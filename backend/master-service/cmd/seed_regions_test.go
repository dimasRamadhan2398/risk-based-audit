package main

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"master-service/internal/regiontest"
	regionSvc "master-service/services/region"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func countRegions(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var n int64
	if err := db.Table("regions").Where("deleted_at IS NULL").Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSeedRegions_IdempotentAndLogsCount(t *testing.T) {
	db := regiontest.Open(t)
	var out bytes.Buffer
	if err := seedRegions(db, "domestic", &out); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if got := countRegions(t, db); got != int64(len(regionSvc.DomesticPreset)) {
		t.Fatalf("regions = %d", got)
	}
	if !strings.Contains(out.String(), "Seeded 11 region(s)") {
		t.Fatalf("output %q does not report the count", out.String())
	}

	// An admin edit survives; mixed adds only the international list.
	if err := db.Exec(`UPDATE regions SET name = 'Edited' WHERE code = 'JATIM'`).Error; err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := seedRegions(db, "mixed", &out); err != nil {
		t.Fatalf("seed mixed: %v", err)
	}
	if !strings.Contains(out.String(), "Seeded 9 region(s)") || !strings.Contains(out.String(), "11 already present") {
		t.Fatalf("output %q", out.String())
	}
	var name string
	db.Table("regions").Select("name").Where("code = ?", "JATIM").Scan(&name)
	if name != "Edited" {
		t.Fatalf("existing region overwritten: %q", name)
	}
	if err := seedRegions(db, "mixed", io.Discard); err != nil {
		t.Fatal(err)
	}
	if got := countRegions(t, db); got != 20 {
		t.Fatalf("after re-run: %d regions, want 20", got)
	}

	if err := seedRegions(db, "galaxy", io.Discard); err == nil {
		t.Fatal("unknown preset accepted")
	}
}

func TestSeedRegions_RequiresMigratedTable(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if err := seedRegions(db, "domestic", io.Discard); err == nil || !strings.Contains(err.Error(), "master migrate") {
		t.Fatalf("err = %v", err)
	}
}

// onboard-tenant.sh checks `./master --help` for seed-regions before calling
// it, and needs a non-zero exit (an error from Execute) on an unknown preset.
func TestSeedRegionsCommand_ListedAndRejectsUnknownPreset(t *testing.T) {
	var help bytes.Buffer
	rootCmd.SetOut(&help)
	rootCmd.SetErr(io.Discard)
	rootCmd.SetArgs([]string{"--help"})
	defer func() {
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		rootCmd.SetArgs(nil)
		regionPreset = ""
	}()
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(help.String(), "seed-regions") {
		t.Fatalf("--help does not list seed-regions:\n%s", help.String())
	}

	rootCmd.SetArgs([]string{"seed-regions", "--preset", "galaxy"})
	if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "unknown region preset") {
		t.Fatalf("unknown preset: err = %v", err)
	}
	regionPreset = ""
	rootCmd.SetArgs([]string{"seed-regions"})
	if err := rootCmd.Execute(); err == nil {
		t.Fatal("missing --preset accepted")
	}
}
