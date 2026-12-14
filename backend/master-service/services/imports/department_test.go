package imports

import (
	"bytes"
	"context"
	"testing"
	"time"

	"master-service/models"
	"master-service/pkg/importer"
	"master-service/pkg/orgmode"
	departmentRepo "master-service/repositories/department"
	departmentSvc "master-service/services/department"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const legacyDeptTestDDL = `
CREATE TABLE companies (
	id TEXT PRIMARY KEY,
	company_code TEXT NOT NULL,
	company_name TEXT NOT NULL,
	deleted_at DATETIME);
CREATE TABLE business_units (
	id TEXT PRIMARY KEY,
	business_unit_code TEXT NOT NULL,
	business_unit_name TEXT NOT NULL,
	company_id TEXT NOT NULL,
	deleted_at DATETIME);
CREATE TABLE employees (
	id TEXT PRIMARY KEY,
	employee_code TEXT NOT NULL,
	full_name TEXT NOT NULL,
	company_id TEXT,
	deleted_at DATETIME);
CREATE TABLE departments (
	id TEXT PRIMARY KEY,
	department_code TEXT NOT NULL,
	department_name TEXT NOT NULL,
	department_description TEXT,
	pic_id TEXT,
	level INTEGER NOT NULL,
	is_active NUMERIC DEFAULT 1,
	created_at DATETIME,
	updated_at DATETIME,
	deleted_at DATETIME,
	company_id TEXT NOT NULL,
	business_unit_id TEXT);
CREATE UNIQUE INDEX idx_departments_department_code ON departments (department_code);
CREATE UNIQUE INDEX idx_departments_department_name ON departments (department_name);
`

const flexibleDeptTestDDL = `
CREATE TABLE companies (
	id TEXT PRIMARY KEY,
	company_code TEXT NOT NULL,
	company_name TEXT NOT NULL,
	deleted_at DATETIME);
CREATE TABLE business_units (
	id TEXT PRIMARY KEY,
	business_unit_code TEXT NOT NULL,
	business_unit_name TEXT NOT NULL,
	company_id TEXT NOT NULL,
	deleted_at DATETIME);
CREATE TABLE employees (
	id TEXT PRIMARY KEY,
	employee_code TEXT NOT NULL,
	full_name TEXT NOT NULL,
	company_id TEXT,
	deleted_at DATETIME);
CREATE TABLE departments (
	id TEXT PRIMARY KEY,
	department_code TEXT NOT NULL,
	department_name TEXT NOT NULL,
	department_description TEXT,
	pic_id TEXT,
	level INTEGER NOT NULL,
	is_active NUMERIC DEFAULT 1,
	created_at DATETIME,
	updated_at DATETIME,
	deleted_at DATETIME,
	company_id TEXT NOT NULL,
	business_unit_id TEXT,
	parent_department_id TEXT NULL REFERENCES departments(id) ON DELETE RESTRICT,
	CHECK (parent_department_id IS NULL OR parent_department_id <> id));
CREATE UNIQUE INDEX uq_departments_company_parent_name ON departments (
	company_id,
	COALESCE(parent_department_id, '00000000-0000-0000-0000-000000000000'),
	lower(department_name)) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX uq_departments_code_live ON departments (department_code) WHERE deleted_at IS NULL;
CREATE TABLE org_levels (
	id TEXT PRIMARY KEY,
	level INTEGER NOT NULL CHECK (level BETWEEN 1 AND 999),
	name TEXT NOT NULL,
	name_key TEXT NULL,
	is_active NUMERIC NOT NULL DEFAULT 1,
	created_at DATETIME,
	updated_at DATETIME,
	deleted_at DATETIME);
CREATE UNIQUE INDEX uq_org_levels_level ON org_levels (level) WHERE deleted_at IS NULL;
`

func openLegacyDeptImportDB(t *testing.T) (*gorm.DB, *importer.Schema) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.Exec(legacyDeptTestDDL).Error; err != nil {
		t.Fatalf("create legacy tables: %v", err)
	}
	svc := departmentSvc.NewDepartmentService(departmentRepo.NewDepartmentRepository(db), nil)
	return db, newDepartmentSchema(db, svc, orgmode.Legacy)
}

func openFlexibleDeptImportDB(t *testing.T) (*gorm.DB, departmentSvc.OrgDepartmentServiceInterface, *importer.Schema) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.Exec("PRAGMA foreign_keys = ON").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(flexibleDeptTestDDL).Error; err != nil {
		t.Fatalf("create flexible tables: %v", err)
	}
	svc := departmentSvc.NewOrgDepartmentService(departmentRepo.NewDepartmentRepository(db), departmentRepo.NewOrgRepository(db), nil)
	return db, svc, newDepartmentSchema(db, svc, orgmode.Flexible)
}

func seedDeptRef(t *testing.T, db *gorm.DB, compCode, compName, buCode, buName, empCode, empName string) (uuid.UUID, uuid.UUID, uuid.UUID) {
	t.Helper()
	compID, buID, empID := uuid.New(), uuid.New(), uuid.New()
	if err := db.Exec(`INSERT INTO companies (id, company_code, company_name) VALUES (?, ?, ?)`,
		compID.String(), compCode, compName).Error; err != nil {
		t.Fatal(err)
	}
	if buCode != "" {
		if err := db.Exec(`INSERT INTO business_units (id, business_unit_code, business_unit_name, company_id) VALUES (?, ?, ?, ?)`,
			buID.String(), buCode, buName, compID.String()).Error; err != nil {
			t.Fatal(err)
		}
	}
	if empCode != "" {
		if err := db.Exec(`INSERT INTO employees (id, employee_code, full_name, company_id) VALUES (?, ?, ?, ?)`,
			empID.String(), empCode, empName, compID.String()).Error; err != nil {
			t.Fatal(err)
		}
	}
	return compID, buID, empID
}

func seedOrgLevel(t *testing.T, db *gorm.DB, level int, name, key string, active bool) {
	t.Helper()
	now := time.Now()
	var nk *string
	if key != "" {
		nk = &key
	}
	if err := db.Exec(`INSERT INTO org_levels (id, level, name, name_key, is_active, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		uuid.NewString(), level, name, nk, active, now, now).Error; err != nil {
		t.Fatal(err)
	}
}

func buildDeptXLSX(t *testing.T, header []any, rows [][]any) []byte {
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

var stdLegacyDeptHeader = []any{
	"Kode Departemen *", "Nama Departemen *", "Perusahaan *", "Level *",
	"Unit Bisnis", "PIC", "Deskripsi", "Aktif",
}

var stdFlexibleDeptHeader = []any{
	"Kode Departemen *", "Nama Departemen *", "Perusahaan *", "Level *",
	"Induk Departemen", "Unit Bisnis", "PIC", "Deskripsi", "Aktif",
}

func TestDepartmentImport_LegacyTemplateHasNoParentColumn(t *testing.T) {
	db, schema := openLegacyDeptImportDB(t)
	seedDeptRef(t, db, "HLD-001", "PT Holding", "BU-001", "Retail Banking", "EMP-0001", "Budi Santoso")

	if len(schema.Columns) != 8 {
		t.Fatalf("legacy column count = %d, want 8", len(schema.Columns))
	}
	for _, c := range schema.Columns {
		if c.Key == "parent_department" {
			t.Fatal("legacy schema must not expose parent_department column")
		}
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

	// Daftar col A = company options, col B = business_unit options, col C = employee options
	vCo, _ := f.GetCellValue(importer.SheetLists, "A2")
	vBU, _ := f.GetCellValue(importer.SheetLists, "B2")
	vEmp, _ := f.GetCellValue(importer.SheetLists, "C2")
	if vCo != "HLD-001" || vBU != "BU-001" || vEmp != "EMP-0001" {
		t.Fatalf("Daftar values = %q, %q, %q", vCo, vBU, vEmp)
	}
}

func TestDepartmentImport_LegacyCreateReimportUnchangedAndPartialUpdate(t *testing.T) {
	ctx := context.Background()
	db, schema := openLegacyDeptImportDB(t)
	compID, buID, empID := seedDeptRef(t, db, "HLD-001", "PT Holding", "BU-001", "Retail Banking", "EMP-0001", "Budi Santoso")

	content := buildDeptXLSX(t, stdLegacyDeptHeader, [][]any{
		{"DEPT-IT", "Information Technology", "HLD-001", 1, "BU-001", "EMP-0001", "IT Infrastructure", "Ya"},
		{"DEPT-OPS", "Operations", "PT Holding", 2, nil, nil, "Ops dept", "Tidak"},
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

	var it, ops models.Department
	db.First(&it, "department_code = ?", "DEPT-IT")
	db.First(&ops, "department_code = ?", "DEPT-OPS")
	if it.CompanyID != compID || it.BusinessUnitID == nil || *it.BusinessUnitID != buID ||
		it.PicID == nil || *it.PicID != empID || it.Level != 1 || !it.IsActive {
		t.Fatalf("DEPT-IT = %+v", it)
	}
	if ops.CompanyID != compID || ops.BusinessUnitID != nil || ops.PicID != nil || ops.IsActive {
		t.Fatalf("DEPT-OPS = %+v", ops)
	}

	// Re-importing identical rows produces Unchanged.
	rep2, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep2.Unchanged != 2 || rep2.Create != 0 || rep2.Update != 0 {
		t.Fatalf("re-import: err=%v rep=%+v", err, rep2)
	}

	// Partial update preserving BU, PIC, description, is_active, and casing of DEPT-IT.
	updBytes := buildDeptXLSX(t, []any{"Kode Departemen *", "Nama Departemen *", "Perusahaan *", "Level *"}, [][]any{
		{"dept-it", "Information Technology Updated", "HLD-001", 1},
		{"DEPT-OPS", "Operations", "HLD-001", 2},
	})
	updParsed, ferr := importer.ReadWorkbook(updBytes, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("upd ReadWorkbook: %v", ferr)
	}
	rep3, err := importer.Run(ctx, schema, updParsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep3.Update != 1 || rep3.Unchanged != 1 {
		t.Fatalf("partial update: err=%v rep=%+v", err, rep3)
	}
	var itAfter models.Department
	db.First(&itAfter, "department_code = ?", "DEPT-IT")
	if itAfter.DepartmentName != "Information Technology Updated" ||
		itAfter.BusinessUnitID == nil || *itAfter.BusinessUnitID != buID ||
		itAfter.PicID == nil || *itAfter.PicID != empID ||
		itAfter.DepartmentDescription != "IT Infrastructure" || !itAfter.IsActive {
		t.Fatalf("optional fields not preserved: %+v", itAfter)
	}
}

func TestDepartmentImport_LegacyValidationErrors(t *testing.T) {
	ctx := context.Background()
	db, schema := openLegacyDeptImportDB(t)
	comp1, _, _ := seedDeptRef(t, db, "HLD-001", "PT Holding", "BU-01", "BU One", "EMP-01", "Alice")
	seedDeptRef(t, db, "SUB-001", "PT Anak", "BU-02", "BU Two", "EMP-02", "Bob")

	now := time.Now()
	if err := db.Exec(`INSERT INTO departments (id, department_code, department_name, level, company_id, is_active, created_at, updated_at) VALUES (?, 'EX-01', 'Existing Dept', 1, ?, 1, ?, ?)`,
		uuid.NewString(), comp1.String(), now, now).Error; err != nil {
		t.Fatal(err)
	}

	content := buildDeptXLSX(t, stdLegacyDeptHeader, [][]any{
		{"D-BADCO", "No Co", "UNKNOWN-CO", 1, nil, nil, nil, "Ya"},          // row 2: REFERENCE_NOT_FOUND (company)
		{"D-BADBU", "No BU", "HLD-001", 1, "NO-BU", nil, nil, "Ya"},        // row 3: REFERENCE_NOT_FOUND (bu)
		{"D-MISBU", "Mis BU", "HLD-001", 1, "BU-02", nil, nil, "Ya"},       // row 4: REFERENCE_MISMATCH (bu)
		{"D-BADPIC", "No PIC", "HLD-001", 1, nil, "NO-EMP", nil, "Ya"},     // row 5: REFERENCE_NOT_FOUND (pic)
		{"D-MISPIC", "Mis PIC", "HLD-001", 1, nil, "EMP-02", nil, "Ya"},    // row 6: REFERENCE_MISMATCH (pic)
		{"D-DUP1", "Shared Dept Name", "HLD-001", 1, nil, nil, nil, "Ya"},  // row 7: DUPLICATE_VALUE
		{"D-DUP2", "shared dept name", "SUB-001", 1, nil, nil, nil, "Ya"},  // row 8: DUPLICATE_VALUE
		{"D-EXNAME", "existing dept", "HLD-001", 1, nil, nil, nil, "Ya"},   // row 9: ALREADY_EXISTS
		{"D-KEY1", "Key Dept One", "HLD-001", 1, nil, nil, nil, "Ya"},      // row 10: valid
		{"d-key1", "Key Dept Two", "HLD-001", 1, nil, nil, nil, "Ya"},      // row 11: DUPLICATE_IN_FILE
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
	byRow := map[int]string{}
	for _, e := range rep.Errors {
		byRow[e.Row] = e.Code
	}
	want := map[int]string{
		2:  "REFERENCE_NOT_FOUND",
		3:  "REFERENCE_NOT_FOUND",
		4:  "REFERENCE_MISMATCH",
		5:  "REFERENCE_NOT_FOUND",
		6:  "REFERENCE_MISMATCH",
		7:  "DUPLICATE_VALUE",
		8:  "DUPLICATE_VALUE",
		9:  "ALREADY_EXISTS",
		11: importer.CodeDuplicateInFile,
	}
	for row, wantCode := range want {
		if byRow[row] != wantCode {
			t.Errorf("row %d code = %q, want %q", row, byRow[row], wantCode)
		}
	}
}

func TestDepartmentImport_FlexibleHierarchyCreateReimportAndPreserveParent(t *testing.T) {
	ctx := context.Background()
	db, svc, schema := openFlexibleDeptImportDB(t)
	seedDeptRef(t, db, "HLD-001", "PT Holding", "BU-001", "Retail Banking", "EMP-0001", "Budi Santoso")
	seedOrgLevel(t, db, 10, "Direktorat", models.OrgLevelKeyDirectorate, true)
	seedOrgLevel(t, db, 20, "Divisi", models.OrgLevelKeyDivision, true)
	seedOrgLevel(t, db, 30, "Departemen", models.OrgLevelKeyDepartment, true)

	// 3-level hierarchy + sibling with same name ("Finance") under a different parent (allowed in flexible mode).
	content := buildDeptXLSX(t, stdFlexibleDeptHeader, [][]any{
		{"DIR-1", "Direktorat Keuangan", "HLD-001", 10, nil, nil, nil, "Root dir 1", "Ya"},
		{"DIR-2", "Direktorat Operasi", "HLD-001", 10, nil, nil, nil, "Root dir 2", "Ya"},
		{"DIV-1", "Divisi Akuntansi", "HLD-001", 20, "DIR-1", "BU-001", "EMP-0001", "Under DIR-1", "Ya"},
		{"DEP-1", "Finance", "HLD-001", 30, "DIV-1", nil, nil, "Under DIV-1", "Tidak"},
		{"DEP-2", "Finance", "HLD-001", 30, "DIR-2", nil, nil, "Same name under DIR-2", "Ya"},
	})
	parsed, ferr := importer.ReadWorkbook(content, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}

	prev, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil || prev.Create != 5 || prev.Invalid != 0 {
		t.Fatalf("flexible preview: err=%v rep=%+v errors=%+v", err, prev, prev.Errors)
	}

	rep, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep.Create != 5 {
		t.Fatalf("flexible commit: err=%v rep=%+v errors=%+v", err, rep, rep.Errors)
	}

	var dir1, dir2, div1, dep1, dep2 models.Department
	db.First(&dir1, "department_code = ?", "DIR-1")
	db.First(&dir2, "department_code = ?", "DIR-2")
	db.First(&div1, "department_code = ?", "DIV-1")
	db.First(&dep1, "department_code = ?", "DEP-1")
	db.First(&dep2, "department_code = ?", "DEP-2")

	loadedDep1, err := svc.FindById(nil, dep1.ID.String())
	if err != nil || loadedDep1.ParentDepartmentID == nil || *loadedDep1.ParentDepartmentID != div1.ID || loadedDep1.IsActive {
		t.Fatalf("DEP-1 mismatch: err=%v dep=%+v", err, loadedDep1)
	}
	loadedDep2, err := svc.FindById(nil, dep2.ID.String())
	if err != nil || loadedDep2.ParentDepartmentID == nil || *loadedDep2.ParentDepartmentID != dir2.ID {
		t.Fatalf("DEP-2 mismatch: err=%v dep=%+v", err, loadedDep2)
	}
	loadedDiv1, err := svc.FindById(nil, div1.ID.String())
	if err != nil || loadedDiv1.ParentDepartmentID == nil || *loadedDiv1.ParentDepartmentID != dir1.ID {
		t.Fatalf("DIV-1 mismatch: err=%v div=%+v", err, loadedDiv1)
	}

	// Re-importing produces Unchanged for all 5 rows.
	rep2, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep2.Unchanged != 5 || rep2.Create != 0 || rep2.Update != 0 {
		t.Fatalf("flexible re-import: err=%v rep=%+v errors=%+v", err, rep2, rep2.Errors)
	}

	// Partial update omitting Induk Departemen preserves ParentDepartmentID!
	updBytes := buildDeptXLSX(t, []any{"Kode Departemen *", "Nama Departemen *", "Perusahaan *", "Level *"}, [][]any{
		{"dep-1", "Finance Team", "HLD-001", 30},
		{"DEP-2", "Finance", "HLD-001", 30},
	})
	updParsed, ferr := importer.ReadWorkbook(updBytes, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("upd ReadWorkbook: %v", ferr)
	}
	rep3, err := importer.Run(ctx, schema, updParsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep3.Update != 1 || rep3.Unchanged != 1 {
		t.Fatalf("flexible partial update: err=%v rep=%+v errors=%+v", err, rep3, rep3.Errors)
	}
	dep1After, err := svc.FindById(nil, dep1.ID.String())
	if err != nil || dep1After.DepartmentName != "Finance Team" ||
		dep1After.ParentDepartmentID == nil || *dep1After.ParentDepartmentID != div1.ID ||
		dep1After.IsActive {
		t.Fatalf("DEP-1 parent_department_id was lost on partial update: %+v", dep1After)
	}
}

func TestDepartmentImport_FlexibleValidationErrors(t *testing.T) {
	ctx := context.Background()
	db, svc, schema := openFlexibleDeptImportDB(t)
	comp1, _, _ := seedDeptRef(t, db, "HLD-001", "PT Holding", "", "", "", "")
	comp2, _, _ := seedDeptRef(t, db, "SUB-001", "PT Anak", "", "", "", "")

	for _, lvl := range []int{10, 20, 30, 40, 50, 60, 70} {
		seedOrgLevel(t, db, lvl, "Level "+string(rune('0'+lvl/10)), "", true)
	}
	seedOrgLevel(t, db, 80, "Inactive Level", "", false)

	// Existing hierarchy in HLD-001: EX-P (10) -> EX-C (20)
	exP, err := svc.Create(nil, &models.Department{DepartmentCode: "EX-P", DepartmentName: "Existing Parent", Level: 10, CompanyID: comp1, IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(nil, &models.Department{DepartmentCode: "EX-C", DepartmentName: "Existing Child", Level: 20, CompanyID: comp1, ParentDepartmentID: &exP.ID, IsActive: true}); err != nil {
		t.Fatal(err)
	}
	// Existing department in SUB-001 for cross-company parent check.
	if _, err := svc.Create(nil, &models.Department{DepartmentCode: "OTHER-P", DepartmentName: "Other Root", Level: 10, CompanyID: comp2, IsActive: true}); err != nil {
		t.Fatal(err)
	}

	content := buildDeptXLSX(t, stdFlexibleDeptHeader, [][]any{
		{"D-BADLVL", "Bad Level", "HLD-001", 80, nil, nil, nil, nil, "Ya"},             // row 2: INVALID_OPTION (inactive level)
		{"D-ORDER", "Child First", "HLD-001", 20, "LATE-P", nil, nil, nil, "Ya"},       // row 3: PARENT_ORDER
		{"LATE-P", "Late Parent", "HLD-001", 10, nil, nil, nil, nil, "Ya"},             // row 4: valid
		{"D-SELF", "Self Dept", "HLD-001", 10, "D-SELF", nil, nil, nil, "Ya"},          // row 5: SELF_REFERENCE
		{"EX-P", "Existing Parent", "HLD-001", 10, "EX-C", nil, nil, nil, "Ya"},        // row 6: CIRCULAR_REFERENCE
		{"D-LVL", "Bad Hier Level", "HLD-001", 10, "EX-P", nil, nil, nil, "Ya"},        // row 7: LEVEL_HIERARCHY (level 10 under parent level 10)
		{"EX-P", "Lowered Parent", "HLD-001", 20, nil, nil, nil, nil, "Ya"},            // row 8: wait - dup key? use fresh parent or skip; test child conflict via another seeded parent!
	})
	_ = content

	// Seed EX-P2 (10) -> EX-C2 (20) so we can update EX-P2's level to 20 without colliding keys with row 6.
	exP2, err := svc.Create(nil, &models.Department{DepartmentCode: "EX-P2", DepartmentName: "Existing Parent 2", Level: 10, CompanyID: comp1, IsActive: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(nil, &models.Department{DepartmentCode: "EX-C2", DepartmentName: "Existing Child 2", Level: 20, CompanyID: comp1, ParentDepartmentID: &exP2.ID, IsActive: true}); err != nil {
		t.Fatal(err)
	}

	fullContent := buildDeptXLSX(t, stdFlexibleDeptHeader, [][]any{
		{"D-BADLVL", "Bad Level", "HLD-001", 80, nil, nil, nil, nil, "Ya"},              // row 2: INVALID_OPTION
		{"D-ORDER", "Child First", "HLD-001", 20, "LATE-P", nil, nil, nil, "Ya"},        // row 3: PARENT_ORDER
		{"LATE-P", "Late Parent", "HLD-001", 10, nil, nil, nil, nil, "Ya"},              // row 4: valid (1)
		{"D-SELF", "Self Dept", "HLD-001", 10, "D-SELF", nil, nil, nil, "Ya"},           // row 5: SELF_REFERENCE
		{"EX-P", "Existing Parent", "HLD-001", 10, "EX-C", nil, nil, nil, "Ya"},         // row 6: CIRCULAR_REFERENCE
		{"D-LVL", "Bad Hier Level", "HLD-001", 10, "EX-P", nil, nil, nil, "Ya"},         // row 7: LEVEL_HIERARCHY (not below parent)
		{"EX-P2", "Existing Parent 2", "HLD-001", 20, nil, nil, nil, nil, "Ya"},         // row 8: LEVEL_HIERARCHY (child conflict)
		{"D-XCOMP", "Cross Co Child", "HLD-001", 20, "OTHER-P", nil, nil, nil, "Ya"},    // row 9: REFERENCE_MISMATCH
		{"D-L1", "Chain 1", "HLD-001", 10, nil, nil, nil, nil, "Ya"},                    // row 10: valid (depth 1)
		{"D-L2", "Chain 2", "HLD-001", 20, "D-L1", nil, nil, nil, "Ya"},                 // row 11: valid (depth 2)
		{"D-L3", "Chain 3", "HLD-001", 30, "D-L2", nil, nil, nil, "Ya"},                 // row 12: valid (depth 3)
		{"D-L4", "Chain 4", "HLD-001", 40, "D-L3", nil, nil, nil, "Ya"},                 // row 13: valid (depth 4)
		{"D-L5", "Chain 5", "HLD-001", 50, "D-L4", nil, nil, nil, "Ya"},                 // row 14: valid (depth 5)
		{"D-L6", "Chain 6", "HLD-001", 60, "D-L5", nil, nil, nil, "Ya"},                 // row 15: valid (depth 6)
		{"D-L7", "Chain 7", "HLD-001", 70, "D-L6", nil, nil, nil, "Ya"},                 // row 16: DEPTH_EXCEEDED (depth 7 > 6)
		{"D-SIB1", "Same Sibling", "HLD-001", 20, "EX-P", nil, nil, nil, "Ya"},          // row 17: DUPLICATE_VALUE
		{"D-SIB2", "same sibling", "HLD-001", 20, "EX-P", nil, nil, nil, "Ya"},          // row 18: DUPLICATE_VALUE
		{"D-EXSIB", "existing child", "HLD-001", 20, "EX-P", nil, nil, nil, "Ya"},       // row 19: ALREADY_EXISTS
	})

	parsed, ferr := importer.ReadWorkbook(fullContent, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}
	rep, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("Run preview: %v", err)
	}
	if rep.Create != 7 || rep.Invalid != 11 {
		t.Fatalf("report = %+v errors=%+v", rep, rep.Errors)
	}
	byRow := map[int]string{}
	for _, e := range rep.Errors {
		byRow[e.Row] = e.Code
	}
	want := map[int]string{
		2:  "INVALID_OPTION",
		3:  "PARENT_ORDER",
		5:  "SELF_REFERENCE",
		6:  "CIRCULAR_REFERENCE",
		7:  "LEVEL_HIERARCHY",
		8:  "LEVEL_HIERARCHY",
		9:  "REFERENCE_MISMATCH",
		16: "DEPTH_EXCEEDED",
		17: "DUPLICATE_VALUE",
		18: "DUPLICATE_VALUE",
		19: "ALREADY_EXISTS",
	}
	for row, wantCode := range want {
		if byRow[row] != wantCode {
			t.Errorf("row %d code = %q, want %q", row, byRow[row], wantCode)
		}
	}
}
