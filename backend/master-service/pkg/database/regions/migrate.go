// Package regions holds the schema steps of the region master
// (docs/region-master-plan.md section 1): the regions table (AutoMigrate, with
// its partial unique index on live codes from the model tag) and, on Postgres,
// the foreign key of locations.region_id. The locations column itself comes
// from models.Location in the main AutoMigrate list. Every statement is
// idempotent and additive.
package regions

import (
	"fmt"

	"master-service/models"

	"gorm.io/gorm"
)

// LocationRegionFK is the foreign key locations.region_id -> regions.id (also
// in pkg/errors/constraints.go).
const LocationRegionFK = "fk_locations_region"

// foreignKeyStatement is Postgres only. The column is new and NULL on
// existing rows, so adding the constraint never fails on old data.
func foreignKeyStatement() string {
	return fmt.Sprintf(`DO $$ BEGIN
	IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = '%s' AND conrelid = 'locations'::regclass) THEN
		ALTER TABLE locations ADD CONSTRAINT %s FOREIGN KEY (region_id) REFERENCES regions (id);
	END IF;
END $$`, LocationRegionFK, LocationRegionFK)
}

// Migrate creates or updates the regions table, then (Postgres) the
// locations.region_id foreign key. Run it after models.Location is migrated.
func Migrate(db *gorm.DB) error {
	if err := db.AutoMigrate(&models.Region{}); err != nil {
		return fmt.Errorf("regions: automigrate: %w", err)
	}
	if db.Dialector.Name() == "postgres" {
		if err := db.Exec(foreignKeyStatement()).Error; err != nil {
			return fmt.Errorf("regions: %w", err)
		}
	}
	return nil
}
