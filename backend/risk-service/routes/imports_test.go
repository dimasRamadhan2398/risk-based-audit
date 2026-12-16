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

	"risk-service/controllers"
	"risk-service/middleware"
	"risk-service/models"
	"risk-service/pkg/avscan"
	"risk-service/pkg/importer"
	"risk-service/pkg/kafka"
	"risk-service/pkg/masterclient"
	"risk-service/pkg/sqlitetest"
	"risk-service/repositories"
	"risk-service/services"
	riskimports "risk-service/services/imports"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

type authAwareLocations struct {
	locs     []masterclient.Location
	lastAuth string
}

func (a *authAwareLocations) ListLocations(ctx context.Context) ([]masterclient.Location, error) {
	// Extract the header via a dummy request through risk-service's HTTP transport check
	// isn't needed; verify masterclient.WithAuthorization carries into risk-service Client
	// or simply test via an httptest master-service server.
	_ = ctx
	return a.locs, nil
}

func newImportRouteTestEngine(t *testing.T, locSrvURL string) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := sqlitetest.Open(t,
		&models.RiskLevel{},
		&models.RiskProfile{},
		&models.RiskRegister{},
		&models.RiskAssessment{},
		&models.RiskAppetite{},
		&models.RiskControlMatrix{},
		&models.CosoComponent{},
		&models.CosoPrinciple{},
		&models.RcmCosoPrinciple{},
		&models.StandardAuditUniverse{},
		&models.CorporateAuditUniverse{},
		&models.AuditUniverseYear{},
		&models.StandardRiskFactor{},
		&models.CorporateRiskFactor{},
		&models.AuditUniverseRiskScore{},
		&models.RiskMitigation{},
		&models.KafkaOutboxEvent{},
		&importer.Job{},
		&importer.MappingProfile{},
	)
	stdFinID := uuid.New()
	_ = db.Create(&models.StandardAuditUniverse{ID: stdFinID, Name: "Finance", Category: "Finance"}).Error
	_ = db.Create(&models.StandardAuditUniverse{ID: uuid.New(), Name: "Accounts Payable", ParentID: &stdFinID, Category: "Finance"}).Error
	_ = db.Create(&models.StandardRiskFactor{ID: uuid.New(), Name: "Financial Materiality"}).Error
	_ = db.Create(&models.StandardRiskFactor{ID: uuid.New(), Name: "Regulatory Impact"}).Error
	for _, comp := range models.Coso2013Catalogue {
		_ = db.Create(&models.CosoComponent{
			ID:        uuid.New(),
			Framework: models.CosoFramework2013,
			Code:      comp.Code,
			SortOrder: comp.SortOrder,
			NameEn:    comp.NameEn,
		}).Error
		for _, p := range comp.Principles {
			_ = db.Create(&models.CosoPrinciple{
				ID:            uuid.New(),
				Framework:     models.CosoFramework2013,
				Code:          p.Code,
				Number:        p.Number,
				ComponentCode: comp.Code,
				NameEn:        p.NameEn,
				IsActive:      true,
			}).Error
		}
	}
	locClient := masterclient.NewClient(locSrvURL, 2*time.Second, time.Nanosecond)
	deptClient := masterclient.NewDepartmentClient(locSrvURL, 2*time.Second, time.Nanosecond)
	empClient := masterclient.NewEmployeeClient(locSrvURL, 2*time.Second, time.Nanosecond)
	riskSvc := services.NewRiskService(repositories.NewRiskRepository(db), locClient)
	mitSvc := services.NewMitigationService(repositories.NewMitigationRepository(db))
	auth, err := middleware.NewAuthMiddleware(viewerTestSecret)
	if err != nil {
		t.Fatal(err)
	}
	engine := gin.New()
	NewRiskRoute(
		controllers.NewRiskController(riskSvc),
		&controllers.MitigationController{},
		&controllers.RiskFactorController{},
		&controllers.AuditUniverseController{},
		&controllers.RCMController{},
		&engine.RouterGroup,
		auth,
	).WithImports(riskimports.Deps{
		DB:                db,
		RiskService:       riskSvc,
		MitigationService: mitSvc,
		Departments:       deptClient,
		Locations:         locClient,
		Employees:         empClient,
		UniverseEvents:    kafka.NewPublisher(db, "risk-service-test"),
	}).Run()
	return engine, db
}

func fakeMasterLocationsServer(t *testing.T, seenAuth *string) *httptest.Server {
	t.Helper()
	locID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	deptID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seenAuth != nil {
			*seenAuth = r.Header.Get("Authorization")
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/api/v1/departments") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"departments": []masterclient.Department{
						{ID: deptID, Code: "DEPT-FIN", Name: "Finance", IsActive: true},
					},
					"pagination": map[string]any{
						"total":       1,
						"total_pages": 1,
					},
				},
			})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/employees") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"employees": []masterclient.Employee{
						{ID: uuid.MustParse("33333333-3333-3333-3333-333333333333"), Code: "EMP-001", FullName: "Budi Hartanto", Email: "budi@example.com", IsActive: true},
						{ID: uuid.MustParse("44444444-4444-4444-4444-444444444444"), Code: "EMP-002", FullName: "Carolina Wijaya", Email: "carolina@example.com", IsActive: true},
					},
					"pagination": map[string]any{
						"total":       2,
						"total_pages": 1,
					},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": []masterclient.Location{
				{ID: locID, Name: "Head Office", IsActive: true},
			},
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func buildTestCRPExcel(t *testing.T, rows [][]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	_ = f.SetSheetName("Sheet1", importer.SheetData)
	for rIdx, row := range rows {
		for cIdx, val := range row {
			if val == nil {
				continue
			}
			cell, _ := excelize.CoordinatesToCellName(cIdx+1, rIdx+1)
			_ = f.SetCellValue(importer.SheetData, cell, val)
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatalf("write xlsx: %v", err)
	}
	return buf.Bytes()
}

func uploadImportReq(t *testing.T, engine *gin.Engine, path, token, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", filename)
	_, _ = fw.Write(content)
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	return w
}

func TestRiskImports_RBACMatrix(t *testing.T) {
	restore := avscan.SetDefault(&avscan.Guard{Mode: avscan.ModeOff})
	defer restore()

	srv := fakeMasterLocationsServer(t, nil)
	engine, _ := newImportRouteTestEngine(t, srv.URL)

	// Unauthenticated -> 401.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/risk-imports/modules", nil)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /modules = %d, want 401", w.Code)
	}

	// Allowed roles: ADMIN, AUDITOR, ADMIN+VIEWER, AUDITOR+VIEWER.
	for _, roles := range [][]string{{"ADMIN"}, {"AUDITOR"}, {"ADMIN", "VIEWER"}, {"AUDITOR", "VIEWER"}} {
		tok := viewerTestToken(t, roles...)
		if c := doViewerReq(engine, http.MethodGet, "/api/v1/risk-imports/modules", tok); c != http.StatusOK {
			t.Errorf("%v GET /modules = %d, want 200", roles, c)
		}
		if c := doViewerReq(engine, http.MethodGet, "/api/v1/risk-imports/jobs", tok); c != http.StatusOK {
			t.Errorf("%v GET /jobs = %d, want 200", roles, c)
		}
	}

	// Refused roles: VIEWER, AUDITEE, DEPARTMENT_HEAD, EXECUTIVE.
	for _, roles := range [][]string{{"VIEWER"}, {"AUDITEE"}, {"DEPARTMENT_HEAD"}, {"EXECUTIVE"}} {
		tok := viewerTestToken(t, roles...)
		if c := doViewerReq(engine, http.MethodGet, "/api/v1/risk-imports/modules", tok); c != http.StatusForbidden {
			t.Errorf("%v GET /modules = %d, want 403", roles, c)
		}
		if c := doViewerReq(engine, http.MethodPost, "/api/v1/risk-imports/modules/risk.corporate_risk_profile/preview", tok); c != http.StatusForbidden {
			t.Errorf("%v POST /preview = %d, want 403", roles, c)
		}
	}
}

func TestRiskImports_FullHTTPLifecycleAndAuthForwarding(t *testing.T) {
	restore := avscan.SetDefault(&avscan.Guard{Mode: avscan.ModeOff})
	defer restore()

	var seenAuth string
	srv := fakeMasterLocationsServer(t, &seenAuth)
	engine, db := newImportRouteTestEngine(t, srv.URL)
	tok := viewerTestToken(t, "AUDITOR")

	// 1. Template download forwards Authorization to Master Location service!
	wTpl := httptest.NewRecorder()
	reqTpl := httptest.NewRequest(http.MethodGet, "/api/v1/risk-imports/modules/risk.corporate_risk_profile/template", nil)
	reqTpl.Header.Set("Authorization", "Bearer "+tok)
	engine.ServeHTTP(wTpl, reqTpl)
	if wTpl.Code != http.StatusOK || !bytes.HasPrefix(wTpl.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("template status=%d len=%d", wTpl.Code, wTpl.Body.Len())
	}
	if seenAuth != "Bearer "+tok {
		t.Fatalf("Master Location call did not receive forwarded Authorization header, got %q", seenAuth)
	}

	// 2. Inspect + Preview + Commit + Jobs + Error Report.
	goodFile := buildTestCRPExcel(t, [][]any{
		{"Nama Risiko", "Kategori Risiko", "Cabang / Lokasi", "Tahun Fiskal", "Dampak Q1", "Kemungkinan Q1", "Deskripsi"},
		{"Gangguan Jaringan Cabang", "Technology", "Head Office", 2026, 4, 3, "Downtime router"},
	})
	wInsp := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.corporate_risk_profile/inspect", tok, "crp.xlsx", goodFile)
	if wInsp.Code != http.StatusOK {
		t.Fatalf("inspect = %d %s", wInsp.Code, wInsp.Body.String())
	}

	wPrev := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.corporate_risk_profile/preview", tok, "crp.xlsx", goodFile)
	if wPrev.Code != http.StatusOK {
		t.Fatalf("preview = %d %s", wPrev.Code, wPrev.Body.String())
	}
	var prevEnv struct {
		Data struct {
			JobID  string          `json:"job_id"`
			Report importer.Report `json:"report"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wPrev.Body.Bytes(), &prevEnv)
	if prevEnv.Data.JobID == "" || prevEnv.Data.Report.Create != 1 {
		t.Fatalf("unexpected preview envelope: %s", wPrev.Body.String())
	}

	reqCommit := httptest.NewRequest(http.MethodPost, "/api/v1/risk-imports/jobs/"+prevEnv.Data.JobID+"/commit", strings.NewReader(`{"skip_invalid":false}`))
	reqCommit.Header.Set("Authorization", "Bearer "+tok)
	reqCommit.Header.Set("Content-Type", "application/json")
	wCommit := httptest.NewRecorder()
	engine.ServeHTTP(wCommit, reqCommit)
	if wCommit.Code != http.StatusOK {
		t.Fatalf("commit = %d %s", wCommit.Code, wCommit.Body.String())
	}
	var count int64
	db.Model(&models.RiskRegister{}).Count(&count)
	if count != 1 {
		t.Fatalf("RiskRegister count = %d, want 1", count)
	}

	// Invalid row generates downloadable errors.xlsx.
	badFile := buildTestCRPExcel(t, [][]any{
		{"Nama Risiko", "Kategori Risiko", "Cabang / Lokasi", "Tahun Fiskal", "Dampak Q1", "Kemungkinan Q1"},
		{"Bad Risk", "Financial", "Cabang Hilang", 2026, 3, 3},
	})
	wBad := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.corporate_risk_profile/preview", tok, "bad.xlsx", badFile)
	if wBad.Code != http.StatusOK {
		t.Fatalf("bad preview = %d %s", wBad.Code, wBad.Body.String())
	}
	_ = json.Unmarshal(wBad.Body.Bytes(), &prevEnv)
	reqErrXlsx := httptest.NewRequest(http.MethodGet, "/api/v1/risk-imports/jobs/"+prevEnv.Data.JobID+"/errors.xlsx", nil)
	reqErrXlsx.Header.Set("Authorization", "Bearer "+tok)
	wErrXlsx := httptest.NewRecorder()
	engine.ServeHTTP(wErrXlsx, reqErrXlsx)
	if wErrXlsx.Code != http.StatusOK || !bytes.HasPrefix(wErrXlsx.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("errors.xlsx = %d len=%d", wErrXlsx.Code, wErrXlsx.Body.Len())
	}
}

func startFakeClamAVServer(t *testing.T, reply string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		_, _ = r.ReadString(0)
		for {
			var n uint32
			if err := binary.Read(r, binary.BigEndian, &n); err != nil || n == 0 {
				break
			}
			buf := make([]byte, n)
			if _, err := io.ReadFull(r, buf); err != nil {
				return
			}
		}
		_, _ = conn.Write([]byte(reply))
	}()
	return ln.Addr().String()
}

func TestRiskImports_MalwareScanResponses(t *testing.T) {
	srv := fakeMasterLocationsServer(t, nil)
	engine, _ := newImportRouteTestEngine(t, srv.URL)
	tok := viewerTestToken(t, "ADMIN")
	fileBytes := buildTestCRPExcel(t, [][]any{
		{"Nama Risiko", "Kategori Risiko", "Tahun Fiskal", "Dampak Q1", "Kemungkinan Q1"},
		{"Scan Test", "Financial", 2026, 2, 2},
	})

	// 1. Infected file -> 422 FILE_REJECTED.
	addr := startFakeClamAVServer(t, "stream: Eicar-Signature FOUND\x00")
	restore := avscan.SetDefault(&avscan.Guard{
		Scanner: &avscan.Clamd{Address: addr, Timeout: 5 * time.Second},
		Mode:    avscan.ModeRequired,
		Logf:    func(string, ...any) {},
	})
	defer restore()

	wInf := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.corporate_risk_profile/preview", tok, "eicar.xlsx", fileBytes)
	if wInf.Code != http.StatusUnprocessableEntity || !strings.Contains(wInf.Body.String(), "FILE_REJECTED") {
		t.Fatalf("infected upload = %d %s, want 422 FILE_REJECTED", wInf.Code, wInf.Body.String())
	}

	// 2. Scanner unavailable -> 503 SCANNER_UNAVAILABLE.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := ln.Addr().String()
	_ = ln.Close()
	avscan.SetDefault(&avscan.Guard{
		Scanner: &avscan.Clamd{Address: deadAddr, Timeout: time.Second},
		Mode:    avscan.ModeRequired,
		Logf:    func(string, ...any) {},
	})
	wDown := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.corporate_risk_profile/preview", tok, "clean.xlsx", fileBytes)
	if wDown.Code != http.StatusServiceUnavailable || !strings.Contains(wDown.Body.String(), "SCANNER_UNAVAILABLE") {
		t.Fatalf("scanner down upload = %d %s, want 503 SCANNER_UNAVAILABLE", wDown.Code, wDown.Body.String())
	}
}

func TestRiskImports_RiskAppetiteHTTPLifecycle(t *testing.T) {
	restore := avscan.SetDefault(&avscan.Guard{Mode: avscan.ModeOff})
	defer restore()

	srv := fakeMasterLocationsServer(t, nil)
	engine, db := newImportRouteTestEngine(t, srv.URL)
	adminTok := viewerTestToken(t, "ADMIN")
	viewerTok := viewerTestToken(t, "VIEWER")
	auditorTok := viewerTestToken(t, "AUDITOR")

	// 1. GET /modules returns both Corporate Risk Profile and Risk Appetite Statement.
	reqMod := httptest.NewRequest(http.MethodGet, "/api/v1/risk-imports/modules", nil)
	reqMod.Header.Set("Authorization", "Bearer "+adminTok)
	wMod := httptest.NewRecorder()
	engine.ServeHTTP(wMod, reqMod)
	if wMod.Code != http.StatusOK {
		t.Fatalf("GET /modules = %d %s", wMod.Code, wMod.Body.String())
	}
	if !strings.Contains(wMod.Body.String(), "risk.corporate_risk_profile") || !strings.Contains(wMod.Body.String(), "risk.risk_appetite") {
		t.Fatalf("GET /modules missing expected risk modules: %s", wMod.Body.String())
	}

	// 2. GET template as ADMIN returns valid xlsx.
	reqTpl := httptest.NewRequest(http.MethodGet, "/api/v1/risk-imports/modules/risk.risk_appetite/template", nil)
	reqTpl.Header.Set("Authorization", "Bearer "+adminTok)
	wTpl := httptest.NewRecorder()
	engine.ServeHTTP(wTpl, reqTpl)
	if wTpl.Code != http.StatusOK || !bytes.HasPrefix(wTpl.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("template status=%d len=%d", wTpl.Code, wTpl.Body.Len())
	}

	// 3. VIEWER preview is forbidden.
	raFile := buildTestCRPExcel(t, [][]any{
		{"Pernyataan Selera Risiko", "Batas Ambang (Threshold)", "Status"},
		{"Risiko rendah dapat diterima tanpa mitigasi", 10.00, "APPROVED"},
		{"Risiko tinggi harus dimitigasi segera", 15.50, "DRAFT"},
	})
	wViewer := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.risk_appetite/preview", viewerTok, "ra.xlsx", raFile)
	if wViewer.Code != http.StatusForbidden {
		t.Fatalf("VIEWER preview = %d, want 403", wViewer.Code)
	}

	// 4. AUDITOR inspect -> preview -> commit.
	wInsp := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.risk_appetite/inspect", auditorTok, "ra.xlsx", raFile)
	if wInsp.Code != http.StatusOK {
		t.Fatalf("AUDITOR inspect = %d %s", wInsp.Code, wInsp.Body.String())
	}
	wPrev := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.risk_appetite/preview", auditorTok, "ra.xlsx", raFile)
	if wPrev.Code != http.StatusOK {
		t.Fatalf("AUDITOR preview = %d %s", wPrev.Code, wPrev.Body.String())
	}
	var prevEnv struct {
		Data struct {
			JobID  string          `json:"job_id"`
			Report importer.Report `json:"report"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wPrev.Body.Bytes(), &prevEnv)
	if prevEnv.Data.JobID == "" || prevEnv.Data.Report.Create != 2 {
		t.Fatalf("unexpected preview envelope: %s", wPrev.Body.String())
	}

	reqCommit := httptest.NewRequest(http.MethodPost, "/api/v1/risk-imports/jobs/"+prevEnv.Data.JobID+"/commit", strings.NewReader(`{"skip_invalid":false}`))
	reqCommit.Header.Set("Authorization", "Bearer "+auditorTok)
	reqCommit.Header.Set("Content-Type", "application/json")
	wCommit := httptest.NewRecorder()
	engine.ServeHTTP(wCommit, reqCommit)
	if wCommit.Code != http.StatusOK {
		t.Fatalf("AUDITOR commit = %d %s", wCommit.Code, wCommit.Body.String())
	}

	var count int64
	db.Model(&models.RiskAppetite{}).Count(&count)
	if count != 2 {
		t.Fatalf("RiskAppetite count = %d, want 2", count)
	}
}

func TestRiskImports_RCMHTTPLifecycle(t *testing.T) {
	restore := avscan.SetDefault(&avscan.Guard{Mode: avscan.ModeOff})
	defer restore()

	var seenAuth string
	srv := fakeMasterLocationsServer(t, &seenAuth)
	engine, db := newImportRouteTestEngine(t, srv.URL)
	adminTok := viewerTestToken(t, "ADMIN")
	viewerTok := viewerTestToken(t, "VIEWER")
	auditorTok := viewerTestToken(t, "AUDITOR")

	// 1. GET /modules includes risk.rcm.
	reqMod := httptest.NewRequest(http.MethodGet, "/api/v1/risk-imports/modules", nil)
	reqMod.Header.Set("Authorization", "Bearer "+adminTok)
	wMod := httptest.NewRecorder()
	engine.ServeHTTP(wMod, reqMod)
	if wMod.Code != http.StatusOK || !strings.Contains(wMod.Body.String(), "risk.rcm") {
		t.Fatalf("GET /modules = %d %s", wMod.Code, wMod.Body.String())
	}

	// 2. GET /modules/risk.rcm/template forwards Authorization & returns xlsx.
	seenAuth = ""
	reqTpl := httptest.NewRequest(http.MethodGet, "/api/v1/risk-imports/modules/risk.rcm/template", nil)
	reqTpl.Header.Set("Authorization", "Bearer "+adminTok)
	wTpl := httptest.NewRecorder()
	engine.ServeHTTP(wTpl, reqTpl)
	if wTpl.Code != http.StatusOK || !bytes.HasPrefix(wTpl.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("template = %d len=%d", wTpl.Code, wTpl.Body.Len())
	}
	if seenAuth != "Bearer "+adminTok {
		t.Fatalf("Authorization not forwarded to master-service, got %q", seenAuth)
	}

	// 3. VIEWER preview forbidden.
	rcmFile := buildTestCRPExcel(t, [][]any{
		{
			"Kode Risiko", "Peristiwa Risiko", "Kode Kontrol", "Deskripsi Kontrol",
			"Tipe Kontrol", "Pemilik Kontrol", "Departemen", "Cabang / Lokasi",
			"Tahun Fiskal", "Komponen COSO", "Prinsip COSO",
			"Rating Design Effectiveness", "Rating Operating Effectiveness",
			"Rating Coverage & Completeness", "Rating Timeliness", "Rating Automation & Monitoring",
		},
		{
			"FIN-001", "Selisih rekonsiliasi bank", "CTL-FIN-01", "Rekonsiliasi harian",
			"Detective", "Finance Manager", "Finance", "Head Office",
			2026, "CA", "P10, P12",
			4, 4, 4, 5, 3,
		},
	})
	wViewer := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.rcm/preview", viewerTok, "rcm.xlsx", rcmFile)
	if wViewer.Code != http.StatusForbidden {
		t.Fatalf("VIEWER preview = %d, want 403", wViewer.Code)
	}

	// 4. AUDITOR inspect -> preview -> commit creates RCM row + COSO principle tags.
	wInsp := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.rcm/inspect", auditorTok, "rcm.xlsx", rcmFile)
	if wInsp.Code != http.StatusOK {
		t.Fatalf("AUDITOR inspect = %d %s", wInsp.Code, wInsp.Body.String())
	}
	wPrev := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.rcm/preview", auditorTok, "rcm.xlsx", rcmFile)
	if wPrev.Code != http.StatusOK {
		t.Fatalf("AUDITOR preview = %d %s", wPrev.Code, wPrev.Body.String())
	}
	var prevEnv struct {
		Data struct {
			JobID  string          `json:"job_id"`
			Report importer.Report `json:"report"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wPrev.Body.Bytes(), &prevEnv)
	if prevEnv.Data.JobID == "" || prevEnv.Data.Report.Create != 1 {
		t.Fatalf("unexpected preview envelope: %s", wPrev.Body.String())
	}

	reqCommit := httptest.NewRequest(http.MethodPost, "/api/v1/risk-imports/jobs/"+prevEnv.Data.JobID+"/commit", strings.NewReader(`{"skip_invalid":false}`))
	reqCommit.Header.Set("Authorization", "Bearer "+auditorTok)
	reqCommit.Header.Set("Content-Type", "application/json")
	wCommit := httptest.NewRecorder()
	engine.ServeHTTP(wCommit, reqCommit)
	if wCommit.Code != http.StatusOK {
		t.Fatalf("AUDITOR commit = %d %s", wCommit.Code, wCommit.Body.String())
	}

	var rcmCount, tagCount int64
	db.Model(&models.RiskControlMatrix{}).Count(&rcmCount)
	db.Model(&models.RcmCosoPrinciple{}).Count(&tagCount)
	if rcmCount != 1 || tagCount != 2 {
		t.Fatalf("counts: rcm=%d cosoTags=%d, want 1 and 2", rcmCount, tagCount)
	}
}

func TestRiskImports_AuditUniverseHTTPLifecycle(t *testing.T) {
	restore := avscan.SetDefault(&avscan.Guard{Mode: avscan.ModeOff})
	defer restore()

	var seenAuth string
	srv := fakeMasterLocationsServer(t, &seenAuth)
	engine, db := newImportRouteTestEngine(t, srv.URL)
	adminTok := viewerTestToken(t, "ADMIN")
	viewerTok := viewerTestToken(t, "VIEWER")
	auditorTok := viewerTestToken(t, "AUDITOR")

	// 1. GET /modules includes risk.audit_universe.
	reqMod := httptest.NewRequest(http.MethodGet, "/api/v1/risk-imports/modules", nil)
	reqMod.Header.Set("Authorization", "Bearer "+adminTok)
	wMod := httptest.NewRecorder()
	engine.ServeHTTP(wMod, reqMod)
	if wMod.Code != http.StatusOK || !strings.Contains(wMod.Body.String(), "risk.audit_universe") {
		t.Fatalf("GET /modules = %d %s", wMod.Code, wMod.Body.String())
	}

	// 2. GET template forwards Authorization & returns xlsx.
	seenAuth = ""
	reqTpl := httptest.NewRequest(http.MethodGet, "/api/v1/risk-imports/modules/risk.audit_universe/template", nil)
	reqTpl.Header.Set("Authorization", "Bearer "+adminTok)
	wTpl := httptest.NewRecorder()
	engine.ServeHTTP(wTpl, reqTpl)
	if wTpl.Code != http.StatusOK || !bytes.HasPrefix(wTpl.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("template = %d len=%d", wTpl.Code, wTpl.Body.Len())
	}
	if seenAuth != "Bearer "+adminTok {
		t.Fatalf("Authorization not forwarded to master-service, got %q", seenAuth)
	}

	// 3. VIEWER preview forbidden.
	auFile := buildTestCRPExcel(t, [][]any{
		{"Nama Entitas Audit", "Entitas Induk", "Referensi Standard Universe", "Departemen"},
		{"Finance", nil, "Finance", "Finance"},
		{"Accounts Payable", "Finance", "Accounts Payable", "Finance"},
	})
	wViewer := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.audit_universe/preview", viewerTok, "au.xlsx", auFile)
	if wViewer.Code != http.StatusForbidden {
		t.Fatalf("VIEWER preview = %d, want 403", wViewer.Code)
	}

	// 4. AUDITOR inspect -> preview -> commit creates 2 corporate nodes + 2 outbox events.
	wInsp := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.audit_universe/inspect", auditorTok, "au.xlsx", auFile)
	if wInsp.Code != http.StatusOK {
		t.Fatalf("AUDITOR inspect = %d %s", wInsp.Code, wInsp.Body.String())
	}
	wPrev := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.audit_universe/preview", auditorTok, "au.xlsx", auFile)
	if wPrev.Code != http.StatusOK {
		t.Fatalf("AUDITOR preview = %d %s", wPrev.Code, wPrev.Body.String())
	}
	var prevEnv struct {
		Data struct {
			JobID  string          `json:"job_id"`
			Report importer.Report `json:"report"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wPrev.Body.Bytes(), &prevEnv)
	if prevEnv.Data.JobID == "" || prevEnv.Data.Report.Create != 2 {
		t.Fatalf("unexpected preview envelope: %s", wPrev.Body.String())
	}

	reqCommit := httptest.NewRequest(http.MethodPost, "/api/v1/risk-imports/jobs/"+prevEnv.Data.JobID+"/commit", strings.NewReader(`{"skip_invalid":false}`))
	reqCommit.Header.Set("Authorization", "Bearer "+auditorTok)
	reqCommit.Header.Set("Content-Type", "application/json")
	wCommit := httptest.NewRecorder()
	engine.ServeHTTP(wCommit, reqCommit)
	if wCommit.Code != http.StatusOK {
		t.Fatalf("AUDITOR commit = %d %s", wCommit.Code, wCommit.Body.String())
	}

	var nodeCount, eventCount int64
	db.Model(&models.CorporateAuditUniverse{}).Count(&nodeCount)
	db.Model(&models.KafkaOutboxEvent{}).Where("event_type = ?", kafka.EventEntityCreated).Count(&eventCount)
	if nodeCount != 2 || eventCount != 2 {
		t.Fatalf("counts: nodes=%d events=%d, want 2 and 2", nodeCount, eventCount)
	}
}

func TestRiskImports_RiskFactorHTTPLifecycle(t *testing.T) {
	restore := avscan.SetDefault(&avscan.Guard{Mode: avscan.ModeOff})
	defer restore()

	srv := fakeMasterLocationsServer(t, nil)
	engine, db := newImportRouteTestEngine(t, srv.URL)
	adminTok := viewerTestToken(t, "ADMIN")
	viewerTok := viewerTestToken(t, "VIEWER")
	auditorTok := viewerTestToken(t, "AUDITOR")

	// 1. GET /modules includes risk.risk_factor.
	reqMod := httptest.NewRequest(http.MethodGet, "/api/v1/risk-imports/modules", nil)
	reqMod.Header.Set("Authorization", "Bearer "+adminTok)
	wMod := httptest.NewRecorder()
	engine.ServeHTTP(wMod, reqMod)
	if wMod.Code != http.StatusOK || !strings.Contains(wMod.Body.String(), "risk.risk_factor") || !strings.Contains(wMod.Body.String(), "Standard Risk Factors") {
		t.Fatalf("GET /modules = %d %s", wMod.Code, wMod.Body.String())
	}

	// 2. GET template returns valid xlsx.
	reqTpl := httptest.NewRequest(http.MethodGet, "/api/v1/risk-imports/modules/risk.risk_factor/template", nil)
	reqTpl.Header.Set("Authorization", "Bearer "+adminTok)
	wTpl := httptest.NewRecorder()
	engine.ServeHTTP(wTpl, reqTpl)
	if wTpl.Code != http.StatusOK || !bytes.HasPrefix(wTpl.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("template = %d len=%d", wTpl.Code, wTpl.Body.Len())
	}

	// 3. VIEWER preview forbidden.
	rfFile := buildTestCRPExcel(t, [][]any{
		{"Nama Faktor Risiko", "Deskripsi", "Panduan Skor 5 (High)", "Panduan Skor 4 (Medium to High)", "Panduan Skor 3 (Medium)", "Panduan Skor 2 (Low to Medium)", "Panduan Skor 1 (Low)"},
		{"Cyber Resilience", "Kesiapan terhadap insiden siber", "Kritis 5", "Tinggi 4", "Sedang 3", "Rendah 2", "Minimal 1"},
		{"Financial Materiality", "Materialitas dampak keuangan korporasi", "Dampak > 5%", "Dampak 3-5%", "Dampak 1-3%", "Dampak 0.5-1%", "Dampak < 0.5%"},
	})
	wViewer := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.risk_factor/preview", viewerTok, "rf.xlsx", rfFile)
	if wViewer.Code != http.StatusForbidden {
		t.Fatalf("VIEWER preview = %d, want 403", wViewer.Code)
	}

	// 4. AUDITOR inspect -> preview -> commit creates 1 and updates 1 StandardRiskFactor.
	wInsp := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.risk_factor/inspect", auditorTok, "rf.xlsx", rfFile)
	if wInsp.Code != http.StatusOK {
		t.Fatalf("AUDITOR inspect = %d %s", wInsp.Code, wInsp.Body.String())
	}
	wPrev := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.risk_factor/preview", auditorTok, "rf.xlsx", rfFile)
	if wPrev.Code != http.StatusOK {
		t.Fatalf("AUDITOR preview = %d %s", wPrev.Code, wPrev.Body.String())
	}
	var prevEnv struct {
		Data struct {
			JobID  string          `json:"job_id"`
			Report importer.Report `json:"report"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wPrev.Body.Bytes(), &prevEnv)
	if prevEnv.Data.JobID == "" || prevEnv.Data.Report.Create != 1 || prevEnv.Data.Report.Update != 1 {
		t.Fatalf("unexpected preview envelope: %s", wPrev.Body.String())
	}

	reqCommit := httptest.NewRequest(http.MethodPost, "/api/v1/risk-imports/jobs/"+prevEnv.Data.JobID+"/commit", strings.NewReader(`{"skip_invalid":false}`))
	reqCommit.Header.Set("Authorization", "Bearer "+auditorTok)
	reqCommit.Header.Set("Content-Type", "application/json")
	wCommit := httptest.NewRecorder()
	engine.ServeHTTP(wCommit, reqCommit)
	if wCommit.Code != http.StatusOK {
		t.Fatalf("AUDITOR commit = %d %s", wCommit.Code, wCommit.Body.String())
	}

	var factors []models.StandardRiskFactor
	db.Order("name ASC").Find(&factors)
	if len(factors) != 3 {
		t.Fatalf("StandardRiskFactor count = %d, want 3 (2 seeded + 1 new)", len(factors))
	}
	byName := make(map[string]models.StandardRiskFactor, len(factors))
	for _, f := range factors {
		byName[f.Name] = f
	}
	for name, wantDesc := range map[string]string{
		"Cyber Resilience":      "Kesiapan terhadap insiden siber",
		"Financial Materiality": "Materialitas dampak keuangan korporasi",
	} {
		sf, ok := byName[name]
		if !ok {
			t.Fatalf("missing StandardRiskFactor %q", name)
		}
		if sf.Description != wantDesc {
			t.Errorf("%q Description = %q, want %q", name, sf.Description, wantDesc)
		}
		var gl []struct {
			Score int    `json:"score"`
			Desc  string `json:"desc"`
		}
		if err := json.Unmarshal([]byte(sf.ScoreGuidelines), &gl); err != nil {
			t.Fatalf("%q ScoreGuidelines JSON error: %v (%s)", name, err, sf.ScoreGuidelines)
		}
		if len(gl) != 5 || gl[0].Score != 5 || gl[4].Score != 1 {
			t.Fatalf("%q ScoreGuidelines = %+v, want 5 items ordered 5..1", name, gl)
		}
	}
	var corpCount int64
	db.Model(&models.CorporateRiskFactor{}).Count(&corpCount)
	if corpCount != 0 {
		t.Fatalf("CorporateRiskFactor count = %d, want 0", corpCount)
	}
}

func TestRiskImports_RiskMitigationHTTPLifecycle(t *testing.T) {
	restore := avscan.SetDefault(&avscan.Guard{Mode: avscan.ModeOff})
	defer restore()

	var seenAuth string
	srv := fakeMasterLocationsServer(t, &seenAuth)
	engine, db := newImportRouteTestEngine(t, srv.URL)
	adminTok := viewerTestToken(t, "ADMIN")
	viewerTok := viewerTestToken(t, "VIEWER")
	auditorTok := viewerTestToken(t, "AUDITOR")

	// Seed a RiskRegister entry at Head Office.
	locID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	prof := models.RiskProfile{
		ID:           uuid.New(),
		DepartmentID: uuid.MustParse("22222222-2222-2222-2222-222222222222"),
		OwnerID:      uuid.New(),
		Category:     "Technology",
		LocationID:   &locID,
		LocationName: "Head Office",
	}
	_ = db.Create(&prof).Error
	_ = db.Create(&models.RiskRegister{
		ID:        uuid.New(),
		ProfileID: prof.ID,
		RiskEvent: "Kegagalan sistem pembayaran inti",
	}).Error

	// 1. GET /modules includes risk.mitigation.
	reqMod := httptest.NewRequest(http.MethodGet, "/api/v1/risk-imports/modules", nil)
	reqMod.Header.Set("Authorization", "Bearer "+adminTok)
	wMod := httptest.NewRecorder()
	engine.ServeHTTP(wMod, reqMod)
	if wMod.Code != http.StatusOK || !strings.Contains(wMod.Body.String(), "risk.mitigation") {
		t.Fatalf("GET /modules = %d %s", wMod.Code, wMod.Body.String())
	}

	// 2. GET template forwards Authorization & returns valid xlsx.
	seenAuth = ""
	reqTpl := httptest.NewRequest(http.MethodGet, "/api/v1/risk-imports/modules/risk.mitigation/template", nil)
	reqTpl.Header.Set("Authorization", "Bearer "+adminTok)
	wTpl := httptest.NewRecorder()
	engine.ServeHTTP(wTpl, reqTpl)
	if wTpl.Code != http.StatusOK || !bytes.HasPrefix(wTpl.Body.Bytes(), []byte("PK\x03\x04")) {
		t.Fatalf("template = %d len=%d", wTpl.Code, wTpl.Body.Len())
	}
	if seenAuth != "Bearer "+adminTok {
		t.Fatalf("Authorization not forwarded to master-service, got %q", seenAuth)
	}

	// 3. VIEWER preview forbidden.
	mitFile := buildTestCRPExcel(t, [][]any{
		{"Nama / Peristiwa Risiko", "Rencana Mitigasi", "Supervisor", "PIC", "Unit Penanggung Jawab", "Tanggal Mulai", "Tanggal Selesai", "Catatan"},
		{"Kegagalan sistem pembayaran inti", "Failover otomatis", "Budi Hartanto", "EMP-002", "Finance", "2026-01-15", "2026-06-30", "Prioritas tinggi"},
	})
	wViewer := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.mitigation/preview", viewerTok, "mit.xlsx", mitFile)
	if wViewer.Code != http.StatusForbidden {
		t.Fatalf("VIEWER preview = %d, want 403", wViewer.Code)
	}

	// 4. AUDITOR inspect -> preview -> commit creates RiskMitigation with MonitoringData & normalized names.
	wInsp := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.mitigation/inspect", auditorTok, "mit.xlsx", mitFile)
	if wInsp.Code != http.StatusOK {
		t.Fatalf("AUDITOR inspect = %d %s", wInsp.Code, wInsp.Body.String())
	}
	wPrev := uploadImportReq(t, engine, "/api/v1/risk-imports/modules/risk.mitigation/preview", auditorTok, "mit.xlsx", mitFile)
	if wPrev.Code != http.StatusOK {
		t.Fatalf("AUDITOR preview = %d %s", wPrev.Code, wPrev.Body.String())
	}
	var prevEnv struct {
		Data struct {
			JobID  string          `json:"job_id"`
			Report importer.Report `json:"report"`
		} `json:"data"`
	}
	_ = json.Unmarshal(wPrev.Body.Bytes(), &prevEnv)
	if prevEnv.Data.JobID == "" || prevEnv.Data.Report.Create != 1 {
		t.Fatalf("unexpected preview envelope: %s", wPrev.Body.String())
	}

	reqCommit := httptest.NewRequest(http.MethodPost, "/api/v1/risk-imports/jobs/"+prevEnv.Data.JobID+"/commit", strings.NewReader(`{"skip_invalid":false}`))
	reqCommit.Header.Set("Authorization", "Bearer "+auditorTok)
	reqCommit.Header.Set("Content-Type", "application/json")
	wCommit := httptest.NewRecorder()
	engine.ServeHTTP(wCommit, reqCommit)
	if wCommit.Code != http.StatusOK {
		t.Fatalf("AUDITOR commit = %d %s", wCommit.Code, wCommit.Body.String())
	}

	var mit models.RiskMitigation
	if err := db.First(&mit).Error; err != nil {
		t.Fatalf("expected created RiskMitigation: %v", err)
	}
	if mit.Supervisor != "Budi Hartanto (EMP-001)" || mit.PIC != "Carolina Wijaya (EMP-002)" || mit.UnitInCharge != "Finance (DEPT-FIN)" || mit.MonitoringData == "" {
		t.Fatalf("unexpected created mitigation: %+v", mit)
	}
}
