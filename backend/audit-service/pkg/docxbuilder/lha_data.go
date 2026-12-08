package docxbuilder

import (
	"strings"

	"audit-service/models"
)

// CompanyLogo is the image of the audited company, as stored in master-service.
type CompanyLogo struct {
	Data []byte // PNG or JPEG bytes
	Mime string // image/png or image/jpeg
}

// LHAData is everything the LHA document is rendered from. The caller scopes
// every slice to the one report and its assignment letter.
type LHAData struct {
	Report *models.AuditResultReport
	Letter *models.AssignmentLetter

	Interviews       []models.FieldworkInterview
	Observations     []models.FieldworkObservation
	FieldworkDocs    []models.FieldworkDocument
	FieldworkSamples []models.FieldworkSample

	WPHeader    *models.WorkingPaperHeader
	WPRisks     []models.WorkingPaperRisk
	WPSamples   []models.WorkingPaperSample
	WPCauses    []models.WorkingPaperCause
	WPPlans     []models.WorkingPaperPlan
	ImportedWPs []models.ImportedWorkingPaper

	// DerivedFindings are the findings detected in the working papers and
	// fieldwork. They are rendered only when the report holds none.
	DerivedFindings []models.AuditReportFinding

	// PKAT are the annual plan activities linked to this assignment.
	PKAT []PKATLink

	// ATRs are the follow-ups of this report that the caller may see.
	ATRs []models.ActionTakenReport
	// ATRRestricted is set when the caller only sees ATRs they are PIC of.
	ATRRestricted bool

	// CompanyLogo is drawn centered on the cover page. Nil when the company has none
	// or master-service could not be reached.
	CompanyLogo *CompanyLogo

	// RiskScores holds Corporate Risk Profile scores by RiskKey(risk name).
	RiskScores map[string]RiskScore
}

// PKATLink is one linked audit activity with its annual plan. Row is the PKAT
// row of the activity, nil for activities not tied to one.
type PKATLink struct {
	Plan     models.AuditAnnual
	Row      *models.AnnualAuditActivity
	Activity models.AuditActivity
}

// RiskScore is a risk's likelihood and impact (1..5) and the period they are
// from, e.g. "2026 Q2".
type RiskScore struct {
	Likelihood int
	Impact     int
	Period     string
}

// RiskKey is the form risk names are matched in.
func RiskKey(name string) string {
	return strings.ToLower(strings.Join(strings.Fields(name), " "))
}
