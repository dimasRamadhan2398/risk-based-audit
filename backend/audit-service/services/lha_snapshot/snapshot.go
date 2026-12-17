// Package lha_snapshot decides which AOIs (working paper causes) an audit result
// report (LHA) is exported from: the live ones while the report is not approved,
// and a copy frozen at approval once it is, so later AOI changes never change an
// approved report's document.
package lha_snapshot

import (
	"errors"
	"strings"
	"time"

	"audit-service/models"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LetterKeys returns the values working paper rows may hold for the letter ref
// names: ref itself plus the letter's number and UUID.
func LetterKeys(db *gorm.DB, ref string) ([]string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, nil
	}
	keys := []string{ref}
	letter, err := models.LookupAssignmentLetter(db, ref)
	if err != nil {
		return nil, err
	}
	if letter != nil {
		if letter.LetterNumber != "" && letter.LetterNumber != ref {
			keys = append(keys, letter.LetterNumber)
		}
		if letter.ID.String() != ref {
			keys = append(keys, letter.ID.String())
		}
	}
	return keys, nil
}

// LiveCauses returns every AOI of the letter in creation order, with evidence
func LiveCauses(db *gorm.DB, ref string) ([]models.WorkingPaperCause, error) {
	keys, err := LetterKeys(db, ref)
	if err != nil || len(keys) == 0 {
		return nil, err
	}
	var causes []models.WorkingPaperCause
	if err := db.Where("working_paper_id IN ?", keys).Order("created_at ASC").Order("id ASC").Find(&causes).Error; err != nil {
		return nil, err
	}
	if err := models.AttachCauseEvidences(db, causes); err != nil {
		return nil, err
	}
	return causes, nil
}

func find(db *gorm.DB, reportID uuid.UUID) (*models.AuditResultReportAOISnapshot, error) {
	var snap models.AuditResultReportAOISnapshot
	err := db.Where("audit_result_report_id = ?", reportID).Take(&snap).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &snap, nil
}

// capture freezes the current AOIs for report. replace overwrites an existing
// snapshot; otherwise the existing one is kept.
func capture(db *gorm.DB, report *models.AuditResultReport, includeUnapproved, replace bool) error {
	causes, err := LiveCauses(db, report.AssignmentLetterID)
	if err != nil {
		return err
	}
	snap := &models.AuditResultReportAOISnapshot{
		AuditResultReportID: report.ID,
		AssignmentLetterID:  report.AssignmentLetterID,
		IncludeUnapproved:   includeUnapproved,
		Causes:              causes,
		CapturedAt:          time.Now().UTC(),
	}
	onConflict := clause.OnConflict{Columns: []clause.Column{{Name: "audit_result_report_id"}}}
	if replace {
		onConflict.UpdateAll = true
	} else {
		onConflict.DoNothing = true
	}
	return db.Clauses(onConflict).Create(snap).Error
}

// EnsureFrozen freezes an already approved report that has no snapshot yet. Such
// a report was approved before AOI approval existed, so it keeps all its AOIs.
func EnsureFrozen(db *gorm.DB, report *models.AuditResultReport) error {
	if report == nil || report.ID == uuid.Nil || !models.IsLHAApproved(report.Status) {
		return nil
	}
	snap, err := find(db, report.ID)
	if err != nil || snap != nil {
		return err
	}
	return capture(db, report, true, false)
}

// Causes returns the AOIs report is exported from. includeUnapproved is true
// when AOIs that are not APPROVED are to be shown too (see EnsureFrozen).
func Causes(db *gorm.DB, report *models.AuditResultReport) (causes []models.WorkingPaperCause, includeUnapproved bool, err error) {
	if !models.IsLHAApproved(report.Status) {
		causes, err = LiveCauses(db, report.AssignmentLetterID)
		return causes, false, err
	}
	if err := EnsureFrozen(db, report); err != nil {
		return nil, false, err
	}
	snap, err := find(db, report.ID)
	if err != nil || snap == nil {
		return nil, false, err
	}
	return snap.Causes, snap.IncludeUnapproved, nil
}

// AfterReportWrite is run in the transaction that saved a report. Approving it
// freezes its AOIs (kept on later saves unless the letter changes); a report
// that leaves the approved state follows the live AOIs again.
func AfterReportWrite(tx *gorm.DB, entity interface{}) error {
	written, ok := entity.(*models.AuditResultReport)
	if !ok || written.ID == uuid.Nil {
		return nil
	}
	var report models.AuditResultReport
	if err := tx.First(&report, "id = ?", written.ID).Error; err != nil {
		return err
	}
	if !models.IsLHAApproved(report.Status) {
		return tx.Where("audit_result_report_id = ?", report.ID).Delete(&models.AuditResultReportAOISnapshot{}).Error
	}
	snap, err := find(tx, report.ID)
	if err != nil {
		return err
	}
	if snap != nil && snap.AssignmentLetterID == report.AssignmentLetterID {
		return nil
	}
	return capture(tx, &report, false, true)
}

// BackfillApproved freezes every approved report that has no snapshot yet and
// returns how many it froze. Idempotent.
func BackfillApproved(db *gorm.DB) (int, error) {
	var reports []models.AuditResultReport
	err := db.Select("id", "assignment_letter_id", "status").
		Where("UPPER(TRIM(status)) IN ?", models.LHAApprovedStatuses).
		Where("id NOT IN (?)", db.Model(&models.AuditResultReportAOISnapshot{}).Select("audit_result_report_id")).
		Find(&reports).Error
	if err != nil {
		return 0, err
	}
	for i := range reports {
		if err := EnsureFrozen(db, &reports[i]); err != nil {
			return i, err
		}
	}
	return len(reports), nil
}
