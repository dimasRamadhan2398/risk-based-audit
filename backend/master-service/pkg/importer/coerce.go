package importer

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

// Stable machine codes for cell errors. The frontend maps them to translated
// messages; Message is an English fallback.
const (
	CodeRequired        = "REQUIRED"
	CodeTooLong         = "TOO_LONG"
	CodeInvalidNumber   = "INVALID_NUMBER"
	CodeOutOfRange      = "OUT_OF_RANGE"
	CodeInvalidDate     = "INVALID_DATE"
	CodeInvalidBool     = "INVALID_BOOL"
	CodeInvalidEnum     = "INVALID_ENUM"
	CodeInvalidChars    = "INVALID_CHARACTERS"
	CodeFormulaLike     = "FORMULA_LIKE"
	CodeExcelError      = "EXCEL_ERROR"
	CodeDuplicateInFile = "DUPLICATE_IN_FILE"
	CodeRowFailed       = "ROW_FAILED"
)

// Dates outside this window are rejected. A bare small number in a date cell is
// far more likely a typo (year typed instead of a date) than a 1900s date, and
// Excel serials below 1950 would otherwise be accepted silently.
var (
	minDate = time.Date(1950, 1, 1, 0, 0, 0, 0, time.UTC)
	maxDate = time.Date(2100, 12, 31, 0, 0, 0, 0, time.UTC)
)

var numberRe = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$`)

var dateLayouts = []string{
	"2006-01-02", "2006/01/02", "02/01/2006", "2/1/2006", "02-01-2006", "2-1-2006",
	"02.01.2006", "2 Jan 2006", "02 Jan 2006", "2-Jan-2006", "02-Jan-06", "2 January 2006",
	"January 2, 2006", "20060102", "2006-01-02T15:04:05", "2006-01-02 15:04:05",
	"2006-01-02T15:04:05Z07:00", "02/01/2006 15:04:05",
}

var boolValues = map[string]bool{
	"true": true, "1": true, "yes": true, "y": true, "ya": true, "t": true,
	"benar": true, "aktif": true, "active": true, "x": true,
	"false": false, "0": false, "no": false, "n": false, "tidak": false, "f": false,
	"salah": false, "nonaktif": false, "inactive": false, "non-aktif": false, "tidak aktif": false,
}

// isExcelError reports whether s is a spreadsheet error value (#REF!, ...).
func isExcelError(s string) bool {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "#REF!", "#N/A", "#DIV/0!", "#VALUE!", "#NAME?", "#NULL!", "#NUM!", "#SPILL!", "#CALC!":
		return true
	}
	return false
}

// coerce converts one raw cell to the column's Go type. blank is true for an
// empty cell (no error, no value). On failure err is non-nil and carries the
// code/message; Row/Column/Header/Value are filled by the caller.
func coerce(col *Column, raw string) (value any, blank bool, err *CellError) {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, "\u00a0", " "))
	if raw == "" {
		return nil, true, nil
	}
	if isExcelError(raw) {
		return nil, false, &CellError{Code: CodeExcelError, Message: "The cell contains a spreadsheet error value"}
	}
	switch col.Type {
	case TypeString:
		return coerceString(col, raw)
	case TypeEnum:
		for _, e := range col.Enum {
			if strings.EqualFold(strings.TrimSpace(e), raw) {
				return e, false, nil
			}
		}
		return nil, false, &CellError{Code: CodeInvalidEnum,
			Message: fmt.Sprintf("Value is not one of: %s", strings.Join(col.Enum, ", "))}
	case TypeBool:
		if b, ok := boolValues[strings.ToLower(raw)]; ok {
			return b, false, nil
		}
		return nil, false, &CellError{Code: CodeInvalidBool, Message: "Use TRUE/FALSE, Ya/Tidak or 1/0"}
	case TypeInt:
		f, e := parseNumber(raw)
		if e != nil {
			return nil, false, e
		}
		if f != math.Trunc(f) {
			return nil, false, &CellError{Code: CodeInvalidNumber, Message: "A whole number is required"}
		}
		if math.Abs(f) > 1e15 {
			return nil, false, &CellError{Code: CodeOutOfRange, Message: "Number is too large"}
		}
		if e := checkRange(col, f); e != nil {
			return nil, false, e
		}
		return int64(f), false, nil
	case TypeDecimal:
		f, e := parseNumber(raw)
		if e != nil {
			return nil, false, e
		}
		if e := checkRange(col, f); e != nil {
			return nil, false, e
		}
		return f, false, nil
	case TypeDate:
		return parseDate(raw)
	}
	return nil, false, &CellError{Code: CodeInvalidChars, Message: "Unsupported column type"}
}

func coerceString(col *Column, raw string) (any, bool, *CellError) {
	for _, r := range raw {
		if r == 0 || (unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t') {
			return nil, false, &CellError{Code: CodeInvalidChars, Message: "The text contains control characters"}
		}
	}
	// A leading = or @ would execute as a formula if the data is ever exported
	// back to a spreadsheet, so it is refused outright.
	if raw[0] == '=' || raw[0] == '@' {
		return nil, false, &CellError{Code: CodeFormulaLike, Message: "Text must not start with '=' or '@'"}
	}
	if col.MaxLen > 0 && utf8.RuneCountInString(raw) > col.MaxLen {
		return nil, false, &CellError{Code: CodeTooLong,
			Message: fmt.Sprintf("Text is longer than %d characters", col.MaxLen)}
	}
	return raw, false, nil
}

func checkRange(col *Column, f float64) *CellError {
	if col.Min != nil && f < *col.Min {
		return &CellError{Code: CodeOutOfRange, Message: fmt.Sprintf("Value must be at least %s", fmtNum(*col.Min))}
	}
	if col.Max != nil && f > *col.Max {
		return &CellError{Code: CodeOutOfRange, Message: fmt.Sprintf("Value must be at most %s", fmtNum(*col.Max))}
	}
	return nil
}

func fmtNum(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// parseNumber accepts plain Excel numbers ("1234.5") and typed text in either
// locale. With both '.' and ',' the right-most one is the decimal mark. A lone
// ',' is a decimal mark ("12,5"); repeated separators are thousands marks
// ("1.234.567", "1,234,567"). "1.234" is therefore 1.234, not 1234 - cells
// copied from a report should be formatted as numbers in Excel first.
func parseNumber(raw string) (float64, *CellError) {
	s := strings.ReplaceAll(strings.TrimSpace(raw), " ", "")
	pct := false
	if strings.HasSuffix(s, "%") {
		pct = true
		s = strings.TrimSuffix(s, "%")
	}
	dots, commas := strings.Count(s, "."), strings.Count(s, ",")
	switch {
	case dots > 0 && commas > 0:
		if strings.LastIndex(s, ",") > strings.LastIndex(s, ".") {
			s = strings.ReplaceAll(s, ".", "")
			s = strings.Replace(s, ",", ".", 1)
		} else {
			s = strings.ReplaceAll(s, ",", "")
		}
	case commas == 1:
		s = strings.Replace(s, ",", ".", 1)
	case commas > 1:
		s = strings.ReplaceAll(s, ",", "")
	case dots > 1:
		s = strings.ReplaceAll(s, ".", "")
	}
	if !numberRe.MatchString(s) {
		return 0, &CellError{Code: CodeInvalidNumber, Message: "Not a valid number"}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return 0, &CellError{Code: CodeInvalidNumber, Message: "Not a valid number"}
	}
	if pct {
		f /= 100
	}
	return f, nil
}

func parseDate(raw string) (any, bool, *CellError) {
	bad := &CellError{Code: CodeInvalidDate, Message: "Use a date such as 2026-01-31 or 31/01/2026"}
	// RawCellValue returns real date cells as Excel serial numbers.
	if f, err := strconv.ParseFloat(raw, 64); err == nil && !strings.ContainsAny(raw, "-/ ") {
		if f >= 1 && f < 2958466 {
			t, err := excelize.ExcelDateToTime(f, false)
			if err != nil {
				return nil, false, bad
			}
			return dateOnly(t, bad)
		}
	}
	for _, layout := range dateLayouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return dateOnly(t, bad)
		}
	}
	return nil, false, bad
}

func dateOnly(t time.Time, bad *CellError) (any, bool, *CellError) {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	if d.Before(minDate) || d.After(maxDate) {
		return nil, false, &CellError{Code: CodeInvalidDate, Message: "Date must be between 1950 and 2100"}
	}
	return d, false, nil
}
