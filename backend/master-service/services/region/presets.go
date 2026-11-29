package region

import (
	"fmt"
	"strings"

	"master-service/models"
	repo "master-service/repositories/region"

	"github.com/google/uuid"
)

// Preset names accepted by `master seed-regions --preset` and the Site
// Generator region_preset (docs/region-master-plan.md section 5).
const (
	PresetNone          = "none"
	PresetDomestic      = "domestic"
	PresetInternational = "international"
	PresetMixed         = "mixed"
)

// PresetRegion is one region of a preset.
type PresetRegion struct {
	Code      string
	Name      string
	Scope     string
	SortOrder int
}

// DomesticPreset is the Indonesian region list. Codes follow the province
// (or island group) of the region's main city.
var DomesticPreset = []PresetRegion{
	{"DKI", "Region Jakarta", models.RegionScopeDomestic, 10},
	{"JABAR", "Region Bandung", models.RegionScopeDomestic, 20},
	{"JATENG", "Region Semarang", models.RegionScopeDomestic, 30},
	{"JATIM", "Region Surabaya", models.RegionScopeDomestic, 40},
	{"BALINUSRA", "Region Denpasar", models.RegionScopeDomestic, 50},
	{"SUMUT", "Region Medan", models.RegionScopeDomestic, 60},
	{"SUMSEL", "Region Palembang", models.RegionScopeDomestic, 70},
	{"KALTIM", "Region Balikpapan", models.RegionScopeDomestic, 80},
	{"SULSEL", "Region Makassar", models.RegionScopeDomestic, 90},
	{"SULUT", "Region Manado", models.RegionScopeDomestic, 100},
	{"PAPUA", "Region Jayapura", models.RegionScopeDomestic, 110},
}

// InternationalPreset is the world region list.
var InternationalPreset = []PresetRegion{
	{"ASIA_TENGGARA", "Asia Tenggara", models.RegionScopeInternational, 210},
	{"ASIA_TIMUR", "Asia Timur", models.RegionScopeInternational, 220},
	{"ASIA_SELATAN", "Asia Selatan", models.RegionScopeInternational, 230},
	{"ASIA_TENGAH", "Asia Tengah", models.RegionScopeInternational, 240},
	{"TIMUR_TENGAH", "Timur Tengah", models.RegionScopeInternational, 250},
	{"EROPA", "Eropa", models.RegionScopeInternational, 260},
	{"AMERIKA", "Amerika", models.RegionScopeInternational, 270},
	{"AFRIKA", "Afrika", models.RegionScopeInternational, 280},
	{"OSEANIA", "Oseania", models.RegionScopeInternational, 290},
}

// Preset returns the regions of a preset (case-insensitive name). none is a
// valid, empty preset; any other unknown name is an error.
func Preset(name string) ([]PresetRegion, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case PresetNone:
		return nil, nil
	case PresetDomestic:
		return append([]PresetRegion(nil), DomesticPreset...), nil
	case PresetInternational:
		return append([]PresetRegion(nil), InternationalPreset...), nil
	case PresetMixed:
		out := append([]PresetRegion(nil), DomesticPreset...)
		return append(out, InternationalPreset...), nil
	default:
		return nil, fmt.Errorf("unknown region preset %q (want %s, %s, %s or %s)",
			name, PresetNone, PresetDomestic, PresetInternational, PresetMixed)
	}
}

// SeedResult reports what SeedPreset did.
type SeedResult struct {
	Created int
	Skipped int // codes already present (soft-deleted included)
}

// SeedPreset creates the preset's regions whose code is not used yet. It is
// idempotent by code: an existing region is never changed, and a region an
// admin soft-deleted is not re-created.
func SeedPreset(r repo.IRegionRepository, preset string) (SeedResult, error) {
	regions, err := Preset(preset)
	if err != nil {
		return SeedResult{}, err
	}
	var res SeedResult
	for _, p := range regions {
		used, err := r.CodeUsed(p.Code)
		if err != nil {
			return res, fmt.Errorf("check region %s: %w", p.Code, err)
		}
		if used {
			res.Skipped++
			continue
		}
		region := models.Region{
			ID:        uuid.New(),
			Code:      p.Code,
			Name:      p.Name,
			Scope:     p.Scope,
			SortOrder: p.SortOrder,
			IsActive:  true,
		}
		if err := r.Create(&region); err != nil {
			return res, fmt.Errorf("create region %s: %w", p.Code, err)
		}
		res.Created++
	}
	return res, nil
}
