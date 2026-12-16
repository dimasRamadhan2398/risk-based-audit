package imports

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"risk-service/models"
	"risk-service/pkg/importer"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type scoreGuideline struct {
	Score int    `json:"score"`
	Desc  string `json:"desc"`
}

type scoreColSpec struct {
	score  int
	key    string
	header string
}

var requiredScoreCols = []scoreColSpec{
	{score: 5, key: "score_5", header: "Panduan Skor 5 (High)"},
	{score: 4, key: "score_4", header: "Panduan Skor 4 (Medium to High)"},
	{score: 3, key: "score_3", header: "Panduan Skor 3 (Medium)"},
	{score: 2, key: "score_2", header: "Panduan Skor 2 (Low to Medium)"},
	{score: 1, key: "score_1", header: "Panduan Skor 1 (Low)"},
}

func newRiskFactorSchema(db *gorm.DB) *importer.Schema {
	h := &riskFactorHandler{db: db}
	return &importer.Schema{
		Module:     "risk.risk_factor",
		Title:      "Standard Risk Factors",
		Group:      "Risk Profile & Audit Universe",
		Version:    2,
		KeyColumns: []string{"name"},
		Roles:      DefaultImportRoles,
		Notes: []string{
			"Kunci alami upsert adalah Nama Faktor Risiko (pencocokan tidak peka huruf besar/kecil dan spasi di awal/akhir).",
			"Data diimpor ke pustaka Standard Risk Factors (sesuai formulir Add Standard Risk Factor) dan tidak mengubah bobot Corporate Risk Factors aktif — pemilihan faktor dan pembobotan korporasi tetap dilakukan pada halaman Risk Factors.",
			"Seluruh panduan skala penilaian (Skor 5 hingga Skor 1) wajib diisi; Deskripsi bersifat opsional (jika dikosongkan saat pembaruan, deskripsi lama dipertahankan).",
		},
		Columns: []importer.Column{
			{
				Key:      "name",
				Header:   "Nama Faktor Risiko",
				Aliases:  []string{"Factor Name", "Risk Factor Name", "Name", "Nama Faktor", "Faktor Risiko", "Risk Factor"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   200,
				Help:     "Nama faktor risiko standar yang unik pada pustaka Standard Risk Factors (maks. 200 karakter).",
				Example:  "Cyber Resilience",
			},
			{
				Key:      "description",
				Header:   "Deskripsi",
				Aliases:  []string{"Description", "Factor Description", "Deskripsi Faktor", "Deskripsi Faktor Risiko", "Keterangan", "Uraian", "Desc"},
				Type:     importer.TypeString,
				Required: false,
				MaxLen:   2000,
				Help:     "Opsional: penjelasan singkat mengenai faktor risiko standar (jika dikosongkan saat pembaruan, nilai lama dipertahankan).",
				Example:  "Mengukur ketahanan sistem dan kesiapan unit terhadap gangguan atau serangan siber.",
			},
			{
				Key:      "score_5",
				Header:   "Panduan Skor 5 (High)",
				Aliases:  []string{"Score 5", "Skor 5", "Score 5 Guideline", "Panduan Skor 5", "Score 5 (High)", "Score 5 - High", "High (5)", "Tinggi (5)", "Panduan Skor 5 (Tinggi)", "Kriteria Skor 5"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   1000,
				Help:     "Karakteristik atau kriteria penilaian untuk Skor 5 (High / Tinggi).",
				Example:  "High – Kontributor utama terhadap risiko perusahaan",
			},
			{
				Key:      "score_4",
				Header:   "Panduan Skor 4 (Medium to High)",
				Aliases:  []string{"Score 4", "Skor 4", "Score 4 Guideline", "Panduan Skor 4", "Score 4 (Medium to High)", "Score 4 - Medium to High", "Medium to High (4)", "Sedang ke Tinggi (4)", "Panduan Skor 4 (Sedang ke Tinggi)", "Kriteria Skor 4"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   1000,
				Help:     "Karakteristik atau kriteria penilaian untuk Skor 4 (Medium to High / Sedang ke Tinggi).",
				Example:  "Medium to High – Risiko signifikan yang memengaruhi operasi utama",
			},
			{
				Key:      "score_3",
				Header:   "Panduan Skor 3 (Medium)",
				Aliases:  []string{"Score 3", "Skor 3", "Score 3 Guideline", "Panduan Skor 3", "Score 3 (Medium)", "Score 3 - Medium", "Medium (3)", "Sedang (3)", "Panduan Skor 3 (Sedang)", "Kriteria Skor 3"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   1000,
				Help:     "Karakteristik atau kriteria penilaian untuk Skor 3 (Medium / Sedang).",
				Example:  "Medium – Eksposur risiko moderat dengan dampak terbatas",
			},
			{
				Key:      "score_2",
				Header:   "Panduan Skor 2 (Low to Medium)",
				Aliases:  []string{"Score 2", "Skor 2", "Score 2 Guideline", "Panduan Skor 2", "Score 2 (Low to Medium)", "Score 2 - Low to Medium", "Low to Medium (2)", "Rendah ke Sedang (2)", "Panduan Skor 2 (Rendah ke Sedang)", "Kriteria Skor 2"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   1000,
				Help:     "Karakteristik atau kriteria penilaian untuk Skor 2 (Low to Medium / Rendah ke Sedang).",
				Example:  "Low to Medium – Operasi berisiko rendah dengan dampak minimal",
			},
			{
				Key:      "score_1",
				Header:   "Panduan Skor 1 (Low)",
				Aliases:  []string{"Score 1", "Skor 1", "Score 1 Guideline", "Panduan Skor 1", "Score 1 (Low)", "Score 1 - Low", "Low (1)", "Rendah (1)", "Panduan Skor 1 (Rendah)", "Kriteria Skor 1"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   1000,
				Help:     "Karakteristik atau kriteria penilaian untuk Skor 1 (Low / Rendah).",
				Example:  "Low – Aktivitas administratif atau rutin dengan risiko minimal",
			},
		},
		Handler: h,
	}
}

type riskFactorHandler struct {
	db *gorm.DB
}

func buildScoreGuidelines(row importer.Row) []scoreGuideline {
	out := make([]scoreGuideline, 0, len(requiredScoreCols))
	for _, spec := range requiredScoreCols {
		out = append(out, scoreGuideline{
			Score: spec.score,
			Desc:  strings.TrimSpace(row.String(spec.key)),
		})
	}
	return out
}

func marshalScoreGuidelines(items []scoreGuideline) (string, error) {
	b, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func guidelinesMatch(existingJSON string, want []scoreGuideline) bool {
	if strings.TrimSpace(existingJSON) == "" {
		return false
	}
	var parsed []scoreGuideline
	if err := json.Unmarshal([]byte(existingJSON), &parsed); err != nil {
		return false
	}
	if len(parsed) != len(want) {
		return false
	}
	byScore := make(map[int]string, len(parsed))
	for _, item := range parsed {
		if item.Score < 1 || item.Score > 5 {
			return false
		}
		if _, dup := byScore[item.Score]; dup {
			return false
		}
		byScore[item.Score] = strings.TrimSpace(item.Desc)
	}
	for _, w := range want {
		got, ok := byScore[w.Score]
		if !ok || got != strings.TrimSpace(w.Desc) {
			return false
		}
	}
	return true
}

func (h *riskFactorHandler) Find(ctx context.Context, row importer.Row) (string, bool, error) {
	name := strings.TrimSpace(row.String("name"))
	if name == "" {
		return "", false, nil
	}
	var existing models.StandardRiskFactor
	err := h.db.WithContext(ctx).
		Where("LOWER(TRIM(name)) = LOWER(?)", name).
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

func (h *riskFactorHandler) Validate(_ context.Context, row importer.Row, _ bool) []importer.CellError {
	var errs []importer.CellError
	if strings.TrimSpace(row.String("name")) == "" {
		errs = append(errs, importer.CellError{
			Column:  "name",
			Header:  "Nama Faktor Risiko",
			Code:    importer.CodeRequired,
			Message: "A value is required",
			Value:   row.String("name"),
		})
	}
	for _, spec := range requiredScoreCols {
		if strings.TrimSpace(row.String(spec.key)) == "" {
			errs = append(errs, importer.CellError{
				Column:  spec.key,
				Header:  spec.header,
				Code:    importer.CodeRequired,
				Message: "A value is required",
				Value:   row.String(spec.key),
			})
		}
	}
	return errs
}

func (h *riskFactorHandler) Create(ctx context.Context, row importer.Row) error {
	name := strings.TrimSpace(row.String("name"))
	desc := ""
	if row.Has("description") {
		desc = strings.TrimSpace(row.String("description"))
	}
	guidelinesJSON, err := marshalScoreGuidelines(buildScoreGuidelines(row))
	if err != nil {
		return err
	}
	now := time.Now()
	rec := models.StandardRiskFactor{
		ID:              uuid.New(),
		Name:            name,
		Description:     desc,
		ScoreGuidelines: guidelinesJSON,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	return h.db.WithContext(ctx).Create(&rec).Error
}

func (h *riskFactorHandler) Update(ctx context.Context, id string, row importer.Row) (bool, error) {
	factorID, err := uuid.Parse(id)
	if err != nil {
		return false, err
	}
	var existing models.StandardRiskFactor
	if err := h.db.WithContext(ctx).First(&existing, "id = ?", factorID).Error; err != nil {
		return false, err
	}

	name := strings.TrimSpace(row.String("name"))
	if strings.EqualFold(strings.TrimSpace(existing.Name), name) {
		name = strings.TrimSpace(existing.Name)
	}

	desc := existing.Description
	if row.Has("description") {
		desc = strings.TrimSpace(row.String("description"))
	}

	wantGuidelines := buildScoreGuidelines(row)
	sameGuidelines := guidelinesMatch(existing.ScoreGuidelines, wantGuidelines)

	if existing.Name == name && existing.Description == desc && sameGuidelines {
		return false, nil
	}

	guidelinesJSON, err := marshalScoreGuidelines(wantGuidelines)
	if err != nil {
		return false, err
	}
	existing.Name = name
	existing.Description = desc
	existing.ScoreGuidelines = guidelinesJSON
	existing.UpdatedAt = time.Now()
	if err := h.db.WithContext(ctx).Save(&existing).Error; err != nil {
		return false, err
	}
	return true, nil
}
