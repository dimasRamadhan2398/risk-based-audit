package routes

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	ctrlFindings "audit-service/controllers/findings"
	"audit-service/models"
	"audit-service/pkg/docxbuilder"
	"audit-service/pkg/logger"
	"audit-service/pkg/middleware"
	"audit-service/pkg/riskclient"
	atrsvc "audit-service/services/action_taken_report"
	activityplanform "audit-service/services/activity_plan_form"
	lhasnapshot "audit-service/services/lha_snapshot"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// riskProfileTimeout bounds the optional risk-service call of an LHA export
const riskProfileTimeout = 5 * time.Second

// loadLHAData reads what the LHA document of report is rendered from. Every
// query is limited to the report or its assignment letter.
func (h *RouteHandler) loadLHAData(c *gin.Context, report *models.AuditResultReport) (docxbuilder.LHAData, error) {
	db := h.db.WithContext(c.Request.Context())
	st := &models.AssignmentLetter{}
	wpHeader := &models.WorkingPaperHeader{}
	data := docxbuilder.LHAData{Report: report, Letter: st, WPHeader: wpHeader}

	// Child rows hold either the letter number or the letter UUID
	altIDs := []string{}
	if ref := strings.TrimSpace(report.AssignmentLetterID); ref != "" {
		altIDs = append(altIDs, ref)
		found, err := models.LookupAssignmentLetter(db, ref)
		if err != nil {
			return data, err
		}
		if found != nil {
			*st = *found
			if st.LetterNumber != "" && st.LetterNumber != ref {
				altIDs = append(altIDs, st.LetterNumber)
			}
			if st.ID.String() != ref {
				altIDs = append(altIDs, st.ID.String())
			}
		}
	}

	var testControls []models.FieldworkTestControl
	if len(altIDs) > 0 {
		// Creation order: derived findings pair causes with plans by position
		find := func(column string, dest interface{}) error {
			return db.Where(column+" IN ?", altIDs).Order("created_at ASC").Order("id ASC").Find(dest).Error
		}
		const byLetter, byPaper = "assignment_letter_id", "working_paper_id"
		for _, q := range []struct {
			column string
			dest   interface{}
		}{
			{byLetter, &data.Interviews},
			{byLetter, &data.Observations},
			{byLetter, &data.FieldworkDocs},
			{byLetter, &data.FieldworkSamples},
			{byLetter, &testControls},
			{byPaper, &data.WPRisks},
			{byPaper, &data.WPSamples},
			{byPaper, &data.WPPlans},
		} {
			if err := find(q.column, q.dest); err != nil {
				return data, err
			}
		}
		if err := db.Where("assignment_letter_id IN ?", altIDs).First(wpHeader).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return data, err
		}
		// Only papers explicitly tied to this assignment letter; never the whole tenant library.
		if err := db.Omit("file_content").Where("assignment_letter_id IN ?", altIDs).Order("created_at ASC").Find(&data.ImportedWPs).Error; err != nil {
			return data, err
		}
	}

	// AOIs: frozen for an approved report, else the live ones. Only approved
	// AOIs are shown, except in reports approved before AOI approval existed.
	causes, includeUnapproved, err := lhasnapshot.Causes(db, report)
	if err != nil {
		return data, err
	}
	for _, cause := range causes {
		if includeUnapproved || cause.IsApproved() {
			data.WPCauses = append(data.WPCauses, cause)
		}
	}

	if len(docxbuilder.PresentFindings(report.Findings)) == 0 {
		data.DerivedFindings = derivedReportFindings(ctrlFindings.LiveSources{
			Causes: causes, Plans: data.WPPlans, Risks: data.WPRisks, TestControls: testControls,
			IncludeUnapproved: includeUnapproved,
		})
	}

	if data.PKAT, err = loadLinkedPKAT(db, report, st, altIDs); err != nil {
		return data, err
	}

	// ATRs follow the ATR role matrix: without view-all, only the caller's own
	userID, _ := c.Get("user_id")
	uid, _ := userID.(string)
	actor := atrsvc.NewActor(uid, "", middleware.ContextRoles(c))
	data.ATRRestricted = !actor.Perms[atrsvc.PermViewAll]
	var atrs []models.ActionTakenReport
	if err := db.Preload("Evidence").Where("audit_result_report_id = ?", report.ID).Order("created_at ASC").Order("id ASC").Find(&atrs).Error; err != nil {
		return data, err
	}
	for i := range atrs {
		if actor.CanView(&atrs[i]) {
			data.ATRs = append(data.ATRs, atrs[i])
		}
	}

	if len(data.WPRisks) > 0 {
		ctx, cancel := context.WithTimeout(c.Request.Context(), riskProfileTimeout)
		defer cancel()
		crp, err := riskclient.NewFromEnv(&http.Client{Timeout: riskProfileTimeout}).ListRisks(ctx, c.GetHeader("Authorization"))
		if err != nil {
			// The document is still produced, without the matrix
			logger.Warn("LHA export: risk profile not available", logger.LogField("error", err))
		} else {
			data.RiskScores = matchRiskScores(data.WPRisks, crp, auditYear(report, st), auditDate(report, st), wpHeader.Location)
		}
	}
	return data, nil
}

func derivedReportFindings(src ctrlFindings.LiveSources) []models.AuditReportFinding {
	var out []models.AuditReportFinding
	for _, f := range ctrlFindings.Derive(src) {
		out = append(out, models.AuditReportFinding{
			Title: f.Title, Category: f.Category, Action: f.Action, Source: f.Source,
			Impact: f.Impact, Criteria: f.Criteria, RiskEvent: f.RiskEvent, Cause: f.Cause,
			RiskLevel: f.RiskLevel, MitigationPlanOption: f.MitigationPlanOption,
			Recommendations: f.Recommendations, AuditeeResponse: f.AuditeeResponse,
			RootCause: f.RootCause, ActionPlans: f.ActionPlans, SourceCauseID: f.SourceCauseID,
		})
	}
	return out
}

// loadLinkedPKAT follows the stored links to the annual plan: the report's own
// activity id, and the activity of the letter's audit execution
// (audit_executions.ref = letter). Nothing is matched by name here.
//
// The execution sync may have set activity_id from a title match, so a link of
// that kind into another year's plan than the letter's audit year is dropped.
func loadLinkedPKAT(db *gorm.DB, report *models.AuditResultReport, st *models.AssignmentLetter, altIDs []string) ([]docxbuilder.PKATLink, error) {
	var ids []uuid.UUID
	direct := map[uuid.UUID]bool{}
	if report.ActivityPlanID != nil && *report.ActivityPlanID != uuid.Nil {
		ids = append(ids, *report.ActivityPlanID)
		direct[*report.ActivityPlanID] = true
	}
	if len(altIDs) > 0 {
		var executions []models.AuditExecution
		if err := db.Where("ref IN ? AND activity_id IS NOT NULL", altIDs).Order("created_at ASC").Find(&executions).Error; err != nil {
			return nil, err
		}
		for _, e := range executions {
			ids = append(ids, *e.ActivityID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}

	var activities []models.AuditActivity
	if err := db.Where("id IN ?", ids).Order("created_at ASC").Order("id ASC").Find(&activities).Error; err != nil {
		return nil, err
	}
	letterYear, _ := strconv.Atoi(strings.TrimSpace(st.AuditYear))
	var out []docxbuilder.PKATLink
	for _, a := range activities {
		var plan models.AuditAnnual
		if err := db.First(&plan, "id = ?", a.AnnualPlanID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return nil, err
		}
		if !direct[a.ID] && letterYear > 0 && plan.Year != letterYear {
			continue
		}
		link := docxbuilder.PKATLink{Plan: plan, Activity: a}
		if a.AnnualActivityID != nil {
			if row, _, ok := activityplanform.NewPKAT(&plan).Row(*a.AnnualActivityID); ok {
				copied := *row
				link.Row = &copied
			}
		}
		out = append(out, link)
	}
	return out, nil
}

// auditDate is the date whose quarter the risk scores are read for
func auditDate(report *models.AuditResultReport, st *models.AssignmentLetter) time.Time {
	if st.LetterDate != nil {
		return *st.LetterDate
	}
	if report.ReportDate != nil {
		return *report.ReportDate
	}
	return time.Time{}
}

func auditYear(report *models.AuditResultReport, st *models.AssignmentLetter) int {
	if y, err := strconv.Atoi(strings.TrimSpace(st.AuditYear)); err == nil && y > 0 {
		return y
	}
	if d := auditDate(report, st); !d.IsZero() {
		return d.Year()
	}
	return 0
}

// matchRiskScores finds each working paper risk in the Corporate Risk Profile
// of the audit year. The working paper stores only the risk name (picked from
// that profile), so the match is by name. A name held by several locations is
// narrowed by the working paper location; if their scores still differ, no
// score is reported. The quarter is that of the audit date (or the last one of
// the year), else the nearest earlier quarter that has a score.
func matchRiskScores(wpRisks []models.WorkingPaperRisk, crp []riskclient.Risk, year int, date time.Time, location string) map[string]docxbuilder.RiskScore {
	out := map[string]docxbuilder.RiskScore{}
	if year <= 0 {
		return out
	}
	quarter := 4
	if date.Year() == year {
		quarter = (int(date.Month())-1)/3 + 1
	}

	type candidate struct {
		score docxbuilder.RiskScore
		here  bool
	}
	byName := map[string][]candidate{}
	for _, r := range crp {
		for _, a := range r.Assessments {
			if a.Year != year {
				continue
			}
			name := a.Name
			if strings.TrimSpace(name) == "" {
				name = r.Name
			}
			branch := a.Branch
			if branch == nil {
				branch = r.Branch
			}
			likelihood := []int{a.LikelihoodQ1, a.LikelihoodQ2, a.LikelihoodQ3, a.LikelihoodQ4}
			impact := []int{a.ImpactQ1, a.ImpactQ2, a.ImpactQ3, a.ImpactQ4}
			for q := quarter; q >= 1; q-- {
				if likelihood[q-1] > 0 && impact[q-1] > 0 {
					byName[docxbuilder.RiskKey(name)] = append(byName[docxbuilder.RiskKey(name)], candidate{
						score: docxbuilder.RiskScore{Likelihood: likelihood[q-1], Impact: impact[q-1], Period: fmt.Sprintf("%d Q%d", year, q)},
						here:  branch != nil && location != "" && strings.EqualFold(strings.TrimSpace(*branch), strings.TrimSpace(location)),
					})
					break
				}
			}
		}
	}

	for _, wr := range wpRisks {
		key := docxbuilder.RiskKey(wr.Risk)
		matches := byName[key]
		var local []candidate
		for _, m := range matches {
			if m.here {
				local = append(local, m)
			}
		}
		if len(local) > 0 {
			matches = local
		}
		if len(matches) == 0 {
			continue
		}
		agreed := true
		for _, m := range matches[1:] {
			if m.score.Likelihood != matches[0].score.Likelihood || m.score.Impact != matches[0].score.Impact {
				agreed = false
			}
		}
		if agreed {
			out[key] = matches[0].score
		}
	}
	return out
}
