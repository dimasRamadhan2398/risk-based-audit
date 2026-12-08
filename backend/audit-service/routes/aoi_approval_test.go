package routes

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"audit-service/models"
	"audit-service/pkg/activitycode/sqlitetest"
	"audit-service/pkg/authclient"
	"audit-service/pkg/avscan"
	"audit-service/pkg/docxbuilder"
	"audit-service/pkg/logger"
	"audit-service/pkg/middleware"
	"audit-service/pkg/safefile"
	atrsvc "audit-service/services/action_taken_report"
	lhasnapshot "audit-service/services/lha_snapshot"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

type fakeAccounts struct {
	linked map[string]bool
	err    error
}

func (f *fakeAccounts) AcceptanceSummary(_ context.Context, _ string, codes []string) ([]authclient.Acceptance, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []authclient.Acceptance
	for _, c := range codes {
		out = append(out, authclient.Acceptance{EmployeeCode: c, HasUser: f.linked[c]})
	}
	return out, nil
}

type aoiFixture struct {
	t        *testing.T
	db       *gorm.DB
	engine   *gin.Engine
	handler  *RouteHandler
	accounts *fakeAccounts
	dir      string
	letter   *models.AssignmentLetter

	auditor, approver, admin, other, viewerApprover, viewer string
}

const aoiSecret = "aoi-test-secret-aoi-test-secret-0123456789"

func aoiToken(t *testing.T, userID, employeeCode, role string) string {
	t.Helper()
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, &middleware.Claims{
		UserID: userID, Username: userID, Roles: []string{role}, EmployeeCode: employeeCode,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))},
	}).SignedString([]byte(aoiSecret))
	require.NoError(t, err)
	return tok
}

func newAOIFixture(t *testing.T) *aoiFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	logger.Log = zap.NewNop()
	t.Setenv("RISK_SERVICE_URL", "http://127.0.0.1:1")
	t.Setenv("DISABLE_AI_WEBHOOK", "true")
	t.Cleanup(avscan.SetDefault(&avscan.Guard{Mode: avscan.ModeOff}))

	db := sqlitetest.Open(t,
		&models.AssignmentLetter{}, &models.FieldworkInterview{}, &models.FieldworkObservation{},
		&models.FieldworkDocument{}, &models.FieldworkSample{}, &models.FieldworkTestControl{},
		&models.WorkingPaperHeader{}, &models.WorkingPaperRisk{}, &models.WorkingPaperSample{},
		&models.WorkingPaperCause{}, &models.WorkingPaperCauseEvidence{}, &models.WorkingPaperPlan{},
		&models.AuditResultReport{}, &models.AuditResultReportAOISnapshot{},
		&models.ActionTakenReport{}, &models.ActionTakenReportEvidence{},
		&models.ImportedWorkingPaper{}, &models.AuditExecution{}, &models.AuditActivity{}, &models.AuditAnnual{},
	)

	f := &aoiFixture{
		t: t, db: db, dir: t.TempDir(),
		accounts: &fakeAccounts{linked: map[string]bool{"EMP-M": true, "EMP-V": true}},
		letter:   &models.AssignmentLetter{ID: uuid.New(), LetterNumber: "ST-1", AuditYear: "2026"},
	}
	require.NoError(t, db.Create(f.letter).Error)

	f.engine = gin.New()
	h := NewRouteHandler(f.engine, middleware.NewAuthMiddleware(aoiSecret), db, nil)
	h.aoiAccounts, h.aoiEvidenceDir = f.accounts, f.dir
	registry := NewRouteRegistry()
	registry.SetAuditCharterController(stubCharterCtrl{})
	registry.SetAuditMandateController(stubMandateCtrl{})
	registry.SetAuditAssignmentController(stubAssignmentCtrl{})
	registry.SetAuditActivityController(stubActivityCtrl{})
	h.SetRegistry(registry)
	h.RegisterRoutes()
	f.handler = h

	f.auditor = aoiToken(t, "u-auditor", "EMP-A", "AUDITOR")
	f.approver = aoiToken(t, "u-manager", "EMP-M", "AUDITEE")
	f.admin = aoiToken(t, "u-admin", "EMP-ADM", "ADMIN")
	f.other = aoiToken(t, "u-other", "EMP-X", "EXECUTIVE")
	f.viewerApprover = aoiToken(t, "u-viewer-mgr", "EMP-V", "VIEWER")
	f.viewer = aoiToken(t, "u-viewer", "EMP-W", "VIEWER")
	return f
}

func (f *aoiFixture) send(method, path, token, contentType string, body io.Reader) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/v1"+path, body)
	req.Header.Set("Authorization", "Bearer "+token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	f.engine.ServeHTTP(w, req)
	return w
}

// call sends a JSON request, checks the status and returns "data"
func (f *aoiFixture) call(method, path, token string, body interface{}, want int) map[string]interface{} {
	f.t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(f.t, err)
		r = bytes.NewReader(b)
	}
	w := f.send(method, path, token, "application/json", r)
	require.Equal(f.t, want, w.Code, "%s %s: %s", method, path, w.Body.String())
	var out struct {
		Data map[string]interface{} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out.Data
}

func (f *aoiFixture) upload(id, token, kind, name, content string) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", name)
	require.NoError(f.t, err)
	_, _ = part.Write([]byte(content))
	require.NoError(f.t, mw.WriteField("kind", kind))
	require.NoError(f.t, mw.Close())
	return f.send("POST", "/working-papers/causes/"+id+"/evidence", token, mw.FormDataContentType(), &body)
}

const causes = "/working-papers/causes"

// newAOI creates an AOI through the API and returns its id
func (f *aoiFixture) newAOI(condition, approver string) string {
	f.t.Helper()
	data := f.call("POST", causes, f.auditor, map[string]interface{}{
		"workingPaperId": "ST-1", "condition": condition, "actionPlan": "Fix " + condition,
		"pic": "Sari", "finalApprover": "Budi", "finalApproverEmployeeCode": approver, "riskLevel": "3",
	}, http.StatusCreated)
	return data["id"].(string)
}

func (f *aoiFixture) approve(id string) {
	f.t.Helper()
	f.call("POST", causes+"/"+id+"/submit", f.auditor, nil, http.StatusOK)
	f.call("POST", causes+"/"+id+"/approve", f.approver, nil, http.StatusOK)
}

func (f *aoiFixture) status(id string) string {
	f.t.Helper()
	return f.call("GET", causes+"/"+id, f.auditor, nil, http.StatusOK)["approvalStatus"].(string)
}

func TestAOIStateTransitions(t *testing.T) {
	f := newAOIFixture(t)

	// server-owned fields in the body are ignored
	created := f.call("POST", causes, f.auditor, map[string]interface{}{
		"workingPaperId": "ST-1", "condition": "Kas selisih",
		"approvalStatus": "APPROVED", "decidedBy": "me", "submittedAt": "", "canApprove": true,
		"evidences": []map[string]string{{"fileName": "fake.pdf"}},
	}, http.StatusCreated)
	id := created["id"].(string)
	assert.Equal(t, "DRAFT", created["approvalStatus"])
	assert.Equal(t, "", created["decidedBy"])
	assert.Equal(t, false, created["canApprove"])
	assert.Equal(t, []interface{}{}, created["evidences"])
	base := causes + "/" + id

	f.call("POST", base+"/submit", f.auditor, nil, http.StatusUnprocessableEntity) // no approver
	f.call("PUT", base, f.auditor, map[string]interface{}{"finalApproverEmployeeCode": "EMP-NOLOGIN"}, http.StatusOK)
	f.call("POST", base+"/submit", f.auditor, nil, http.StatusUnprocessableEntity) // no active login
	f.call("PUT", base, f.auditor, map[string]interface{}{"finalApproverEmployeeCode": "EMP-A"}, http.StatusOK)
	f.call("POST", base+"/submit", f.auditor, nil, http.StatusUnprocessableEntity) // submitter is approver
	f.call("PUT", base, f.auditor, map[string]interface{}{"finalApproverEmployeeCode": " EMP-M "}, http.StatusOK)
	f.accounts.err = errors.New("down")
	f.call("POST", base+"/submit", f.auditor, nil, http.StatusServiceUnavailable)
	f.accounts.err = &authclient.StatusError{Status: http.StatusForbidden}
	f.call("POST", base+"/submit", f.auditor, nil, http.StatusForbidden)
	f.accounts.err = nil
	assert.Equal(t, "DRAFT", f.status(id))
	f.call("POST", base+"/approve", f.approver, nil, http.StatusConflict) // not submitted

	up := f.upload(id, f.auditor, "action", "bukti.txt", "hello")
	require.Equal(t, http.StatusOK, up.Code, up.Body.String())
	var ev models.WorkingPaperCauseEvidence
	require.NoError(t, f.db.First(&ev).Error)
	evidence := base + "/evidence/" + ev.ID.String()

	submitted := f.call("POST", base+"/submit", f.auditor, nil, http.StatusOK)
	assert.Equal(t, "PENDING_APPROVAL", submitted["approvalStatus"])
	assert.Equal(t, "u-auditor", submitted["submittedBy"])
	assert.NotNil(t, submitted["submittedAt"])

	// locked while pending
	f.call("POST", base+"/submit", f.auditor, nil, http.StatusConflict)
	f.call("PUT", base, f.auditor, map[string]interface{}{"condition": "x"}, http.StatusConflict)
	f.call("DELETE", base, f.admin, nil, http.StatusConflict)
	assert.Equal(t, http.StatusConflict, f.upload(id, f.auditor, "action", "b.txt", "hello").Code)
	f.call("DELETE", evidence, f.auditor, nil, http.StatusConflict)

	f.call("POST", base+"/reject", f.approver, map[string]string{"note": "  "}, http.StatusBadRequest)
	rejected := f.call("POST", base+"/reject", f.approver, map[string]string{"note": "Lengkapi"}, http.StatusOK)
	assert.Equal(t, "REJECTED", rejected["approvalStatus"])
	assert.Equal(t, "Lengkapi", rejected["approvalNote"])

	edited := f.call("PUT", base, f.auditor, map[string]interface{}{"condition": "Kas selisih 2"}, http.StatusOK)
	assert.Equal(t, "REJECTED", edited["approvalStatus"])
	assert.Len(t, edited["evidences"], 1)
	f.call("POST", base+"/submit", f.auditor, nil, http.StatusOK)
	approved := f.call("POST", base+"/approve", f.approver, map[string]string{"decidedBy": "somebody else"}, http.StatusOK)
	assert.Equal(t, "APPROVED", approved["approvalStatus"])
	assert.Equal(t, "u-manager", approved["decidedBy"])
	f.call("POST", base+"/approve", f.approver, nil, http.StatusConflict)
	f.call("POST", base+"/submit", f.auditor, nil, http.StatusConflict)

	// editing an approved AOI returns it to DRAFT, whatever the body claims
	back := f.call("PUT", base, f.auditor, map[string]interface{}{"cause": "SOP", "approvalStatus": "APPROVED"}, http.StatusOK)
	assert.Equal(t, "DRAFT", back["approvalStatus"])
	assert.Nil(t, back["decidedAt"])
	assert.Nil(t, back["submittedAt"])
	assert.Equal(t, "", back["decidedBy"])

	// so does changing its evidence
	f.approve(id)
	require.Equal(t, http.StatusOK, f.upload(id, f.auditor, "condition", "c.txt", "hello").Code)
	assert.Equal(t, "DRAFT", f.status(id))
	f.approve(id)
	f.call("DELETE", evidence, f.auditor, nil, http.StatusOK)
	assert.Equal(t, "DRAFT", f.status(id))

	f.approve(id)
	f.call("DELETE", base, f.auditor, nil, http.StatusOK)
	f.call("GET", base, f.auditor, nil, http.StatusNotFound)
}

func TestAOIApprovalPermissions(t *testing.T) {
	f := newAOIFixture(t)
	id := f.newAOI("Kas selisih", "EMP-M")
	base := causes + "/" + id
	require.Equal(t, http.StatusOK, f.upload(id, f.auditor, "condition", "foto.txt", "isi bukti").Code)
	var ev models.WorkingPaperCauseEvidence
	require.NoError(t, f.db.First(&ev).Error)
	f.call("POST", base+"/submit", f.auditor, nil, http.StatusOK)

	// nobody but the approver, no admin bypass, never the submitter
	for name, token := range map[string]string{
		"admin": f.admin, "other": f.other, "author": f.auditor, "viewer": f.viewer,
		"no employee link":  aoiToken(t, "u-none", "", "ADMIN"),
		"submitter as code": aoiToken(t, "u-auditor", "EMP-M", "AUDITOR"),
	} {
		for _, action := range []string{"/approve", "/reject"} {
			w := f.send("POST", base+action, token, "application/json", strings.NewReader(`{"note":"n","finalApproverEmployeeCode":"EMP-M"}`))
			assert.Equal(t, http.StatusForbidden, w.Code, "%s %s: %s", name, action, w.Body.String())
		}
	}
	assert.Equal(t, "PENDING_APPROVAL", f.status(id))

	// canApprove and the pending list are per caller
	assert.Equal(t, true, f.call("GET", base, f.approver, nil, http.StatusOK)["canApprove"])
	assert.Equal(t, false, f.call("GET", base, f.admin, nil, http.StatusOK)["canApprove"])
	list := f.call("GET", causes+"?workingPaperId=ST-1", f.approver, nil, http.StatusOK)
	assert.Equal(t, true, list["items"].([]interface{})[0].(map[string]interface{})["canApprove"])
	pending := f.call("GET", causes+"/pending-approval", f.approver, nil, http.StatusOK)
	assert.EqualValues(t, 1, pending["total"])
	assert.Len(t, pending["items"], 1)
	assert.EqualValues(t, 0, f.call("GET", causes+"/pending-approval", f.admin, nil, http.StatusOK)["total"])

	// evidence download: authenticated, attachment; viewers only as approver
	evidence := base + "/evidence/" + ev.ID.String()
	w := f.send("GET", evidence, f.approver, "", nil)
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "isi bukti", w.Body.String())
	assert.Contains(t, w.Header().Get("Content-Disposition"), "foto.txt")
	assert.Equal(t, http.StatusForbidden, f.send("GET", evidence, f.viewer, "", nil).Code)
	assert.Equal(t, http.StatusForbidden, f.send("GET", evidence, f.viewerApprover, "", nil).Code)
	assert.Equal(t, http.StatusUnauthorized, f.send("GET", evidence, "nope", "", nil).Code)
	otherAOI := f.newAOI("Lain", "EMP-V")
	assert.Equal(t, http.StatusNotFound, f.send("GET", causes+"/"+otherAOI+"/evidence/"+ev.ID.String(), f.auditor, "", nil).Code)
	assert.True(t, safefile.IsPrivatePath("working-paper-evidence/x.pdf"))

	f.call("POST", base+"/approve", f.approver, nil, http.StatusOK)

	// a VIEWER approver can list, read, download and decide, nothing else
	require.Equal(t, http.StatusOK, f.upload(otherAOI, f.auditor, "action", "v.txt", "v").Code)
	var viewerEv models.WorkingPaperCauseEvidence
	require.NoError(t, f.db.Where("file_name = ?", "v.txt").First(&viewerEv).Error)
	f.call("POST", causes+"/"+otherAOI+"/submit", f.auditor, nil, http.StatusOK)
	assert.EqualValues(t, 1, f.call("GET", causes+"/pending-approval", f.viewerApprover, nil, http.StatusOK)["total"])
	f.call("GET", causes+"/"+otherAOI, f.viewerApprover, nil, http.StatusOK)
	assert.Equal(t, http.StatusOK, f.send("GET", causes+"/"+otherAOI+"/evidence/"+viewerEv.ID.String(), f.viewerApprover, "", nil).Code)
	f.call("PUT", causes+"/"+otherAOI, f.viewerApprover, map[string]string{"condition": "x"}, http.StatusForbidden)
	f.call("POST", causes+"/"+otherAOI+"/submit", f.viewerApprover, nil, http.StatusForbidden)
	assert.Equal(t, http.StatusForbidden, f.upload(otherAOI, f.viewerApprover, "action", "x.txt", "x").Code)
	f.call("POST", causes+"/"+otherAOI+"/reject", f.viewerApprover, map[string]string{"note": "tidak"}, http.StatusOK)
}

func TestAOIEvidenceRules(t *testing.T) {
	f := newAOIFixture(t)
	id := f.newAOI("Kas selisih", "EMP-M")
	assert.Equal(t, http.StatusBadRequest, f.upload(id, f.auditor, "other", "a.txt", "a").Code)
	assert.Equal(t, http.StatusBadRequest, f.upload(id, f.auditor, "action", "a.exe", "MZ").Code)
	assert.Equal(t, http.StatusBadRequest, f.upload(id, f.auditor, "action", "a.txt", "").Code)
	assert.NotEqual(t, http.StatusOK, f.upload(id, f.auditor, "action", "a.pdf", "not a pdf").Code)
	assert.Equal(t, http.StatusRequestEntityTooLarge, f.upload(id, f.auditor, "action", "big.txt", strings.Repeat("a", 10<<20+1)).Code)
	stored, err := os.ReadDir(f.dir)
	require.NoError(t, err)
	assert.Empty(t, stored, "rejected uploads leave no file")
}

func (f *aoiFixture) report(status string, findings ...models.AuditReportFinding) *models.AuditResultReport {
	f.t.Helper()
	r := &models.AuditResultReport{
		ID: uuid.New(), AssignmentLetterID: "ST-1", ReportNumber: "LHA-" + uuid.NewString()[:8],
		CompanyName: "PT Fiktif", Status: status, Findings: findings,
	}
	require.NoError(f.t, f.db.Create(r).Error)
	return r
}

func (f *aoiFixture) stored(r *models.AuditResultReport) models.AuditResultReport {
	f.t.Helper()
	var out models.AuditResultReport
	require.NoError(f.t, f.db.First(&out, "id = ?", r.ID).Error)
	return out
}

// document renders the Word body of the stored report, as the download does
func (f *aoiFixture) document(r *models.AuditResultReport) string {
	f.t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	c.Set("roles", []string{"ADMIN"})
	report := f.stored(r)
	data, err := f.handler.loadLHAData(c, &report)
	require.NoError(f.t, err)
	docx, err := docxbuilder.GenerateAuditReportDocx(data)
	require.NoError(f.t, err)
	zr, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	require.NoError(f.t, err)
	file, err := zr.Open("word/document.xml")
	require.NoError(f.t, err)
	xml, err := io.ReadAll(file)
	require.NoError(f.t, err)
	return string(xml)
}

func (f *aoiFixture) autoFindings() []interface{} {
	f.t.Helper()
	data := f.call("GET", "/audit-result-reports/auto-findings?assignmentLetterId=ST-1", f.auditor, nil, http.StatusOK)
	list, _ := data["findings"].([]interface{})
	return list
}

func TestLHAGatingOnApproval(t *testing.T) {
	f := newAOIFixture(t)
	approved := f.newAOI("Temuan disetujui", "EMP-M")
	draft := f.newAOI("Temuan belum disetujui", "EMP-M")
	require.Equal(t, http.StatusOK, f.upload(approved, f.auditor, "action", "rekap.txt", "x").Code)
	require.Equal(t, http.StatusOK, f.upload(approved, f.auditor, "condition", "foto.txt", "x").Code)
	assert.Empty(t, f.autoFindings())

	f.approve(approved)
	found := f.autoFindings()
	require.Len(t, found, 1)
	finding := found[0].(map[string]interface{})
	assert.Equal(t, approved, finding["sourceCauseId"])
	plan := finding["actionPlans"].([]interface{})[0].(map[string]interface{})
	assert.Equal(t, "rekap.txt", plan["evidence"], "action evidence file names only")

	recent := f.call("GET", "/audit-result-reports/recent-findings", f.auditor, nil, http.StatusOK)
	assert.EqualValues(t, 1, recent["total"])

	// a draft report without findings derives only the approved AOI
	report := f.report("Draft")
	doc := f.document(report)
	assert.Contains(t, doc, "Temuan disetujui")
	assert.NotContains(t, doc, "Temuan belum disetujui")

	// unapproved AOI content cannot be saved into a report
	path := "/audit-result-reports/" + report.ID.String()
	for _, bad := range []map[string]interface{}{
		{"title": "Judul lain", "sourceCauseId": draft},
		{"title": "Temuan belum disetujui", "source": "Digital Working Paper (KKA - AOI & RCA)"},
	} {
		f.call("PUT", path, f.auditor, map[string]interface{}{"findings": []interface{}{bad}}, http.StatusUnprocessableEntity)
		f.call("POST", "/audit-result-reports", f.auditor, map[string]interface{}{"assignmentLetterId": "ST-1", "reportNumber": "LHA-9", "findings": []interface{}{bad}}, http.StatusUnprocessableEntity)
	}
	// manual findings and approved AOIs are saved
	f.call("PUT", path, f.auditor, map[string]interface{}{"findings": []interface{}{
		map[string]interface{}{"title": "Temuan belum disetujui", "source": "Manual"},
		map[string]interface{}{"title": "Temuan disetujui", "sourceCauseId": approved},
	}}, http.StatusOK)

	// a finding already in the report can be saved again after its AOI changed
	f.call("PUT", causes+"/"+approved, f.auditor, map[string]string{"cause": "berubah"}, http.StatusOK)
	stored := f.stored(report)
	stored.Findings[1].SourceCauseID = "" // a client that drops the field
	f.call("PUT", path, f.auditor, map[string]interface{}{"findings": stored.Findings}, http.StatusOK)
	assert.Equal(t, approved, f.stored(report).Findings[1].SourceCauseID)
}

func TestApprovalUpsertsOnlyDraftReports(t *testing.T) {
	f := newAOIFixture(t)
	manual := models.AuditReportFinding{ID: uuid.NewString(), Title: "Kas selisih", Source: "Manual", Impact: "tulisan sendiri"}
	legacy := models.AuditReportFinding{ID: uuid.NewString(), Title: "kas  selisih", Source: "Audit Features", Criteria: "SOP lama",
		ActionPlans: []models.FindingActionPlan{{Action: "lama"}, {Action: "tambahan"}}}

	draft := f.report("Draft", manual, legacy)
	returned := f.report("Returned")
	inReview := f.report("IN_REVIEW", legacy)
	final := f.report("Final", legacy)
	reviewBefore, finalBefore := f.stored(inReview), f.stored(final)

	id := f.newAOI("Kas selisih", "EMP-M")
	f.approve(id)

	got := f.stored(draft)
	require.Len(t, got.Findings, 2)
	assert.Equal(t, 2, got.FindingsCount)
	assert.Equal(t, manual, got.Findings[0], "manual finding untouched")
	upserted := got.Findings[1]
	assert.Equal(t, legacy.ID, upserted.ID)
	assert.Equal(t, id, upserted.SourceCauseID)
	assert.Equal(t, "SOP lama", upserted.Criteria, "kept where the AOI is empty")
	require.Len(t, upserted.ActionPlans, 2)
	assert.Equal(t, "Fix Kas selisih", upserted.ActionPlans[0].Action)
	assert.Equal(t, "tambahan", upserted.ActionPlans[1].Action)

	require.Len(t, f.stored(returned).Findings, 1)
	assert.Equal(t, id, f.stored(returned).Findings[0].SourceCauseID)
	assert.Equal(t, reviewBefore, f.stored(inReview))
	assert.Equal(t, finalBefore, f.stored(final))

	// a changed condition is matched by sourceCauseId on re-approval
	f.call("PUT", causes+"/"+id, f.auditor, map[string]string{"condition": "Kas selisih besar"}, http.StatusOK)
	assert.Equal(t, got, f.stored(draft), "editing alone changes no report")
	f.approve(id)
	again := f.stored(draft)
	require.Len(t, again.Findings, 2)
	assert.Equal(t, "Kas selisih besar", again.Findings[1].Title)
	assert.Equal(t, legacy.ID, again.Findings[1].ID)
	assert.Equal(t, manual, again.Findings[0])
	assert.Equal(t, finalBefore, f.stored(final))
}

// changeAOIs edits, deletes and adds (and approves) AOIs of the letter
func (f *aoiFixture) changeAOIs(edit, remove string) {
	f.t.Helper()
	f.call("PUT", causes+"/"+edit, f.auditor, map[string]interface{}{"condition": "Diubah", "actionPlan": "Rencana baru", "criteria": "Kriteria baru"}, http.StatusOK)
	f.approve(edit)
	f.call("DELETE", causes+"/"+remove, f.auditor, nil, http.StatusOK)
	f.approve(f.newAOI("AOI tambahan", "EMP-M"))
}

// Reports approved before this feature keep everything they showed, although
// none of their AOIs is approved
func TestLegacyApprovedLHAExportUnchanged(t *testing.T) {
	for name, findings := range map[string][]models.AuditReportFinding{
		"saved findings":   {{ID: uuid.NewString(), Title: "Kondisi lama"}},
		"derived findings": nil,
	} {
		t.Run(name, func(t *testing.T) {
			f := newAOIFixture(t)
			first := f.newAOI("Kondisi lama", "EMP-M")
			second := f.newAOI("Kondisi kedua", "EMP-M")
			f.call("PUT", causes+"/"+first, f.auditor, map[string]string{"criteria": "Kriteria lama"}, http.StatusOK)
			report := f.report("Final", findings...)
			_, err := atrsvc.SyncReportByID(f.db, report.ID, time.Now()) // as approval did
			require.NoError(t, err)

			n, err := lhasnapshot.BackfillApproved(f.db)
			require.NoError(t, err)
			assert.Equal(t, 1, n)
			n, err = lhasnapshot.BackfillApproved(f.db)
			require.NoError(t, err)
			assert.Zero(t, n)

			before := f.document(report)
			for _, text := range []string{"Kondisi lama", "Kriteria lama", "Kondisi kedua", "Fix Kondisi kedua"} {
				assert.Contains(t, before, text)
			}
			f.changeAOIs(first, second)
			assert.Equal(t, before, f.document(report))

			// saving the approved report again keeps the frozen AOIs
			f.call("PUT", "/audit-result-reports/"+report.ID.String(), f.admin, map[string]string{"status": "Final"}, http.StatusOK)
			assert.Equal(t, before, f.document(report))
		})
	}
}

func TestApprovedLHAExportUnchanged(t *testing.T) {
	f := newAOIFixture(t)
	first := f.newAOI("Kondisi satu", "EMP-M")
	second := f.newAOI("Kondisi dua", "EMP-M")
	f.newAOI("Kondisi draf", "EMP-M")
	f.approve(first)
	f.approve(second)

	report := f.report("Draft")
	path := "/audit-result-reports/" + report.ID.String()
	f.call("PUT", path, f.admin, map[string]string{"status": "Final"}, http.StatusOK)

	before := f.document(report)
	assert.Contains(t, before, "Kondisi satu")
	assert.Contains(t, before, "Fix Kondisi dua")
	assert.NotContains(t, before, "Kondisi draf")

	f.changeAOIs(first, second)
	assert.Equal(t, before, f.document(report))

	// re-opened, it follows the live approved AOIs again
	f.call("PUT", path, f.admin, map[string]string{"status": "Draft"}, http.StatusOK)
	reopened := f.document(report)
	assert.Contains(t, reopened, "AOI tambahan")
	assert.NotContains(t, reopened, "Fix Kondisi dua")
}
