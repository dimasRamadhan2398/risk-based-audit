package models

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type TeamMember struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

type ActivityItem struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type WorkingPaperHeader struct {
	ID                 uuid.UUID      `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	AssignmentLetterID string         `gorm:"type:varchar(100);index" json:"assignmentLetterId"`
	AuditPurpose       string         `gorm:"type:text" json:"auditPurpose"`
	BusinessProcess    string         `gorm:"type:varchar(255)" json:"businessProcess"`
	Period             string         `gorm:"type:varchar(100)" json:"period"`
	Location           string         `gorm:"type:varchar(255)" json:"location"`
	TeamMembers        []TeamMember   `gorm:"serializer:json" json:"teamMembers"`
	Activities         []ActivityItem `gorm:"serializer:json" json:"activities"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
	DeletedAt          gorm.DeletedAt `gorm:"index" json:"-"`
}

func (WorkingPaperHeader) TableName() string {
	return "working_paper_headers"
}

// BeforeCreate fills an empty audit purpose and team from the linked
// Assignment Letter. Updates go through the generic crud handler, which
// writes a column map; a BeforeUpdate hook only sees the stored record there
// and cannot change what is written, so the update-time sync lives in
// controllers/working_paper (SyncHeaderOnUpdate).
func (w *WorkingPaperHeader) BeforeCreate(tx *gorm.DB) error {
	w.syncFromAssignmentLetter(tx)
	return nil
}

// AfterFind shows the linked letter's audit purpose for headers stored
// without one (older records, or saved before the letter had a purpose).
// Nothing is written back.
func (w *WorkingPaperHeader) AfterFind(tx *gorm.DB) error {
	if strings.TrimSpace(w.AuditPurpose) != "" || strings.TrimSpace(w.AssignmentLetterID) == "" {
		return nil
	}
	if st, ok := FindAssignmentLetter(tx, w.AssignmentLetterID); ok {
		w.AuditPurpose = st.EffectiveAuditPurpose()
	}
	return nil
}

func (w *WorkingPaperHeader) syncFromAssignmentLetter(tx *gorm.DB) {
	st, ok := FindAssignmentLetter(tx, w.AssignmentLetterID)
	if ok {
		if strings.TrimSpace(w.AuditPurpose) == "" {
			w.AuditPurpose = st.EffectiveAuditPurpose()
		}
		if len(w.TeamMembers) == 0 && len(st.MembersList) > 0 {
			members := make([]TeamMember, 0, len(st.MembersList))
			for idx, m := range st.MembersList {
				members = append(members, TeamMember{
					ID:   time.Now().UnixMilli() + int64(idx),
					Name: m.Name,
					Role: m.Role,
				})
			}
			w.TeamMembers = members
		}
	}
}

type WorkingPaperRisk struct {
	ID                 uuid.UUID      `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	WorkingPaperID     string         `gorm:"type:varchar(100);index" json:"workingPaperId"` // Link back if needed, or assignment letter ID
	Risk               string         `gorm:"type:text" json:"risk"`
	Taxonomy           string         `gorm:"type:varchar(100)" json:"taxonomy"`
	RiskLevel          string         `gorm:"type:varchar(50)" json:"riskLevel"`
	ControlDescription string         `gorm:"type:text" json:"controlDescription"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
	DeletedAt          gorm.DeletedAt `gorm:"index" json:"-"`
}

func (WorkingPaperRisk) TableName() string {
	return "working_paper_risks"
}

type SampleDoc struct {
	ID                int64  `json:"id"`
	FieldworkDocument string `json:"fieldworkDocument,omitempty"`
	Document          string `json:"document"`
	Step1             string `json:"step1,omitempty"`
	Step2             string `json:"step2,omitempty"`
	Step3             string `json:"step3,omitempty"`
	L1                any    `json:"l1"`
	L2                any    `json:"l2"`
	L3                any    `json:"l3"`
}

// UnmarshalJSON handles flexible parsing of L1, L2, L3 which can be boolean, string ("Pass"/"Fail"), or nil
func (s *SampleDoc) UnmarshalJSON(data []byte) error {
	type Alias SampleDoc
	aux := &struct {
		L1 any `json:"l1"`
		L2 any `json:"l2"`
		L3 any `json:"l3"`
		*Alias
	}{
		Alias: (*Alias)(s),
	}

	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}

	parseResult := func(val any) any {
		if val == nil {
			return nil
		}
		switch v := val.(type) {
		case bool:
			return v
		case string:
			lower := strings.ToLower(strings.TrimSpace(v))
			if lower == "pass" || lower == "true" {
				return true
			}
			if lower == "fail" || lower == "false" {
				return false
			}
			return v
		default:
			return v
		}
	}

	s.L1 = parseResult(aux.L1)
	s.L2 = parseResult(aux.L2)
	s.L3 = parseResult(aux.L3)
	return nil
}

type WorkingPaperSample struct {
	ID             uuid.UUID      `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	WorkingPaperID string         `gorm:"type:varchar(100);index" json:"workingPaperId"`
	Population     *string        `gorm:"type:varchar(255)" json:"population"`
	SampleSize     *int           `gorm:"type:int" json:"sampleSize"`
	Samples        []SampleDoc    `gorm:"serializer:json" json:"samples"`
	Conclusion     string         `gorm:"type:text" json:"conclusion"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	DeletedAt      gorm.DeletedAt `gorm:"index" json:"-"`
}

func (w *WorkingPaperSample) UnmarshalJSON(data []byte) error {
	type Alias WorkingPaperSample
	aux := &struct {
		Population interface{} `json:"population"`
		*Alias
	}{
		Alias: (*Alias)(w),
	}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if aux.Population != nil {
		switch v := aux.Population.(type) {
		case string:
			w.Population = &v
		case float64:
			str := fmt.Sprintf("%.0f", v)
			w.Population = &str
		case int:
			str := fmt.Sprintf("%d", v)
			w.Population = &str
		default:
			str := fmt.Sprintf("%v", v)
			w.Population = &str
		}
	} else {
		w.Population = nil
	}
	return nil
}

func (WorkingPaperSample) TableName() string {
	return "working_paper_samples"
}

type RootCauseItem struct {
	ID     int64  `json:"id"`
	Method string `json:"method"`
	W1     string `json:"w1"`
	W2     string `json:"w2"`
	W3     string `json:"w3"`
}

type WorkingPaperRecommendation struct {
	ID             int64  `json:"id"`
	Recommendation string `json:"recommendation"`
}

type WorkingPaperCause struct {
	ID                   uuid.UUID                    `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	WorkingPaperID       string                       `gorm:"type:varchar(100);index" json:"workingPaperId"`
	Condition            string                       `gorm:"type:text" json:"condition"`
	RiskEvent            string                       `gorm:"type:text" json:"riskEvent"`
	Cause                string                       `gorm:"type:text" json:"cause"`
	RiskLevel            string                       `gorm:"type:varchar(50)" json:"riskLevel"`
	MitigationPlanOption string                       `gorm:"type:text" json:"mitigationPlanOption"`
	Criteria             string                       `gorm:"type:text" json:"criteria"`
	Impact               string                       `gorm:"type:text" json:"impact"`
	RootCause            []RootCauseItem              `gorm:"serializer:json" json:"rootCause"`
	Recommendations      []WorkingPaperRecommendation `gorm:"serializer:json" json:"recommendations"`
	AuditeeResponse      string                       `gorm:"type:text" json:"auditeeResponse"`
	ActionPlan           string                       `gorm:"type:text" json:"actionPlan"`
	TargetDate           string                       `gorm:"type:varchar(100)" json:"targetDate"`
	ActionEvidence       string                       `gorm:"type:text" json:"actionEvidence"`
	PIC                  string                       `gorm:"type:varchar(200)" json:"pic"`
	FinalApprover        string                       `gorm:"type:varchar(200)" json:"finalApprover"`
	EvidenceFile         string                       `gorm:"type:varchar(255)" json:"evidenceFile"`

	// PICEmployeeCode and FinalApproverEmployeeCode are master employees'
	// employee_code (= users.employee_id of their login). PIC and
	// FinalApprover stay as the display strings.
	PICEmployeeCode           string `gorm:"column:pic_employee_code;type:varchar(64)" json:"picEmployeeCode"`
	FinalApproverEmployeeCode string `gorm:"type:varchar(64);index" json:"finalApproverEmployeeCode"`

	// Approval fields are server-owned (see controllers/working_paper)
	ApprovalStatus    string     `gorm:"type:varchar(30);not null;default:'DRAFT';index" json:"approvalStatus"`
	ApprovalNote      string     `gorm:"type:text" json:"approvalNote"`
	SubmittedAt       *time.Time `json:"submittedAt"`
	SubmittedBy       string     `gorm:"type:varchar(200)" json:"submittedBy"`
	SubmittedByUserID string     `gorm:"type:varchar(64)" json:"-"`
	DecidedAt         *time.Time `json:"decidedAt"`
	DecidedBy         string     `gorm:"type:varchar(200)" json:"decidedBy"`

	// Not columns: filled on read (AttachCauseEvidences, per caller)
	CanApprove bool                        `gorm:"-" json:"canApprove"`
	Evidences  []WorkingPaperCauseEvidence `gorm:"-" json:"evidences"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

func (WorkingPaperCause) TableName() string {
	return "working_paper_causes"
}

// AOI approval states (WorkingPaperCause.ApprovalStatus)
const (
	AOIStatusDraft           = "DRAFT"
	AOIStatusPendingApproval = "PENDING_APPROVAL"
	AOIStatusApproved        = "APPROVED"
	AOIStatusRejected        = "REJECTED"
)

// IsApproved reports whether the AOI may feed an audit result report
func (w WorkingPaperCause) IsApproved() bool {
	return w.ApprovalStatus == AOIStatusApproved
}

// ActionEvidenceText is the "evidence" of the AOI's action plan: the names of
// its action evidence files, else the legacy free text. Evidences must have
// been attached.
func (w WorkingPaperCause) ActionEvidenceText() string {
	var names []string
	for _, e := range w.Evidences {
		if e.Kind == EvidenceKindAction {
			names = append(names, e.FileName)
		}
	}
	if len(names) > 0 {
		return strings.Join(names, ", ")
	}
	return strings.TrimSpace(w.ActionEvidence)
}

// Evidence kinds of an AOI
const (
	EvidenceKindCondition = "condition"
	EvidenceKindAction    = "action"
)

// WorkingPaperCauseEvidence is one uploaded evidence file of an AOI. Deleting
// is a soft delete and the file stays on disk (audit evidence retention).
type WorkingPaperCauseEvidence struct {
	ID                  uuid.UUID      `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	WorkingPaperCauseID uuid.UUID      `gorm:"type:uuid;not null;index" json:"-"`
	Kind                string         `gorm:"type:varchar(20);not null" json:"kind"`
	FileName            string         `gorm:"type:varchar(255);not null" json:"fileName"`
	StoredName          string         `gorm:"type:varchar(255);not null" json:"-"`
	ContentType         string         `gorm:"type:varchar(150)" json:"-"`
	FileSize            int64          `json:"fileSize"`
	UploadedBy          string         `gorm:"type:varchar(200)" json:"uploadedBy"`
	UploadedByUserID    string         `gorm:"type:varchar(64)" json:"-"`
	UploadedAt          time.Time      `json:"uploadedAt"`
	DeletedAt           gorm.DeletedAt `gorm:"index" json:"-"`
}

func (WorkingPaperCauseEvidence) TableName() string {
	return "working_paper_cause_evidences"
}

// AttachCauseEvidences fills Evidences of every cause (an empty list when it
// has none) with one query.
func AttachCauseEvidences(db *gorm.DB, causes []WorkingPaperCause) error {
	if len(causes) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(causes))
	for i := range causes {
		ids[i] = causes[i].ID
	}
	var rows []WorkingPaperCauseEvidence
	if err := db.Where("working_paper_cause_id IN ?", ids).Order("uploaded_at ASC").Order("id ASC").Find(&rows).Error; err != nil {
		return err
	}
	byCause := map[uuid.UUID][]WorkingPaperCauseEvidence{}
	for _, r := range rows {
		byCause[r.WorkingPaperCauseID] = append(byCause[r.WorkingPaperCauseID], r)
	}
	for i := range causes {
		causes[i].Evidences = byCause[causes[i].ID]
		if causes[i].Evidences == nil {
			causes[i].Evidences = []WorkingPaperCauseEvidence{}
		}
	}
	return nil
}

type WorkingPaperPlan struct {
	ID                uuid.UUID      `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	WorkingPaperID    string         `gorm:"type:varchar(100);index" json:"workingPaperId"`
	Recommendation    string         `gorm:"type:text" json:"recommendation"`
	Response          string         `gorm:"type:text" json:"response"`
	ActionDescription string         `gorm:"type:text" json:"actionDescription"`
	PIC               string         `gorm:"type:varchar(200)" json:"pic"`
	PeriodAction      string         `gorm:"type:varchar(100)" json:"periodAction"`
	CreatedAt         time.Time      `json:"created_at"`
	UpdatedAt         time.Time      `json:"updated_at"`
	DeletedAt         gorm.DeletedAt `gorm:"index" json:"-"`
}

func (WorkingPaperPlan) TableName() string {
	return "working_paper_plans"
}

// Keep original WorkingPaper struct as well
type WorkingPaper struct {
	ID             uuid.UUID      `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	ActivityPlanID uuid.UUID      `gorm:"type:uuid;not null;index" json:"activity_plan_id"`
	ActivityPlan   AuditActivity  `gorm:"foreignKey:ActivityPlanID" json:"activity_plan"`
	PreparedByID   uuid.UUID      `gorm:"type:uuid;not null" json:"prepared_by_id"`
	ReviewedByID   *uuid.UUID     `gorm:"type:uuid" json:"reviewed_by_id"`
	PaperCode      string         `gorm:"type:varchar(50);uniqueIndex;not null" json:"paper_code"`
	Title          string         `gorm:"type:varchar(255);not null" json:"title"`
	Methodology    string         `gorm:"type:text" json:"methodology"`
	TestResults    string         `gorm:"type:text" json:"test_results"`
	Conclusion     string         `gorm:"type:text" json:"conclusion"`
	RiskID         *uuid.UUID     `gorm:"type:uuid" json:"risk_id"`
	ControlID      *uuid.UUID     `gorm:"type:uuid" json:"control_id"`
	Status         string         `gorm:"type:varchar(50);default:'DRAFT'" json:"status"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	DeletedAt      gorm.DeletedAt `gorm:"index" json:"-"`
}
