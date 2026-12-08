package routes

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"audit-service/models"
	"audit-service/pkg/activitycode/sqlitetest"
	"audit-service/pkg/logger"
	"audit-service/pkg/riskclient"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestLoadLHAData_ScopesToTheReport(t *testing.T) {
	logger.Log = zap.NewNop() // the unreachable risk-service is logged
	gin.SetMode(gin.TestMode)
	t.Setenv("RISK_SERVICE_URL", "http://127.0.0.1:1") // unreachable: export must still work
	db := sqlitetest.Open(t,
		&models.AssignmentLetter{}, &models.FieldworkInterview{}, &models.FieldworkObservation{},
		&models.FieldworkDocument{}, &models.FieldworkSample{}, &models.FieldworkTestControl{},
		&models.WorkingPaperHeader{}, &models.WorkingPaperRisk{}, &models.WorkingPaperSample{},
		&models.WorkingPaperCause{}, &models.WorkingPaperCauseEvidence{}, &models.WorkingPaperPlan{}, &models.ImportedWorkingPaper{},
		&models.AuditExecution{}, &models.AuditActivity{}, &models.AuditAnnual{},
		&models.ActionTakenReport{}, &models.ActionTakenReportEvidence{},
	)
	create := func(v interface{}) {
		t.Helper()
		require.NoError(t, db.Create(v).Error)
	}

	letter := &models.AssignmentLetter{ID: uuid.New(), LetterNumber: "ST-001/SKAI/2026", AuditYear: "2026"}
	create(letter)
	// rows are stored under the number or the UUID; both belong to the report
	create(&models.FieldworkInterview{ID: uuid.New(), AssignmentLetterID: letter.LetterNumber, Interviewee: "A"})
	create(&models.FieldworkInterview{ID: uuid.New(), AssignmentLetterID: letter.ID.String(), Interviewee: "B"})
	create(&models.FieldworkInterview{ID: uuid.New(), AssignmentLetterID: "ST-999/SKAI/2026", Interviewee: "other"})
	create(&models.WorkingPaperRisk{ID: uuid.New(), WorkingPaperID: letter.LetterNumber, Risk: "Kas"})
	create(&models.WorkingPaperCause{ApprovalStatus: models.AOIStatusApproved, ID: uuid.New(), WorkingPaperID: letter.ID.String(), Condition: "Kondisi"})
	create(&models.ImportedWorkingPaper{ID: uuid.New(), Title: "unscoped", FileName: "x", FilePath: "x"})

	annual := &models.AuditAnnual{ID: uuid.New(), Year: 2026, Code: "PKAT-2026-001"}
	rowID := uuid.NewString()
	annual.Activities = []models.AnnualAuditActivity{{ID: rowID, Name: "Row"}, {ID: uuid.NewString(), Name: "Other row"}}
	create(annual)
	oldAnnual := &models.AuditAnnual{ID: uuid.New(), Year: 2025, Code: "PKAT-2025-001"}
	create(oldAnnual)
	activity := &models.AuditActivity{ID: uuid.New(), AnnualPlanID: annual.ID, AnnualActivityID: &rowID, ProjectCode: "ASR-1", Title: "Row"}
	create(activity)
	wrongYear := &models.AuditActivity{ID: uuid.New(), AnnualPlanID: oldAnnual.ID, ProjectCode: "ASR-0", Title: "Row"}
	create(wrongYear)
	create(&models.AuditExecution{ID: uuid.New(), Ref: letter.LetterNumber, ActivityID: &activity.ID})
	create(&models.AuditExecution{ID: uuid.New(), Ref: letter.ID.String(), ActivityID: &wrongYear.ID})

	report := &models.AuditResultReport{ID: uuid.New(), AssignmentLetterID: letter.LetterNumber}
	otherReport := uuid.New()
	create(&models.ActionTakenReport{ID: uuid.New(), AuditResultReportID: &report.ID, FindingID: "1", PICUserID: "user-1"})
	create(&models.ActionTakenReport{ID: uuid.New(), AuditResultReportID: &report.ID, FindingID: "2", PICUserID: "user-2"})
	create(&models.ActionTakenReport{ID: uuid.New(), AuditResultReportID: &otherReport, FindingID: "3", PICUserID: "user-1"})

	h := &RouteHandler{db: db}
	load := func(role string) (atrs int, restricted bool) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		c.Request.Header.Set("Authorization", "Bearer test")
		c.Set("user_id", "user-1")
		c.Set("roles", []string{role})

		data, err := h.loadLHAData(c, report)
		require.NoError(t, err)
		assert.Len(t, data.Interviews, 2)
		assert.Len(t, data.WPRisks, 1)
		assert.Len(t, data.DerivedFindings, 1)
		assert.Empty(t, data.ImportedWPs)
		assert.Empty(t, data.RiskScores)
		require.Len(t, data.PKAT, 1)
		assert.Equal(t, "PKAT-2026-001", data.PKAT[0].Plan.Code)
		require.NotNil(t, data.PKAT[0].Row)
		assert.Equal(t, "Row", data.PKAT[0].Row.Name)
		return len(data.ATRs), data.ATRRestricted
	}

	n, restricted := load("auditor")
	assert.Equal(t, 2, n)
	assert.False(t, restricted)
	n, restricted = load("AUDITEE")
	assert.Equal(t, 1, n)
	assert.True(t, restricted)
}

func TestMatchRiskScores(t *testing.T) {
	north, south := "North", "South"
	assessment := func(year, likelihood, impact int) []riskclient.RiskAssessment {
		return []riskclient.RiskAssessment{{Year: year, LikelihoodQ1: likelihood, ImpactQ1: impact, LikelihoodQ3: 5, ImpactQ3: 5}}
	}
	crp := []riskclient.Risk{
		{Name: "Fraud Kas", Assessments: assessment(2026, 2, 3)},
		{Name: "Old", Assessments: assessment(2025, 2, 2)},
		{Name: "Branch", Branch: &north, Assessments: assessment(2026, 1, 1)},
		{Name: "Branch", Branch: &south, Assessments: assessment(2026, 4, 4)},
	}
	risks := []models.WorkingPaperRisk{{Risk: " fraud  kas "}, {Risk: "Old"}, {Risk: "Branch"}, {Risk: "Unknown"}}
	may := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)

	got := matchRiskScores(risks, crp, 2026, may, "")
	// Q2 has no score, so Q1 is used; Q3 is after the audit date
	assert.Equal(t, 2, got["fraud kas"].Likelihood)
	assert.Equal(t, "2026 Q1", got["fraud kas"].Period)
	assert.NotContains(t, got, "old")
	assert.NotContains(t, got, "branch", "same name, different scores: ambiguous")
	assert.NotContains(t, got, "unknown")

	assert.Equal(t, 4, matchRiskScores(risks, crp, 2026, may, "south")["branch"].Impact)
}

// A failing letter lookup must not produce a partial document; a letter that
// does not exist still produces one.
func TestDownloadLHA_LetterLookupFailureIs500(t *testing.T) {
	gin.SetMode(gin.TestMode)
	logger.Log = zap.NewNop()
	tables := []interface{}{
		&models.AuditResultReport{}, &models.FieldworkInterview{}, &models.FieldworkObservation{},
		&models.FieldworkDocument{}, &models.FieldworkSample{}, &models.FieldworkTestControl{},
		&models.WorkingPaperHeader{}, &models.WorkingPaperRisk{}, &models.WorkingPaperSample{},
		&models.WorkingPaperCause{}, &models.WorkingPaperCauseEvidence{}, &models.WorkingPaperPlan{}, &models.ImportedWorkingPaper{},
		&models.AuditExecution{}, &models.ActionTakenReport{}, &models.ActionTakenReportEvidence{},
	}
	download := func(extra ...interface{}) int {
		db := sqlitetest.Open(t, append(extra, tables...)...)
		report := &models.AuditResultReport{
			ID: uuid.New(), ReportNumber: "LHA-001/SKAI/2026", CompanyName: "PT Fiktif",
			AssignmentLetterID: "ST-404/SKAI/2026",
		}
		require.NoError(t, db.Create(report).Error)

		r := gin.New()
		r.GET("/:id", (&RouteHandler{db: db}).downloadAuditResultReportDocx)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/"+report.ID.String(), nil))
		return w.Code
	}

	assert.Equal(t, http.StatusInternalServerError, download(), "no assignment_letters table")
	assert.Equal(t, http.StatusOK, download(&models.AssignmentLetter{}), "letter not found")
}

// A saved finding without content must not hide the ones in the working paper
func TestLoadLHAData_BlankFindingsStillDerive(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := sqlitetest.Open(t,
		&models.AssignmentLetter{}, &models.FieldworkInterview{}, &models.FieldworkObservation{},
		&models.FieldworkDocument{}, &models.FieldworkSample{}, &models.FieldworkTestControl{},
		&models.WorkingPaperHeader{}, &models.WorkingPaperRisk{}, &models.WorkingPaperSample{},
		&models.WorkingPaperCause{}, &models.WorkingPaperCauseEvidence{}, &models.WorkingPaperPlan{}, &models.ImportedWorkingPaper{},
		&models.AuditExecution{}, &models.ActionTakenReport{}, &models.ActionTakenReportEvidence{},
	)
	require.NoError(t, db.Create(&models.WorkingPaperCause{ApprovalStatus: models.AOIStatusApproved, ID: uuid.New(), WorkingPaperID: "ST-1", Condition: "Kondisi"}).Error)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)

	data, err := (&RouteHandler{db: db}).loadLHAData(c, &models.AuditResultReport{
		ID: uuid.New(), AssignmentLetterID: "ST-1",
		Findings: []models.AuditReportFinding{{ID: uuid.NewString()}},
	})
	require.NoError(t, err)
	require.Len(t, data.DerivedFindings, 1)
	assert.Equal(t, "Kondisi", data.DerivedFindings[0].Title)
}
