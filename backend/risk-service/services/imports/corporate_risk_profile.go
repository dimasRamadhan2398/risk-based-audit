package imports

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"risk-service/models"
	"risk-service/pkg/importer"
	"risk-service/pkg/masterclient"
	"risk-service/services"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	codeLocationMasterUnavailable = "LOCATION_MASTER_UNAVAILABLE"
	codeReferenceNotFound         = "REFERENCE_NOT_FOUND"
)

func numPtr(v float64) *float64 { return &v }

var crpCategories = []string{
	"Financial",
	"Technology",
	"Compliance",
	"Governance",
	"Operations",
	"Human Resources",
	"Strategic",
}

// legacySentinelNames mirrors services.legacySentinelBranch so historical seeded
// risks without location_id still match by branch name.
var legacySentinelNames = map[uuid.UUID]string{
	uuid.MustParse("00000000-0000-0000-0000-000000000001"): "Head Office",
	uuid.MustParse("00000000-0000-0000-0000-000000000002"): "Jakarta Branch",
	uuid.MustParse("00000000-0000-0000-0000-000000000003"): "Surabaya Branch",
	uuid.MustParse("00000000-0000-0000-0000-000000000004"): "Bandung Branch",
	uuid.MustParse("00000000-0000-0000-0000-000000000005"): "Bali Branch",
}

func normalizeBranchName(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

func newCorporateRiskProfileSchema(db *gorm.DB, svc services.IRiskService, locations masterclient.LocationSource) *importer.Schema {
	h := &corporateRiskProfileHandler{
		db:        db,
		svc:       svc,
		locations: locations,
	}
	return &importer.Schema{
		Module:     "risk.corporate_risk_profile",
		Title:      "Corporate Risk Profile",
		Group:      "Risk Profile & Audit Universe",
		Version:    1,
		KeyColumns: []string{"name", "branch", "year"},
		Roles:      DefaultImportRoles,
		Notes: []string{
			"Kunci alami upsert adalah kombinasi Nama Risiko, Cabang / Lokasi, dan Tahun Fiskal.",
			"Pada data baru, nilai kuartal Q2–Q4 yang dikosongkan otomatis mengikuti nilai Q1. Pada pembaruan data yang sudah ada, kolom opsional yang dikosongkan mempertahankan nilai sebelumnya.",
			"Skor risiko dan level risiko (Low s/d High) dihitung otomatis oleh sistem berdasarkan Dampak (1–5) dan Kemungkinan (1–5).",
		},
		Columns: []importer.Column{
			{
				Key:      "name",
				Header:   "Nama Risiko",
				Aliases:  []string{"Risk Event", "Risk Name", "Event Risiko", "Peristiwa Risiko", "Nama", "Risk"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   100,
				Help:     "Nama atau peristiwa risiko (maks. 100 karakter).",
				Example:  "Kegagalan sistem pembayaran inti",
			},
			{
				Key:      "category",
				Header:   "Kategori Risiko",
				Aliases:  []string{"Category", "Risk Category", "Kategori"},
				Type:     importer.TypeEnum,
				Required: true,
				Enum:     crpCategories,
				Help:     "Pilih salah satu: Financial, Technology, Compliance, Governance, Operations, Human Resources, atau Strategic.",
				Example:  "Technology",
			},
			{
				Key:     "branch",
				Header:  "Cabang / Lokasi",
				Aliases: []string{"Branch", "Location", "Lokasi", "Cabang", "Kantor", "Location Name", "Unit Lokasi"},
				Type:    importer.TypeString,
				MaxLen:  100,
				Help:    "Nama lokasi/cabang aktif dari Master Location (atau kosongkan jika tidak terkait lokasi tertentu).",
				Example: "Head Office",
				Options: func(ctx context.Context) ([]string, error) {
					if locations == nil {
						return nil, nil
					}
					locs, err := locations.ListLocations(ctx)
					if err != nil {
						return nil, nil
					}
					seen := make(map[string]bool, len(locs))
					var out []string
					for _, l := range locs {
						if !l.IsActive {
							continue
						}
						name := strings.TrimSpace(l.Name)
						if name == "" || seen[name] {
							continue
						}
						seen[name] = true
						out = append(out, name)
					}
					sort.Strings(out)
					return out, nil
				},
			},
			{
				Key:      "year",
				Header:   "Tahun Fiskal",
				Aliases:  []string{"Year", "Fiscal Year", "Tahun", "FY", "Periode Tahun"},
				Type:     importer.TypeInt,
				Required: true,
				Min:      numPtr(2000),
				Max:      numPtr(2100),
				Help:     "Tahun fiskal penilaian risiko (2000–2100).",
				Example:  "2026",
			},
			{
				Key:      "impact_q1",
				Header:   "Dampak Q1",
				Aliases:  []string{"Impact Q1", "Dampak", "Impact", "Skala Dampak Q1", "Inherent Impact", "Dampak TW1"},
				Type:     importer.TypeInt,
				Required: true,
				Min:      numPtr(1),
				Max:      numPtr(5),
				Help:     "Skala dampak Q1 (1–5).",
				Example:  "4",
			},
			{
				Key:      "likelihood_q1",
				Header:   "Kemungkinan Q1",
				Aliases:  []string{"Likelihood Q1", "Kemungkinan", "Likelihood", "Probabilitas", "Skala Kemungkinan Q1", "Inherent Likelihood", "Kemungkinan TW1"},
				Type:     importer.TypeInt,
				Required: true,
				Min:      numPtr(1),
				Max:      numPtr(5),
				Help:     "Skala kemungkinan Q1 (1–5).",
				Example:  "3",
			},
			{
				Key:     "impact_q2",
				Header:  "Dampak Q2",
				Aliases: []string{"Impact Q2", "Skala Dampak Q2", "Dampak TW2"},
				Type:    importer.TypeInt,
				Min:     numPtr(1),
				Max:     numPtr(5),
				Help:    "Skala dampak Q2 (1–5, opsional; data baru mengikuti Q1 jika kosong).",
				Example: "4",
			},
			{
				Key:     "likelihood_q2",
				Header:  "Kemungkinan Q2",
				Aliases: []string{"Likelihood Q2", "Skala Kemungkinan Q2", "Kemungkinan TW2"},
				Type:    importer.TypeInt,
				Min:     numPtr(1),
				Max:     numPtr(5),
				Help:    "Skala kemungkinan Q2 (1–5, opsional; data baru mengikuti Q1 jika kosong).",
				Example: "3",
			},
			{
				Key:     "impact_q3",
				Header:  "Dampak Q3",
				Aliases: []string{"Impact Q3", "Skala Dampak Q3", "Dampak TW3"},
				Type:    importer.TypeInt,
				Min:     numPtr(1),
				Max:     numPtr(5),
				Help:    "Skala dampak Q3 (1–5, opsional; data baru mengikuti Q1 jika kosong).",
				Example: "3",
			},
			{
				Key:     "likelihood_q3",
				Header:  "Kemungkinan Q3",
				Aliases: []string{"Likelihood Q3", "Skala Kemungkinan Q3", "Kemungkinan TW3"},
				Type:    importer.TypeInt,
				Min:     numPtr(1),
				Max:     numPtr(5),
				Help:    "Skala kemungkinan Q3 (1–5, opsional; data baru mengikuti Q1 jika kosong).",
				Example: "2",
			},
			{
				Key:     "impact_q4",
				Header:  "Dampak Q4",
				Aliases: []string{"Impact Q4", "Skala Dampak Q4", "Dampak TW4"},
				Type:    importer.TypeInt,
				Min:     numPtr(1),
				Max:     numPtr(5),
				Help:    "Skala dampak Q4 (1–5, opsional; data baru mengikuti Q1 jika kosong).",
				Example: "2",
			},
			{
				Key:     "likelihood_q4",
				Header:  "Kemungkinan Q4",
				Aliases: []string{"Likelihood Q4", "Skala Kemungkinan Q4", "Kemungkinan TW4"},
				Type:    importer.TypeInt,
				Min:     numPtr(1),
				Max:     numPtr(5),
				Help:    "Skala kemungkinan Q4 (1–5, opsional; data baru mengikuti Q1 jika kosong).",
				Example: "2",
			},
			{
				Key:     "description",
				Header:  "Deskripsi",
				Aliases: []string{"Description", "Keterangan", "Uraian", "Detail Risiko", "Risk Description"},
				Type:    importer.TypeString,
				MaxLen:  2000,
				Help:    "Penjelasan detail risiko (opsional, maks. 2000 karakter).",
				Example: "Potensi gangguan jaringan transaksi real-time.",
			},
		},
		Handler: h,
	}
}

type corporateRiskProfileHandler struct {
	db        *gorm.DB
	svc       services.IRiskService
	locations masterclient.LocationSource
}

func (h *corporateRiskProfileHandler) resolveBranch(ctx context.Context, raw string) (*masterclient.Location, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if h.locations == nil {
		return nil, &importer.CellError{
			Column:  "branch",
			Header:  "Cabang / Lokasi",
			Code:    codeLocationMasterUnavailable,
			Message: "Location master data is unavailable",
			Value:   raw,
		}
	}
	locs, err := h.locations.ListLocations(ctx)
	if err != nil {
		return nil, &importer.CellError{
			Column:  "branch",
			Header:  "Cabang / Lokasi",
			Code:    codeLocationMasterUnavailable,
			Message: "Location master data is unavailable",
			Value:   raw,
		}
	}

	if parsed, err := uuid.Parse(trimmed); err == nil && parsed != uuid.Nil {
		for i := range locs {
			if locs[i].ID == parsed {
				loc := locs[i]
				return &loc, nil
			}
		}
		return nil, &importer.CellError{
			Column:  "branch",
			Header:  "Cabang / Lokasi",
			Code:    codeReferenceNotFound,
			Message: "Branch/location not found in Master Location",
			Value:   raw,
		}
	}

	want := normalizeBranchName(trimmed)
	var matched *masterclient.Location
	for i := range locs {
		if normalizeBranchName(locs[i].Name) == want {
			if matched == nil || (!matched.IsActive && locs[i].IsActive) {
				loc := locs[i]
				matched = &loc
			}
		}
	}
	if matched != nil {
		return matched, nil
	}

	return nil, &importer.CellError{
		Column:  "branch",
		Header:  "Cabang / Lokasi",
		Code:    codeReferenceNotFound,
		Message: "Branch/location not found in Master Location",
		Value:   raw,
	}
}

func profileMatchesLocation(p models.RiskProfile, loc *masterclient.Location) bool {
	if loc != nil {
		if p.LocationID != nil && *p.LocationID == loc.ID {
			return true
		}
		if p.LocationID == nil {
			if p.LocationName != "" && normalizeBranchName(p.LocationName) == normalizeBranchName(loc.Name) {
				return true
			}
			if legacyName, ok := legacySentinelNames[p.DepartmentID]; ok && strings.TrimSpace(p.LocationName) == "" {
				return normalizeBranchName(legacyName) == normalizeBranchName(loc.Name)
			}
		}
		return false
	}
	// Searching for an unassigned risk (no branch specified).
	if p.LocationID != nil && *p.LocationID != uuid.Nil {
		return false
	}
	if strings.TrimSpace(p.LocationName) != "" {
		return false
	}
	_, hasLegacy := legacySentinelNames[p.DepartmentID]
	return !hasLegacy
}

func (h *corporateRiskProfileHandler) Find(ctx context.Context, row importer.Row) (string, bool, error) {
	name := strings.TrimSpace(row.String("name"))
	if name == "" {
		return "", false, nil
	}
	branchRaw := strings.TrimSpace(row.String("branch"))
	var loc *masterclient.Location
	if branchRaw != "" {
		resolved, ce := h.resolveBranch(ctx, branchRaw)
		if ce != nil {
			// Let Validate report the structured cell error instead of failing preview lookup.
			return "", false, nil
		}
		loc = resolved
	}

	var candidates []models.RiskRegister
	err := h.db.WithContext(ctx).
		Model(&models.RiskRegister{}).
		Joins("JOIN risk_profile p ON p.id = risk_register.profile_id AND p.deleted_at IS NULL").
		Where("LOWER(TRIM(risk_register.risk_event)) = LOWER(?)", name).
		Order("risk_register.created_at ASC").
		Preload("Profile").
		Find(&candidates).Error
	if err != nil {
		return "", false, err
	}

	for _, reg := range candidates {
		if profileMatchesLocation(reg.Profile, loc) {
			return reg.ID.String(), true, nil
		}
	}

	// Fallback: check year snapshot risk_event in case the risk was renamed in another year.
	if yr, ok := row.Int("year"); ok {
		var astMatches []models.RiskRegister
		err := h.db.WithContext(ctx).
			Model(&models.RiskRegister{}).
			Joins("JOIN risk_profile p ON p.id = risk_register.profile_id AND p.deleted_at IS NULL").
			Joins("JOIN risk_assessment a ON a.risk_register_id = risk_register.id AND a.year = ?", int(yr)).
			Where("LOWER(TRIM(a.risk_event)) = LOWER(?)", name).
			Order("risk_register.created_at ASC").
			Preload("Profile").
			Find(&astMatches).Error
		if err != nil {
			return "", false, err
		}
		for _, reg := range astMatches {
			if profileMatchesLocation(reg.Profile, loc) {
				return reg.ID.String(), true, nil
			}
		}
	}

	return "", false, nil
}

func (h *corporateRiskProfileHandler) Validate(ctx context.Context, row importer.Row, _ bool) []importer.CellError {
	var errs []importer.CellError
	if strings.TrimSpace(row.String("name")) == "" {
		errs = append(errs, importer.CellError{
			Column:  "name",
			Header:  "Nama Risiko",
			Code:    importer.CodeRequired,
			Message: "A value is required",
			Value:   row.String("name"),
		})
	}
	if row.Has("branch") {
		if _, ce := h.resolveBranch(ctx, row.String("branch")); ce != nil {
			errs = append(errs, *ce)
		}
	}
	return errs
}

func optionalIntOrDefault(row importer.Row, key string, fallback int) int {
	if v, ok := row.Int(key); ok {
		return int(v)
	}
	return fallback
}

func syncAssessmentRiskLevels(ctx context.Context, db *gorm.DB, regID uuid.UUID, astReq services.RiskAssessmentReq) error {
	return db.WithContext(ctx).
		Model(&models.RiskAssessment{}).
		Where("risk_register_id = ? AND year = ?", regID, astReq.Year).
		Updates(map[string]any{
			"risk_level_q1": services.RiskLevelFor(astReq.LikelihoodQ1, astReq.ImpactQ1),
			"risk_level_q2": services.RiskLevelFor(astReq.LikelihoodQ2, astReq.ImpactQ2),
			"risk_level_q3": services.RiskLevelFor(astReq.LikelihoodQ3, astReq.ImpactQ3),
			"risk_level_q4": services.RiskLevelFor(astReq.LikelihoodQ4, astReq.ImpactQ4),
		}).Error
}

func (h *corporateRiskProfileHandler) Create(ctx context.Context, row importer.Row) error {
	// Intra-file multi-year rows sharing the same (name, branch) upsert into one register.
	if id, found, err := h.Find(ctx, row); err != nil {
		return err
	} else if found {
		_, err = h.Update(ctx, id, row)
		return err
	}

	var loc *masterclient.Location
	if row.Has("branch") {
		resolved, ce := h.resolveBranch(ctx, row.String("branch"))
		if ce != nil {
			return errors.New(ce.Message)
		}
		loc = resolved
	}

	yr64, _ := row.Int("year")
	iq1_64, _ := row.Int("impact_q1")
	lq1_64, _ := row.Int("likelihood_q1")
	year := int(yr64)
	iq1 := int(iq1_64)
	lq1 := int(lq1_64)

	iq2 := optionalIntOrDefault(row, "impact_q2", iq1)
	lq2 := optionalIntOrDefault(row, "likelihood_q2", lq1)
	iq3 := optionalIntOrDefault(row, "impact_q3", iq1)
	lq3 := optionalIntOrDefault(row, "likelihood_q3", lq1)
	iq4 := optionalIntOrDefault(row, "impact_q4", iq1)
	lq4 := optionalIntOrDefault(row, "likelihood_q4", lq1)

	astReq := services.RiskAssessmentReq{
		Year:         year,
		ImpactQ1:     iq1,
		ImpactQ2:     iq2,
		ImpactQ3:     iq3,
		ImpactQ4:     iq4,
		LikelihoodQ1: lq1,
		LikelihoodQ2: lq2,
		LikelihoodQ3: lq3,
		LikelihoodQ4: lq4,
	}

	req := &services.RiskRequest{
		Year:        year,
		Name:        strings.TrimSpace(row.String("name")),
		Category:    row.String("category"),
		Description: strings.TrimSpace(row.String("description")),
		Impact:      iq1,
		Likelihood:  lq1,
		Severity:    iq1 * lq1,
		Assessments: []services.RiskAssessmentReq{astReq},
	}
	if loc != nil {
		req.LocationID = loc.ID.String()
		req.Branch = loc.Name
	}

	res, err := h.svc.Create(ctx, req)
	if err != nil {
		return err
	}
	regID, err := uuid.Parse(res.ID)
	if err != nil {
		return fmt.Errorf("parse created risk id: %w", err)
	}
	return syncAssessmentRiskLevels(ctx, h.db, regID, astReq)
}

func (h *corporateRiskProfileHandler) Update(ctx context.Context, id string, row importer.Row) (bool, error) {
	regID, err := uuid.Parse(id)
	if err != nil {
		return false, err
	}

	var reg models.RiskRegister
	if err := h.db.WithContext(ctx).
		Preload("Profile").
		Preload("Assessments").
		First(&reg, "id = ?", regID).Error; err != nil {
		return false, err
	}

	var loc *masterclient.Location
	if row.Has("branch") {
		resolved, ce := h.resolveBranch(ctx, row.String("branch"))
		if ce != nil {
			return false, errors.New(ce.Message)
		}
		loc = resolved
	}

	yr64, _ := row.Int("year")
	year := int(yr64)

	var existingAst *models.RiskAssessment
	for i := range reg.Assessments {
		if reg.Assessments[i].Year == year {
			existingAst = &reg.Assessments[i]
			break
		}
	}

	iq1_64, _ := row.Int("impact_q1")
	lq1_64, _ := row.Int("likelihood_q1")
	iq1 := int(iq1_64)
	lq1 := int(lq1_64)

	defIQ2, defLQ2 := iq1, lq1
	defIQ3, defLQ3 := iq1, lq1
	defIQ4, defLQ4 := iq1, lq1
	if existingAst != nil {
		defIQ2, defLQ2 = existingAst.ImpactQ2, existingAst.LikelihoodQ2
		defIQ3, defLQ3 = existingAst.ImpactQ3, existingAst.LikelihoodQ3
		defIQ4, defLQ4 = existingAst.ImpactQ4, existingAst.LikelihoodQ4
	}
	iq2 := optionalIntOrDefault(row, "impact_q2", defIQ2)
	lq2 := optionalIntOrDefault(row, "likelihood_q2", defLQ2)
	iq3 := optionalIntOrDefault(row, "impact_q3", defIQ3)
	lq3 := optionalIntOrDefault(row, "likelihood_q3", defLQ3)
	iq4 := optionalIntOrDefault(row, "impact_q4", defIQ4)
	lq4 := optionalIntOrDefault(row, "likelihood_q4", defLQ4)

	name := strings.TrimSpace(row.String("name"))
	existingName := reg.RiskEvent
	if existingAst != nil && strings.TrimSpace(existingAst.RiskEvent) != "" {
		existingName = existingAst.RiskEvent
	}
	if strings.EqualFold(strings.TrimSpace(existingName), name) {
		name = strings.TrimSpace(existingName)
	}

	cat := row.String("category")
	desc := reg.Profile.Description
	if existingAst != nil && existingAst.SnapshotAt != nil {
		desc = existingAst.Description
	}
	if row.Has("description") {
		desc = strings.TrimSpace(row.String("description"))
	}

	if existingAst != nil {
		existingCat := reg.Profile.Category
		if strings.TrimSpace(existingAst.Category) != "" {
			existingCat = existingAst.Category
		}
		sameLoc := true
		if loc != nil {
			curLocID := reg.Profile.LocationID
			if existingAst.LocationID != nil {
				curLocID = existingAst.LocationID
			}
			sameLoc = curLocID != nil && *curLocID == loc.ID
		}
		unchanged := strings.TrimSpace(existingName) == name &&
			existingCat == cat &&
			desc == existingAst.Description &&
			sameLoc &&
			existingAst.ImpactQ1 == iq1 &&
			existingAst.LikelihoodQ1 == lq1 &&
			existingAst.ImpactQ2 == iq2 &&
			existingAst.LikelihoodQ2 == lq2 &&
			existingAst.ImpactQ3 == iq3 &&
			existingAst.LikelihoodQ3 == lq3 &&
			existingAst.ImpactQ4 == iq4 &&
			existingAst.LikelihoodQ4 == lq4
		if unchanged {
			return false, nil
		}
	}

	astReq := services.RiskAssessmentReq{
		Year:         year,
		ImpactQ1:     iq1,
		ImpactQ2:     iq2,
		ImpactQ3:     iq3,
		ImpactQ4:     iq4,
		LikelihoodQ1: lq1,
		LikelihoodQ2: lq2,
		LikelihoodQ3: lq3,
		LikelihoodQ4: lq4,
	}
	req := &services.RiskRequest{
		Year:        year,
		Name:        name,
		Category:    cat,
		Description: desc,
		Impact:      iq1,
		Likelihood:  lq1,
		Severity:    iq1 * lq1,
		Assessments: []services.RiskAssessmentReq{astReq},
	}
	if loc != nil {
		req.LocationID = loc.ID.String()
		req.Branch = loc.Name
	}

	if _, err := h.svc.Update(ctx, regID, req); err != nil {
		return false, err
	}
	if err := syncAssessmentRiskLevels(ctx, h.db, regID, astReq); err != nil {
		return true, err
	}
	return true, nil
}
