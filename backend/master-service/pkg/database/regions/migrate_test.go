package regions

import (
	"strings"
	"sync"
	"testing"

	"master-service/models"

	"gorm.io/gorm/schema"
)

// The live-code uniqueness (docs/region-master-plan.md 1.1) comes from the
// model tag, so AutoMigrate creates it as a partial unique index.
func TestRegionCodeIndexIsPartialUnique(t *testing.T) {
	s, err := schema.Parse(&models.Region{}, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatal(err)
	}
	if s.Table != "regions" {
		t.Fatalf("table = %q", s.Table)
	}
	var found bool
	for _, idx := range s.ParseIndexes() {
		if idx.Name != models.RegionCodeIndex {
			continue
		}
		found = true
		if idx.Class != "UNIQUE" || idx.Where != "deleted_at IS NULL" || len(idx.Fields) != 1 || idx.Fields[0].DBName != "code" {
			t.Fatalf("index = class %q where %q fields %d", idx.Class, idx.Where, len(idx.Fields))
		}
	}
	if !found {
		t.Fatalf("index %s not declared", models.RegionCodeIndex)
	}
	for col, want := range map[string]string{"scope": "DOMESTIC", "sort_order": "0", "is_active": "true"} {
		f := s.LookUpField(col)
		if f == nil || f.DefaultValue != want {
			t.Errorf("%s default = %+v, want %s", col, f, want)
		}
	}
}

func TestLocationRegionColumn(t *testing.T) {
	s, err := schema.Parse(&models.Location{}, &sync.Map{}, schema.NamingStrategy{})
	if err != nil {
		t.Fatal(err)
	}
	if f := s.LookUpField("region_id"); f == nil || f.DBName != "region_id" {
		t.Fatal("locations.region_id is not a column")
	}
	if f := s.LookUpField("RegionName"); f != nil && f.DBName != "" {
		t.Fatalf("region_name must not be a column, got %q", f.DBName)
	}
	if fk := foreignKeyStatement(); !strings.Contains(fk, "FOREIGN KEY (region_id) REFERENCES regions (id)") ||
		!strings.Contains(fk, "conname = '"+LocationRegionFK+"'") {
		t.Fatalf("fk statement: %s", fk)
	}
}
