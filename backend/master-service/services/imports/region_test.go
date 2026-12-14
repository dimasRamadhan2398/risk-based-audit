package imports

import (
	"bytes"
	"context"
	"testing"

	"master-service/models"
	"master-service/pkg/importer"
	regionRepo "master-service/repositories/region"
	regionSvc "master-service/services/region"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const testDDL = `
CREATE TABLE regions (
	id TEXT PRIMARY KEY, code TEXT NOT NULL, name TEXT NOT NULL,
	scope TEXT NOT NULL DEFAULT 'DOMESTIC', description TEXT, head_employee_id TEXT,
	sort_order INTEGER NOT NULL DEFAULT 0, is_active NUMERIC DEFAULT 1,
	created_at DATETIME, updated_at DATETIME, deleted_at DATETIME);
CREATE UNIQUE INDEX uq_regions_code_live ON regions (code) WHERE deleted_at IS NULL;
CREATE TABLE locations (
	id TEXT PRIMARY KEY, name TEXT NOT NULL, address TEXT NOT NULL DEFAULT '', city TEXT NOT NULL DEFAULT '',
	province TEXT, postal_code TEXT, country TEXT DEFAULT 'Indonesia', latitude REAL, longitude REAL,
	is_active NUMERIC DEFAULT 1, created_at DATETIME, updated_at DATETIME, deleted_at DATETIME,
	company_id TEXT, parent_location_id TEXT, level INTEGER, office_code TEXT,
	office_function TEXT NOT NULL DEFAULT 'operational', head_employee_id TEXT, region_id TEXT);
CREATE TABLE employees (
	id TEXT PRIMARY KEY, employee_code TEXT NOT NULL, full_name TEXT NOT NULL, deleted_at DATETIME);
`

func openRegionImportDB(t *testing.T) (*gorm.DB, *importer.Schema) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.Exec(testDDL).Error; err != nil {
		t.Fatalf("create tables: %v", err)
	}
	svc := regionSvc.NewService(regionRepo.NewRegionRepository(db))
	return db, newRegionSchema(db, svc)
}

func addEmployee(t *testing.T, db *gorm.DB, code, fullName string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if err := db.Exec(`INSERT INTO employees (id, employee_code, full_name) VALUES (?, ?, ?)`, id.String(), code, fullName).Error; err != nil {
		t.Fatalf("insert employee: %v", err)
	}
	return id
}

func buildRegionXLSX(t *testing.T, header []any, rows [][]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	_ = f.SetSheetName("Sheet1", importer.SheetData)
	put := func(r int, vals []any) {
		for i, v := range vals {
			if v == nil {
				continue
			}
			cell, _ := excelize.CoordinatesToCellName(i+1, r)
			if err := f.SetCellValue(importer.SheetData, cell, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	put(1, header)
	for i, r := range rows {
		put(i+2, r)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

var stdRegionHeader = []any{"Kode Region *", "Nama Region *", "Cakupan *", "Deskripsi", "Kepala Region", "Urutan", "Aktif"}

func TestRegionImport_TemplateIncludesEmployeeCodes(t *testing.T) {
	db, schema := openRegionImportDB(t)
	addEmployee(t, db, "EMP-0001", "Budi Santoso")
	addEmployee(t, db, "EMP-0002", "Siti Aminah")

	b, err := importer.BuildTemplate(context.Background(), schema, importer.DefaultLimits())
	if err != nil {
		t.Fatalf("BuildTemplate: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if got := f.GetSheetList(); len(got) != 3 || got[0] != importer.SheetData || got[1] != importer.SheetInstructions || got[2] != importer.SheetLists {
		t.Fatalf("sheets = %v", got)
	}
	// Column A in Daftar is Scope enum, Column B is head_employee options.
	firstCode, _ := f.GetCellValue(importer.SheetLists, "B2")
	secondCode, _ := f.GetCellValue(importer.SheetLists, "B3")
	if firstCode != "EMP-0001" || secondCode != "EMP-0002" {
		t.Fatalf("Daftar employee codes = %q, %q", firstCode, secondCode)
	}
}

func TestRegionImport_CreateUpdateUnchangedAndPreserveBlankOptional(t *testing.T) {
	ctx := context.Background()
	db, schema := openRegionImportDB(t)
	emp1 := addEmployee(t, db, "EMP-0001", "Budi Santoso")
	emp2 := addEmployee(t, db, "EMP-0002", "Siti Aminah")
	emp3 := addEmployee(t, db, "EMP-0003", "Andi Wijaya")

	content := buildRegionXLSX(t, stdRegionHeader, [][]any{
		{" jatim ", "Region Jawa Timur", "domestic", "Wilayah Timur", "emp-0001", 10, "Ya"},
		{"jabar", "Region Jawa Barat", "DOMESTIC", "Wilayah Barat", "Siti Aminah", 20, "Tidak"},
		{"apac", "Asia Pacific", "INTERNATIONAL", nil, emp3.String(), 30, "Ya"},
	})
	parsed, ferr := importer.ReadWorkbook(content, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}

	// Dry-run preview must not write.
	prev, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if prev.Create != 3 || prev.Update != 0 || prev.Invalid != 0 {
		t.Fatalf("preview = %+v", prev)
	}
	var cnt int64
	db.Model(&models.Region{}).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("preview wrote %d rows", cnt)
	}

	// Commit creates all 3.
	rep, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if rep.Create != 3 || rep.Update != 0 || rep.Unchanged != 0 {
		t.Fatalf("commit = %+v", rep)
	}

	var jatim, jabar, apac models.Region
	db.First(&jatim, "code = ?", "JATIM")
	db.First(&jabar, "code = ?", "JABAR")
	db.First(&apac, "code = ?", "APAC")
	if jatim.HeadEmployeeID == nil || *jatim.HeadEmployeeID != emp1 || !jatim.IsActive || jatim.SortOrder != 10 {
		t.Fatalf("jatim = %+v", jatim)
	}
	if jabar.HeadEmployeeID == nil || *jabar.HeadEmployeeID != emp2 || jabar.IsActive || jabar.SortOrder != 20 {
		t.Fatalf("jabar = %+v", jabar)
	}
	if apac.HeadEmployeeID == nil || *apac.HeadEmployeeID != emp3 || apac.Scope != models.RegionScopeInternational {
		t.Fatalf("apac = %+v", apac)
	}

	// Re-importing identical rows produces Unchanged.
	rep2, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("re-import: %v", err)
	}
	if rep2.Unchanged != 3 || rep2.Create != 0 || rep2.Update != 0 {
		t.Fatalf("re-import = %+v", rep2)
	}

	// Updating JATIM with blank optional cells preserves description, head, sort_order, is_active.
	updBytes := buildRegionXLSX(t, []any{"Kode Region *", "Nama Region *", "Cakupan *"}, [][]any{
		{"JATIM", "Region Surabaya Baru", "DOMESTIC"},
		{"JABAR", "Region Jawa Barat", "DOMESTIC"},
	})
	updParsed, ferr := importer.ReadWorkbook(updBytes, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("upd ReadWorkbook: %v", ferr)
	}
	rep3, err := importer.Run(ctx, schema, updParsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("update run: %v", err)
	}
	if rep3.Update != 1 || rep3.Unchanged != 1 {
		t.Fatalf("update report = %+v", rep3)
	}
	var jatimAfter models.Region
	db.First(&jatimAfter, "code = ?", "JATIM")
	if jatimAfter.Name != "Region Surabaya Baru" ||
		jatimAfter.Description == nil || *jatimAfter.Description != "Wilayah Timur" ||
		jatimAfter.HeadEmployeeID == nil || *jatimAfter.HeadEmployeeID != emp1 ||
		jatimAfter.SortOrder != 10 || !jatimAfter.IsActive {
		t.Fatalf("optional fields not preserved: %+v", jatimAfter)
	}
}

func TestRegionImport_ValidationErrors(t *testing.T) {
	ctx := context.Background()
	db, schema := openRegionImportDB(t)
	addEmployee(t, db, "EMP-0001", "Dewi Lestari")
	addEmployee(t, db, "EMP-0002", "Dewi Lestari")

	// Missing required column.
	_, ferr := importer.ReadWorkbook(buildRegionXLSX(t, []any{"Kode Region", "Nama Region"}, [][]any{{"A", "B"}}), schema, importer.DefaultLimits())
	if ferr == nil || ferr.Code != importer.FileMissingCols {
		t.Fatalf("missing col = %v, want %s", ferr, importer.FileMissingCols)
	}

	content := buildRegionXLSX(t, stdRegionHeader, [][]any{
		{"jatim", "Region Timur", "DOMESTIC", nil, nil, nil, nil},
		{"JATIM", "Duplicate", "DOMESTIC", nil, nil, nil, nil},           // duplicate case-insensitive code
		{"BAD1", "Bad Scope", "GALAXY", nil, nil, nil, nil},             // invalid enum
		{"BAD2", nil, "DOMESTIC", nil, nil, nil, nil},                   // missing name
		{"BAD3", "No Head", "DOMESTIC", nil, "EMP-9999", nil, nil},      // unknown employee
		{"BAD4", "Ambig Head", "DOMESTIC", nil, "Dewi Lestari", nil, nil}, // ambiguous full_name
	})
	parsed, ferr := importer.ReadWorkbook(content, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}
	rep, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("Run preview: %v", err)
	}
	if rep.Create != 1 || rep.Invalid != 5 {
		t.Fatalf("report = %+v", rep)
	}
	codes := map[int]string{}
	for _, e := range rep.Errors {
		codes[e.Row] = e.Code
	}
	want := map[int]string{
		3: importer.CodeDuplicateInFile,
		4: importer.CodeInvalidEnum,
		5: importer.CodeRequired,
		6: "REFERENCE_NOT_FOUND",
		7: "AMBIGUOUS_REFERENCE",
	}
	for row, wantCode := range want {
		if codes[row] != wantCode {
			t.Errorf("row %d code = %q, want %q", row, codes[row], wantCode)
		}
	}
}
