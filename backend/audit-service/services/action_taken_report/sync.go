// Package action_taken_report keeps action taken reports (ATRs) in step with
// the audit result reports (LHAs) they follow up, and holds the ATR role
// matrix.
//
// One ATR exists per finding of an approved LHA. They are created by
// SyncFromReport, which the LHA create/update handlers run in the same
// transaction as the write, and by BackfillApprovedReports for LHAs approved
// before this existed.
package action_taken_report

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	gosync "sync"
	"time"

	"audit-service/models"
	pkgredis "audit-service/pkg/redis"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	webhookMu    gosync.RWMutex
	webhookDB    *gorm.DB
	webhookRedis *pkgredis.Client
)

// SetWebhookRuntime registers the DB and Redis handles used by
// NotifyAnomalyEngineAsync so ATR pushes include the live active ATR snapshot
// (needed when python-ai runs on a separate VPS) and invalidate the analytics
// anomaly cache right away.
func SetWebhookRuntime(db *gorm.DB, redisClient *pkgredis.Client) {
	webhookMu.Lock()
	webhookDB = db
	webhookRedis = redisClient
	webhookMu.Unlock()
}

type anomalyATRItem struct {
	ID                  string  `json:"id"`
	AuditResultReportID *string `json:"audit_result_report_id,omitempty"`
	ReportNumber        string  `json:"report_number"`
	ReportTitle         string  `json:"report_title"`
	Department          string  `json:"department"`
	FindingID           string  `json:"finding_id,omitempty"`
	FindingTitle        string  `json:"finding_title"`
	FindingCategory     string  `json:"finding_category"`
	Recommendation      string  `json:"recommendation"`
	ActionPlan          string  `json:"action_plan"`
	PICName             string  `json:"pic_name"`
	DueDate             *string `json:"due_date,omitempty"`
	Progress            int     `json:"progress"`
	Status              string  `json:"status"`
	IsOverdue           bool    `json:"is_overdue"`
	OverdueDays         int     `json:"overdue_days"`
	CreatedAt           string  `json:"created_at"`
	UpdatedAt           string  `json:"updated_at"`
}

type anomalyWebhookPayload struct {
	Trigger string           `json:"trigger"`
	Source  string           `json:"source"`
	Replace bool             `json:"replace,omitempty"`
	Items   []anomalyATRItem `json:"items,omitempty"`
}

func loadActiveATRWebhookItems(db *gorm.DB, now time.Time) ([]anomalyATRItem, error) {
	var rows []models.ActionTakenReport
	if err := db.Model(&models.ActionTakenReport{}).
		Order("updated_at DESC").Order("id ASC").
		Limit(500).
		Find(&rows).Error; err != nil {
		return nil, err
	}

	lhaIDs := make([]uuid.UUID, 0, len(rows))
	seenLHA := make(map[uuid.UUID]struct{}, len(rows))
	for i := range rows {
		if rows[i].AuditResultReportID != nil && *rows[i].AuditResultReportID != uuid.Nil {
			id := *rows[i].AuditResultReportID
			if _, ok := seenLHA[id]; !ok {
				seenLHA[id] = struct{}{}
				lhaIDs = append(lhaIDs, id)
			}
		}
	}

	lhaByID := make(map[uuid.UUID]models.AuditResultReport, len(lhaIDs))
	if len(lhaIDs) > 0 {
		var lhas []models.AuditResultReport
		if err := db.Select("id", "department", "report_title", "title").
			Where("id IN ?", lhaIDs).
			Find(&lhas).Error; err == nil {
			for i := range lhas {
				lhaByID[lhas[i].ID] = lhas[i]
			}
		}
	}

	items := make([]anomalyATRItem, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		isOverdue, overdueDays := models.ComputeATROverdue(r.DueDate, r.Status, now)
		item := anomalyATRItem{
			ID:              r.ID.String(),
			ReportNumber:    r.ReportNumber,
			ReportTitle:     r.ReportTitle,
			FindingID:       r.FindingID,
			FindingTitle:    r.FindingTitle,
			FindingCategory: r.FindingCategory,
			Recommendation:  r.Recommendation,
			ActionPlan:      r.ActionPlan,
			PICName:         r.PICName,
			Progress:        r.Progress,
			Status:          r.Status,
			IsOverdue:       isOverdue,
			OverdueDays:     overdueDays,
			CreatedAt:       r.CreatedAt.UTC().Format(time.RFC3339),
			UpdatedAt:       r.UpdatedAt.UTC().Format(time.RFC3339),
		}
		if r.AuditResultReportID != nil && *r.AuditResultReportID != uuid.Nil {
			s := r.AuditResultReportID.String()
			item.AuditResultReportID = &s
			if lha, ok := lhaByID[*r.AuditResultReportID]; ok {
				item.Department = strings.TrimSpace(lha.Department)
				if item.ReportTitle == "" {
					if strings.TrimSpace(lha.ReportTitle) != "" {
						item.ReportTitle = lha.ReportTitle
					} else {
						item.ReportTitle = lha.Title
					}
				}
			}
		}
		if r.DueDate != nil && !r.DueDate.IsZero() {
			s := models.ATRDueDate(r.DueDate.UTC()).Format("2006-01-02")
			item.DueDate = &s
		}
		items = append(items, item)
	}
	return items, nil
}

// PushAnomalySnapshot sends the current ATR snapshot to python-ai's
// /predict/anomaly/atr-webhook endpoint and invalidates the cached anomaly
// batch in Redis so analytics-service immediately serves updated findings.
func PushAnomalySnapshot(trigger string) error {
	if os.Getenv("DISABLE_AI_WEBHOOK") == "true" {
		return nil
	}

	baseURL := strings.TrimSpace(os.Getenv("PYTHON_AI_URL"))
	if baseURL == "" {
		if _, err := os.Stat("/.dockerenv"); err == nil {
			baseURL = "http://python-ai:8000"
		} else {
			baseURL = "http://localhost:8000"
		}
	}
	apiKey := strings.TrimSpace(os.Getenv("PYTHON_AI_API_KEY"))
	if apiKey == "" {
		apiKey = "dev-ai-api-key"
	}
	internalToken := strings.TrimSpace(os.Getenv("INTERNAL_RETRAIN_TOKEN"))
	if internalToken == "" {
		internalToken = "dev-internal-token"
	}

	webhookMu.RLock()
	db := webhookDB
	rc := webhookRedis
	webhookMu.RUnlock()

	bodyObj := anomalyWebhookPayload{
		Trigger: trigger,
		Source:  "audit-service",
	}
	if db != nil {
		items, err := loadActiveATRWebhookItems(db, time.Now().UTC())
		if err != nil {
			log.Printf("[ATR-Webhook] failed loading active ATR snapshot: %v", err)
		} else {
			bodyObj.Replace = true
			bodyObj.Items = items
		}
	}

	payload, err := json.Marshal(bodyObj)
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(baseURL, "/")+"/predict/anomaly/atr-webhook", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", apiKey)
	req.Header.Set("X-Internal-Token", internalToken)

	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("atr-webhook returned HTTP %d", resp.StatusCode)
	}

	if rc != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = rc.Del(ctx, "analytics:v2:batch:anomaly", "analytics:v1:batch:anomaly").Err()
	}
	return nil
}

// NotifyAnomalyEngineAsync fires a non-blocking webhook to python-ai so the
// Anomaly Detection RetrainScheduler immediately syncs ATR findings and
// queues a model retrain when findings are created or updated.
func NotifyAnomalyEngineAsync(trigger string) {
	if os.Getenv("DISABLE_AI_WEBHOOK") == "true" {
		return
	}
	go func() {
		if err := PushAnomalySnapshot(trigger); err != nil {
			log.Printf("[ATR-Webhook] notify (%s) warning: %v", trigger, err)
		}
	}()
}

// RemovedFindingNote is the review note set on an untouched (PLANNED) ATR
// whose finding was removed from its LHA
const RemovedFindingNote = "Cancelled automatically: the finding was removed from the audit result report"

// SystemActor is recorded as reviewed_by for changes the server makes itself
const SystemActor = "system"

// SyncResult reports what SyncFromReport changed
type SyncResult struct {
	Created   int64
	Cancelled int64
}

// SyncFromReport brings the ATRs of report in line with it. Run it inside the
// transaction that saved the report, with the report as stored (findings
// carrying their ids).
//
//   - The report number/title copied on its ATRs are refreshed.
//   - ATRs still PLANNED (nobody worked on them) get the current title,
//     category and action of their finding; later statuses keep their copy.
//   - ATRs still PLANNED whose finding is no longer in the report are
//     cancelled with RemovedFindingNote. ATRs that were worked on are left
//     alone for a manager to decide (cancel endpoint).
//   - A report that goes back to a non-approved status keeps its ATRs.
//   - When the report is approved (models.IsLHAApproved), an ATR is created for
//     every finding that has none yet. The unique index on
//     (audit_result_report_id, finding_id) makes this idempotent: re-approving
//     or re-saving an approved report only adds ATRs for new findings. A
//     soft-deleted ATR still occupies its slot, so an ATR an admin deleted is
//     not recreated.
//
// Draft (non-approved) reports never get ATRs.
func SyncFromReport(tx *gorm.DB, report *models.AuditResultReport, now time.Time) (SyncResult, error) {
	var res SyncResult
	if report == nil || report.ID == uuid.Nil {
		return res, nil
	}
	reportTitle := reportTitleOf(report)

	if err := tx.Model(&models.ActionTakenReport{}).
		Where("audit_result_report_id = ?", report.ID).
		UpdateColumns(map[string]interface{}{
			"report_number": report.ReportNumber,
			"report_title":  reportTitle,
		}).Error; err != nil {
		return res, err
	}

	ids := make([]string, 0, len(report.Findings))
	for _, f := range report.Findings {
		if f.ID == "" {
			continue
		}
		ids = append(ids, f.ID)
		// An edited finding refreshes the copy on its ATR while nobody has
		// worked on it; once the PIC started, the copy they planned against
		// is kept
		if err := tx.Model(&models.ActionTakenReport{}).
			Where("audit_result_report_id = ? AND finding_id = ? AND status = ?", report.ID, f.ID, models.ATRStatusPlanned).
			UpdateColumns(map[string]interface{}{
				"finding_title":    strings.TrimSpace(f.Title),
				"finding_category": strings.TrimSpace(f.Category),
				"recommendation":   findingRecommendation(f),
			}).Error; err != nil {
			return res, err
		}
		// ... and the action plan fields too, as long as the PIC has not
		// submitted their own plan
		if err := tx.Model(&models.ActionTakenReport{}).
			Where("audit_result_report_id = ? AND finding_id = ? AND status = ? AND action_plan_submitted_at IS NULL", report.ID, f.ID, models.ATRStatusPlanned).
			UpdateColumns(planColumns(f)).Error; err != nil {
			return res, err
		}
	}

	removed := tx.Model(&models.ActionTakenReport{}).
		Where("audit_result_report_id = ? AND status = ?", report.ID, models.ATRStatusPlanned)
	if len(ids) > 0 {
		removed = removed.Where("finding_id NOT IN ?", ids)
	}
	cancel := removed.UpdateColumns(map[string]interface{}{
		"status":      models.ATRStatusCancelled,
		"review_note": RemovedFindingNote,
		"reviewed_by": SystemActor,
		"reviewed_at": now,
		"updated_at":  now,
	})
	if cancel.Error != nil {
		return res, cancel.Error
	}
	res.Cancelled = cancel.RowsAffected

	if !models.IsLHAApproved(report.Status) {
		return res, nil
	}

	reportID := report.ID
	for _, f := range report.Findings {
		if f.ID == "" {
			continue
		}
		atr := models.ActionTakenReport{
			ID:                  uuid.New(),
			AuditResultReportID: &reportID,
			FindingID:           f.ID,
			ReportNumber:        report.ReportNumber,
			ReportTitle:         reportTitle,
			FindingTitle:        strings.TrimSpace(f.Title),
			FindingCategory:     strings.TrimSpace(f.Category),
			Recommendation:      findingRecommendation(f),
			Status:              models.ATRStatusPlanned,
			PlannedActions:      cleanPlans(f.ActionPlans),
			FinalApprover:       firstFinalApprover(f.ActionPlans),
			PICName:             firstPIC(f.ActionPlans),
			DueDate:             earliestTarget(f.ActionPlans),
			CreatedAt:           now,
			UpdatedAt:           now,
		}
		insert := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "audit_result_report_id"}, {Name: "finding_id"}},
			DoNothing: true,
		}).Omit(clause.Associations).Create(&atr)
		if insert.Error != nil {
			return res, insert.Error
		}
		res.Created += insert.RowsAffected
	}
	return res, nil
}

// AfterReportWrite is the after-write hook (crud.AfterHook) of the audit
// result report create and update routes: it reloads the saved report in the
// write transaction and syncs its ATRs. An error rolls the report write back.
func AfterReportWrite(tx *gorm.DB, entity interface{}) error {
	report, ok := entity.(*models.AuditResultReport)
	if !ok || report.ID == uuid.Nil {
		return nil
	}
	res, err := SyncReportByID(tx, report.ID, time.Now())
	if err == nil && (res.Created > 0 || res.Cancelled > 0 || models.IsLHAApproved(report.Status)) {
		NotifyAnomalyEngineAsync("lha_sync")
	}
	return err
}

// SyncReportByID loads report id inside tx and syncs its ATRs
func SyncReportByID(tx *gorm.DB, id uuid.UUID, now time.Time) (SyncResult, error) {
	var report models.AuditResultReport
	if err := tx.First(&report, "id = ?", id).Error; err != nil {
		return SyncResult{}, err
	}
	return SyncFromReport(tx, &report, now)
}

func reportTitleOf(r *models.AuditResultReport) string {
	if t := strings.TrimSpace(r.ReportTitle); t != "" {
		return t
	}
	return strings.TrimSpace(r.Title)
}
