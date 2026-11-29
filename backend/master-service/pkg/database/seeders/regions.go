package seeders

import (
	"fmt"

	"master-service/models"
	apperrors "master-service/pkg/errors"
	regionRepo "master-service/repositories/region"
	regionSvc "master-service/services/region"
)

// locationRegionCodes assigns the seeded locations to a domestic preset
// region (docs/region-master-plan.md section 5, demo seeder).
var locationRegionCodes = map[string]string{
	"Head Office":     "DKI",
	"Jakarta Branch":  "DKI",
	"Surabaya Branch": "JATIM",
	"Bandung Branch":  "JABAR",
	"Bali Branch":     "BALINUSRA",
}

// SeedRegions seeds the domestic region list (idempotent by code, see
// regionSvc.SeedPreset) and assigns the seeded locations to their region. A
// location that already has a region keeps it, so admin edits survive a re-run.
func (s *Seeder) SeedRegions() error {
	repo := regionRepo.NewRegionRepository(s.DB)
	res, err := regionSvc.SeedPreset(repo, regionSvc.PresetDomestic)
	if err != nil {
		return err
	}
	fmt.Printf("Regions: %d created, %d already present\n", res.Created, res.Skipped)

	for name, code := range locationRegionCodes {
		region, err := repo.FindByCode(code)
		if err == apperrors.ErrNotFound {
			continue // deleted by an admin: leave the location unassigned
		}
		if err != nil {
			return fmt.Errorf("load region %s: %w", code, err)
		}
		if err := s.DB.Model(&models.Location{}).
			Where("name = ? AND region_id IS NULL", name).
			Update("region_id", region.ID).Error; err != nil {
			return fmt.Errorf("assign location %q to region %s: %w", name, code, err)
		}
	}
	return nil
}
