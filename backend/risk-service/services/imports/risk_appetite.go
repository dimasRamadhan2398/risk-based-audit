package imports

import (
	"context"
	"errors"
	"math"
	"strings"

	"risk-service/models"
	"risk-service/pkg/importer"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func newRiskAppetiteSchema(db *gorm.DB) *importer.Schema {
	h := &riskAppetiteHandler{db: db}
	return &importer.Schema{
		Module:     "risk.risk_appetite",
		Title:      "Risk Appetite Statement",
		Group:      "Risk Profile & Audit Universe",
		Version:    1,
		KeyColumns: []string{"statement"},
		Roles:      DefaultImportRoles,
		Notes: []string{
			"Kunci alami upsert adalah Pernyataan Selera Risiko (pencocokan tidak peka huruf besar/kecil).",
			"Nilai Batas Ambang (Threshold) harus berupa angka >= 0 (maks. 9.999.999.999.999,99) dan dibulatkan hingga 2 angka desimal.",
			"Status bersifat opsional (DRAFT, SUBMITTED, atau APPROVED). Pada data baru default DRAFT jika dikosongkan; pada pembaruan data eksisting, kolom Status yang kosong mempertahankan status sebelumnya.",
		},
		Columns: []importer.Column{
			{
				Key:      "statement",
				Header:   "Pernyataan Selera Risiko",
				Aliases:  []string{"Statement", "Risk Appetite Statement", "Pernyataan", "Pernyataan Risiko", "RAS", "Appetite Statement", "Deskripsi Selera Risiko"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   2000,
				Help:     "Isi pernyataan selera risiko organisasi (maks. 2000 karakter).",
				Example:  "Risiko tingkat Low dan Low to Moderate dapat diterima tanpa mitigasi tambahan.",
			},
			{
				Key:      "threshold_limit",
				Header:   "Batas Ambang (Threshold)",
				Aliases:  []string{"Threshold Limit", "Threshold", "Batas Ambang", "Batas Toleransi", "Limit", "Nilai Ambang", "Ambang Batas", "Toleransi Risiko", "Risk Tolerance"},
				Type:     importer.TypeDecimal,
				Required: true,
				Min:      numPtr(0),
				Max:      numPtr(9999999999999.99),
				Help:     "Nilai numerik batas ambang / toleransi risiko (>= 0, dibulatkan hingga 2 angka desimal).",
				Example:  "10.00",
			},
			{
				Key:     "status",
				Header:  "Status",
				Aliases: []string{"Appetite Status", "Status Persetujuan", "Approval Status", "Status RAS"},
				Type:    importer.TypeEnum,
				Enum: []string{
					string(models.RiskAppetiteStatusDraft),
					string(models.RiskAppetiteStatusSubmitted),
					string(models.RiskAppetiteStatusApproved),
				},
				Help:    "Opsional: DRAFT, SUBMITTED, atau APPROVED (default DRAFT untuk data baru; mempertahankan status sebelumnya jika kosong saat pembaruan).",
				Example: "DRAFT",
			},
		},
		Handler: h,
	}
}

type riskAppetiteHandler struct {
	db *gorm.DB
}

func roundThreshold(v float64) float64 {
	return math.Round(v*100) / 100
}

func (h *riskAppetiteHandler) Find(ctx context.Context, row importer.Row) (string, bool, error) {
	stmt := strings.TrimSpace(row.String("statement"))
	if stmt == "" {
		return "", false, nil
	}
	var existing models.RiskAppetite
	err := h.db.WithContext(ctx).
		Where("LOWER(TRIM(statement)) = LOWER(?)", stmt).
		Order("created_at ASC").
		First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return existing.ID.String(), true, nil
}

func (h *riskAppetiteHandler) Validate(_ context.Context, row importer.Row, _ bool) []importer.CellError {
	if strings.TrimSpace(row.String("statement")) == "" {
		return []importer.CellError{{
			Column:  "statement",
			Header:  "Pernyataan Selera Risiko",
			Code:    importer.CodeRequired,
			Message: "A value is required",
			Value:   row.String("statement"),
		}}
	}
	return nil
}

func (h *riskAppetiteHandler) Create(ctx context.Context, row importer.Row) error {
	stmt := strings.TrimSpace(row.String("statement"))
	threshold, _ := row.Float("threshold_limit")
	status := models.RiskAppetiteStatusDraft
	if row.Has("status") {
		status = models.RiskAppetiteStatus(row.String("status"))
	}
	rec := models.RiskAppetite{
		ID:             uuid.New(),
		Statement:      stmt,
		ThresholdLimit: roundThreshold(threshold),
		Status:         status,
	}
	return h.db.WithContext(ctx).Create(&rec).Error
}

func (h *riskAppetiteHandler) Update(ctx context.Context, id string, row importer.Row) (bool, error) {
	appID, err := uuid.Parse(id)
	if err != nil {
		return false, err
	}
	var existing models.RiskAppetite
	if err := h.db.WithContext(ctx).First(&existing, "id = ?", appID).Error; err != nil {
		return false, err
	}

	stmt := strings.TrimSpace(row.String("statement"))
	if strings.EqualFold(strings.TrimSpace(existing.Statement), stmt) {
		stmt = strings.TrimSpace(existing.Statement)
	}
	thresholdVal, _ := row.Float("threshold_limit")
	threshold := roundThreshold(thresholdVal)

	status := existing.Status
	if row.Has("status") {
		status = models.RiskAppetiteStatus(row.String("status"))
	}

	if existing.Statement == stmt &&
		math.Round(existing.ThresholdLimit*100) == math.Round(threshold*100) &&
		existing.Status == status {
		return false, nil
	}

	existing.Statement = stmt
	existing.ThresholdLimit = threshold
	existing.Status = status
	if err := h.db.WithContext(ctx).Save(&existing).Error; err != nil {
		return false, err
	}
	return true, nil
}
