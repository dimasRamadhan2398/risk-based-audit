package main

import (
	"fmt"
	"io"

	"master-service/models"
	"master-service/pkg/database"
	"master-service/pkg/logger"
	regionRepo "master-service/repositories/region"
	regionSvc "master-service/services/region"

	"github.com/spf13/cobra"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var regionPreset string

// seedRegionsCmd seeds the initial region list of a tenant
// (docs/region-master-plan.md section 5). onboard-tenant.sh runs it in step 4
// (migrate) when the Site Generator preset is not none. Idempotent by code:
// existing codes are left untouched, so admin edits survive a re-run. It never
// runs DDL: `master migrate` must have run first.
var seedRegionsCmd = &cobra.Command{
	Use:   "seed-regions",
	Short: "Seed the region master from a preset (idempotent by code)",
	Long: `Seed regions from a preset: domestic, international, mixed (both) or none.
Existing region codes are left untouched. Requires a prior "master migrate".`,
	RunE: runSeedRegions,
}

func init() {
	seedRegionsCmd.Flags().StringVar(&regionPreset, "preset", "", "domestic | international | mixed | none")
	_ = seedRegionsCmd.MarkFlagRequired("preset")
	rootCmd.AddCommand(seedRegionsCmd)
}

func runSeedRegions(cmd *cobra.Command, args []string) error {
	// Validate the preset before loading config or touching the database.
	if _, err := regionSvc.Preset(regionPreset); err != nil {
		return err
	}
	if err := initConfig(); err != nil {
		return err
	}
	if err := initLogger(); err != nil {
		return err
	}
	defer logger.Sync()

	db, err := database.NewPostgresConnection(&cfg.Database)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}
	return seedRegions(db, regionPreset, cmd.OutOrStdout())
}

// seedRegions is the database part of seed-regions, separate for tests.
func seedRegions(db *gorm.DB, preset string, out io.Writer) error {
	if !db.Migrator().HasTable(&models.Region{}) {
		return fmt.Errorf("table regions does not exist: run `master migrate` first")
	}
	res, err := regionSvc.SeedPreset(regionRepo.NewRegionRepository(db), preset)
	if err != nil {
		return fmt.Errorf("seed regions: %w", err)
	}
	if log := logger.GetLogger(); log != nil {
		log.Info("seed-regions completed", zap.String("preset", preset),
			zap.Int("created", res.Created), zap.Int("skipped", res.Skipped))
	}
	fmt.Fprintf(out, "Seeded %d region(s) from preset %q (%d already present)\n", res.Created, preset, res.Skipped)
	return nil
}
