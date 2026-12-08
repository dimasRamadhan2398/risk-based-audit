package routes

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	ctrlFindings "audit-service/controllers/findings"
	"audit-service/models"
	"audit-service/pkg/docxbuilder"
	apperrors "audit-service/pkg/errors"
	lhasnapshot "audit-service/services/lha_snapshot"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// beforeReportCreate is the before-create hook of POST /audit-result-reports
func beforeReportCreate(tx *gorm.DB, entity interface{}) error {
	if err := models.ApplyLetterDepartmentOnCreate(tx, entity); err != nil {
		return err
	}
	report, ok := entity.(*models.AuditResultReport)
	if !ok {
		return nil
	}
	return refuseUnapprovedAOIs(tx, report.AssignmentLetterID, report.Findings, nil)
}

// beforeReportUpdate is the before-update hook of PUT /audit-result-reports/:id
func beforeReportUpdate(tx *gorm.DB, existing interface{}, cols map[string]interface{}) error {
	report, ok := existing.(*models.AuditResultReport)
	if !ok {
		return nil
	}
	// An approved report without a snapshot is frozen before it is changed
	if err := lhasnapshot.EnsureFrozen(tx, report); err != nil {
		return err
	}
	if err := models.ApplyLetterDepartmentOnUpdate(tx, existing, cols); err != nil {
		return err
	}
	raw, ok := cols["findings"].([]byte)
	if !ok {
		return nil
	}
	var incoming []models.AuditReportFinding
	if err := json.Unmarshal(raw, &incoming); err != nil {
		return nil // rejected by the model's own decoding
	}
	ref := report.AssignmentLetterID
	if s, ok := cols["assignment_letter_id"].(string); ok {
		ref = s
	}
	return refuseUnapprovedAOIs(tx, ref, incoming, report.Findings)
}

// refuseUnapprovedAOIs keeps AOI content that is not approved out of a report.
// Only findings being added are checked: what a report already stores can be
// saved again. A finding comes from an AOI when it carries sourceCauseId, or is
// labelled as coming from the working paper and is titled like an AOI.
func refuseUnapprovedAOIs(tx *gorm.DB, letterRef string, incoming, stored []models.AuditReportFinding) error {
	ids, titles := map[string]bool{}, map[string]bool{}
	for _, f := range stored {
		if f.ID != "" {
			ids[strings.ToLower(f.ID)] = true
		}
		titles[docxbuilder.RiskKey(f.Title)] = true
	}

	var causes []models.WorkingPaperCause
	loaded := false
	for _, f := range incoming {
		if (f.ID != "" && ids[strings.ToLower(f.ID)]) || titles[docxbuilder.RiskKey(f.Title)] {
			continue
		}
		refused := false
		switch {
		case f.SourceCauseID != "":
			var n int64
			if id, err := uuid.Parse(f.SourceCauseID); err == nil {
				if err := tx.Model(&models.WorkingPaperCause{}).
					Where("id = ? AND approval_status = ?", id, models.AOIStatusApproved).Count(&n).Error; err != nil {
					return err
				}
			}
			refused = n == 0
		case f.Source == ctrlFindings.SourceWorkingPaper:
			if !loaded {
				var err error
				if causes, err = lhasnapshot.LiveCauses(tx, letterRef); err != nil {
					return err
				}
				loaded = true
			}
			matched, approved := false, false
			for _, c := range causes {
				if docxbuilder.RiskKey(c.Condition) == docxbuilder.RiskKey(f.Title) {
					matched = true
					approved = approved || c.IsApproved()
				}
			}
			refused = matched && !approved
		}
		if refused {
			return &apperrors.AppError{
				Code:       "AOI_NOT_APPROVED",
				StatusCode: http.StatusUnprocessableEntity,
				Message:    fmt.Sprintf("Finding %q comes from an AOI that is not approved. Have its Final Approver approve it first, or remove the finding.", strings.TrimSpace(f.Title)),
			}
		}
	}
	return nil
}
