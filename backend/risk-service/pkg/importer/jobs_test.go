package importer

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openTestDB(t *testing.T) *GormStore {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	store := NewGormStore(db)
	if err := store.Migrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return store
}

func TestGormStore_Lifecycle(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)

	// Migrate is idempotent.
	if err := store.Migrate(); err != nil {
		t.Fatalf("second migrate: %v", err)
	}

	if _, err := store.Get(ctx, uuid.New()); !errors.Is(err, ErrJobNotFound) {
		t.Fatalf("missing get err = %v, want ErrJobNotFound", err)
	}

	t0 := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	rep := &Report{
		DryRun: true, Total: 2, Create: 1, Update: 1,
		Rows: []RowResult{{Row: 2, Key: "A", Action: ActionCreate}},
	}
	j1 := &Job{
		ID: uuid.New(), Module: "master.region", FileName: "regions.xlsx", FileSHA256: "abc123",
		FileSize: 120, Status: StatusPreviewed, CreatedBy: "u1", FileContent: []byte("PK\x03\x04test"),
		CreatedAt: t0, UpdatedAt: t0,
	}
	j1.applyReport(rep)
	if err := store.Create(ctx, j1); err != nil {
		t.Fatalf("create j1: %v", err)
	}

	got, err := store.Get(ctx, j1.ID)
	if err != nil {
		t.Fatalf("get j1: %v", err)
	}
	if got.Module != "master.region" || string(got.FileContent) != "PK\x03\x04test" ||
		got.Report == nil || got.Report.Create != 1 || len(got.Report.Rows) != 1 ||
		got.Total != 2 || got.Created != 1 || got.Updated != 1 {
		t.Fatalf("round-trip mismatch: %+v", got)
	}

	// Claim succeeds once and fails the second time.
	ok, err := store.Claim(ctx, j1.ID, "u1")
	if err != nil || !ok {
		t.Fatalf("first claim = %v, %v", ok, err)
	}
	ok, err = store.Claim(ctx, j1.ID, "u1")
	if err != nil || ok {
		t.Fatalf("second claim = %v, %v (want false)", ok, err)
	}

	// Save completed state with cleared FileContent.
	fin := t0.Add(time.Minute)
	got.Status = StatusCompleted
	got.CommittedBy = "u1"
	got.FinishedAt = &fin
	got.FileContent = nil
	got.Report.DryRun = false
	got.applyReport(got.Report)
	if err := store.Save(ctx, got); err != nil {
		t.Fatalf("save: %v", err)
	}
	saved, err := store.Get(ctx, j1.ID)
	if err != nil || saved.Status != StatusCompleted || saved.FinishedAt == nil || len(saved.FileContent) != 0 {
		t.Fatalf("saved mismatch: %+v err=%v", saved, err)
	}

	// Add older and newer previewed jobs and a different module job for List & PurgePreviews.
	oldPreview := &Job{
		ID: uuid.New(), Module: "master.region", FileName: "old.xlsx", FileSHA256: "old",
		Status: StatusPreviewed, CreatedBy: "u1", FileContent: []byte("PK\x03\x04old"),
		CreatedAt: t0.Add(-2 * time.Hour), UpdatedAt: t0.Add(-2 * time.Hour),
	}
	newPreview := &Job{
		ID: uuid.New(), Module: "master.region", FileName: "new.xlsx", FileSHA256: "new",
		Status: StatusPreviewed, CreatedBy: "u2", FileContent: []byte("PK\x03\x04new"),
		CreatedAt: t0.Add(5 * time.Minute), UpdatedAt: t0.Add(5 * time.Minute),
	}
	otherMod := &Job{
		ID: uuid.New(), Module: "master.company", FileName: "co.xlsx", FileSHA256: "co",
		Status: StatusPreviewed, CreatedBy: "u2", FileContent: []byte("PK\x03\x04co"),
		CreatedAt: t0.Add(-2 * time.Hour), UpdatedAt: t0.Add(-2 * time.Hour),
	}
	for _, j := range []*Job{oldPreview, newPreview, otherMod} {
		if err := store.Create(ctx, j); err != nil {
			t.Fatalf("create %s: %v", j.FileName, err)
		}
	}

	// List filters by allowed modules, orders newest first, respects limit, omits FileContent and Report.
	list, err := store.List(ctx, []string{"master.region"}, 2)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 || list[0].ID != newPreview.ID || list[1].ID != j1.ID {
		t.Fatalf("list order/limit mismatch: %+v", list)
	}
	for _, item := range list {
		if len(item.FileContent) != 0 || item.Report != nil {
			t.Errorf("list item %s should omit file_content and report", item.ID)
		}
	}

	// PurgePreviews removes only StatusPreviewed jobs older than cutoff.
	cutoff := t0.Add(-30 * time.Minute)
	if err := store.PurgePreviews(ctx, cutoff); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if _, err := store.Get(ctx, oldPreview.ID); !errors.Is(err, ErrJobNotFound) {
		t.Errorf("old preview should be purged, err=%v", err)
	}
	if _, err := store.Get(ctx, otherMod.ID); !errors.Is(err, ErrJobNotFound) {
		t.Errorf("old otherMod preview should be purged, err=%v", err)
	}
	if _, err := store.Get(ctx, newPreview.ID); err != nil {
		t.Errorf("new preview should remain, err=%v", err)
	}
	if _, err := store.Get(ctx, j1.ID); err != nil {
		t.Errorf("completed job should remain, err=%v", err)
	}
}

func TestGormStore_MappingProfilesAndJobMapping(t *testing.T) {
	ctx := context.Background()
	store := openTestDB(t)

	t0 := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	spec := MappingSpec{
		Sheet:     "Custom",
		HeaderRow: 3,
		Columns: []ColumnMapping{
			{ColumnKey: "code", SourceHeader: "Kode"},
			{ColumnKey: "name", SourceHeader: "Nama"},
		},
		ValueMaps: map[string]map[string]string{
			"scope": {"Domestik": "DOMESTIC"},
		},
	}
	p1 := &MappingProfile{
		ID:              uuid.New(),
		Module:          "master.region",
		Name:            "Tim Audit A",
		Description:     "Format tahunan",
		HeaderSignature: ComputeHeaderSignature([]string{"Kode", "Nama"}),
		Mapping:         spec,
		CreatedBy:       "u1",
		CreatedAt:       t0,
		UpdatedAt:       t0,
	}
	if err := store.CreateProfile(ctx, p1); err != nil {
		t.Fatalf("CreateProfile: %v", err)
	}

	// Duplicate name (case-insensitive) in same module returns ErrProfileNameTaken.
	dup := &MappingProfile{
		Module:    "master.region",
		Name:      "  tim audit a ",
		Mapping:   spec,
		CreatedBy: "u2",
	}
	if err := store.CreateProfile(ctx, dup); !errors.Is(err, ErrProfileNameTaken) {
		t.Fatalf("duplicate name err = %v, want ErrProfileNameTaken", err)
	}

	// Same name in another module is allowed.
	otherMod := &MappingProfile{
		Module:    "master.company",
		Name:      "Tim Audit A",
		Mapping:   spec,
		CreatedBy: "u1",
	}
	if err := store.CreateProfile(ctx, otherMod); err != nil {
		t.Fatalf("same name in other module failed: %v", err)
	}

	got, err := store.GetProfile(ctx, p1.ID)
	if err != nil {
		t.Fatalf("GetProfile: %v", err)
	}
	if got.Mapping.Sheet != "Custom" || got.Mapping.HeaderRow != 3 ||
		len(got.Mapping.Columns) != 2 || got.Mapping.ValueMaps["scope"]["Domestik"] != "DOMESTIC" {
		t.Fatalf("profile round-trip mismatch: %+v", got)
	}

	list, err := store.ListProfiles(ctx, "master.region")
	if err != nil || len(list) != 1 || list[0].ID != p1.ID {
		t.Fatalf("ListProfiles = %+v, err=%v", list, err)
	}

	got.Name = "Tim Audit A v2"
	got.UpdatedAt = t0.Add(time.Minute)
	if err := store.UpdateProfile(ctx, got); err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}
	got2, _ := store.GetProfile(ctx, p1.ID)
	if got2.Name != "Tim Audit A v2" {
		t.Fatalf("updated name = %q", got2.Name)
	}

	if err := store.DeleteProfile(ctx, p1.ID); err != nil {
		t.Fatalf("DeleteProfile: %v", err)
	}
	if err := store.DeleteProfile(ctx, p1.ID); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("second delete = %v, want ErrProfileNotFound", err)
	}

	// Job.Mapping JSON round-trip and List omission.
	j := &Job{
		ID: uuid.New(), Module: "master.region", FileName: "custom.xlsx",
		Status: StatusPreviewed, CreatedBy: "u1", Mapping: &spec,
		CreatedAt: t0, UpdatedAt: t0,
	}
	if err := store.Create(ctx, j); err != nil {
		t.Fatalf("Create job with mapping: %v", err)
	}
	jGot, err := store.Get(ctx, j.ID)
	if err != nil || jGot.Mapping == nil || jGot.Mapping.HeaderRow != 3 {
		t.Fatalf("job mapping round-trip: %+v, err=%v", jGot, err)
	}
	jList, err := store.List(ctx, []string{"master.region"}, 10)
	if err != nil || len(jList) != 1 || jList[0].Mapping != nil {
		t.Fatalf("job list should omit mapping: %+v, err=%v", jList, err)
	}
}
