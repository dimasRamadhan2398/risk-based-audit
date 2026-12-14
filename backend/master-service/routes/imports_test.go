package routes

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"master-service/controllers"
	"master-service/models"
	"master-service/pkg/authclient"
	"master-service/pkg/avscan"
	"master-service/pkg/importer"
	applogger "master-service/pkg/logger"
	"master-service/pkg/middleware"
	"master-service/pkg/validations"
	"master-service/services"
	employeeSvc "master-service/services/employee"

	"github.com/gin-gonic/gin"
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

const importTestDDL = `
CREATE TABLE companies (
	id TEXT PRIMARY KEY, company_code TEXT NOT NULL, company_name TEXT NOT NULL,
	legal_name TEXT, tax_id TEXT, company_type TEXT NOT NULL,
	parent_id TEXT, location_id TEXT, phone TEXT, email TEXT, website TEXT,
	is_active NUMERIC DEFAULT 1, established_at DATETIME,
	created_at DATETIME, updated_at DATETIME, deleted_at DATETIME);
CREATE UNIQUE INDEX idx_companies_company_code ON companies (company_code);
CREATE UNIQUE INDEX idx_companies_tax_id ON companies (tax_id);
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
	id TEXT PRIMARY KEY, employee_code TEXT NOT NULL, full_name TEXT NOT NULL, email TEXT,
	phone TEXT, company_id TEXT, department_id TEXT, job_role_id TEXT, level_grade INTEGER NOT NULL DEFAULT 1,
	work_location_id TEXT, residence_address TEXT, residence_city TEXT, residence_province TEXT,
	residence_postal TEXT, manager_id TEXT, is_active NUMERIC DEFAULT 1, join_date DATETIME,
	created_at DATETIME, updated_at DATETIME, deleted_at DATETIME);
CREATE UNIQUE INDEX idx_employees_employee_code ON employees (employee_code);
CREATE UNIQUE INDEX idx_employees_email ON employees (email);
CREATE TABLE business_units (
	id TEXT PRIMARY KEY, business_unit_code TEXT NOT NULL, business_unit_name TEXT NOT NULL, company_id TEXT NOT NULL, deleted_at DATETIME);
CREATE TABLE departments (
	id TEXT PRIMARY KEY, department_code TEXT NOT NULL, department_name TEXT NOT NULL,
	department_description TEXT, pic_id TEXT, level INTEGER NOT NULL, is_active NUMERIC DEFAULT 1,
	created_at DATETIME, updated_at DATETIME, deleted_at DATETIME,
	company_id TEXT NOT NULL, business_unit_id TEXT);
CREATE UNIQUE INDEX idx_departments_department_code ON departments (department_code);
CREATE UNIQUE INDEX idx_departments_department_name ON departments (department_name);
CREATE TABLE job_roles (
	id TEXT PRIMARY KEY, job_role_code TEXT NOT NULL, job_role_name TEXT NOT NULL,
	job_role_description TEXT, job_position_type TEXT NOT NULL, default_access_role TEXT,
	is_active NUMERIC DEFAULT 1, created_at DATETIME, updated_at DATETIME, deleted_at DATETIME);
CREATE UNIQUE INDEX idx_job_roles_job_role_code ON job_roles (job_role_code);
CREATE UNIQUE INDEX idx_job_roles_job_role_name ON job_roles (job_role_name);
`

func newImportTestEngine(t *testing.T) (*gin.Engine, *gorm.DB) {
	return newImportTestEngineWithAccounts(t, nil)
}

func newImportTestEngineWithAccounts(t *testing.T, accounts employeeSvc.AccountClient) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.Exec(importTestDDL).Error; err != nil {
		t.Fatalf("create tables: %v", err)
	}
	if err := importer.NewGormStore(db).Migrate(); err != nil {
		t.Fatalf("migrate import_jobs: %v", err)
	}

	restore := avscan.SetDefault(&avscan.Guard{Mode: avscan.ModeOff})
	t.Cleanup(restore)

	svc := services.NewServiceRegistry(db, nil, accounts, services.OrgOptions{})
	ctrl := controllers.NewControllerRegistry(svc, validations.New())
	engine := gin.New()
	engine.Use(gin.RecoveryWithWriter(io.Discard))
	RegisterRoutes(engine, ctrl, svc, db, middleware.NewAuthMiddleware(viewerTestSecret), nil, OrgRouteOptions{})
	return engine, db
}

type importEnvelope struct {
	Success bool            `json:"success"`
	Code    string          `json:"code"`
	Data    json.RawMessage `json:"data"`
}

func doImportReq(t *testing.T, engine *gin.Engine, method, path, token string, body []byte, contentType string) (*httptest.ResponseRecorder, importEnvelope) {
	t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	var env importEnvelope
	if strings.Contains(w.Header().Get("Content-Type"), "application/json") {
		_ = json.Unmarshal(w.Body.Bytes(), &env)
	}
	return w, env
}

func uploadImportPreview(t *testing.T, engine *gin.Engine, module, token, filename string, content []byte) (*httptest.ResponseRecorder, importEnvelope) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()
	return doImportReq(t, engine, http.MethodPost, "/api/v1/master-imports/modules/"+module+"/preview", token, buf.Bytes(), mw.FormDataContentType())
}

func fakeClamd(t *testing.T, reply string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				if _, err := r.ReadString(0); err != nil {
					return
				}
				for {
					var n uint32
					if err := binary.Read(r, binary.BigEndian, &n); err != nil || n == 0 {
						break
					}
					if _, err := io.CopyN(io.Discard, r, int64(n)); err != nil {
						return
					}
				}
				_, _ = c.Write([]byte(reply))
			}(conn)
		}
	}()
	return ln.Addr().String()
}

func TestMasterImports_EndToEndRegion(t *testing.T) {
	engine, db := newImportTestEngine(t)
	empID := uuid.New()
	if err := db.Exec(`INSERT INTO employees (id, employee_code, full_name) VALUES (?, ?, ?)`,
		empID.String(), "EMP-0001", "Budi Santoso").Error; err != nil {
		t.Fatal(err)
	}

	adminTok := viewerTestToken(t, "ADMIN")
	auditorTok := viewerTestToken(t, "AUDITOR")
	auditeeTok := viewerTestToken(t, "AUDITEE")
	viewerTok := viewerTestToken(t, "VIEWER")

	// 1. Modules listing per role.
	for _, tok := range []string{adminTok, auditorTok} {
		w, env := doImportReq(t, engine, http.MethodGet, "/api/v1/master-imports/modules", tok, nil, "")
		if w.Code != http.StatusOK || !env.Success {
			t.Fatalf("modules = %d %s", w.Code, w.Body.String())
		}
		var mods []struct {
			Module string `json:"module"`
		}
		_ = json.Unmarshal(env.Data, &mods)
		seen := map[string]bool{}
		for _, m := range mods {
			seen[m.Module] = true
		}
		if len(mods) != 6 || !seen["master.company"] || !seen["master.department"] || !seen["master.employee"] || !seen["master.job_role"] || !seen["master.location"] || !seen["master.region"] {
			t.Fatalf("unexpected modules: %+v", mods)
		}
	}
	w, env := doImportReq(t, engine, http.MethodGet, "/api/v1/master-imports/modules", auditeeTok, nil, "")
	if w.Code != http.StatusOK {
		t.Fatalf("auditee modules = %d", w.Code)
	}
	var auditeeMods []any
	_ = json.Unmarshal(env.Data, &auditeeMods)
	if len(auditeeMods) != 0 {
		t.Fatalf("auditee should see 0 modules, got %d", len(auditeeMods))
	}
	w, _ = doImportReq(t, engine, http.MethodGet, "/api/v1/master-imports/modules", viewerTok, nil, "")
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer modules = %d, want 403", w.Code)
	}

	// 2. Download template, fill 2 rows (1 with head_employee code, 1 without), preview then commit.
	wTpl, _ := doImportReq(t, engine, http.MethodGet, "/api/v1/master-imports/modules/master.region/template", auditorTok, nil, "")
	if wTpl.Code != http.StatusOK || !bytes.HasPrefix(wTpl.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("template = %d", wTpl.Code)
	}
	f, err := excelize.OpenReader(bytes.NewReader(wTpl.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	_ = f.SetCellValue(importer.SheetData, "A2", "jatim")
	_ = f.SetCellValue(importer.SheetData, "B2", "Region Jawa Timur")
	_ = f.SetCellValue(importer.SheetData, "C2", "DOMESTIC")
	_ = f.SetCellValue(importer.SheetData, "E2", "EMP-0001")
	_ = f.SetCellValue(importer.SheetData, "F2", 10)
	_ = f.SetCellValue(importer.SheetData, "G2", "Ya")

	_ = f.SetCellValue(importer.SheetData, "A3", "jabar")
	_ = f.SetCellValue(importer.SheetData, "B3", "Region Jawa Barat")
	_ = f.SetCellValue(importer.SheetData, "C3", "DOMESTIC")
	var filled bytes.Buffer
	if err := f.Write(&filled); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	wPrev, envPrev := uploadImportPreview(t, engine, "master.region", auditorTok, "regions.xlsx", filled.Bytes())
	if wPrev.Code != http.StatusOK || !envPrev.Success {
		t.Fatalf("preview = %d %s", wPrev.Code, wPrev.Body.String())
	}
	var prevData struct {
		JobID  string          `json:"job_id"`
		Status string          `json:"status"`
		Report importer.Report `json:"report"`
	}
	_ = json.Unmarshal(envPrev.Data, &prevData)
	if prevData.Report.Create != 2 || prevData.Report.Invalid != 0 {
		t.Fatalf("preview report = %+v", prevData.Report)
	}
	var countBefore int64
	db.Model(&models.Region{}).Count(&countBefore)
	if countBefore != 0 {
		t.Fatalf("preview must not write, found %d", countBefore)
	}

	wCommit, envCommit := doImportReq(t, engine, http.MethodPost, "/api/v1/master-imports/jobs/"+prevData.JobID+"/commit", auditorTok, []byte(`{}`), "application/json")
	if wCommit.Code != http.StatusOK || !envCommit.Success {
		t.Fatalf("commit = %d %s", wCommit.Code, wCommit.Body.String())
	}
	var commitData struct {
		Status string          `json:"status"`
		Report importer.Report `json:"report"`
	}
	_ = json.Unmarshal(envCommit.Data, &commitData)
	if commitData.Status != "completed" || commitData.Report.Create != 2 {
		t.Fatalf("commit data = %+v", commitData)
	}
	var jatim, jabar models.Region
	if err := db.First(&jatim, "code = ?", "JATIM").Error; err != nil {
		t.Fatalf("JATIM missing: %v", err)
	}
	if jatim.HeadEmployeeID == nil || *jatim.HeadEmployeeID != empID {
		t.Fatalf("JATIM head_employee_id = %v, want %s", jatim.HeadEmployeeID, empID)
	}
	if err := db.First(&jabar, "code = ?", "JABAR").Error; err != nil {
		t.Fatalf("JABAR missing: %v", err)
	}

	// 3. Re-upload with 1 unchanged + 1 modified + 1 new.
	f2, err := excelize.OpenReader(bytes.NewReader(wTpl.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	_ = f2.SetCellValue(importer.SheetData, "A2", "JATIM")
	_ = f2.SetCellValue(importer.SheetData, "B2", "Region Jawa Timur")
	_ = f2.SetCellValue(importer.SheetData, "C2", "DOMESTIC")
	_ = f2.SetCellValue(importer.SheetData, "E2", "EMP-0001")
	_ = f2.SetCellValue(importer.SheetData, "F2", 10)
	_ = f2.SetCellValue(importer.SheetData, "G2", "Ya")

	_ = f2.SetCellValue(importer.SheetData, "A3", "JABAR")
	_ = f2.SetCellValue(importer.SheetData, "B3", "Region Jawa Barat Updated")
	_ = f2.SetCellValue(importer.SheetData, "C3", "DOMESTIC")

	_ = f2.SetCellValue(importer.SheetData, "A4", "BALI")
	_ = f2.SetCellValue(importer.SheetData, "B4", "Region Bali")
	_ = f2.SetCellValue(importer.SheetData, "C4", "DOMESTIC")
	var filled2 bytes.Buffer
	if err := f2.Write(&filled2); err != nil {
		_ = f2.Close()
		t.Fatal(err)
	}
	_ = f2.Close()

	wPrev2, envPrev2 := uploadImportPreview(t, engine, "master.region", adminTok, "regions2.xlsx", filled2.Bytes())
	if wPrev2.Code != http.StatusOK {
		t.Fatalf("preview2 = %d %s", wPrev2.Code, wPrev2.Body.String())
	}
	var prevData2 struct {
		JobID  string          `json:"job_id"`
		Report importer.Report `json:"report"`
	}
	_ = json.Unmarshal(envPrev2.Data, &prevData2)
	if prevData2.Report.Create != 1 || prevData2.Report.Update != 2 {
		t.Fatalf("preview2 report = %+v", prevData2.Report)
	}

	wCommit2, envCommit2 := doImportReq(t, engine, http.MethodPost, "/api/v1/master-imports/jobs/"+prevData2.JobID+"/commit", adminTok, []byte(`{}`), "application/json")
	if wCommit2.Code != http.StatusOK {
		t.Fatalf("commit2 = %d %s", wCommit2.Code, wCommit2.Body.String())
	}
	var commitData2 struct {
		Report importer.Report `json:"report"`
	}
	_ = json.Unmarshal(envCommit2.Data, &commitData2)
	if commitData2.Report.Create != 1 || commitData2.Report.Update != 1 || commitData2.Report.Unchanged != 1 {
		t.Fatalf("commit2 report = %+v", commitData2.Report)
	}

	// 4. Invalid row (REFERENCE_NOT_FOUND) -> commit refused -> errors.xlsx downloadable.
	f3, err := excelize.OpenReader(bytes.NewReader(wTpl.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	_ = f3.SetCellValue(importer.SheetData, "A2", "SUMUT")
	_ = f3.SetCellValue(importer.SheetData, "B2", "Sumatera Utara")
	_ = f3.SetCellValue(importer.SheetData, "C2", "DOMESTIC")
	_ = f3.SetCellValue(importer.SheetData, "E2", "EMP-UNKNOWN")
	var filled3 bytes.Buffer
	if err := f3.Write(&filled3); err != nil {
		_ = f3.Close()
		t.Fatal(err)
	}
	_ = f3.Close()

	_, envPrev3 := uploadImportPreview(t, engine, "master.region", auditorTok, "bad.xlsx", filled3.Bytes())
	var prevData3 struct {
		JobID  string          `json:"job_id"`
		Report importer.Report `json:"report"`
	}
	_ = json.Unmarshal(envPrev3.Data, &prevData3)
	if prevData3.Report.Invalid != 1 || prevData3.Report.Errors[0].Code != "REFERENCE_NOT_FOUND" {
		t.Fatalf("preview3 = %+v", prevData3.Report)
	}

	wBadCommit, envBadCommit := doImportReq(t, engine, http.MethodPost, "/api/v1/master-imports/jobs/"+prevData3.JobID+"/commit", auditorTok, []byte(`{"skip_invalid":false}`), "application/json")
	if wBadCommit.Code != http.StatusUnprocessableEntity || envBadCommit.Code != "HAS_ERRORS" {
		t.Fatalf("bad commit = %d %s", wBadCommit.Code, wBadCommit.Body.String())
	}

	wErrXlsx, _ := doImportReq(t, engine, http.MethodGet, "/api/v1/master-imports/jobs/"+prevData3.JobID+"/errors.xlsx", auditorTok, nil, "")
	if wErrXlsx.Code != http.StatusOK || !bytes.HasPrefix(wErrXlsx.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("errors.xlsx = %d", wErrXlsx.Code)
	}

	// 5. Jobs list & detail return audit log without FileContent.
	wJobs, envJobs := doImportReq(t, engine, http.MethodGet, "/api/v1/master-imports/jobs", adminTok, nil, "")
	if wJobs.Code != http.StatusOK {
		t.Fatalf("jobs = %d", wJobs.Code)
	}
	var jobs []importer.Job
	_ = json.Unmarshal(envJobs.Data, &jobs)
	if len(jobs) != 3 {
		t.Fatalf("jobs count = %d, want 3", len(jobs))
	}
	for _, j := range jobs {
		if len(j.FileContent) != 0 || j.Report != nil {
			t.Errorf("jobs list leaked file/report on %s", j.ID)
		}
	}
	wJobDetail, envJobDetail := doImportReq(t, engine, http.MethodGet, "/api/v1/master-imports/jobs/"+prevData.JobID, adminTok, nil, "")
	if wJobDetail.Code != http.StatusOK || strings.Contains(wJobDetail.Body.String(), "file_content") {
		t.Fatalf("job detail = %d %s", wJobDetail.Code, wJobDetail.Body.String())
	}
	var detail importer.Job
	_ = json.Unmarshal(envJobDetail.Data, &detail)
	if detail.Status != importer.StatusCompleted || detail.FileSHA256 == "" || detail.Created != 2 {
		t.Fatalf("job detail = %+v", detail)
	}

	// 6. ClamAV integration: unreachable scanner -> 503 SCANNER_UNAVAILABLE; infected -> 422 FILE_REJECTED.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := ln.Addr().String()
	_ = ln.Close()

	avscan.SetDefault(&avscan.Guard{
		Scanner: &avscan.Clamd{Address: deadAddr, Timeout: 500 * time.Millisecond},
		Mode:    avscan.ModeRequired,
	})
	wDown, envDown := uploadImportPreview(t, engine, "master.region", adminTok, "regions.xlsx", filled.Bytes())
	if wDown.Code != http.StatusServiceUnavailable || envDown.Code != "SCANNER_UNAVAILABLE" {
		t.Fatalf("scanner down = %d %s", wDown.Code, wDown.Body.String())
	}

	infectedAddr := fakeClamd(t, "stream: Eicar-Test-Signature FOUND\x00")
	avscan.SetDefault(&avscan.Guard{
		Scanner: &avscan.Clamd{Address: infectedAddr, Timeout: time.Second},
		Mode:    avscan.ModeRequired,
	})
	wInf, envInf := uploadImportPreview(t, engine, "master.region", adminTok, "regions.xlsx", filled.Bytes())
	if wInf.Code != http.StatusUnprocessableEntity || envInf.Code != "FILE_REJECTED" {
		t.Fatalf("infected upload = %d %s", wInf.Code, wInf.Body.String())
	}
}

func buildCustomSheetForRouteTest(t *testing.T, sheet string, rows [][]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	_ = f.SetSheetName("Sheet1", sheet)
	for r, vals := range rows {
		for c, v := range vals {
			if v == nil {
				continue
			}
			cell, _ := excelize.CoordinatesToCellName(c+1, r+1)
			if err := f.SetCellValue(sheet, cell, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func uploadImportForm(t *testing.T, engine *gin.Engine, path, token, filename string, content []byte, fields map[string]string) (*httptest.ResponseRecorder, importEnvelope) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatal(err)
	}
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	_ = mw.Close()
	return doImportReq(t, engine, http.MethodPost, path, token, buf.Bytes(), mw.FormDataContentType())
}

func TestMasterImports_CustomFormatAutoMapAndSavedProfile(t *testing.T) {
	engine, db := newImportTestEngine(t)
	empID := uuid.New()
	if err := db.Exec(`INSERT INTO employees (id, employee_code, full_name) VALUES (?, ?, ?)`,
		empID.String(), "EMP-0001", "Budi Santoso").Error; err != nil {
		t.Fatal(err)
	}
	auditorTok := viewerTestToken(t, "AUDITOR")
	adminTok := viewerTestToken(t, "ADMIN")

	file1 := buildCustomSheetForRouteTest(t, "Daftar Wilayah", [][]any{
		{"LAPORAN DAFTAR REGION 2026"},
		{nil},
		{"Status Aktif", "Lingkup", "Nama Wilayah", "Kode Regoin", "Kepala"},
		{"Ya", "Domestik", "Region Jawa Timur", "JATIM", "EMP-0001"},
		{"Tidak", "Luar Negeri", "Region Singapura", "SG", nil},
	})

	// Step A: inspect detects header_row=3, maps all columns, and suggests enum conversions.
	wInsp, envInsp := uploadImportForm(t, engine, "/api/v1/master-imports/modules/master.region/inspect", auditorTok, "team.xlsx", file1, nil)
	if wInsp.Code != http.StatusOK || !envInsp.Success {
		t.Fatalf("inspect = %d %s", wInsp.Code, wInsp.Body.String())
	}
	var insp importer.InspectResult
	_ = json.Unmarshal(envInsp.Data, &insp)
	if insp.SelectedSheet != "Daftar Wilayah" || insp.HeaderRow != 3 || len(insp.MissingRequired) != 0 {
		t.Fatalf("inspect result = %+v", insp)
	}
	if insp.SuggestedValueMaps["scope"]["Domestik"] != "DOMESTIC" ||
		insp.SuggestedValueMaps["scope"]["Luar Negeri"] != "INTERNATIONAL" {
		t.Fatalf("suggested_value_maps = %+v", insp.SuggestedValueMaps)
	}

	var cols []importer.ColumnMapping
	for _, sg := range insp.Suggestions {
		if sg.SourceHeader != "" {
			cols = append(cols, importer.ColumnMapping{
				ColumnKey:    sg.ColumnKey,
				SourceHeader: sg.SourceHeader,
				SourceIndex:  sg.SourceIndex,
			})
		}
	}
	spec := importer.MappingSpec{
		Sheet:     insp.SelectedSheet,
		HeaderRow: insp.HeaderRow,
		Columns:   cols,
		ValueMaps: insp.SuggestedValueMaps,
	}

	// Step B: Save confirmed mapping profile.
	saveBody, _ := json.Marshal(map[string]any{
		"name":        "Format Tim Audit",
		"description": "Standar worksheet tim audit",
		"mapping":     spec,
	})
	wSave, envSave := doImportReq(t, engine, http.MethodPost, "/api/v1/master-imports/modules/master.region/mappings", auditorTok, saveBody, "application/json")
	if wSave.Code != http.StatusCreated || !envSave.Success {
		t.Fatalf("create profile = %d %s", wSave.Code, wSave.Body.String())
	}
	var savedProf importer.MappingProfile
	_ = json.Unmarshal(envSave.Data, &savedProf)

	// Step C: Preview with mapping JSON -> create: 2, invalid: 0.
	specBytes, _ := json.Marshal(spec)
	wPrev, envPrev := uploadImportForm(t, engine, "/api/v1/master-imports/modules/master.region/preview", auditorTok, "team.xlsx", file1, map[string]string{
		"mapping": string(specBytes),
	})
	if wPrev.Code != http.StatusOK || !envPrev.Success {
		t.Fatalf("preview = %d %s", wPrev.Code, wPrev.Body.String())
	}
	var prevData struct {
		JobID  string          `json:"job_id"`
		Report importer.Report `json:"report"`
	}
	_ = json.Unmarshal(envPrev.Data, &prevData)
	if prevData.Report.Create != 2 || prevData.Report.Invalid != 0 {
		t.Fatalf("preview report = %+v", prevData.Report)
	}

	// Step D: Commit creates both regions with canonical scopes.
	wCommit, envCommit := doImportReq(t, engine, http.MethodPost, "/api/v1/master-imports/jobs/"+prevData.JobID+"/commit", auditorTok, []byte(`{}`), "application/json")
	if wCommit.Code != http.StatusOK || !envCommit.Success {
		t.Fatalf("commit = %d %s", wCommit.Code, wCommit.Body.String())
	}
	var jatim, sg models.Region
	if err := db.First(&jatim, "code = ?", "JATIM").Error; err != nil {
		t.Fatalf("JATIM missing: %v", err)
	}
	if jatim.Scope != models.RegionScopeDomestic || jatim.HeadEmployeeID == nil || *jatim.HeadEmployeeID != empID || !jatim.IsActive {
		t.Fatalf("JATIM = %+v", jatim)
	}
	if err := db.First(&sg, "code = ?", "SG").Error; err != nil {
		t.Fatalf("SG missing: %v", err)
	}
	if sg.Scope != models.RegionScopeInternational || sg.IsActive {
		t.Fatalf("SG = %+v", sg)
	}

	// Step E: Upload a second file with the SAME headers in a COMPLETELY DIFFERENT column order.
	file2 := buildCustomSheetForRouteTest(t, "Daftar Wilayah", [][]any{
		{"LAPORAN DAFTAR REGION Q2"},
		{nil},
		{"Kode Regoin", "Kepala", "Status Aktif", "Nama Wilayah", "Lingkup"},
		{"BALI", "EMP-0001", "Ya", "Region Bali", "Domestik"},
	})
	wInsp2, envInsp2 := uploadImportForm(t, engine, "/api/v1/master-imports/modules/master.region/inspect", adminTok, "team_q2.xlsx", file2, nil)
	if wInsp2.Code != http.StatusOK || !envInsp2.Success {
		t.Fatalf("inspect2 = %d %s", wInsp2.Code, wInsp2.Body.String())
	}
	var insp2 importer.InspectResult
	_ = json.Unmarshal(envInsp2.Data, &insp2)
	if insp2.MatchedProfile == nil || insp2.MatchedProfile.ID != savedProf.ID || !insp2.MatchedProfile.ExactSignature {
		t.Fatalf("expected exact saved profile match, got %+v", insp2.MatchedProfile)
	}
	for _, s := range insp2.Suggestions {
		if s.SourceHeader != "" && (s.Reason != "saved_profile" || s.Confidence != 1.0) {
			t.Errorf("expected saved_profile 1.0 for %s, got %+v", s.ColumnKey, s)
		}
	}

	// Preview directly with profile_id succeeds on reordered file2!
	wPrev2, envPrev2 := uploadImportForm(t, engine, "/api/v1/master-imports/modules/master.region/preview", adminTok, "team_q2.xlsx", file2, map[string]string{
		"profile_id": savedProf.ID.String(),
	})
	if wPrev2.Code != http.StatusOK || !envPrev2.Success {
		t.Fatalf("preview with profile_id = %d %s", wPrev2.Code, wPrev2.Body.String())
	}
	var prevData2 struct {
		Report importer.Report `json:"report"`
	}
	_ = json.Unmarshal(envPrev2.Data, &prevData2)
	if prevData2.Report.Create != 1 || prevData2.Report.Invalid != 0 {
		t.Fatalf("preview2 report = %+v", prevData2.Report)
	}
}

func TestMasterImports_EndToEndCompany(t *testing.T) {
	engine, db := newImportTestEngine(t)
	locID := uuid.New()
	if err := db.Exec(`INSERT INTO locations (id, name, office_code) VALUES (?, ?, ?)`,
		locID.String(), "HQ Jakarta", "HQ-JKT").Error; err != nil {
		t.Fatal(err)
	}

	adminTok := viewerTestToken(t, "ADMIN")

	// 1. Download template, fill HLD-001 (HOLDING) + SUB-001 (SUBSIDIARY referencing HLD-001 & HQ Jakarta), preview & commit.
	wTpl, _ := doImportReq(t, engine, http.MethodGet, "/api/v1/master-imports/modules/master.company/template", adminTok, nil, "")
	if wTpl.Code != http.StatusOK || !bytes.HasPrefix(wTpl.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("company template = %d", wTpl.Code)
	}
	f, err := excelize.OpenReader(bytes.NewReader(wTpl.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	_ = f.SetCellValue(importer.SheetData, "A2", "HLD-001")
	_ = f.SetCellValue(importer.SheetData, "B2", "PT AIFL Indonesia")
	_ = f.SetCellValue(importer.SheetData, "C2", "HOLDING")
	_ = f.SetCellValue(importer.SheetData, "E2", "01.111.111.1-111.000")
	_ = f.SetCellValue(importer.SheetData, "G2", "HQ Jakarta")

	_ = f.SetCellValue(importer.SheetData, "A3", "SUB-001")
	_ = f.SetCellValue(importer.SheetData, "B3", "AIFL Finance")
	_ = f.SetCellValue(importer.SheetData, "C3", "SUBSIDIARY")
	_ = f.SetCellValue(importer.SheetData, "E3", "02.222.222.2-222.000")
	_ = f.SetCellValue(importer.SheetData, "F3", "HLD-001")
	_ = f.SetCellValue(importer.SheetData, "G3", "HQ-JKT")
	var filled bytes.Buffer
	if err := f.Write(&filled); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	wPrev, envPrev := uploadImportPreview(t, engine, "master.company", adminTok, "companies.xlsx", filled.Bytes())
	if wPrev.Code != http.StatusOK || !envPrev.Success {
		t.Fatalf("company preview = %d %s", wPrev.Code, wPrev.Body.String())
	}
	var prevData struct {
		JobID  string          `json:"job_id"`
		Report importer.Report `json:"report"`
	}
	_ = json.Unmarshal(envPrev.Data, &prevData)
	if prevData.Report.Create != 2 || prevData.Report.Invalid != 0 {
		t.Fatalf("company preview report = %+v", prevData.Report)
	}

	wCommit, envCommit := doImportReq(t, engine, http.MethodPost, "/api/v1/master-imports/jobs/"+prevData.JobID+"/commit", adminTok, []byte(`{}`), "application/json")
	if wCommit.Code != http.StatusOK || !envCommit.Success {
		t.Fatalf("company commit = %d %s", wCommit.Code, wCommit.Body.String())
	}
	var hld, sub models.Company
	if err := db.First(&hld, "company_code = ?", "HLD-001").Error; err != nil {
		t.Fatalf("HLD-001 missing: %v", err)
	}
	if err := db.First(&sub, "company_code = ?", "SUB-001").Error; err != nil {
		t.Fatalf("SUB-001 missing: %v", err)
	}
	if sub.ParentID == nil || *sub.ParentID != hld.ID || sub.LocationID == nil || *sub.LocationID != locID {
		t.Fatalf("SUB-001 links mismatch: %+v", sub)
	}

	// 2. Inspect custom Indonesian Excel format -> suggests Perusahaan Induk -> HOLDING, Anak Perusahaan -> SUBSIDIARY.
	customFile := buildCustomSheetForRouteTest(t, "Perusahaan", [][]any{
		{"Kode", "Nama", "Jenis Perusahaan", "NPWP"},
		{"BR-001", "AIFL Induk 2", "Perusahaan Induk", "03.333.333.3-333.000"},
		{"BR-002", "AIFL Anak", "Anak Perusahaan", "04.444.444.4-444.000"},
	})
	wInsp, envInsp := uploadImportForm(t, engine, "/api/v1/master-imports/modules/master.company/inspect", adminTok, "custom_co.xlsx", customFile, nil)
	if wInsp.Code != http.StatusOK || !envInsp.Success {
		t.Fatalf("company inspect = %d %s", wInsp.Code, wInsp.Body.String())
	}
	var insp importer.InspectResult
	_ = json.Unmarshal(envInsp.Data, &insp)
	if insp.SuggestedValueMaps["company_type"]["Perusahaan Induk"] != "HOLDING" ||
		insp.SuggestedValueMaps["company_type"]["Anak Perusahaan"] != "SUBSIDIARY" {
		t.Fatalf("suggested_value_maps = %+v", insp.SuggestedValueMaps)
	}
}

func TestMasterImports_EndToEndLocation(t *testing.T) {
	engine, db := newImportTestEngine(t)
	regID := uuid.New()
	if err := db.Exec(`INSERT INTO regions (id, code, name, scope, is_active) VALUES (?, ?, ?, 'DOMESTIC', 1)`,
		regID.String(), "JATIM", "Region Jawa Timur").Error; err != nil {
		t.Fatal(err)
	}

	adminTok := viewerTestToken(t, "ADMIN")

	// 1. Download template, fill 2 rows (Indonesian short city + non-Indonesia inactive), preview & commit.
	wTpl, _ := doImportReq(t, engine, http.MethodGet, "/api/v1/master-imports/modules/master.location/template", adminTok, nil, "")
	if wTpl.Code != http.StatusOK || !bytes.HasPrefix(wTpl.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("location template = %d", wTpl.Code)
	}
	f, err := excelize.OpenReader(bytes.NewReader(wTpl.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	_ = f.SetCellValue(importer.SheetData, "A2", "Surabaya Branch")
	_ = f.SetCellValue(importer.SheetData, "B2", "Jl. Ahmad Yani No. 88")
	_ = f.SetCellValue(importer.SheetData, "C2", "Surabaya")
	_ = f.SetCellValue(importer.SheetData, "D2", "Jawa Timur")
	_ = f.SetCellValue(importer.SheetData, "E2", "60234")
	_ = f.SetCellValue(importer.SheetData, "G2", "JATIM")
	_ = f.SetCellValue(importer.SheetData, "H2", -7.2575)
	_ = f.SetCellValue(importer.SheetData, "I2", 112.7521)
	_ = f.SetCellValue(importer.SheetData, "J2", "Ya")

	_ = f.SetCellValue(importer.SheetData, "A3", "SG Office")
	_ = f.SetCellValue(importer.SheetData, "B3", "10 Marina Blvd")
	_ = f.SetCellValue(importer.SheetData, "C3", "Singapore")
	_ = f.SetCellValue(importer.SheetData, "F3", "sg")
	_ = f.SetCellValue(importer.SheetData, "J3", "Tidak")
	var filled bytes.Buffer
	if err := f.Write(&filled); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	wPrev, envPrev := uploadImportPreview(t, engine, "master.location", adminTok, "locations.xlsx", filled.Bytes())
	if wPrev.Code != http.StatusOK || !envPrev.Success {
		t.Fatalf("location preview = %d %s", wPrev.Code, wPrev.Body.String())
	}
	var prevData struct {
		JobID  string          `json:"job_id"`
		Report importer.Report `json:"report"`
	}
	_ = json.Unmarshal(envPrev.Data, &prevData)
	if prevData.Report.Create != 2 || prevData.Report.Invalid != 0 {
		t.Fatalf("location preview report = %+v", prevData.Report)
	}

	wCommit, envCommit := doImportReq(t, engine, http.MethodPost, "/api/v1/master-imports/jobs/"+prevData.JobID+"/commit", adminTok, []byte(`{}`), "application/json")
	if wCommit.Code != http.StatusOK || !envCommit.Success {
		t.Fatalf("location commit = %d %s", wCommit.Code, wCommit.Body.String())
	}
	var sby, sg models.Location
	if err := db.First(&sby, "name = ?", "Surabaya Branch").Error; err != nil {
		t.Fatalf("Surabaya Branch missing: %v", err)
	}
	if sby.City != "Kota Surabaya" || sby.Country != "Indonesia" || sby.RegionID == nil || *sby.RegionID != regID {
		t.Fatalf("Surabaya Branch mismatch: %+v", sby)
	}
	if err := db.First(&sg, "name = ?", "SG Office").Error; err != nil {
		t.Fatalf("SG Office missing: %v", err)
	}
	if sg.Country != "Singapore" || sg.IsActive {
		t.Fatalf("SG Office mismatch: %+v", sg)
	}

	// 2. Inspect custom Indonesian format -> all required and optional columns map cleanly.
	customFile := buildCustomSheetForRouteTest(t, "Daftar Cabang", [][]any{
		{"Nama Cabang", "Alamat Lengkap", "Kab/Kota", "Propinsi", "Kodepos", "Wilayah", "Lintang", "Bujur", "Status"},
		{"Denpasar Branch", "Jl. Raya Puputan No. 10", "Kota Denpasar", "Bali", "80234", "JATIM", -8.6705, 115.2126, "Ya"},
	})
	wInsp, envInsp := uploadImportForm(t, engine, "/api/v1/master-imports/modules/master.location/inspect", adminTok, "custom_loc.xlsx", customFile, nil)
	if wInsp.Code != http.StatusOK || !envInsp.Success {
		t.Fatalf("location inspect = %d %s", wInsp.Code, wInsp.Body.String())
	}
	var insp importer.InspectResult
	_ = json.Unmarshal(envInsp.Data, &insp)
	if len(insp.MissingRequired) != 0 {
		t.Fatalf("missing required = %v, suggestions = %+v", insp.MissingRequired, insp.Suggestions)
	}
	mapped := map[string]string{}
	for _, sg := range insp.Suggestions {
		if sg.SourceHeader != "" {
			mapped[sg.ColumnKey] = sg.SourceHeader
		}
	}
	for k, wantHdr := range map[string]string{
		"name":        "Nama Cabang",
		"address":     "Alamat Lengkap",
		"city":        "Kab/Kota",
		"province":    "Propinsi",
		"postal_code": "Kodepos",
		"region":      "Wilayah",
		"latitude":    "Lintang",
		"longitude":   "Bujur",
		"is_active":   "Status",
	} {
		if mapped[k] != wantHdr {
			t.Errorf("mapped[%s] = %q, want %q", k, mapped[k], wantHdr)
		}
	}
}

func TestMasterImports_EndToEndJobRole(t *testing.T) {
	engine, db := newImportTestEngine(t)
	adminTok := viewerTestToken(t, "ADMIN")

	// 1. Download template, fill 2 rows, preview & commit.
	wTpl, _ := doImportReq(t, engine, http.MethodGet, "/api/v1/master-imports/modules/master.job_role/template", adminTok, nil, "")
	if wTpl.Code != http.StatusOK || !bytes.HasPrefix(wTpl.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("job_role template = %d", wTpl.Code)
	}
	f, err := excelize.OpenReader(bytes.NewReader(wTpl.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	_ = f.SetCellValue(importer.SheetData, "A2", "JR-CAE")
	_ = f.SetCellValue(importer.SheetData, "B2", "Chief Audit Executive")
	_ = f.SetCellValue(importer.SheetData, "C2", "CHIEF_AUDIT_EXECUTIVE")
	_ = f.SetCellValue(importer.SheetData, "D2", "AUDITOR")
	_ = f.SetCellValue(importer.SheetData, "E2", "Kepala Audit Internal")
	_ = f.SetCellValue(importer.SheetData, "F2", "Ya")

	_ = f.SetCellValue(importer.SheetData, "A3", "JR-EXT")
	_ = f.SetCellValue(importer.SheetData, "B3", "External Auditor")
	_ = f.SetCellValue(importer.SheetData, "C3", "EXTERNAL_AUDITOR")
	_ = f.SetCellValue(importer.SheetData, "F3", "Tidak")
	var filled bytes.Buffer
	if err := f.Write(&filled); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	wPrev, envPrev := uploadImportPreview(t, engine, "master.job_role", adminTok, "job_roles.xlsx", filled.Bytes())
	if wPrev.Code != http.StatusOK || !envPrev.Success {
		t.Fatalf("job_role preview = %d %s", wPrev.Code, wPrev.Body.String())
	}
	var prevData struct {
		JobID  string          `json:"job_id"`
		Report importer.Report `json:"report"`
	}
	_ = json.Unmarshal(envPrev.Data, &prevData)
	if prevData.Report.Create != 2 || prevData.Report.Invalid != 0 {
		t.Fatalf("job_role preview report = %+v", prevData.Report)
	}

	wCommit, envCommit := doImportReq(t, engine, http.MethodPost, "/api/v1/master-imports/jobs/"+prevData.JobID+"/commit", adminTok, []byte(`{}`), "application/json")
	if wCommit.Code != http.StatusOK || !envCommit.Success {
		t.Fatalf("job_role commit = %d %s", wCommit.Code, wCommit.Body.String())
	}
	var cae, ext models.JobRole
	if err := db.First(&cae, "job_role_code = ?", "JR-CAE").Error; err != nil {
		t.Fatalf("JR-CAE missing: %v", err)
	}
	if cae.JobPositionType != models.PositionTypeChiefAuditExec || cae.DefaultAccessRole != models.AccessRoleAuditor || !cae.IsActive {
		t.Fatalf("JR-CAE mismatch: %+v", cae)
	}
	if err := db.First(&ext, "job_role_code = ?", "JR-EXT").Error; err != nil {
		t.Fatalf("JR-EXT missing: %v", err)
	}
	if ext.DefaultAccessRole != "" || ext.IsActive {
		t.Fatalf("JR-EXT mismatch: %+v", ext)
	}

	// 2. Inspect custom Indonesian format -> suggests enums for job_position_type and default_access_role.
	customFile := buildCustomSheetForRouteTest(t, "Jabatan", [][]any{
		{"Kode Role", "Jabatan", "Jenis Posisi", "Role Akses"},
		{"JR-01", "Direktur Utama", "Direktur", "Eksekutif"},
		{"JR-02", "Kepala SPI", "Kepala Audit Internal", "Auditor Internal"},
	})
	wInsp, envInsp := uploadImportForm(t, engine, "/api/v1/master-imports/modules/master.job_role/inspect", adminTok, "custom_roles.xlsx", customFile, nil)
	if wInsp.Code != http.StatusOK || !envInsp.Success {
		t.Fatalf("job_role inspect = %d %s", wInsp.Code, wInsp.Body.String())
	}
	var insp importer.InspectResult
	_ = json.Unmarshal(envInsp.Data, &insp)
	if len(insp.MissingRequired) != 0 {
		t.Fatalf("missing required = %v, suggestions = %+v", insp.MissingRequired, insp.Suggestions)
	}
	if insp.SuggestedValueMaps["job_position_type"]["Direktur"] != "DIRECTOR" ||
		insp.SuggestedValueMaps["job_position_type"]["Kepala Audit Internal"] != "CHIEF_AUDIT_EXECUTIVE" {
		t.Fatalf("suggested job_position_type = %+v", insp.SuggestedValueMaps["job_position_type"])
	}
	if insp.SuggestedValueMaps["default_access_role"]["Eksekutif"] != "EXECUTIVE" ||
		insp.SuggestedValueMaps["default_access_role"]["Auditor Internal"] != "AUDITOR" {
		t.Fatalf("suggested default_access_role = %+v", insp.SuggestedValueMaps["default_access_role"])
	}
}

func TestMasterImports_EndToEndDepartment(t *testing.T) {
	engine, db := newImportTestEngine(t)
	compID, buID, empID := uuid.New(), uuid.New(), uuid.New()
	if err := db.Exec(`INSERT INTO companies (id, company_code, company_name, company_type) VALUES (?, ?, ?, 'HOLDING')`,
		compID.String(), "HLD-001", "PT Holding").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO business_units (id, business_unit_code, business_unit_name, company_id) VALUES (?, ?, ?, ?)`,
		buID.String(), "BU-01", "Retail Banking", compID.String()).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO employees (id, employee_code, full_name, company_id) VALUES (?, ?, ?, ?)`,
		empID.String(), "EMP-0001", "Budi Santoso", compID.String()).Error; err != nil {
		t.Fatal(err)
	}

	adminTok := viewerTestToken(t, "ADMIN")

	// 1. Download template, fill 2 rows (active with BU+PIC, inactive without), preview & commit.
	wTpl, _ := doImportReq(t, engine, http.MethodGet, "/api/v1/master-imports/modules/master.department/template", adminTok, nil, "")
	if wTpl.Code != http.StatusOK || !bytes.HasPrefix(wTpl.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("department template = %d", wTpl.Code)
	}
	f, err := excelize.OpenReader(bytes.NewReader(wTpl.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	_ = f.SetCellValue(importer.SheetData, "A2", "DEPT-IT")
	_ = f.SetCellValue(importer.SheetData, "B2", "Information Technology")
	_ = f.SetCellValue(importer.SheetData, "C2", "HLD-001")
	_ = f.SetCellValue(importer.SheetData, "D2", 1)
	_ = f.SetCellValue(importer.SheetData, "E2", "BU-01")
	_ = f.SetCellValue(importer.SheetData, "F2", "EMP-0001")
	_ = f.SetCellValue(importer.SheetData, "G2", "IT Infrastructure")
	_ = f.SetCellValue(importer.SheetData, "H2", "Ya")

	_ = f.SetCellValue(importer.SheetData, "A3", "DEPT-OPS")
	_ = f.SetCellValue(importer.SheetData, "B3", "Operations")
	_ = f.SetCellValue(importer.SheetData, "C3", "PT Holding")
	_ = f.SetCellValue(importer.SheetData, "D3", 2)
	_ = f.SetCellValue(importer.SheetData, "H3", "Tidak")
	var filled bytes.Buffer
	if err := f.Write(&filled); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	wPrev, envPrev := uploadImportPreview(t, engine, "master.department", adminTok, "departments.xlsx", filled.Bytes())
	if wPrev.Code != http.StatusOK || !envPrev.Success {
		t.Fatalf("department preview = %d %s", wPrev.Code, wPrev.Body.String())
	}
	var prevData struct {
		JobID  string          `json:"job_id"`
		Report importer.Report `json:"report"`
	}
	_ = json.Unmarshal(envPrev.Data, &prevData)
	if prevData.Report.Create != 2 || prevData.Report.Invalid != 0 {
		t.Fatalf("department preview report = %+v", prevData.Report)
	}

	wCommit, envCommit := doImportReq(t, engine, http.MethodPost, "/api/v1/master-imports/jobs/"+prevData.JobID+"/commit", adminTok, []byte(`{}`), "application/json")
	if wCommit.Code != http.StatusOK || !envCommit.Success {
		t.Fatalf("department commit = %d %s", wCommit.Code, wCommit.Body.String())
	}
	var it, ops models.Department
	if err := db.First(&it, "department_code = ?", "DEPT-IT").Error; err != nil {
		t.Fatalf("DEPT-IT missing: %v", err)
	}
	if it.CompanyID != compID || it.BusinessUnitID == nil || *it.BusinessUnitID != buID ||
		it.PicID == nil || *it.PicID != empID || !it.IsActive {
		t.Fatalf("DEPT-IT mismatch: %+v", it)
	}
	if err := db.First(&ops, "department_code = ?", "DEPT-OPS").Error; err != nil {
		t.Fatalf("DEPT-OPS missing: %v", err)
	}
	if ops.IsActive {
		t.Fatalf("DEPT-OPS should be inactive: %+v", ops)
	}

	// 2. Inspect custom Indonesian format -> all required and optional columns map cleanly.
	customFile := buildCustomSheetForRouteTest(t, "Unit Kerja", [][]any{
		{"Kode Unit", "Nama Unit", "Kode Perusahaan", "Tingkat", "Unit Bisnis", "Kepala Departemen", "Status"},
		{"DEPT-HR", "Human Resources", "HLD-001", 2, "BU-01", "EMP-0001", "Ya"},
	})
	wInsp, envInsp := uploadImportForm(t, engine, "/api/v1/master-imports/modules/master.department/inspect", adminTok, "custom_depts.xlsx", customFile, nil)
	if wInsp.Code != http.StatusOK || !envInsp.Success {
		t.Fatalf("department inspect = %d %s", wInsp.Code, wInsp.Body.String())
	}
	var insp importer.InspectResult
	_ = json.Unmarshal(envInsp.Data, &insp)
	if len(insp.MissingRequired) != 0 {
		t.Fatalf("missing required = %v, suggestions = %+v", insp.MissingRequired, insp.Suggestions)
	}
	mapped := map[string]string{}
	for _, sg := range insp.Suggestions {
		if sg.SourceHeader != "" {
			mapped[sg.ColumnKey] = sg.SourceHeader
		}
	}
	for k, wantHdr := range map[string]string{
		"department_code": "Kode Unit",
		"department_name": "Nama Unit",
		"company":         "Kode Perusahaan",
		"level":           "Tingkat",
		"business_unit":   "Unit Bisnis",
		"pic":             "Kepala Departemen",
		"is_active":       "Status",
	} {
		if mapped[k] != wantHdr {
			t.Errorf("mapped[%s] = %q, want %q", k, mapped[k], wantHdr)
		}
	}
}

type routeFakeAccounts struct {
	authHeaders []string
	created     []authclient.CreateUserInput
}

func (f *routeFakeAccounts) FindUser(context.Context, string, string, string) (*authclient.User, error) {
	return nil, nil
}
func (f *routeFakeAccounts) CreateUser(_ context.Context, in authclient.CreateUserInput, authHeader string) (*authclient.CreatedUser, error) {
	f.authHeaders = append(f.authHeaders, authHeader)
	f.created = append(f.created, in)
	return &authclient.CreatedUser{
		ID:                uuid.NewString(),
		Username:          in.Username,
		TemporaryPassword: "OneTimeRoutePass!99",
		RequestedRoles:    in.Roles,
		AssignedRoles:     in.Roles,
	}, nil
}
func (f *routeFakeAccounts) LinkEmployee(context.Context, string, string, string) error    { return nil }
func (f *routeFakeAccounts) SetUserStatus(context.Context, string, bool, string) error     { return nil }
func (f *routeFakeAccounts) DeleteUser(context.Context, string, bool, string) error        { return nil }

func TestMasterImports_EndToEndEmployee(t *testing.T) {
	fakeAcc := &routeFakeAccounts{}
	engine, db := newImportTestEngineWithAccounts(t, fakeAcc)
	compID, deptID, jrID, locID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	_ = db.Exec(`INSERT INTO companies (id, company_code, company_name, company_type) VALUES (?, 'HLD-001', 'PT Holding', 'HOLDING')`, compID.String()).Error
	_ = db.Exec(`INSERT INTO departments (id, department_code, department_name, level, company_id) VALUES (?, 'DEPT-IA', 'Internal Audit', 1, ?)`, deptID.String(), compID.String()).Error
	_ = db.Exec(`INSERT INTO job_roles (id, job_role_code, job_role_name, job_position_type, default_access_role) VALUES (?, 'JR-AUD', 'Senior Auditor', 'MANAGER', 'AUDITOR')`, jrID.String()).Error
	_ = db.Exec(`INSERT INTO locations (id, name, office_code) VALUES (?, 'Surabaya Branch', 'SBY-01')`, locID.String()).Error

	adminTok := viewerTestToken(t, "ADMIN")

	// 1. Download template, fill 2 rows (row 2 provisions login, row 3 skips login & is inactive), preview & commit.
	wTpl, _ := doImportReq(t, engine, http.MethodGet, "/api/v1/master-imports/modules/master.employee/template", adminTok, nil, "")
	if wTpl.Code != http.StatusOK || !bytes.HasPrefix(wTpl.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("employee template = %d", wTpl.Code)
	}
	f, err := excelize.OpenReader(bytes.NewReader(wTpl.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	_ = f.SetCellValue(importer.SheetData, "A2", "EMP-0001")
	_ = f.SetCellValue(importer.SheetData, "B2", "Budi Santoso")
	_ = f.SetCellValue(importer.SheetData, "C2", "budi@aifl.co.id")
	_ = f.SetCellValue(importer.SheetData, "D2", "HLD-001")
	_ = f.SetCellValue(importer.SheetData, "E2", "DEPT-IA")
	_ = f.SetCellValue(importer.SheetData, "F2", "JR-AUD")
	_ = f.SetCellValue(importer.SheetData, "H2", "Surabaya Branch")
	_ = f.SetCellValue(importer.SheetData, "L2", "Jawa Timur")
	_ = f.SetCellValue(importer.SheetData, "M2", "Surabaya")
	_ = f.SetCellValue(importer.SheetData, "O2", "Ya")
	_ = f.SetCellValue(importer.SheetData, "P2", "Ya")

	_ = f.SetCellValue(importer.SheetData, "A3", "EMP-0002")
	_ = f.SetCellValue(importer.SheetData, "B3", "Siti Aminah")
	_ = f.SetCellValue(importer.SheetData, "C3", "siti@aifl.co.id")
	_ = f.SetCellValue(importer.SheetData, "D3", "HLD-001")
	_ = f.SetCellValue(importer.SheetData, "E3", "DEPT-IA")
	_ = f.SetCellValue(importer.SheetData, "F3", "JR-AUD")
	_ = f.SetCellValue(importer.SheetData, "I3", "EMP-0001")
	_ = f.SetCellValue(importer.SheetData, "O3", "Tidak")
	_ = f.SetCellValue(importer.SheetData, "P3", "Tidak")
	var filled bytes.Buffer
	if err := f.Write(&filled); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()

	wPrev, envPrev := uploadImportPreview(t, engine, "master.employee", adminTok, "employees.xlsx", filled.Bytes())
	if wPrev.Code != http.StatusOK || !envPrev.Success {
		t.Fatalf("employee preview = %d %s", wPrev.Code, wPrev.Body.String())
	}
	var prevData struct {
		JobID  string          `json:"job_id"`
		Report importer.Report `json:"report"`
	}
	_ = json.Unmarshal(envPrev.Data, &prevData)
	if prevData.Report.Create != 2 || prevData.Report.Invalid != 0 {
		t.Fatalf("employee preview report = %+v errors=%+v", prevData.Report, prevData.Report.Errors)
	}

	wCommit, envCommit := doImportReq(t, engine, http.MethodPost, "/api/v1/master-imports/jobs/"+prevData.JobID+"/commit", adminTok, []byte(`{}`), "application/json")
	if wCommit.Code != http.StatusOK || !envCommit.Success {
		t.Fatalf("employee commit = %d %s", wCommit.Code, wCommit.Body.String())
	}
	var commitPayload struct {
		Status string          `json:"status"`
		Report importer.Report `json:"report"`
		Extras struct {
			ProvisionedAccounts []struct {
				EmployeeCode      string `json:"employee_code"`
				Status            string `json:"status"`
				TemporaryPassword string `json:"temporary_password"`
			} `json:"provisioned_accounts"`
		} `json:"extras"`
	}
	_ = json.Unmarshal(envCommit.Data, &commitPayload)
	if commitPayload.Status != "completed" || commitPayload.Report.Create != 2 || len(commitPayload.Extras.ProvisionedAccounts) != 1 ||
		commitPayload.Extras.ProvisionedAccounts[0].TemporaryPassword != "OneTimeRoutePass!99" {
		t.Fatalf("employee commit payload = %s", wCommit.Body.String())
	}
	if len(fakeAcc.authHeaders) == 0 || !strings.HasPrefix(fakeAcc.authHeaders[0], "Bearer ") {
		t.Fatalf("expected Authorization header forwarded to auth-service, got %v", fakeAcc.authHeaders)
	}

	// Temporary password MUST NOT be persisted in GET /jobs/:id.
	wJob, _ := doImportReq(t, engine, http.MethodGet, "/api/v1/master-imports/jobs/"+prevData.JobID, adminTok, nil, "")
	if wJob.Code != http.StatusOK || strings.Contains(wJob.Body.String(), "OneTimeRoutePass!99") {
		t.Fatalf("job history leaked temporary password or failed: %d %s", wJob.Code, wJob.Body.String())
	}

	// 2. Inspect custom Indonesian headers -> 0 missing required columns.
	customFile := buildCustomSheetForRouteTest(t, "Karyawan", [][]any{
		{"NIP", "Nama Karyawan", "Surel", "Kode Perusahaan", "Unit Kerja", "Kode Jabatan", "Atasan", "Buat Akun"},
		{"EMP-100", "Dian Pratama", "dian@aifl.co.id", "HLD-001", "DEPT-IA", "JR-AUD", "EMP-0001", "Ya"},
	})
	wInsp, envInsp := uploadImportForm(t, engine, "/api/v1/master-imports/modules/master.employee/inspect", adminTok, "custom_emp.xlsx", customFile, nil)
	if wInsp.Code != http.StatusOK || !envInsp.Success {
		t.Fatalf("employee inspect = %d %s", wInsp.Code, wInsp.Body.String())
	}
	var insp importer.InspectResult
	_ = json.Unmarshal(envInsp.Data, &insp)
	if len(insp.MissingRequired) != 0 {
		t.Fatalf("missing required = %v, suggestions = %+v", insp.MissingRequired, insp.Suggestions)
	}
}
