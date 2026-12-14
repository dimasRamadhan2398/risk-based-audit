package imports

import (
	"bytes"
	"context"
	"testing"
	"time"

	"master-service/models"
	"master-service/pkg/importer"
	companyRepo "master-service/repositories/company"
	companySvc "master-service/services/company"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const companyTestDDL = `
CREATE TABLE companies (
	id TEXT PRIMARY KEY,
	company_code TEXT NOT NULL,
	company_name TEXT NOT NULL,
	legal_name TEXT,
	tax_id TEXT,
	company_type TEXT NOT NULL,
	parent_id TEXT,
	location_id TEXT,
	phone TEXT,
	email TEXT,
	website TEXT,
	is_active NUMERIC DEFAULT 1,
	established_at DATETIME,
	created_at DATETIME,
	updated_at DATETIME,
	deleted_at DATETIME);
CREATE UNIQUE INDEX idx_companies_company_code ON companies (company_code);
CREATE UNIQUE INDEX idx_companies_tax_id ON companies (tax_id);
CREATE TABLE locations (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	office_code TEXT,
	deleted_at DATETIME);
`

func openCompanyImportDB(t *testing.T) (*gorm.DB, *importer.Schema) {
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
	if err := db.Exec(companyTestDDL).Error; err != nil {
		t.Fatalf("create tables: %v", err)
	}
	svc := companySvc.NewCompanyService(companyRepo.NewCompanyRepository(db))
	return db, newCompanySchema(db, svc)
}

func addCompanyLocation(t *testing.T, db *gorm.DB, name, officeCode string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if err := db.Exec(`INSERT INTO locations (id, name, office_code) VALUES (?, ?, ?)`, id.String(), name, officeCode).Error; err != nil {
		t.Fatalf("insert location: %v", err)
	}
	return id
}

func buildCompanyXLSX(t *testing.T, header []any, rows [][]any) []byte {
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

var stdCompanyHeader = []any{
	"Kode Perusahaan *", "Nama Perusahaan *", "Tipe Perusahaan *", "Nama Legal", "NPWP",
	"Induk Perusahaan", "Lokasi Kantor Pusat", "Telepon", "Email", "Website", "Tanggal Berdiri", "Aktif",
}

func TestCompanyImport_TemplateIncludesDropdownsAndOptions(t *testing.T) {
	db, schema := openCompanyImportDB(t)
	addCompanyLocation(t, db, "HQ Jakarta", "HQ-JKT")
	if err := db.Exec(`INSERT INTO companies (id, company_code, company_name, tax_id, company_type) VALUES (?, 'HLD-001', 'Holding', '01.000', 'HOLDING')`, uuid.NewString()).Error; err != nil {
		t.Fatal(err)
	}

	b, err := importer.BuildTemplate(context.Background(), schema, importer.DefaultLimits())
	if err != nil {
		t.Fatalf("BuildTemplate: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if got := f.GetSheetList(); len(got) != 3 || got[0] != importer.SheetData {
		t.Fatalf("sheets = %v", got)
	}
	// Daftar col A = company_type enum, col B = parent_company, col C = location
	vEnum, _ := f.GetCellValue(importer.SheetLists, "A2")
	vParent, _ := f.GetCellValue(importer.SheetLists, "B2")
	vLoc, _ := f.GetCellValue(importer.SheetLists, "C2")
	if vEnum != "HOLDING" || vParent != "HLD-001" || vLoc != "HQ-JKT" {
		t.Fatalf("Daftar values = %q, %q, %q", vEnum, vParent, vLoc)
	}
}

func TestCompanyImport_HierarchyCreateReimportUnchangedAndPartialUpdate(t *testing.T) {
	ctx := context.Background()
	db, schema := openCompanyImportDB(t)
	locID := addCompanyLocation(t, db, "HQ Jakarta", "HQ-JKT")

	content := buildCompanyXLSX(t, stdCompanyHeader, [][]any{
		{"HLD-001", "PT AIFL Indonesia", "HOLDING", "PT AIFL Indonesia Tbk", "01.234.567.8-901.000", nil, "HQ Jakarta", "+62-21-1111", "hq@aifl.co.id", "https://aifl.co.id", "2015-01-15", "Ya"},
		{"SUB-001", "AIFL Finance", "SUBSIDIARY", "PT AIFL Finance", "02.345.678.9-012.000", "HLD-001", "HQ-JKT", "+62-21-2222", "fin@aifl.co.id", nil, "2020-05-01", "Tidak"},
	})
	parsed, ferr := importer.ReadWorkbook(content, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}

	prev, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil || prev.Create != 2 || prev.Invalid != 0 {
		t.Fatalf("preview: err=%v rep=%+v", err, prev)
	}

	rep, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep.Create != 2 {
		t.Fatalf("commit: err=%v rep=%+v", err, rep)
	}

	var hld, sub models.Company
	db.First(&hld, "company_code = ?", "HLD-001")
	db.First(&sub, "company_code = ?", "SUB-001")
	if hld.LocationID == nil || *hld.LocationID != locID || !hld.IsActive || hld.EstablishedAt == nil {
		t.Fatalf("hld = %+v", hld)
	}
	if sub.ParentID == nil || *sub.ParentID != hld.ID || sub.LocationID == nil || *sub.LocationID != locID ||
		sub.IsActive || sub.EstablishedAt == nil || sub.EstablishedAt.UTC().Format("2006-01-02") != "2020-05-01" {
		t.Fatalf("sub = %+v", sub)
	}

	// Re-importing identical rows produces Unchanged.
	rep2, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep2.Unchanged != 2 || rep2.Create != 0 || rep2.Update != 0 {
		t.Fatalf("re-import: err=%v rep=%+v", err, rep2)
	}

	// Partial update preserving optional fields left blank.
	updBytes := buildCompanyXLSX(t, []any{"Kode Perusahaan *", "Nama Perusahaan *", "Tipe Perusahaan *"}, [][]any{
		{"hld-001", "PT AIFL Indonesia", "HOLDING"},
		{"SUB-001", "AIFL Finance Renamed", "SUBSIDIARY"},
	})
	updParsed, ferr := importer.ReadWorkbook(updBytes, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("upd ReadWorkbook: %v", ferr)
	}
	rep3, err := importer.Run(ctx, schema, updParsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep3.Update != 1 || rep3.Unchanged != 1 {
		t.Fatalf("partial update: err=%v rep=%+v", err, rep3)
	}
	var subAfter models.Company
	db.First(&subAfter, "company_code = ?", "SUB-001")
	if subAfter.CompanyName != "AIFL Finance Renamed" || subAfter.LegalName != "PT AIFL Finance" ||
		subAfter.TaxID != "02.345.678.9-012.000" || subAfter.ParentID == nil || *subAfter.ParentID != hld.ID ||
		subAfter.IsActive || subAfter.EstablishedAt == nil {
		t.Fatalf("optional fields not preserved: %+v", subAfter)
	}
}

func TestCompanyImport_ValidationErrors(t *testing.T) {
	ctx := context.Background()
	db, schema := openCompanyImportDB(t)
	addCompanyLocation(t, db, "Dup Loc", "DL-1")
	addCompanyLocation(t, db, "Dup Loc", "DL-2")

	// Seed existing company for ALREADY_EXISTS and cycle detection.
	parentID := uuid.New()
	childID := uuid.New()
	now := time.Now()
	_ = db.Exec(`INSERT INTO companies (id, company_code, company_name, tax_id, company_type, created_at, updated_at) VALUES (?, 'EX-1', 'Existing 1', '99.999', 'HOLDING', ?, ?)`,
		parentID.String(), now, now).Error
	_ = db.Exec(`INSERT INTO companies (id, company_code, company_name, tax_id, company_type, parent_id, created_at, updated_at) VALUES (?, 'EX-2', 'Existing 2', '88.888', 'SUBSIDIARY', ?, ?, ?)`,
		childID.String(), parentID.String(), now, now).Error

	content := buildCompanyXLSX(t, stdCompanyHeader, [][]any{
		{"C-1", "Child First", "SUBSIDIARY", nil, "10.001", "P-1", nil, nil, nil, nil, nil, nil},           // row 2: PARENT_ORDER (P-1 is row 3)
		{"P-1", "Parent Later", "HOLDING", nil, "10.002", nil, nil, nil, nil, nil, nil, nil},              // row 3: valid
		{"C-SELF", "Self", "SUBSIDIARY", nil, "10.003", "C-SELF", nil, nil, nil, nil, nil, nil},           // row 4: SELF_REFERENCE
		{"EX-1", "Cycle", "HOLDING", nil, "99.999", "EX-2", nil, nil, nil, nil, nil, nil},                 // row 5: CIRCULAR_REFERENCE
		{"C-DUP1", "Dup Tax 1", "BRANCH", nil, "77.777", nil, nil, nil, nil, nil, nil, nil},               // row 6: DUPLICATE_VALUE
		{"C-DUP2", "Dup Tax 2", "BRANCH", nil, "77.777", nil, nil, nil, nil, nil, nil, nil},               // row 7: DUPLICATE_VALUE
		{"C-EX", "Existing Tax", "BRANCH", nil, "88.888", nil, nil, nil, nil, nil, nil, nil},              // row 8: ALREADY_EXISTS (EX-2's tax_id)
		{"C-LOC1", "Bad Loc", "BRANCH", nil, "10.004", nil, "NO-LOC", nil, nil, nil, nil, nil},            // row 9: REFERENCE_NOT_FOUND
		{"C-LOC2", "Amb Loc", "BRANCH", nil, "10.005", nil, "Dup Loc", nil, nil, nil, nil, nil},           // row 10: AMBIGUOUS_REFERENCE
		{"C-MAIL", "Bad Mail", "BRANCH", nil, "10.006", nil, nil, nil, "not-an-email", nil, nil, nil},     // row 11: INVALID_FORMAT
	})
	parsed, ferr := importer.ReadWorkbook(content, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}
	rep, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("Run preview: %v", err)
	}
	if rep.Create != 1 || rep.Invalid != 9 {
		t.Fatalf("report = %+v", rep)
	}
	codes := map[int]string{}
	for _, e := range rep.Errors {
		codes[e.Row] = e.Code
	}
	want := map[int]string{
		2:  "PARENT_ORDER",
		4:  "SELF_REFERENCE",
		5:  "CIRCULAR_REFERENCE",
		6:  "DUPLICATE_VALUE",
		7:  "DUPLICATE_VALUE",
		8:  "ALREADY_EXISTS",
		9:  "REFERENCE_NOT_FOUND",
		10: "AMBIGUOUS_REFERENCE",
		11: "INVALID_FORMAT",
	}
	for row, wantCode := range want {
		if codes[row] != wantCode {
			t.Errorf("row %d code = %q, want %q", row, codes[row], wantCode)
		}
	}
}
