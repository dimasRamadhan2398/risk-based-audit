package models

import (
	"time"

	"github.com/google/uuid"
)

// AuditResultReportAOISnapshot freezes the AOIs an approved audit result report
// is exported from, so later AOI changes never change its Word document.
type AuditResultReportAOISnapshot struct {
	AuditResultReportID uuid.UUID `gorm:"type:uuid;primaryKey"`
	// AssignmentLetterID is the report's letter reference at capture time
	AssignmentLetterID string `gorm:"type:varchar(100)"`
	// IncludeUnapproved is set for reports approved before AOI approval
	// existed: their document shows every AOI, whatever its status.
	IncludeUnapproved bool
	// Causes are all AOIs of the letter, in creation order, with their evidence
	Causes     []WorkingPaperCause `gorm:"serializer:json"`
	CapturedAt time.Time
}

func (AuditResultReportAOISnapshot) TableName() string {
	return "audit_result_report_aoi_snapshots"
}
