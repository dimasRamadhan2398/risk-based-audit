package imports

import (
	"bytes"
	"context"
	"testing"
	"time"

	"master-service/models"
	"master-service/pkg/importer"
	jobRoleRepo "master-service/repositories/job_role"
	jobRoleSvc "master-service/services/job_role"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const jobRoleTestDDL = `
CREATE TABLE job_roles (
	id TEXT PRIMARY KEY,
	job_role_code TEXT NOT NULL,
	job_role_name TEXT NOT NULL,
	job_role_description TEXT,
	job_position_type TEXT NOT NULL,
	default_access_role TEXT,
	is_active NUMERIC DEFAULT 1,
	created_at DATETIME,
	updated_at DATETIME,
	deleted_at DATETIME);
CREATE UNIQUE INDEX idx_job_roles_job_role_code ON job_roles (job_role_code);
CREATE UNIQUE INDEX idx_job_roles_job_role_name ON job_roles (job_role_name);
`

func openJobRoleImportDB(t *testing.T) (*gorm.DB, *importer.Schema) {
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
	if err := db.Exec(jobRoleTestDDL).Error; err != nil {
		t.Fatalf("create tables: %v", err)
	}
	svc := jobRoleSvc.NewJobRoleService(jobRoleRepo.NewJobRoleRepository(db))
	return db, newJobRoleSchema(db, svc)
}

func buildJobRoleXLSX(t *testing.T, header []any, rows [][]any) []byte {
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

var stdJobRoleHeader = []any{
	"Kode Jabatan *", "Nama Jabatan *", "Tipe Posisi *", "Hak Akses Default", "Deskripsi", "Aktif",
}

func TestJobRoleImport_TemplateIncludesEnumDropdowns(t *testing.T) {
	_, schema := openJobRoleImportDB(t)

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
	// Daftar col A = JobPositionType enum, col B = DefaultAccessRole enum
	vPos, _ := f.GetCellValue(importer.SheetLists, "A2")
	vAcc, _ := f.GetCellValue(importer.SheetLists, "B2")
	if vPos != "STAFF" || vAcc != "AUDITOR" {
		t.Fatalf("Daftar values = %q, %q", vPos, vAcc)
	}
	// ADMIN must never appear in DefaultAccessRole dropdown list.
	for row := 2; row <= 10; row++ {
		cell, _ := excelize.CoordinatesToCellName(2, row)
		val, _ := f.GetCellValue(importer.SheetLists, cell)
		if val == "ADMIN" {
			t.Fatalf("Daftar col B unexpectedly contains ADMIN at row %d", row)
		}
	}
}

func TestJobRoleImport_CreateReimportUnchangedAndPartialUpdate(t *testing.T) {
	ctx := context.Background()
	db, schema := openJobRoleImportDB(t)

	content := buildJobRoleXLSX(t, stdJobRoleHeader, [][]any{
		{"JR-CAE", "Chief Audit Executive", "CHIEF_AUDIT_EXECUTIVE", "AUDITOR", "Lead internal audit function", "Ya"},
		{"JR-STF", "Audit Staff", "STAFF", nil, "Operational audit staff", "Tidak"},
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

	var cae, stf models.JobRole
	db.First(&cae, "job_role_code = ?", "JR-CAE")
	db.First(&stf, "job_role_code = ?", "JR-STF")
	if cae.JobRoleName != "Chief Audit Executive" || cae.JobPositionType != models.PositionTypeChiefAuditExec ||
		cae.DefaultAccessRole != models.AccessRoleAuditor || cae.JobRoleDescription != "Lead internal audit function" || !cae.IsActive {
		t.Fatalf("cae = %+v", cae)
	}
	if stf.JobRoleName != "Audit Staff" || stf.JobPositionType != models.PositionTypeStaff ||
		stf.DefaultAccessRole != "" || stf.IsActive {
		t.Fatalf("stf = %+v", stf)
	}

	// Re-importing identical rows produces Unchanged.
	rep2, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep2.Unchanged != 2 || rep2.Create != 0 || rep2.Update != 0 {
		t.Fatalf("re-import: err=%v rep=%+v", err, rep2)
	}

	// Partial update preserving optional fields left blank (and preserving "JR-CAE" casing).
	updBytes := buildJobRoleXLSX(t, []any{"Kode Jabatan *", "Nama Jabatan *", "Tipe Posisi *"}, [][]any{
		{"jr-cae", "Chief Audit Executive Updated", "CHIEF_AUDIT_EXECUTIVE"},
		{"JR-STF", "Audit Staff", "STAFF"},
	})
	updParsed, ferr := importer.ReadWorkbook(updBytes, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("upd ReadWorkbook: %v", ferr)
	}
	rep3, err := importer.Run(ctx, schema, updParsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep3.Update != 1 || rep3.Unchanged != 1 {
		t.Fatalf("partial update: err=%v rep=%+v", err, rep3)
	}
	var caeAfter, stfAfter models.JobRole
	db.First(&caeAfter, "job_role_code = ?", "JR-CAE")
	db.First(&stfAfter, "job_role_code = ?", "JR-STF")
	if caeAfter.JobRoleName != "Chief Audit Executive Updated" ||
		caeAfter.DefaultAccessRole != models.AccessRoleAuditor ||
		caeAfter.JobRoleDescription != "Lead internal audit function" ||
		!caeAfter.IsActive {
		t.Fatalf("cae optional fields not preserved: %+v", caeAfter)
	}
	if stfAfter.DefaultAccessRole != "" || stfAfter.IsActive {
		t.Fatalf("stf fields changed unexpectedly: %+v", stfAfter)
	}
}

func TestJobRoleImport_ValidationErrors(t *testing.T) {
	ctx := context.Background()
	db, schema := openJobRoleImportDB(t)
	now := time.Now()
	if err := db.Exec(`INSERT INTO job_roles (id, job_role_code, job_role_name, job_position_type, default_access_role, is_active, created_at, updated_at) VALUES (?, 'JR-EX', 'Existing Role', 'STAFF', 'AUDITEE', 1, ?, ?)`,
		uuid.NewString(), now, now).Error; err != nil {
		t.Fatal(err)
	}

	content := buildJobRoleXLSX(t, stdJobRoleHeader, [][]any{
		{"JR-ADM", "Super Admin Role", "DIRECTOR", "ADMIN", nil, "Ya"},          // row 2: INVALID_ENUM (ADMIN blocked)
		{"JR-UNK", "Unknown Pos Role", "UNKNOWN_TYPE", "AUDITOR", nil, "Ya"},     // row 3: INVALID_ENUM (unknown position)
		{"JR-DUP1", "Same Role Name", "STAFF", nil, nil, "Ya"},                   // row 4: DUPLICATE_VALUE
		{"JR-DUP2", "same role name", "MANAGER", nil, nil, "Ya"},                 // row 5: DUPLICATE_VALUE
		{"JR-EXNAME", "existing role", "SUPERVISOR", nil, nil, "Ya"},             // row 6: ALREADY_EXISTS
		{"JR-KEY", "Unique Key One", "STAFF", nil, nil, "Ya"},                    // row 7: valid
		{"jr-key", "Unique Key Two", "STAFF", nil, nil, "Ya"},                    // row 8: DUPLICATE_IN_FILE
	})
	parsed, ferr := importer.ReadWorkbook(content, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}
	rep, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("Run preview: %v", err)
	}
	if rep.Create != 1 || rep.Invalid != 6 {
		t.Fatalf("report = %+v", rep)
	}
	byRow := map[int]string{}
	for _, e := range rep.Errors {
		byRow[e.Row] = e.Code
	}
	want := map[int]string{
		2: importer.CodeInvalidEnum,
		3: importer.CodeInvalidEnum,
		4: "DUPLICATE_VALUE",
		5: "DUPLICATE_VALUE",
		6: "ALREADY_EXISTS",
		8: importer.CodeDuplicateInFile,
	}
	for row, wantCode := range want {
		if byRow[row] != wantCode {
			t.Errorf("row %d code = %q, want %q", row, byRow[row], wantCode)
		}
	}
}
