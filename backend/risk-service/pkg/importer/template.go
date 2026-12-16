package importer

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

const maxListOptions = 5000

// BuildTemplate generates the downloadable .xlsx template of a schema:
//
//	Data      header row (required columns marked *), typed/validated columns
//	Petunjuk  instructions and a description of every column
//	Daftar    hidden lists feeding the dropdowns
//
// The workbook description carries a marker so ReadWorkbook can tell a
// generated template from a team's own file and reject a template of another
// module.
func BuildTemplate(ctx context.Context, s *Schema, lim Limits) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetSheetName("Sheet1", SheetData); err != nil {
		return nil, err
	}
	if _, err := f.NewSheet(SheetInstructions); err != nil {
		return nil, err
	}
	if _, err := f.NewSheet(SheetLists); err != nil {
		return nil, err
	}

	st, err := newTemplateStyles(f)
	if err != nil {
		return nil, err
	}

	lastRow := lim.MaxRows + 1
	listCol := 0 // columns used so far in the Daftar sheet
	for i := range s.Columns {
		c := &s.Columns[i]
		letter, _ := excelize.ColumnNumberToName(i + 1)

		header := c.Header
		hStyle := st.header
		if c.Required {
			header += " *"
			hStyle = st.headerRequired
		}
		cell := letter + "1"
		if err := f.SetCellValue(SheetData, cell, header); err != nil {
			return nil, err
		}
		if err := f.SetCellStyle(SheetData, cell, cell, hStyle); err != nil {
			return nil, err
		}
		if err := f.SetColWidth(SheetData, letter, letter, columnWidth(c)); err != nil {
			return nil, err
		}
		// Text columns are formatted as text so "001" keeps its zeros.
		switch c.Type {
		case TypeString, TypeEnum:
			if err := f.SetColStyle(SheetData, letter, st.text); err != nil {
				return nil, err
			}
		case TypeDate:
			if err := f.SetColStyle(SheetData, letter, st.date); err != nil {
				return nil, err
			}
		}
		sqref := fmt.Sprintf("%s2:%s%d", letter, letter, lastRow)
		dv, err := columnValidation(ctx, f, c, sqref, &listCol)
		if err != nil {
			return nil, err
		}
		if dv != nil {
			if err := f.AddDataValidation(SheetData, dv); err != nil {
				return nil, err
			}
		}
	}
	if err := f.SetRowHeight(SheetData, 1, 30); err != nil {
		return nil, err
	}
	if err := f.SetPanes(SheetData, &excelize.Panes{
		Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft",
		Selection: []excelize.Selection{{SQRef: "A2", ActiveCell: "A2", Pane: "bottomLeft"}},
	}); err != nil {
		return nil, err
	}

	if err := writeInstructions(f, s, lim, st); err != nil {
		return nil, err
	}
	if err := f.SetSheetVisible(SheetLists, false); err != nil {
		return nil, err
	}
	if err := f.SetDocProps(&excelize.DocProperties{
		Title:       s.Title + " - Import Template",
		Subject:     "AuditSphere Import Template",
		Description: templateMarker(s),
		Creator:     "AuditSphere",
	}); err != nil {
		return nil, err
	}
	idx, _ := f.GetSheetIndex(SheetData)
	f.SetActiveSheet(idx)

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

type templateStyles struct{ header, headerRequired, text, date, title, wrap, bold int }

func newTemplateStyles(f *excelize.File) (*templateStyles, error) {
	var st templateStyles
	var err error
	border := []excelize.Border{
		{Type: "left", Color: "BFBFBF", Style: 1}, {Type: "right", Color: "BFBFBF", Style: 1},
		{Type: "top", Color: "BFBFBF", Style: 1}, {Type: "bottom", Color: "BFBFBF", Style: 1},
	}
	align := &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true}
	if st.header, err = f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: "1F2937"}, Border: border, Alignment: align,
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"E5E7EB"}},
	}); err != nil {
		return nil, err
	}
	if st.headerRequired, err = f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Border: border, Alignment: align,
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"1D4ED8"}},
	}); err != nil {
		return nil, err
	}
	text49 := 49 // "@"
	if st.text, err = f.NewStyle(&excelize.Style{NumFmt: text49}); err != nil {
		return nil, err
	}
	dateFmt := "yyyy-mm-dd"
	if st.date, err = f.NewStyle(&excelize.Style{CustomNumFmt: &dateFmt}); err != nil {
		return nil, err
	}
	if st.title, err = f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 14}}); err != nil {
		return nil, err
	}
	if st.bold, err = f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Border: border,
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"E5E7EB"}}}); err != nil {
		return nil, err
	}
	if st.wrap, err = f.NewStyle(&excelize.Style{Border: border,
		Alignment: &excelize.Alignment{Vertical: "top", WrapText: true}}); err != nil {
		return nil, err
	}
	return &st, nil
}

func columnWidth(c *Column) float64 {
	w := float64(len(c.Header)) + 6
	if c.MaxLen > 0 && float64(c.MaxLen)+2 > w && c.MaxLen <= 60 {
		w = float64(c.MaxLen) + 2
	}
	switch {
	case w < 14:
		w = 14
	case w > 50:
		w = 50
	}
	return w
}

// columnValidation builds the Excel data validation of one column (nil when the
// column needs none). Dropdown lists live in the hidden Daftar sheet.
func columnValidation(ctx context.Context, f *excelize.File, c *Column, sqref string, listCol *int) (*excelize.DataValidation, error) {
	dv := excelize.NewDataValidation(!c.Required)
	dv.SetSqref(sqref)
	dv.ShowErrorMessage = true
	var errMsg string
	switch c.Type {
	case TypeEnum:
		errMsg = "Choose one of the listed values."
		ref, err := writeList(f, c.Header, c.Enum, listCol)
		if err != nil {
			return nil, err
		}
		dv.SetSqrefDropList(ref)
	case TypeBool:
		errMsg = "Choose Ya or Tidak."
		if err := dv.SetDropList([]string{"Ya", "Tidak"}); err != nil {
			return nil, err
		}
	case TypeInt, TypeDecimal:
		lo, hi := -1e15, 1e15
		if c.Min != nil {
			lo = *c.Min
		}
		if c.Max != nil {
			hi = *c.Max
		}
		dvType := excelize.DataValidationTypeDecimal
		errMsg = fmt.Sprintf("Enter a number between %s and %s.", fmtNum(lo), fmtNum(hi))
		if c.Type == TypeInt {
			dvType = excelize.DataValidationTypeWhole
			errMsg = fmt.Sprintf("Enter a whole number between %s and %s.", fmtNum(lo), fmtNum(hi))
		}
		if err := dv.SetRange(lo, hi, dvType, excelize.DataValidationOperatorBetween); err != nil {
			return nil, err
		}
	case TypeDate:
		errMsg = "Enter a valid date (1950-2100)."
		lo, hi := excelSerial(minDate), excelSerial(maxDate)
		if err := dv.SetRange(lo, hi, excelize.DataValidationTypeDate, excelize.DataValidationOperatorBetween); err != nil {
			return nil, err
		}
	case TypeString:
		if c.Options != nil {
			opts, err := c.Options(ctx)
			if err != nil {
				return nil, fmt.Errorf("options for %s: %w", c.Key, err)
			}
			if len(opts) > 0 {
				if len(opts) > maxListOptions {
					opts = opts[:maxListOptions]
				}
				ref, err := writeList(f, c.Header, opts, listCol)
				if err != nil {
					return nil, err
				}
				dv.SetSqrefDropList(ref)
				// Typing a value not in the list is allowed: the module decides.
				dv.ShowErrorMessage = false
				return dv, nil
			}
		}
		if c.MaxLen <= 0 {
			return nil, nil
		}
		errMsg = fmt.Sprintf("At most %d characters.", c.MaxLen)
		if err := dv.SetRange(0, c.MaxLen, excelize.DataValidationTypeTextLength, excelize.DataValidationOperatorBetween); err != nil {
			return nil, err
		}
	default:
		return nil, nil
	}
	if errMsg != "" {
		dv.SetError(excelize.DataValidationErrorStyleStop, c.Header, errMsg)
	}
	return dv, nil
}

// writeList stores values in the next free column of the Daftar sheet and
// returns the absolute range to use in a validation.
func writeList(f *excelize.File, title string, values []string, listCol *int) (string, error) {
	*listCol++
	letter, _ := excelize.ColumnNumberToName(*listCol)
	if err := f.SetCellValue(SheetLists, letter+"1", title); err != nil {
		return "", err
	}
	for i, v := range values {
		cell, _ := excelize.CoordinatesToCellName(*listCol, i+2)
		if err := f.SetCellValue(SheetLists, cell, v); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%s!$%s$2:$%s$%d", SheetLists, letter, letter, len(values)+1), nil
}

func writeInstructions(f *excelize.File, s *Schema, lim Limits, st *templateStyles) error {
	set := func(cell string, v any, style int) error {
		if err := f.SetCellValue(SheetInstructions, cell, v); err != nil {
			return err
		}
		if style != 0 {
			return f.SetCellStyle(SheetInstructions, cell, cell, style)
		}
		return nil
	}
	if err := set("A1", "Petunjuk Pengisian - "+s.Title, st.title); err != nil {
		return err
	}
	keyHeaders := make([]string, 0, len(s.KeyColumns))
	for _, k := range s.KeyColumns {
		keyHeaders = append(keyHeaders, s.column(k).Header)
	}
	rules := []string{
		"Isi data pada sheet \"" + SheetData + "\" mulai baris ke-2. Jangan mengubah nama sheet maupun judul kolom.",
		"Kolom bertanda * (header biru) wajib diisi.",
		fmt.Sprintf("Maksimal %d baris data dan %d MB per file. Pisahkan file jika lebih besar.", lim.MaxRows, lim.MaxFileBytes>>20),
		"Kolom kunci: " + strings.Join(keyHeaders, " + ") + ". Jika kunci sudah ada di AuditSphere maka datanya DIPERBARUI; jika belum ada maka data BARU dibuat.",
		"Sebelum disimpan, sistem menampilkan pratinjau berisi jumlah data baru, diperbarui, dan baris yang bermasalah. Tidak ada data yang tersimpan sebelum Anda mengonfirmasi.",
		"Angka: gunakan titik sebagai pemisah desimal atau format sel sebagai Number. Tanggal: gunakan format tanggal Excel atau yyyy-mm-dd.",
		"Teks tidak boleh diawali tanda = atau @.",
	}
	rules = append(rules, s.Notes...)
	row := 3
	for _, r := range rules {
		if err := set(fmt.Sprintf("A%d", row), "- "+r, 0); err != nil {
			return err
		}
		row++
	}
	row++
	heads := []string{"Kolom", "Wajib", "Tipe", "Batas", "Nilai yang diizinkan", "Keterangan", "Contoh"}
	for i, h := range heads {
		cell, _ := excelize.CoordinatesToCellName(i+1, row)
		if err := set(cell, h, st.bold); err != nil {
			return err
		}
	}
	row++
	for i := range s.Columns {
		c := &s.Columns[i]
		required := "Tidak"
		if c.Required {
			required = "Ya"
		}
		vals := []any{c.Header, required, typeLabel(c.Type), limitLabel(c), strings.Join(c.Enum, ", "), c.Help, c.Example}
		for j, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(j+1, row)
			if err := set(cell, v, st.wrap); err != nil {
				return err
			}
		}
		row++
	}
	for col, w := range map[string]float64{"A": 28, "B": 8, "C": 12, "D": 20, "E": 34, "F": 50, "G": 24} {
		if err := f.SetColWidth(SheetInstructions, col, col, w); err != nil {
			return err
		}
	}
	return nil
}

func typeLabel(t ColumnType) string {
	switch t {
	case TypeString:
		return "Teks"
	case TypeInt:
		return "Bilangan bulat"
	case TypeDecimal:
		return "Angka"
	case TypeBool:
		return "Ya/Tidak"
	case TypeDate:
		return "Tanggal"
	case TypeEnum:
		return "Pilihan"
	}
	return string(t)
}

func limitLabel(c *Column) string {
	switch {
	case c.MaxLen > 0:
		return fmt.Sprintf("maks. %d karakter", c.MaxLen)
	case c.Min != nil && c.Max != nil:
		return fmt.Sprintf("%s s/d %s", fmtNum(*c.Min), fmtNum(*c.Max))
	case c.Min != nil:
		return "min. " + fmtNum(*c.Min)
	case c.Max != nil:
		return "maks. " + fmtNum(*c.Max)
	case c.Type == TypeDate:
		return fmt.Sprintf("%d-%d", minDate.Year(), maxDate.Year())
	}
	return ""
}

// excelSerial is the Excel (1900 system) serial number of a date after 1900-03-01.
func excelSerial(t time.Time) int {
	return int(t.Sub(time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)).Hours() / 24)
}
