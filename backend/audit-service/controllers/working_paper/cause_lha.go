package workingpaper

import (
	"encoding/json"
	"strings"
	"time"

	ctrlFindings "audit-service/controllers/findings"
	"audit-service/models"
	atrsvc "audit-service/services/action_taken_report"
	lhasnapshot "audit-service/services/lha_snapshot"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// manualSource marks findings typed into the LHA form; the server never
// changes them
const manualSource = "Manual"

// upsertIntoDraftReports writes the just approved AOI into the findings of its
// letter's draft and returned reports (models.IsLHAEditable), in the approval's
// transaction. No finding is ever removed.
func upsertIntoDraftReports(tx *gorm.DB, causeID uuid.UUID, now time.Time) error {
	var cause models.WorkingPaperCause
	if err := tx.First(&cause, "id = ?", causeID).Error; err != nil {
		return err
	}
	keys, err := lhasnapshot.LetterKeys(tx, cause.WorkingPaperID)
	if err != nil || len(keys) == 0 {
		return err
	}

	var src ctrlFindings.LiveSources
	if src.Causes, err = lhasnapshot.LiveCauses(tx, cause.WorkingPaperID); err != nil {
		return err
	}
	for _, dest := range []interface{}{&src.Plans, &src.Risks} {
		if err := tx.Where("working_paper_id IN ?", keys).Order("created_at ASC").Order("id ASC").Find(dest).Error; err != nil {
			return err
		}
	}
	found, duplicate := derivedFor(src, causeID.String())
	if found == nil {
		return nil // an AOI without a condition is not a finding
	}

	var reports []models.AuditResultReport
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("assignment_letter_id IN ?", keys).Find(&reports).Error; err != nil {
		return err
	}
	for i := range reports {
		report := &reports[i]
		if !models.IsLHAEditable(report.Status) {
			continue
		}
		findings := append([]models.AuditReportFinding(nil), report.Findings...)
		at := matchFinding(findings, *found)
		switch {
		case at >= 0:
			findings[at] = mergeFinding(findings[at], *found)
		case duplicate:
			continue // another approved AOI already stands for this condition
		default:
			findings = append(findings, *found)
		}
		encoded, err := json.Marshal(findings)
		if err != nil {
			return err
		}
		// Same write path as PUT: the model assigns finding ids and the count
		if err := tx.Model(report).Updates(map[string]interface{}{"findings": string(encoded)}).Error; err != nil {
			return err
		}
		if _, err := atrsvc.SyncReportByID(tx, report.ID, now); err != nil {
			return err
		}
	}
	return nil
}

// derivedFor returns the finding auto-findings would give for the AOI.
// duplicate is true when it is hidden there behind an earlier approved AOI with
// the same condition.
func derivedFor(src ctrlFindings.LiveSources, causeID string) (*models.AuditReportFinding, bool) {
	pick := func(src ctrlFindings.LiveSources) *models.AuditReportFinding {
		for _, f := range ctrlFindings.Derive(src) {
			if f.SourceCauseID == causeID {
				return &models.AuditReportFinding{
					Title: f.Title, Category: f.Category, Action: f.Action, Source: f.Source,
					Impact: f.Impact, Criteria: f.Criteria, RiskEvent: f.RiskEvent, Cause: f.Cause,
					RiskLevel: f.RiskLevel, MitigationPlanOption: f.MitigationPlanOption,
					Recommendations: f.Recommendations, AuditeeResponse: f.AuditeeResponse,
					RootCause: f.RootCause, ActionPlans: f.ActionPlans, SourceCauseID: f.SourceCauseID,
				}
			}
		}
		return nil
	}
	if f := pick(src); f != nil {
		return f, false
	}
	for _, c := range src.Causes {
		if c.ID.String() == causeID {
			src.Causes = []models.WorkingPaperCause{c}
			return pick(src), true
		}
	}
	return nil, false
}

func titleKey(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// matchFinding finds the AOI's finding: by sourceCauseId, else by title among
// older findings that carry none. Manual findings never match.
func matchFinding(findings []models.AuditReportFinding, derived models.AuditReportFinding) int {
	manual := func(f models.AuditReportFinding) bool {
		return strings.EqualFold(strings.TrimSpace(f.Source), manualSource)
	}
	for i, f := range findings {
		if f.SourceCauseID == derived.SourceCauseID && !manual(f) {
			return i
		}
	}
	for i, f := range findings {
		if f.SourceCauseID == "" && !manual(f) && titleKey(f.Title) == titleKey(derived.Title) {
			return i
		}
	}
	return -1
}

func prefer(value, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

// mergeFinding takes the AOI's values over the stored ones. What the AOI leaves
// empty, and action plan rows added in the report, are kept.
func mergeFinding(have, aoi models.AuditReportFinding) models.AuditReportFinding {
	out := have
	out.Title, out.Source, out.SourceCauseID = aoi.Title, aoi.Source, aoi.SourceCauseID
	// Without a risk level the category is only a guess: keep the report's
	if strings.TrimSpace(aoi.RiskLevel) != "" || strings.TrimSpace(out.Category) == "" {
		out.Category = aoi.Category
	}
	out.Impact = prefer(aoi.Impact, have.Impact)
	out.Criteria = prefer(aoi.Criteria, have.Criteria)
	out.RiskEvent = prefer(aoi.RiskEvent, have.RiskEvent)
	out.Cause = prefer(aoi.Cause, have.Cause)
	out.RiskLevel = prefer(aoi.RiskLevel, have.RiskLevel)
	out.MitigationPlanOption = prefer(aoi.MitigationPlanOption, have.MitigationPlanOption)
	out.AuditeeResponse = prefer(aoi.AuditeeResponse, have.AuditeeResponse)
	if len(aoi.Recommendations) > 0 {
		out.Recommendations = aoi.Recommendations
	}
	for _, r := range aoi.RootCause {
		if strings.TrimSpace(r.W1+r.W2+r.W3) != "" {
			out.RootCause = aoi.RootCause
			break
		}
	}
	if len(aoi.ActionPlans) > 0 {
		plan := aoi.ActionPlans[0]
		var rest []models.FindingActionPlan
		if len(have.ActionPlans) > 0 {
			old := have.ActionPlans[0]
			plan.Action = prefer(plan.Action, old.Action)
			plan.TargetDate = prefer(plan.TargetDate, old.TargetDate)
			plan.PIC = prefer(plan.PIC, old.PIC)
			plan.FinalApprover = prefer(plan.FinalApprover, old.FinalApprover)
			plan.Evidence = prefer(plan.Evidence, old.Evidence)
			rest = have.ActionPlans[1:]
		}
		out.ActionPlans = append([]models.FindingActionPlan{plan}, rest...)
	}
	var actions []string
	for _, p := range out.ActionPlans {
		if a := strings.TrimSpace(p.Action); a != "" {
			actions = append(actions, a)
		}
	}
	if len(actions) > 0 {
		out.Action = strings.Join(actions, "\n")
	} else {
		out.Action = prefer(aoi.Action, have.Action)
	}
	return out
}
