package workingpaper

import (
	"errors"
	"os"

	ctrlATR "audit-service/controllers/action_taken_report"
	"audit-service/models"
	"audit-service/pkg/middleware"
	"audit-service/pkg/response"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// changeEvidence runs write on a locked AOI: 409 while it waits for approval,
// and an approved AOI returns to DRAFT
func (ctl *CauseController) changeEvidence(causeID uuid.UUID, write func(tx *gorm.DB) error) error {
	return ctl.DB.Transaction(func(tx *gorm.DB) error {
		w, err := lockCause(tx, causeID)
		if err != nil {
			return err
		}
		if w.ApprovalStatus == models.AOIStatusPendingApproval {
			return errPending
		}
		if err := write(tx); err != nil {
			return err
		}
		if w.ApprovalStatus != models.AOIStatusApproved {
			return nil
		}
		return tx.Model(w).Updates(draftColumns()).Error
	})
}

// UploadEvidence stores a file (multipart "file") of "kind" condition|action,
// under the Action Taken Report evidence rules
func (ctl *CauseController) UploadEvidence(c *gin.Context) {
	a := callerOf(c)
	w, ok := ctl.load(c)
	if !ok {
		return
	}
	if w.ApprovalStatus == models.AOIStatusPendingApproval {
		respondError(c, errPending, "")
		return
	}
	id := uuid.New()
	file, ok := ctrlATR.ReceiveEvidence(c, ctl.EvidenceDir, ctrlATR.DefaultMaxEvidenceBytes, id, "AOI evidence")
	if !ok {
		return
	}
	kind := c.PostForm("kind")
	if kind != models.EvidenceKindCondition && kind != models.EvidenceKindAction {
		_ = os.Remove(file.Path)
		response.BadRequest(c, `kind must be "condition" or "action"`)
		return
	}
	err := ctl.changeEvidence(w.ID, func(tx *gorm.DB) error {
		return tx.Create(&models.WorkingPaperCauseEvidence{
			ID:                  id,
			WorkingPaperCauseID: w.ID,
			Kind:                kind,
			FileName:            file.Name,
			StoredName:          file.StoredName,
			ContentType:         file.ContentType,
			FileSize:            file.Size,
			UploadedBy:          a.name(),
			UploadedByUserID:    a.userID,
			UploadedAt:          ctl.Now().UTC(),
		}).Error
	})
	if err != nil {
		_ = os.Remove(file.Path)
		respondError(c, err, "Failed to save the evidence record")
		return
	}
	ctl.respondOne(c, w.ID, "Evidence uploaded")
}

// findEvidence returns the evidence of the :evidenceId parameter belonging to
// the AOI; false means a response was sent
func (ctl *CauseController) findEvidence(c *gin.Context, causeID uuid.UUID) (*models.WorkingPaperCauseEvidence, bool) {
	id, err := uuid.Parse(c.Param("evidenceId"))
	if err != nil {
		response.BadRequest(c, "Invalid evidence ID")
		return nil, false
	}
	var ev models.WorkingPaperCauseEvidence
	err = ctl.DB.Where("id = ? AND working_paper_cause_id = ?", id, causeID).First(&ev).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		response.NotFound(c, "Evidence not found")
		return nil, false
	}
	if err != nil {
		respondError(c, err, "Failed to fetch evidence")
		return nil, false
	}
	return &ev, true
}

// DownloadEvidence sends an evidence file. Like the working paper itself it is
// readable by any signed-in user; a VIEWER-only account gets no files except as
// the AOI's Final Approver.
func (ctl *CauseController) DownloadEvidence(c *gin.Context) {
	a := callerOf(c)
	viewer := middleware.IsViewerOnly(c)
	const denied = "Viewer accounts cannot access files or exports"
	if viewer && a.employeeCode == "" {
		response.Forbidden(c, denied)
		return
	}
	w, ok := ctl.load(c)
	if !ok {
		return
	}
	if viewer && !a.isApprover(w) {
		response.Forbidden(c, denied)
		return
	}
	if ev, ok := ctl.findEvidence(c, w.ID); ok {
		ctrlATR.SendEvidence(c, ctl.EvidenceDir, ev.StoredName, ev.FileName)
	}
}

// DeleteEvidence removes an evidence file from its AOI (soft delete)
func (ctl *CauseController) DeleteEvidence(c *gin.Context) {
	w, ok := ctl.load(c)
	if !ok {
		return
	}
	if w.ApprovalStatus == models.AOIStatusPendingApproval {
		respondError(c, errPending, "")
		return
	}
	ev, ok := ctl.findEvidence(c, w.ID)
	if !ok {
		return
	}
	if err := ctl.changeEvidence(w.ID, func(tx *gorm.DB) error { return tx.Delete(ev).Error }); err != nil {
		respondError(c, err, "Failed to delete the evidence")
		return
	}
	ctl.respondOne(c, w.ID, "Evidence deleted")
}
