package imports

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"master-service/models"
	"master-service/pkg/authclient"
	"master-service/pkg/importer"
	applogger "master-service/pkg/logger"
	"master-service/pkg/middleware"
	employeeRepo "master-service/repositories/employee"
	jobRoleRepo "master-service/repositories/job_role"
	employeeSvc "master-service/services/employee"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func init() {
	if applogger.Log == nil {
		applogger.Log = zap.NewNop()
	}
}

const employeeTestDDL = `
CREATE TABLE companies (
	id TEXT PRIMARY KEY,
	company_code TEXT NOT NULL,
	company_name TEXT NOT NULL,
	deleted_at DATETIME);
CREATE TABLE departments (
	id TEXT PRIMARY KEY,
	department_code TEXT NOT NULL,
	department_name TEXT NOT NULL,
	company_id TEXT NOT NULL,
	deleted_at DATETIME);
CREATE TABLE job_roles (
	id TEXT PRIMARY KEY,
	job_role_code TEXT NOT NULL,
	job_role_name TEXT NOT NULL,
	job_position_type TEXT NOT NULL DEFAULT 'STAFF',
	default_access_role TEXT,
	is_active NUMERIC DEFAULT 1,
	deleted_at DATETIME);
CREATE TABLE locations (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	office_code TEXT,
	deleted_at DATETIME);
CREATE TABLE employees (
	id TEXT PRIMARY KEY,
	employee_code TEXT NOT NULL,
	full_name TEXT NOT NULL,
	email TEXT NOT NULL,
	phone TEXT,
	company_id TEXT NOT NULL,
	department_id TEXT NOT NULL,
	job_role_id TEXT NOT NULL,
	level_grade INTEGER NOT NULL DEFAULT 1,
	work_location_id TEXT,
	residence_address TEXT,
	residence_city TEXT,
	residence_province TEXT,
	residence_postal TEXT,
	manager_id TEXT,
	is_active NUMERIC DEFAULT 1,
	join_date DATETIME,
	created_at DATETIME,
	updated_at DATETIME,
	deleted_at DATETIME);
CREATE UNIQUE INDEX idx_employees_employee_code ON employees (employee_code);
CREATE UNIQUE INDEX idx_employees_email ON employees (email);
`

type fakeEmpAccounts struct {
	users      map[string]authclient.User
	createErr  error
	created    []authclient.CreateUserInput
	authHeader []string
}

func newFakeEmpAccounts() *fakeEmpAccounts {
	return &fakeEmpAccounts{users: map[string]authclient.User{}}
}

func (f *fakeEmpAccounts) FindUser(_ context.Context, code, email, authHeader string) (*authclient.User, error) {
	if authHeader != "" {
		f.authHeader = append(f.authHeader, authHeader)
	}
	if u, ok := f.users[strings.ToLower(code)]; ok {
		return &u, nil
	}
	if u, ok := f.users[strings.ToLower(email)]; ok {
		return &u, nil
	}
	return nil, nil
}

func (f *fakeEmpAccounts) CreateUser(_ context.Context, in authclient.CreateUserInput, authHeader string) (*authclient.CreatedUser, error) {
	if f.createErr != nil {
		return nil, f.createErr
	}
	if authHeader != "" {
		f.authHeader = append(f.authHeader, authHeader)
	}
	f.created = append(f.created, in)
	u := authclient.User{
		ID:         uuid.NewString(),
		EmployeeID: in.EmployeeID,
		Username:   in.Username,
		Email:      in.Email,
		IsActive:   true,
	}
	f.users[strings.ToLower(in.EmployeeID)] = u
	f.users[strings.ToLower(in.Email)] = u
	return &authclient.CreatedUser{
		ID:                u.ID,
		Username:          in.Username,
		TemporaryPassword: "TmpPass-" + in.EmployeeID + "!",
		RequestedRoles:    in.Roles,
		AssignedRoles:     in.Roles,
	}, nil
}

func (f *fakeEmpAccounts) LinkEmployee(context.Context, string, string, string) error { return nil }
func (f *fakeEmpAccounts) SetUserStatus(_ context.Context, userID string, active bool, _ string) error {
	for k, u := range f.users {
		if u.ID == userID {
			u.IsActive = active
			f.users[k] = u
		}
	}
	return nil
}
func (f *fakeEmpAccounts) DeleteUser(context.Context, string, bool, string) error { return nil }

func openEmployeeImportDB(t *testing.T, accounts employeeSvc.AccountClient) (*gorm.DB, *importer.Schema) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	if err := db.Exec(employeeTestDDL).Error; err != nil {
		t.Fatalf("create tables: %v", err)
	}
	svc := employeeSvc.NewEmployeeServiceWithAccess(employeeRepo.NewEmployeeRepository(db), accounts, jobRoleRepo.NewJobRoleRepository(db))
	return db, newEmployeeSchema(db, svc)
}

type empRefIDs struct {
	comp1, comp2, dept1, dept2, jrAud, jrStf, loc1 uuid.UUID
}

func seedEmployeeRefs(t *testing.T, db *gorm.DB) empRefIDs {
	t.Helper()
	r := empRefIDs{
		comp1: uuid.New(), comp2: uuid.New(),
		dept1: uuid.New(), dept2: uuid.New(),
		jrAud: uuid.New(), jrStf: uuid.New(),
		loc1: uuid.New(),
	}
	_ = db.Exec(`INSERT INTO companies (id, company_code, company_name) VALUES (?, 'HLD-001', 'PT Holding')`, r.comp1.String()).Error
	_ = db.Exec(`INSERT INTO companies (id, company_code, company_name) VALUES (?, 'SUB-001', 'PT Anak')`, r.comp2.String()).Error
	_ = db.Exec(`INSERT INTO departments (id, department_code, department_name, company_id) VALUES (?, 'DEPT-IA', 'Internal Audit', ?)`, r.dept1.String(), r.comp1.String()).Error
	_ = db.Exec(`INSERT INTO departments (id, department_code, department_name, company_id) VALUES (?, 'DEPT-SUB', 'Sub Finance', ?)`, r.dept2.String(), r.comp2.String()).Error
	_ = db.Exec(`INSERT INTO job_roles (id, job_role_code, job_role_name, job_position_type, default_access_role, is_active) VALUES (?, 'JR-AUD', 'Senior Auditor', 'MANAGER', 'AUDITOR', 1)`, r.jrAud.String()).Error
	_ = db.Exec(`INSERT INTO job_roles (id, job_role_code, job_role_name, job_position_type, default_access_role, is_active) VALUES (?, 'JR-STF', 'Audit Staff', 'STAFF', '', 1)`, r.jrStf.String()).Error
	_ = db.Exec(`INSERT INTO locations (id, name, office_code) VALUES (?, 'Surabaya Branch', 'SBY-01')`, r.loc1.String()).Error
	return r
}

func buildEmployeeXLSX(t *testing.T, header []any, rows [][]any) []byte {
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

var stdEmployeeHeader = []any{
	"Kode Karyawan *", "Nama Lengkap *", "Email *", "Perusahaan *", "Departemen *", "Jabatan *",
	"Telepon", "Lokasi Kerja", "Atasan Langsung", "Tanggal Bergabung",
	"Alamat Domisili", "Provinsi Domisili", "Kota / Kabupaten Domisili", "Kode Pos Domisili",
	"Aktif", "Buat Akun Login", "Hak Akses Login",
}

func TestEmployeeImport_TemplateIncludesDropdownsAndNoAdminAccessRole(t *testing.T) {
	db, schema := openEmployeeImportDB(t, newFakeEmpAccounts())
	seedEmployeeRefs(t, db)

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
	// Daftar cols: A=company, B=department, C=job_role, D=work_location, E=residence_province, F=access_role (no employees yet so manager empty)
	vCo, _ := f.GetCellValue(importer.SheetLists, "A2")
	vDept, _ := f.GetCellValue(importer.SheetLists, "B2")
	vJR, _ := f.GetCellValue(importer.SheetLists, "C2")
	vLoc, _ := f.GetCellValue(importer.SheetLists, "D2")
	vProv, _ := f.GetCellValue(importer.SheetLists, "E2")
	vAcc, _ := f.GetCellValue(importer.SheetLists, "F2")
	if vCo != "HLD-001" || vDept != "DEPT-IA" || vJR != "JR-AUD" || vLoc != "Surabaya Branch" || vProv == "" || vAcc != "AUDITOR" {
		t.Fatalf("Daftar values = %q, %q, %q, %q, %q, %q", vCo, vDept, vJR, vLoc, vProv, vAcc)
	}
	for row := 2; row <= 10; row++ {
		cell, _ := excelize.CoordinatesToCellName(6, row)
		if val, _ := f.GetCellValue(importer.SheetLists, cell); val == "ADMIN" {
			t.Fatalf("access_role dropdown must never offer ADMIN")
		}
	}
}

func TestEmployeeImport_CreateWithOptionalLoginReimportAndPartialUpdate(t *testing.T) {
	accounts := newFakeEmpAccounts()
	db, schema := openEmployeeImportDB(t, accounts)
	refs := seedEmployeeRefs(t, db)

	ctx := importer.WithActorRoles(context.Background(), []string{middleware.RoleAdmin})
	ctx = authclient.WithAuthorization(ctx, "Bearer test-admin-jwt")

	// Row 2: EMP-0001 with create_login_account=Ya (inherits AUDITOR from JR-AUD), Surabaya -> Kota Surabaya.
	// Row 3: EMP-0002 reports to EMP-0001, create_login_account=Tidak, is_active=Tidak -> no auth call!
	content := buildEmployeeXLSX(t, stdEmployeeHeader, [][]any{
		{"EMP-0001", "Budi Santoso", "Budi.Santoso@AIFL.co.id", "HLD-001", "DEPT-IA", "JR-AUD",
			"081234567890", "Surabaya Branch", nil, "2024-01-15", "Jl. Darmo 12", "jawa timur", "Surabaya", "60264", "Ya", "Ya", nil},
		{"EMP-0002", "Siti Aminah", "siti.aminah@aifl.co.id", "PT Holding", "Internal Audit", "JR-STF",
			"081299998888", "SBY-01", "EMP-0001", "2024-02-01", "Jl. Tunjungan 5", "Jawa Timur", "Kota Surabaya", "60261", "Tidak", "Tidak", nil},
	})
	parsed, ferr := importer.ReadWorkbook(content, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}

	prev, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil || prev.Create != 2 || prev.Invalid != 0 {
		t.Fatalf("preview: err=%v rep=%+v errors=%+v", err, prev, prev.Errors)
	}
	if len(accounts.created) != 0 {
		t.Fatal("dry-run preview must not call auth-service CreateUser")
	}

	rep, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep.Create != 2 {
		t.Fatalf("commit: err=%v rep=%+v errors=%+v", err, rep, rep.Errors)
	}

	var e1, e2 models.Employee
	db.First(&e1, "employee_code = ?", "EMP-0001")
	db.First(&e2, "employee_code = ?", "EMP-0002")
	if e1.Email != "budi.santoso@aifl.co.id" || e1.CompanyID != refs.comp1 || e1.DepartmentID != refs.dept1 ||
		e1.JobRoleID != refs.jrAud || e1.WorkLocationID == nil || *e1.WorkLocationID != refs.loc1 ||
		e1.ResidenceCity != "Kota Surabaya" || e1.ResidenceProvince != "Jawa Timur" || !e1.IsActive {
		t.Fatalf("e1 = %+v", e1)
	}
	if e2.ManagerID == nil || *e2.ManagerID != e1.ID || e2.IsActive {
		t.Fatalf("e2 = %+v", e2)
	}

	if len(accounts.created) != 1 || accounts.created[0].EmployeeID != "EMP-0001" ||
		accounts.created[0].Roles[0] != "AUDITOR" {
		t.Fatalf("auth-service created = %+v", accounts.created)
	}
	if len(accounts.authHeader) == 0 || accounts.authHeader[0] != "Bearer test-admin-jwt" {
		t.Fatalf("authHeader not forwarded: %v", accounts.authHeader)
	}
	rawExtras, ok := rep.Transient["provisioned_accounts"].([]any)
	if !ok || len(rawExtras) != 1 {
		t.Fatalf("Transient provisioned_accounts = %+v", rep.Transient)
	}
	acc1 := rawExtras[0].(provisionedAccountExtra)
	if acc1.Status != "created" || acc1.TemporaryPassword == "" {
		t.Fatalf("acc1 = %+v", acc1)
	}

	// Re-importing with create_login_account = Tidak yields Unchanged == 2.
	reimportContent := buildEmployeeXLSX(t, stdEmployeeHeader, [][]any{
		{"EMP-0001", "Budi Santoso", "budi.santoso@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD",
			"081234567890", "Surabaya Branch", nil, "2024-01-15", "Jl. Darmo 12", "Jawa Timur", "Kota Surabaya", "60264", "Ya", "Tidak", nil},
		{"EMP-0002", "Siti Aminah", "siti.aminah@aifl.co.id", "HLD-001", "DEPT-IA", "JR-STF",
			"081299998888", "Surabaya Branch", "EMP-0001", "2024-02-01", "Jl. Tunjungan 5", "Jawa Timur", "Kota Surabaya", "60261", "Tidak", "Tidak", nil},
	})
	reimportParsed, _ := importer.ReadWorkbook(reimportContent, schema, importer.DefaultLimits())
	rep2, err := importer.Run(ctx, schema, reimportParsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep2.Unchanged != 2 || rep2.Create != 0 || rep2.Update != 0 {
		t.Fatalf("re-import: err=%v rep=%+v errors=%+v", err, rep2, rep2.Errors)
	}

	// Activate EMP-0002 and provision login account on update + partial update on EMP-0001 preserving optional fields.
	updContent := buildEmployeeXLSX(t, []any{
		"Kode Karyawan *", "Nama Lengkap *", "Email *", "Perusahaan *", "Departemen *", "Jabatan *",
		"Aktif", "Buat Akun Login", "Hak Akses Login",
	}, [][]any{
		{"emp-0001", "Budi Santoso", "budi.santoso@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", nil, nil, nil},
		{"EMP-0002", "Siti Aminah", "siti.aminah@aifl.co.id", "HLD-001", "DEPT-IA", "JR-STF", "Ya", "Ya", "VIEWER"},
	})
	updParsed, ferr := importer.ReadWorkbook(updContent, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("upd ReadWorkbook: %v", ferr)
	}
	rep3, err := importer.Run(ctx, schema, updParsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep3.Unchanged != 1 || rep3.Update != 1 {
		t.Fatalf("update + provision: err=%v rep=%+v errors=%+v", err, rep3, rep3.Errors)
	}
	var e1After, e2After models.Employee
	db.First(&e1After, "employee_code = ?", "EMP-0001")
	db.First(&e2After, "employee_code = ?", "EMP-0002")
	if e1After.Phone != "081234567890" || e1After.WorkLocationID == nil || *e1After.WorkLocationID != refs.loc1 ||
		e1After.ResidenceCity != "Kota Surabaya" || !e1After.IsActive {
		t.Fatalf("e1 optional fields not preserved: %+v", e1After)
	}
	if !e2After.IsActive {
		t.Fatalf("e2After should be active: %+v", e2After)
	}
	if len(accounts.created) != 2 || accounts.created[1].EmployeeID != "EMP-0002" || accounts.created[1].Roles[0] != "VIEWER" {
		t.Fatalf("EMP-0002 account = %+v", accounts.created)
	}
}

func TestEmployeeImport_ValidationErrors(t *testing.T) {
	accounts := newFakeEmpAccounts()
	db, schema := openEmployeeImportDB(t, accounts)
	refs := seedEmployeeRefs(t, db)
	now := time.Now()

	// Seed existing employee EX-1 and EX-2 (EX-1's manager = EX-2) for email conflict & manager cycle.
	ex1ID, ex2ID := uuid.New(), uuid.New()
	_ = db.Exec(`INSERT INTO employees (id, employee_code, full_name, email, company_id, department_id, job_role_id, manager_id, is_active, join_date, created_at, updated_at) VALUES (?, 'EX-2', 'Existing Two', 'ex2@aifl.co.id', ?, ?, ?, NULL, 1, ?, ?, ?)`,
		ex2ID.String(), refs.comp1.String(), refs.dept1.String(), refs.jrAud.String(), now, now, now).Error
	_ = db.Exec(`INSERT INTO employees (id, employee_code, full_name, email, company_id, department_id, job_role_id, manager_id, is_active, join_date, created_at, updated_at) VALUES (?, 'EX-1', 'Existing One', 'ex1@aifl.co.id', ?, ?, ?, ?, 1, ?, ?, ?)`,
		ex1ID.String(), refs.comp1.String(), refs.dept1.String(), refs.jrAud.String(), ex2ID.String(), now, now, now).Error

	adminCtx := importer.WithActorRoles(context.Background(), []string{middleware.RoleAdmin})

	content := buildEmployeeXLSX(t, stdEmployeeHeader, [][]any{
		{"E-FMT", "Bad Email", "not-an-email", "HLD-001", "DEPT-IA", "JR-AUD", nil, nil, nil, nil, nil, nil, nil, nil, "Ya", nil, nil},                                // row 2: INVALID_FORMAT
		{"E-D1", "Dup Email 1", "dup@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", nil, nil, nil, nil, nil, nil, nil, nil, "Ya", nil, nil},                               // row 3: DUPLICATE_VALUE
		{"E-D2", "Dup Email 2", "DUP@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", nil, nil, nil, nil, nil, nil, nil, nil, "Ya", nil, nil},                               // row 4: DUPLICATE_VALUE
		{"E-EXMAIL", "Ex Mail", "ex1@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", nil, nil, nil, nil, nil, nil, nil, nil, "Ya", nil, nil},                               // row 5: ALREADY_EXISTS
		{"E-BADCO", "Bad Co", "badco@aifl.co.id", "NO-CO", "DEPT-IA", "JR-AUD", nil, nil, nil, nil, nil, nil, nil, nil, "Ya", nil, nil},                                 // row 6: REFERENCE_NOT_FOUND
		{"E-MISDEPT", "Mis Dept", "misd@aifl.co.id", "HLD-001", "DEPT-SUB", "JR-AUD", nil, nil, nil, nil, nil, nil, nil, nil, "Ya", nil, nil},                           // row 7: REFERENCE_MISMATCH (dept)
		{"E-BADJR", "Bad JR", "badjr@aifl.co.id", "HLD-001", "DEPT-IA", "NO-JR", nil, nil, nil, nil, nil, nil, nil, nil, "Ya", nil, nil},                                // row 8: REFERENCE_NOT_FOUND
		{"E-BADLOC", "Bad Loc", "badloc@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", nil, "NO-LOC", nil, nil, nil, nil, nil, nil, "Ya", nil, nil},                       // row 9: REFERENCE_NOT_FOUND
		{"E-SELF", "Self Mgr", "self@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", nil, nil, "E-SELF", nil, nil, nil, nil, nil, "Ya", nil, nil},                          // row 10: SELF_REFERENCE
		{"E-ORD", "Sub First", "ord@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", nil, nil, "LATE-MGR", nil, nil, nil, nil, nil, "Ya", nil, nil},                         // row 11: PARENT_ORDER
		{"LATE-MGR", "Late Mgr", "latemgr@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", nil, nil, nil, nil, nil, nil, nil, nil, "Ya", nil, nil},                          // row 12: valid (1)
		{"EX-2", "Existing Two", "ex2@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", nil, nil, "EX-1", nil, nil, nil, nil, nil, "Ya", nil, nil},                           // row 13: CIRCULAR_REFERENCE
		{"E-AMBCITY", "Amb City", "ambc@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", nil, nil, nil, nil, nil, "Jawa Barat", "Bandung", nil, "Ya", nil, nil},             // row 14: AMBIGUOUS_CITY
		{"E-MISCITY", "Mis City", "misc@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", nil, nil, nil, nil, nil, "Jawa Timur", "Kota Bandung", nil, "Ya", nil, nil},        // row 15: REFERENCE_MISMATCH (city)
		{"E-BADACC", "Bad Role", "bada@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", nil, nil, nil, nil, nil, nil, nil, nil, "Ya", "Ya", "ADMIN"},                        // row 16: INVALID_ENUM
		{"E-INACT", "Inactive Login", "inact@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", nil, nil, nil, nil, nil, nil, nil, nil, "Tidak", "Ya", nil},                   // row 17: INACTIVE_LOGIN_ACCOUNT
		{"E-LONG", "Long Email", "very.long.employee.email.address.over50chars@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", nil, nil, nil, nil, nil, nil, nil, nil, "Ya", "Ya", nil}, // row 18: LOGIN_EMAIL_TOO_LONG
	})
	parsed, ferr := importer.ReadWorkbook(content, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}
	rep, err := importer.Run(adminCtx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("Run preview: %v", err)
	}
	if rep.Create != 1 || rep.Invalid != 16 {
		t.Fatalf("report = %+v errors=%+v", rep, rep.Errors)
	}
	byRow := map[int]string{}
	for _, e := range rep.Errors {
		byRow[e.Row] = e.Code
	}
	want := map[int]string{
		2:  "INVALID_FORMAT",
		3:  "DUPLICATE_VALUE",
		4:  "DUPLICATE_VALUE",
		5:  "ALREADY_EXISTS",
		6:  "REFERENCE_NOT_FOUND",
		7:  "REFERENCE_MISMATCH",
		8:  "REFERENCE_NOT_FOUND",
		9:  "REFERENCE_NOT_FOUND",
		10: "SELF_REFERENCE",
		11: "PARENT_ORDER",
		13: "CIRCULAR_REFERENCE",
		14: "AMBIGUOUS_CITY",
		15: "REFERENCE_MISMATCH",
		16: importer.CodeInvalidEnum,
		17: "INACTIVE_LOGIN_ACCOUNT",
		18: "LOGIN_EMAIL_TOO_LONG",
	}
	for row, wantCode := range want {
		if byRow[row] != wantCode {
			t.Errorf("row %d code = %q, want %q", row, byRow[row], wantCode)
		}
	}

	// AUDITOR cannot set create_login_account=Ya -> ADMIN_REQUIRED.
	auditorCtx := importer.WithActorRoles(context.Background(), []string{middleware.RoleAuditor})
	audContent := buildEmployeeXLSX(t, stdEmployeeHeader, [][]any{
		{"E-AUD", "Auditor Check", "audcheck@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", nil, nil, nil, nil, nil, nil, nil, nil, "Ya", "Ya", nil},
	})
	audParsed, _ := importer.ReadWorkbook(audContent, schema, importer.DefaultLimits())
	audRep, _ := importer.Run(auditorCtx, schema, audParsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if audRep.Invalid != 1 || audRep.Errors[0].Code != "ADMIN_REQUIRED" {
		t.Fatalf("auditor login provision = %+v", audRep)
	}

	// Unconfigured accounts client -> LOGIN_ACCOUNT_NOT_CONFIGURED.
	_, schemaNoAcc := openEmployeeImportDB(t, nil)
	seedEmployeeRefs(t, schemaNoAcc.Handler.(*employeeHandler).db)
	noAccRep, _ := importer.Run(adminCtx, schemaNoAcc, audParsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if noAccRep.Invalid != 1 || noAccRep.Errors[0].Code != "LOGIN_ACCOUNT_NOT_CONFIGURED" {
		t.Fatalf("unconfigured accounts = %+v", noAccRep)
	}
}
