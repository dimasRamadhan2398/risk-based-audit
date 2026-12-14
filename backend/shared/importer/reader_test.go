package importer

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestReadWorkbook_HeaderOrderAliasesAndBlankRows(t *testing.T) {
	s := testSchema(newFakeHandler())
	content := buildXLSX(t,
		[]any{"Nama", "Kind *", "kode", "Extra Col"}, // reordered, aliases, unknown column
		[][]any{
			{"Alpha thing", "alpha", "T-01", "x"},
			{nil, nil, nil, nil}, // blank row is skipped
			{"Beta thing", "BETA", "T-02", nil},
			{nil, nil, nil, "only unknown filled"}, // ignored
		})
	p, ferr := ReadWorkbook(content, s, DefaultLimits())
	if ferr != nil {
		t.Fatalf("unexpected file error: %v", ferr)
	}
	if len(p.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(p.Rows))
	}
	if p.Rows[0].Num != 2 || p.Rows[1].Num != 4 {
		t.Errorf("row numbers = %d,%d want 2,4", p.Rows[0].Num, p.Rows[1].Num)
	}
	if p.Rows[0].Cells["code"] != "T-01" || p.Rows[0].Cells["name"] != "Alpha thing" {
		t.Errorf("cells not mapped by header: %#v", p.Rows[0].Cells)
	}
	if len(p.Unknown) != 1 || p.Unknown[0] != "Extra Col" {
		t.Errorf("unknown = %v", p.Unknown)
	}
}

func TestReadWorkbook_FileErrors(t *testing.T) {
	s := testSchema(newFakeHandler())
	lim := DefaultLimits()
	lim.MaxRows = 2

	check := func(name string, content []byte, l Limits, wantCode string) {
		t.Helper()
		_, ferr := ReadWorkbook(content, s, l)
		if ferr == nil || ferr.Code != wantCode {
			t.Errorf("%s: got %v, want %s", name, ferr, wantCode)
		}
	}
	check("not a zip", []byte("a,b,c\n1,2,3"), DefaultLimits(), FileNotXLSX)
	check("fake xlsx", append([]byte("PK\x03\x04"), []byte("garbage")...), DefaultLimits(), FileUnreadable)

	tiny := DefaultLimits()
	tiny.MaxFileBytes = 100
	check("too large", buildXLSX(t, stdHeader, [][]any{{"a", "b", "ALPHA"}}), tiny, FileTooLarge)

	check("missing required", buildXLSX(t, []any{"Code", "Name"}, [][]any{{"a", "b"}}), DefaultLimits(), FileMissingCols)
	check("duplicate column", buildXLSX(t, []any{"Code", "Kode", "Name", "Kind"}, [][]any{{"a", "a", "b", "ALPHA"}}), DefaultLimits(), FileDuplicateCol)
	check("no data rows", buildXLSX(t, stdHeader, nil), DefaultLimits(), FileEmpty)
	check("too many rows", buildXLSX(t, stdHeader, [][]any{
		{"a", "n", "ALPHA"}, {"b", "n", "ALPHA"}, {"c", "n", "ALPHA"},
	}), lim, FileTooManyRows)
	check("empty sheet", buildXLSX(t, nil, nil), DefaultLimits(), FileNoHeader)
}

func TestReadWorkbook_WrongTemplateModule(t *testing.T) {
	s := testSchema(newFakeHandler())
	other := testSchema(newFakeHandler())
	other.Module = "test.other"
	tpl, err := BuildTemplate(context.Background(), other, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	_, ferr := ReadWorkbook(tpl, s, DefaultLimits())
	if ferr == nil || ferr.Code != FileWrongTemplate {
		t.Fatalf("got %v, want %s", ferr, FileWrongTemplate)
	}
}

func TestBuildTemplate_StructureAndRoundTrip(t *testing.T) {
	s := testSchema(newFakeHandler())
	b, err := BuildTemplate(context.Background(), s, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if got := f.GetSheetList(); len(got) != 3 || got[0] != SheetData || got[1] != SheetInstructions || got[2] != SheetLists {
		t.Fatalf("sheets = %v", got)
	}
	if vis, _ := f.GetSheetVisible(SheetLists); vis {
		t.Error("lists sheet must be hidden")
	}
	h1, _ := f.GetCellValue(SheetData, "A1")
	h4, _ := f.GetCellValue(SheetData, "D1")
	if h1 != "Code *" || h4 != "Quantity" {
		t.Errorf("headers = %q, %q (required columns carry *)", h1, h4)
	}
	dvs, err := f.GetDataValidations(SheetData)
	if err != nil {
		t.Fatal(err)
	}
	if len(dvs) < 6 {
		t.Errorf("expected validations on enum/int/decimal/date/bool/options/length columns, got %d", len(dvs))
	}
	if deptList, _ := f.GetCellValue(SheetLists, "B2"); deptList != "Finance" {
		t.Errorf("options list not written to Daftar: %q", deptList)
	}
	props, _ := f.GetDocProps()
	if !strings.Contains(props.Description, "module=test.thing") {
		t.Errorf("marker missing: %q", props.Description)
	}

	// A filled-in template reads back; the empty template is "no data rows".
	if _, ferr := ReadWorkbook(b, s, DefaultLimits()); ferr == nil || ferr.Code != FileEmpty {
		t.Fatalf("empty template: %v", ferr)
	}
	_ = f.SetCellValue(SheetData, "A2", "T-01")
	_ = f.SetCellValue(SheetData, "B2", "Thing")
	_ = f.SetCellValue(SheetData, "C2", "ALPHA")
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	p, ferr := ReadWorkbook(buf.Bytes(), s, DefaultLimits())
	if ferr != nil || len(p.Rows) != 1 || p.TemplateModule != "test.thing" {
		t.Fatalf("filled template: err=%v rows=%v module=%q", ferr, p, "")
	}
}

func TestBuildTemplate_TextColumnKeepsLeadingZeros(t *testing.T) {
	s := testSchema(newFakeHandler())
	b, _ := BuildTemplate(context.Background(), s, DefaultLimits())
	f, _ := excelize.OpenReader(bytes.NewReader(b))
	defer f.Close()
	// Writing "007" into a text-formatted column must read back unchanged.
	_ = f.SetCellValue(SheetData, "A2", "007")
	_ = f.SetCellValue(SheetData, "B2", "n")
	_ = f.SetCellValue(SheetData, "C2", "BETA")
	var buf bytes.Buffer
	_ = f.Write(&buf)
	p, ferr := ReadWorkbook(buf.Bytes(), s, DefaultLimits())
	if ferr != nil {
		t.Fatal(ferr)
	}
	if got := p.Rows[0].Cells["code"]; got != "007" {
		t.Errorf("code = %q, want 007", got)
	}
}
