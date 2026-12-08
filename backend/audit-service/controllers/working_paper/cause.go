package workingpaper

// AOI (working paper cause) approval. Every AOI is approved by its Final
// Approver before it can go into an audit result report:
//
//	DRAFT|REJECTED --submit--> PENDING_APPROVAL --approve--> APPROVED
//	                           PENDING_APPROVAL --reject---> REJECTED
//	APPROVED --edit or evidence change--> DRAFT
//
// While PENDING_APPROVAL the AOI and its evidence cannot change. Only the user
// whose token employee_code is the AOI's final approver may decide, never the
// submitter, and no role bypasses that.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"audit-service/models"
	"audit-service/pkg/authclient"
	apperrors "audit-service/pkg/errors"
	"audit-service/pkg/logger"
	"audit-service/pkg/response"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DefaultEvidenceDir is where AOI evidence is stored. It is a private upload
// directory (pkg/safefile.PrivateDirs): only DownloadEvidence serves it.
const DefaultEvidenceDir = "./uploads/working-paper-evidence"

const maxApprovalNoteLen = 5000

// AccountLookup tells whether an employee code has an active login
type AccountLookup interface {
	AcceptanceSummary(ctx context.Context, authorization string, codes []string) ([]authclient.Acceptance, error)
}

// CauseController serves the AOI endpoints that the generic crud cannot
type CauseController struct {
	DB          *gorm.DB
	EvidenceDir string
	Accounts    AccountLookup
	Now         func() time.Time
}

// NewCauseController returns a controller using this stack's auth-service
func NewCauseController(db *gorm.DB) *CauseController {
	return &CauseController{DB: db, EvidenceDir: DefaultEvidenceDir, Accounts: authclient.New(), Now: time.Now}
}

type caller struct {
	userID, username, employeeCode string
}

func callerOf(c *gin.Context) caller {
	return caller{
		userID:       c.GetString("user_id"),
		username:     c.GetString("username"),
		employeeCode: strings.TrimSpace(c.GetString("employee_code")),
	}
}

func (a caller) name() string {
	if strings.TrimSpace(a.username) != "" {
		return a.username
	}
	return a.userID
}

func (a caller) isApprover(w *models.WorkingPaperCause) bool {
	return a.employeeCode != "" && a.employeeCode == strings.TrimSpace(w.FinalApproverEmployeeCode)
}

func (a caller) isSubmitter(w *models.WorkingPaperCause) bool {
	return a.userID != "" && a.userID == w.SubmittedByUserID
}

func (a caller) canApprove(w *models.WorkingPaperCause) bool {
	return w.ApprovalStatus == models.AOIStatusPendingApproval && a.isApprover(w) && !a.isSubmitter(w)
}

func invalidState(msg string) *apperrors.AppError {
	return &apperrors.AppError{Code: "INVALID_STATE", Message: msg, StatusCode: http.StatusConflict}
}

var errPending = invalidState("This AOI is waiting for approval and cannot be changed")

func respondError(c *gin.Context, err error, fallback string) {
	var appErr *apperrors.AppError
	switch {
	case errors.As(err, &appErr):
		response.Error(c, appErr.StatusCode, appErr.Code, appErr.Message, appErr.Details)
	case errors.Is(err, gorm.ErrRecordNotFound):
		response.NotFound(c, "WorkingPaperCause not found")
	default:
		logger.Error("AOI request failed", logger.LogField("error", err))
		response.InternalServerError(c, fallback)
	}
}

// lockCause reads the AOI and locks its row until the transaction ends
func lockCause(tx *gorm.DB, id uuid.UUID) (*models.WorkingPaperCause, error) {
	var w models.WorkingPaperCause
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&w, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &w, nil
}

// load returns the AOI of the :id parameter; false means a response was sent
func (ctl *CauseController) load(c *gin.Context) (*models.WorkingPaperCause, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.BadRequest(c, "Invalid WorkingPaperCause ID")
		return nil, false
	}
	var w models.WorkingPaperCause
	if err := ctl.DB.First(&w, "id = ?", id).Error; err != nil {
		respondError(c, err, "Failed to fetch WorkingPaperCause")
		return nil, false
	}
	return &w, true
}

// respondOne sends the stored AOI with its evidence and the caller's canApprove
func (ctl *CauseController) respondOne(c *gin.Context, id uuid.UUID, message string) {
	var w models.WorkingPaperCause
	if err := ctl.DB.First(&w, "id = ?", id).Error; err != nil {
		respondError(c, err, "Failed to fetch WorkingPaperCause")
		return
	}
	rows := []models.WorkingPaperCause{w}
	if err := ctl.decorate(callerOf(c), rows); err != nil {
		respondError(c, err, "Failed to fetch WorkingPaperCause")
		return
	}
	response.OK(c, message, rows[0])
}

func (ctl *CauseController) decorate(a caller, rows []models.WorkingPaperCause) error {
	if err := models.AttachCauseEvidences(ctl.DB, rows); err != nil {
		return err
	}
	for i := range rows {
		rows[i].CanApprove = a.canApprove(&rows[i])
	}
	return nil
}

// DecorateList is the crud.ItemsDecorator of GET /working-papers/causes
func (ctl *CauseController) DecorateList(c *gin.Context, items interface{}) (interface{}, error) {
	if rows, ok := items.(*[]models.WorkingPaperCause); ok {
		if err := ctl.decorate(callerOf(c), *rows); err != nil {
			return nil, err
		}
	}
	return items, nil
}

// Get answers GET /working-papers/causes/:id
func (ctl *CauseController) Get(c *gin.Context) {
	if w, ok := ctl.load(c); ok {
		ctl.respondOne(c, w.ID, "WorkingPaperCause fetched successfully")
	}
}

// PendingApproval lists the AOIs waiting for the calling user, oldest first
func (ctl *CauseController) PendingApproval(c *gin.Context) {
	a := callerOf(c)
	rows := []models.WorkingPaperCause{}
	if a.employeeCode != "" {
		if err := ctl.DB.
			Where("approval_status = ? AND final_approver_employee_code = ?", models.AOIStatusPendingApproval, a.employeeCode).
			Where("submitted_by_user_id <> ?", a.userID).
			Order("submitted_at ASC").Order("id ASC").Find(&rows).Error; err != nil {
			respondError(c, err, "Failed to fetch pending approvals")
			return
		}
		if err := ctl.decorate(a, rows); err != nil {
			respondError(c, err, "Failed to fetch pending approvals")
			return
		}
	}
	response.OK(c, "Pending approvals fetched successfully", gin.H{"items": rows, "total": len(rows)})
}

// serverFields are the JSON keys (lower case, no "_") clients cannot set
var serverFields = map[string]bool{
	"approvalstatus": true, "approvalnote": true, "submittedat": true, "submittedby": true,
	"submittedbyuserid": true, "decidedat": true, "decidedby": true, "canapprove": true,
	"evidences": true, "deletedat": true,
}

// IgnoreServerFields drops server-owned fields from a create or update body
func IgnoreServerFields() gin.HandlerFunc {
	return func(c *gin.Context) {
		body, err := io.ReadAll(c.Request.Body)
		if err != nil {
			response.BadRequest(c, "Failed to read request body")
			c.Abort()
			return
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(body, &fields) == nil && fields != nil {
			for key := range fields {
				k := strings.ToLower(strings.ReplaceAll(key, "_", ""))
				if serverFields[k] || (k == "id" && c.Request.Method == http.MethodPut) {
					delete(fields, key)
				}
			}
			if cleaned, err := json.Marshal(fields); err == nil {
				body = cleaned
			}
		}
		c.Request.Body = io.NopCloser(bytes.NewReader(body))
		c.Next()
	}
}

// PrepareCauseOnCreate is the before-create hook: a new AOI is a draft
func PrepareCauseOnCreate(_ *gorm.DB, entity interface{}) error {
	w, ok := entity.(*models.WorkingPaperCause)
	if !ok {
		return nil
	}
	w.PICEmployeeCode = strings.TrimSpace(w.PICEmployeeCode)
	w.FinalApproverEmployeeCode = strings.TrimSpace(w.FinalApproverEmployeeCode)
	w.ApprovalStatus = models.AOIStatusDraft
	w.ApprovalNote, w.SubmittedBy, w.SubmittedByUserID, w.DecidedBy = "", "", "", ""
	w.SubmittedAt, w.DecidedAt = nil, nil
	w.CanApprove = false
	w.Evidences = []models.WorkingPaperCauseEvidence{}
	return nil
}

// draftColumns return an AOI to DRAFT
func draftColumns() map[string]interface{} {
	return map[string]interface{}{
		"approval_status": models.AOIStatusDraft, "approval_note": "",
		"submitted_at": nil, "submitted_by": "", "submitted_by_user_id": "",
		"decided_at": nil, "decided_by": "",
	}
}

// PrepareCauseOnUpdate is the before-update hook: 409 while waiting for
// approval, and an edit of an approved AOI returns it to DRAFT
func PrepareCauseOnUpdate(tx *gorm.DB, existing interface{}, cols map[string]interface{}) error {
	w, ok := existing.(*models.WorkingPaperCause)
	if !ok {
		return nil
	}
	current, err := lockCause(tx, w.ID)
	if err != nil {
		return err
	}
	if current.ApprovalStatus == models.AOIStatusPendingApproval {
		return errPending
	}
	for col := range draftColumns() {
		delete(cols, col)
	}
	delete(cols, "id")
	delete(cols, "deleted_at")
	for _, col := range []string{"pic_employee_code", "final_approver_employee_code"} {
		if s, ok := cols[col].(string); ok {
			cols[col] = strings.TrimSpace(s)
		}
	}
	if current.ApprovalStatus == models.AOIStatusApproved && len(cols) > 0 {
		for col, v := range draftColumns() {
			cols[col] = v
		}
	}
	return nil
}

// AttachAfterWrite puts the evidence list on the AOI an update responds with
func AttachAfterWrite(tx *gorm.DB, entity interface{}) error {
	w, ok := entity.(*models.WorkingPaperCause)
	if !ok {
		return nil
	}
	rows := []models.WorkingPaperCause{*w}
	if err := models.AttachCauseEvidences(tx, rows); err != nil {
		return err
	}
	w.Evidences = rows[0].Evidences
	return nil
}

// Delete soft-deletes an AOI that is not waiting for approval
func (ctl *CauseController) Delete(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.BadRequest(c, "Invalid WorkingPaperCause ID")
		return
	}
	err = ctl.DB.Transaction(func(tx *gorm.DB) error {
		w, err := lockCause(tx, id)
		if err != nil {
			return err
		}
		if w.ApprovalStatus == models.AOIStatusPendingApproval {
			return errPending
		}
		return tx.Delete(w).Error
	})
	if err != nil {
		respondError(c, err, "Failed to delete WorkingPaperCause")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "WorkingPaperCause deleted successfully"})
}

func unprocessable(c *gin.Context, code, msg string) {
	response.Error(c, http.StatusUnprocessableEntity, code, msg, "")
}

// Submit sends a DRAFT or REJECTED AOI to its Final Approver
func (ctl *CauseController) Submit(c *gin.Context) {
	a := callerOf(c)
	w, ok := ctl.load(c)
	if !ok {
		return
	}
	if w.ApprovalStatus != models.AOIStatusDraft && w.ApprovalStatus != models.AOIStatusRejected {
		respondError(c, invalidState("Only a draft or rejected AOI can be submitted; this one is "+w.ApprovalStatus), "")
		return
	}
	approver := strings.TrimSpace(w.FinalApproverEmployeeCode)
	if approver == "" {
		unprocessable(c, "APPROVER_REQUIRED", "Select a Final Approver before submitting the AOI")
		return
	}
	if approver == a.employeeCode {
		unprocessable(c, "SELF_APPROVAL", "You are the Final Approver of this AOI, so someone else has to submit it")
		return
	}

	accounts, err := ctl.Accounts.AcceptanceSummary(c.Request.Context(), c.GetHeader("Authorization"), []string{approver})
	if err != nil {
		var status *authclient.StatusError
		if errors.As(err, &status) && status.Status == http.StatusForbidden {
			response.Forbidden(c, "Your role cannot submit AOIs for approval")
			return
		}
		logger.Warn("AOI submit: cannot check the approver's account", logger.LogField("error", err))
		response.Error(c, http.StatusServiceUnavailable, "APPROVER_CHECK_UNAVAILABLE", "The Final Approver's account could not be checked right now. Please try again.", "")
		return
	}
	linked := false
	for _, acc := range accounts {
		linked = linked || (acc.EmployeeCode == approver && acc.HasUser)
	}
	if !linked {
		unprocessable(c, "APPROVER_HAS_NO_LOGIN", "The Final Approver has no active login linked to their employee record. Ask an administrator to create or link the account, or pick another approver.")
		return
	}

	cols := draftColumns()
	cols["approval_status"] = models.AOIStatusPendingApproval
	cols["submitted_at"] = ctl.Now().UTC()
	cols["submitted_by"] = a.name()
	cols["submitted_by_user_id"] = a.userID
	// Conditional: the AOI must still be what was just checked
	res := ctl.DB.Model(&models.WorkingPaperCause{}).
		Where("id = ? AND approval_status = ? AND final_approver_employee_code = ?", w.ID, w.ApprovalStatus, w.FinalApproverEmployeeCode).
		Updates(cols)
	if res.Error != nil {
		respondError(c, res.Error, "Failed to submit the AOI")
		return
	}
	if res.RowsAffected == 0 {
		respondError(c, invalidState("The AOI was changed in the meantime. Reload and try again."), "")
		return
	}
	ctl.respondOne(c, w.ID, "AOI submitted for approval")
}

// Approve approves a pending AOI and writes it into the letter's draft reports
func (ctl *CauseController) Approve(c *gin.Context) { ctl.decide(c, true) }

// Reject returns a pending AOI to its authors with a note
func (ctl *CauseController) Reject(c *gin.Context) { ctl.decide(c, false) }

func (ctl *CauseController) decide(c *gin.Context, approve bool) {
	a := callerOf(c)
	const onlyApprover = "Only the Final Approver of this AOI can approve or reject it"
	if a.employeeCode == "" {
		response.Forbidden(c, onlyApprover+". Your session has no linked employee record; sign in again if it was linked recently.")
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	if err := c.ShouldBindJSON(&body); err != nil && !errors.Is(err, io.EOF) {
		response.BadRequest(c, "Invalid request body")
		return
	}
	note := strings.TrimSpace(body.Note)
	if len([]rune(note)) > maxApprovalNoteLen {
		response.BadRequest(c, "The note is too long")
		return
	}

	w, ok := ctl.load(c)
	if !ok {
		return
	}
	if !a.isApprover(w) {
		response.Forbidden(c, onlyApprover)
		return
	}
	if a.isSubmitter(w) {
		response.Forbidden(c, "You cannot approve or reject an AOI you submitted yourself")
		return
	}
	if !approve && note == "" {
		response.BadRequest(c, "A note is required when rejecting an AOI")
		return
	}
	if w.ApprovalStatus != models.AOIStatusPendingApproval {
		respondError(c, invalidState("This AOI is not waiting for approval; it is "+w.ApprovalStatus), "")
		return
	}

	status, message := models.AOIStatusRejected, "AOI rejected"
	if approve {
		status, message = models.AOIStatusApproved, "AOI approved"
	}
	now := ctl.Now().UTC()
	err := ctl.DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&models.WorkingPaperCause{}).
			Where("id = ? AND approval_status = ? AND final_approver_employee_code = ?", w.ID, models.AOIStatusPendingApproval, w.FinalApproverEmployeeCode).
			Updates(map[string]interface{}{
				"approval_status": status, "approval_note": note,
				"decided_at": now, "decided_by": a.name(),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return invalidState("The AOI was changed in the meantime. Reload and try again.")
		}
		if !approve {
			return nil
		}
		return upsertIntoDraftReports(tx, w.ID, now)
	})
	if err != nil {
		respondError(c, err, "Failed to save the decision")
		return
	}
	ctl.respondOne(c, w.ID, message)
}
