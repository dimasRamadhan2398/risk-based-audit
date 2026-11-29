package seeders

import (
	"testing"

	"master-service/internal/regiontest"
	regionSvc "master-service/services/region"

	"github.com/google/uuid"
)

func TestLocationRegionCodesMatchSeeds(t *testing.T) {
	seeded := map[string]bool{}
	for _, l := range LocationSeeds {
		seeded[l.Name] = true
	}
	domestic := map[string]bool{}
	for _, p := range regionSvc.DomesticPreset {
		domestic[p.Code] = true
	}
	for name, code := range locationRegionCodes {
		if !seeded[name] {
			t.Errorf("%q is not a seeded location", name)
		}
		if !domestic[code] {
			t.Errorf("%q -> %s is not a domestic preset region", name, code)
		}
	}
	for name := range seeded {
		if _, ok := locationRegionCodes[name]; !ok {
			t.Errorf("seeded location %q has no region", name)
		}
	}
}

func TestSeedRegions_AssignsLocationsIdempotently(t *testing.T) {
	db := regiontest.Open(t)
	for _, l := range LocationSeeds {
		regiontest.AddLocation(t, db, l.Name, nil)
	}
	s := NewSeeder(db)
	if err := s.SeedRegions(); err != nil {
		t.Fatalf("SeedRegions: %v", err)
	}

	regionOf := func(location string) string {
		var code string
		db.Raw(`SELECT r.code FROM locations l JOIN regions r ON r.id = l.region_id WHERE l.name = ?`, location).Scan(&code)
		return code
	}
	for name, code := range locationRegionCodes {
		if got := regionOf(name); got != code {
			t.Errorf("%s region = %q, want %s", name, got, code)
		}
	}

	// An admin reassignment survives a re-run, and no region is duplicated.
	var jabar string
	db.Raw(`SELECT id FROM regions WHERE code = 'JABAR'`).Scan(&jabar)
	if _, err := uuid.Parse(jabar); err != nil {
		t.Fatalf("JABAR id %q: %v", jabar, err)
	}
	if err := db.Exec(`UPDATE locations SET region_id = ? WHERE name = 'Surabaya Branch'`, jabar).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.SeedRegions(); err != nil {
		t.Fatalf("re-run: %v", err)
	}
	if got := regionOf("Surabaya Branch"); got != "JABAR" {
		t.Fatalf("admin assignment overwritten: %s", got)
	}
	var n int64
	db.Table("regions").Count(&n)
	if n != int64(len(regionSvc.DomesticPreset)) {
		t.Fatalf("regions = %d after re-run", n)
	}
}
