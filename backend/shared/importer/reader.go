package importer

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Sheet names of generated templates.
const (
	SheetData         = "Data"
	SheetInstructions = "Petunjuk"
	SheetLists        = "Daftar"
)

// Limits bounds what one import may contain. The defaults are the product
// decision: 10 MB and 5,000 data rows per import.
type Limits struct {
	MaxFileBytes    int64
	MaxRows         int
	MaxColumns      int
	MaxErrorsStored int // errors kept on the job record / returned in full
	PreviewRows     int // per-row results returned in a preview
}

// DefaultLimits returns the standard limits.
func DefaultLimits() Limits {
	return Limits{MaxFileBytes: 10 << 20, MaxRows: 5000, MaxColumns: 100, MaxErrorsStored: 1000, PreviewRows: 200}
}

// FileError is a problem with the file as a whole (nothing can be imported).
type FileError struct {
	Code    string   `json:"code"`
	Message string   `json:"message"`
	Details []string `json:"details,omitempty"`
}

func (e *FileError) Error() string { return e.Code + ": " + e.Message }

// File-level error codes.
const (
	FileTooLarge      = "FILE_TOO_LARGE"
	FileNotXLSX       = "FILE_NOT_XLSX"
	FileUnreadable    = "FILE_UNREADABLE"
	FileNoSheet       = "NO_SHEET"
	FileNoHeader      = "NO_HEADER"
	FileMissingCols   = "MISSING_COLUMNS"
	FileDuplicateCol  = "DUPLICATE_COLUMN"
	FileTooManyRows   = "TOO_MANY_ROWS"
	FileTooManyCols   = "TOO_MANY_COLUMNS"
	FileEmpty         = "NO_DATA_ROWS"
	FileWrongTemplate = "WRONG_TEMPLATE"
)

// rawRow is one data row before type conversion.
type rawRow struct {
	Num   int               // 1-based Excel row number
	Cells map[string]string // by Column.Key; only non-empty cells
}

// Parsed is a workbook read against a schema.
type Parsed struct {
	Sheet string
	// Unknown lists header cells that matched no column; they are ignored.
	Unknown []string
	Rows    []rawRow
	// TemplateModule/TemplateVersion come from the template marker, if any.
	TemplateModule  string
	TemplateVersion int
}

// templateMarker is written to the workbook description by BuildTemplate.
func templateMarker(s *Schema) string {
	return fmt.Sprintf("AuditSphere-Import module=%s version=%d layout=%d", s.Module, s.Version, SchemaVersion)
}

func parseMarker(desc string) (module string, version int, ok bool) {
	if !strings.HasPrefix(desc, "AuditSphere-Import ") {
		return "", 0, false
	}
	for _, kv := range strings.Fields(strings.TrimPrefix(desc, "AuditSphere-Import ")) {
		k, v, found := strings.Cut(kv, "=")
		if !found {
			continue
		}
		switch k {
		case "module":
			module = v
		case "version":
			version, _ = strconv.Atoi(v)
		}
	}
	return module, version, module != ""
}

// ReadWorkbook reads an .xlsx against schema s. Headers are matched by
// NormalizeHeader on Header, Key and Aliases, so column order is irrelevant.
func ReadWorkbook(content []byte, s *Schema, lim Limits) (*Parsed, *FileError) {
	return ReadWorkbookWithMapping(content, s, lim, nil)
}

// ReadWorkbookWithMapping reads an .xlsx against schema s using an optional
// custom MappingSpec (sheet, header row, column mapping, and value conversions).
func ReadWorkbookWithMapping(content []byte, s *Schema, lim Limits, spec *MappingSpec) (*Parsed, *FileError) {
	if int64(len(content)) > lim.MaxFileBytes {
		return nil, &FileError{Code: FileTooLarge,
			Message: fmt.Sprintf("File is larger than %d MB", lim.MaxFileBytes>>20)}
	}
	// .xlsx is a zip container; .xls/.csv/.pdf renamed to .xlsx are rejected here.
	if len(content) < 4 || !bytes.HasPrefix(content, []byte("PK\x03\x04")) {
		return nil, &FileError{Code: FileNotXLSX, Message: "The file is not an .xlsx workbook"}
	}
	f, err := excelize.OpenReader(bytes.NewReader(content), excelize.Options{
		// Guards against zip bombs: a 10 MB upload may not inflate past this.
		UnzipSizeLimit:    200 << 20,
		UnzipXMLSizeLimit: 64 << 20,
	})
	if err != nil {
		return nil, &FileError{Code: FileUnreadable, Message: "The workbook could not be read (corrupt or password protected)"}
	}
	defer f.Close()

	p := &Parsed{}
	if props, err := f.GetDocProps(); err == nil && props != nil {
		if m, v, ok := parseMarker(props.Description); ok {
			p.TemplateModule, p.TemplateVersion = m, v
			if m != s.Module {
				return nil, &FileError{Code: FileWrongTemplate,
					Message: fmt.Sprintf("This is the template for %q, not %q", m, s.Module)}
			}
		}
	}

	var sheet string
	if spec != nil && strings.TrimSpace(spec.Sheet) != "" {
		sheet = pickNamedSheet(f, spec.Sheet)
		if sheet == "" {
			return nil, &FileError{Code: FileNoSheet,
				Message: fmt.Sprintf("Sheet %q was not found in the workbook", strings.TrimSpace(spec.Sheet))}
		}
	} else {
		sheet = pickSheet(f)
		if sheet == "" {
			return nil, &FileError{Code: FileNoSheet, Message: "The workbook has no visible sheet"}
		}
	}
	p.Sheet = sheet

	rows, err := f.Rows(sheet)
	if err != nil {
		return nil, &FileError{Code: FileUnreadable, Message: "The data sheet could not be read"}
	}
	defer rows.Close()

	var valMaps map[string]map[string]string
	if spec != nil && len(spec.ValueMaps) > 0 {
		valMaps = make(map[string]map[string]string, len(spec.ValueMaps))
		for colKey, vm := range spec.ValueMaps {
			lowered := make(map[string]string, len(vm))
			for raw, target := range vm {
				if k := strings.ToLower(strings.TrimSpace(raw)); k != "" {
					lowered[k] = target
				}
			}
			if len(lowered) > 0 {
				valMaps[colKey] = lowered
			}
		}
	}

	targetHeaderRow := 0
	if spec != nil && spec.HeaderRow > 0 {
		targetHeaderRow = spec.HeaderRow
	}

	colByIndex := map[int]*Column{}
	headerFound := false
	rowNum := 0
	scanned := 0
	for rows.Next() {
		rowNum++
		if !headerFound && targetHeaderRow > 0 && rowNum < targetHeaderRow {
			continue
		}
		cells, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, &FileError{Code: FileUnreadable, Message: fmt.Sprintf("Row %d could not be read", rowNum)}
		}
		if !headerFound {
			if targetHeaderRow > 0 {
				if blankRow(cells) {
					return nil, &FileError{Code: FileNoHeader,
						Message: fmt.Sprintf("Header row %d is empty", targetHeaderRow)}
				}
			} else if blankRow(cells) {
				scanned++
				if scanned > 10 {
					break
				}
				continue
			}
			if len(cells) > lim.MaxColumns {
				return nil, &FileError{Code: FileTooManyCols,
					Message: fmt.Sprintf("More than %d columns", lim.MaxColumns)}
			}
			var ferr *FileError
			if spec != nil && len(spec.Columns) > 0 {
				colByIndex, p.Unknown, ferr = mapHeaderWithSpec(s, cells, spec)
			} else {
				colByIndex, p.Unknown, ferr = mapHeader(s, cells)
			}
			if ferr != nil {
				return nil, ferr
			}
			headerFound = true
			continue
		}
		if blankRow(cells) {
			continue
		}
		if len(p.Rows) >= lim.MaxRows {
			return nil, &FileError{Code: FileTooManyRows,
				Message: fmt.Sprintf("More than %d data rows; split the file", lim.MaxRows)}
		}
		rr := rawRow{Num: rowNum, Cells: map[string]string{}}
		for idx, col := range colByIndex {
			if idx < len(cells) {
				if v := strings.TrimSpace(cells[idx]); v != "" {
					if vm := valMaps[col.Key]; vm != nil {
						if mapped, hit := vm[strings.ToLower(v)]; hit {
							v = mapped
						}
					}
					rr.Cells[col.Key] = v
				}
			}
		}
		if len(rr.Cells) == 0 {
			continue // only unknown columns filled
		}
		p.Rows = append(p.Rows, rr)
	}
	if err := rows.Error(); err != nil {
		return nil, &FileError{Code: FileUnreadable, Message: "The data sheet could not be read"}
	}
	if !headerFound {
		return nil, &FileError{Code: FileNoHeader, Message: "No header row found in the first rows of the sheet"}
	}
	if len(p.Rows) == 0 {
		return nil, &FileError{Code: FileEmpty, Message: "The file has a header but no data rows"}
	}
	return p, nil
}

func pickNamedSheet(f *excelize.File, wanted string) string {
	w := strings.TrimSpace(wanted)
	for _, n := range f.GetSheetList() {
		if strings.EqualFold(n, w) {
			return n
		}
	}
	return ""
}

// pickSheet prefers the "Data" sheet of a generated template, otherwise the
// first visible sheet.
func pickSheet(f *excelize.File) string {
	list := f.GetSheetList()
	for _, n := range list {
		if strings.EqualFold(n, SheetData) {
			return n
		}
	}
	for _, n := range list {
		if vis, err := f.GetSheetVisible(n); err == nil && vis {
			return n
		}
	}
	return ""
}

func blankRow(cells []string) bool {
	for _, c := range cells {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

// mapHeader maps header cells to schema columns.
func mapHeader(s *Schema, cells []string) (map[int]*Column, []string, *FileError) {
	lookup := map[string]*Column{}
	for i := range s.Columns {
		c := &s.Columns[i]
		for _, n := range append([]string{c.Header, c.Key}, c.Aliases...) {
			lookup[NormalizeHeader(n)] = c
		}
	}
	byIndex := map[int]*Column{}
	seen := map[string]int{}
	var unknown []string
	for i, h := range cells {
		if strings.TrimSpace(h) == "" {
			continue
		}
		c, ok := lookup[NormalizeHeader(h)]
		if !ok {
			unknown = append(unknown, strings.TrimSpace(h))
			continue
		}
		if prev, dup := seen[c.Key]; dup {
			return nil, nil, &FileError{Code: FileDuplicateCol,
				Message: fmt.Sprintf("Column %q appears twice (columns %d and %d)", c.Header, prev+1, i+1)}
		}
		seen[c.Key] = i
		byIndex[i] = c
	}
	var missing []string
	for _, c := range s.Columns {
		if _, ok := seen[c.Key]; !ok && c.Required {
			missing = append(missing, c.Header)
		}
	}
	if len(missing) > 0 {
		return nil, nil, &FileError{Code: FileMissingCols,
			Message: "Required columns are missing from the header row", Details: missing}
	}
	return byIndex, unknown, nil
}

// mapHeaderWithSpec maps header cells to schema columns according to an
// explicit MappingSpec. It resolves by SourceIndex when its header matches (or
// when no SourceHeader is given) and otherwise falls back to normalized header
// name lookup so reordered columns in custom files still work seamlessly.
func mapHeaderWithSpec(s *Schema, cells []string, spec *MappingSpec) (map[int]*Column, []string, *FileError) {
	byIndex := map[int]*Column{}
	seenCols := map[string]int{}

	findByHeader := func(normHdr string) int {
		for i, h := range cells {
			if strings.TrimSpace(h) != "" && NormalizeHeader(h) == normHdr {
				if _, used := byIndex[i]; !used {
					return i
				}
			}
		}
		for i, h := range cells {
			if strings.TrimSpace(h) != "" && NormalizeHeader(h) == normHdr {
				return i
			}
		}
		return -1
	}

	for _, cm := range spec.Columns {
		col := s.column(cm.ColumnKey)
		if col == nil {
			continue
		}
		idx := -1
		srcNorm := NormalizeHeader(cm.SourceHeader)
		if cm.SourceIndex != nil && *cm.SourceIndex >= 0 && *cm.SourceIndex < len(cells) {
			candIdx := *cm.SourceIndex
			if srcNorm == "" || NormalizeHeader(cells[candIdx]) == srcNorm {
				idx = candIdx
			} else {
				if found := findByHeader(srcNorm); found >= 0 {
					idx = found
				} else {
					idx = candIdx
				}
			}
		} else if srcNorm != "" {
			idx = findByHeader(srcNorm)
		}

		if idx < 0 {
			continue
		}
		if prevCol, used := byIndex[idx]; used {
			return nil, nil, &FileError{Code: FileDuplicateCol,
				Message: fmt.Sprintf("Source column %d is mapped to both %q and %q", idx+1, prevCol.Header, col.Header)}
		}
		if prevIdx, dup := seenCols[col.Key]; dup {
			return nil, nil, &FileError{Code: FileDuplicateCol,
				Message: fmt.Sprintf("Column %q appears twice (columns %d and %d)", col.Header, prevIdx+1, idx+1)}
		}
		byIndex[idx] = col
		seenCols[col.Key] = idx
	}

	var missing []string
	for _, c := range s.Columns {
		if _, ok := seenCols[c.Key]; !ok && c.Required {
			missing = append(missing, c.Header)
		}
	}
	if len(missing) > 0 {
		return nil, nil, &FileError{Code: FileMissingCols,
			Message: "Required columns are missing or unmapped", Details: missing}
	}

	var unknown []string
	for i, h := range cells {
		if strings.TrimSpace(h) == "" {
			continue
		}
		if byIndex[i] == nil {
			unknown = append(unknown, strings.TrimSpace(h))
		}
	}
	return byIndex, unknown, nil
}
