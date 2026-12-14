package imports

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"master-service/models"
	"master-service/pkg/importer"
	locationRepo "master-service/repositories/location"
	regionRepo "master-service/repositories/region"
	locationSvc "master-service/services/location"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const locationTestDDL = `
CREATE TABLE regions (
	id TEXT PRIMARY KEY,
	code TEXT NOT NULL,
	name TEXT NOT NULL,
	scope TEXT NOT NULL DEFAULT 'DOMESTIC',
	description TEXT,
	head_employee_id TEXT,
	sort_order INTEGER NOT NULL DEFAULT 0,
	is_active NUMERIC DEFAULT 1,
	created_at DATETIME,
	updated_at DATETIME,
	deleted_at DATETIME);
CREATE UNIQUE INDEX uq_regions_code_live ON regions (code) WHERE deleted_at IS NULL;
CREATE TABLE locations (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	address TEXT NOT NULL DEFAULT '',
	city TEXT NOT NULL DEFAULT '',
	province TEXT,
	postal_code TEXT,
	country TEXT DEFAULT 'Indonesia',
	latitude REAL,
	longitude REAL,
	is_active NUMERIC DEFAULT 1,
	created_at DATETIME,
	updated_at DATETIME,
	deleted_at DATETIME,
	company_id TEXT,
	parent_location_id TEXT,
	level INTEGER,
	office_code TEXT,
	office_function TEXT NOT NULL DEFAULT 'operational',
	head_employee_id TEXT,
	region_id TEXT);
`

func openLocationImportDB(t *testing.T) (*gorm.DB, *importer.Schema) {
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
	if err := db.Exec(locationTestDDL).Error; err != nil {
		t.Fatalf("create tables: %v", err)
	}
	svc := locationSvc.NewLocationService(locationRepo.NewLocationRepository(db), regionRepo.NewRegionRepository(db))
	return db, newLocationSchema(db, svc)
}

func addLocationRegion(t *testing.T, db *gorm.DB, code, name string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	now := time.Now()
	if err := db.Exec(`INSERT INTO regions (id, code, name, scope, is_active, created_at, updated_at) VALUES (?, ?, ?, 'DOMESTIC', 1, ?, ?)`,
		id.String(), code, name, now, now).Error; err != nil {
		t.Fatalf("insert region: %v", err)
	}
	return id
}

func buildLocationXLSX(t *testing.T, header []any, rows [][]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	_ = f.SetSheetName("Sheet1", importer.SheetData)
	put := func(r int, vals []any) {
		for i, v := range vals {
			if v == nil {
				continue
			}
			cell, _ := excelize.CoordinatesToCellName(i+1, r)
			if err := f.SetCellValue(importer.SheetData, cell, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	put(1, header)
	for i, r := range rows {
		put(i+2, r)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

var stdLocationHeader = []any{
	"Nama Lokasi *", "Alamat *", "Kota / Kabupaten *", "Provinsi", "Kode Pos",
	"Negara", "Region", "Latitude", "Longitude", "Aktif",
}

func TestLocationImport_TemplateIncludesDropdownsAndOptions(t *testing.T) {
	db, schema := openLocationImportDB(t)
	addLocationRegion(t, db, "JATIM", "Region Jawa Timur")

	b, err := importer.BuildTemplate(context.Background(), schema, importer.DefaultLimits())
	if err != nil {
		t.Fatalf("BuildTemplate: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if got := f.GetSheetList(); len(got) != 3 || got[0] != importer.SheetData {
		t.Fatalf("sheets = %v", got)
	}
	// Daftar col A = province options, col B = country options, col C = region codes
	vProv, _ := f.GetCellValue(importer.SheetLists, "A2")
	vCountry, _ := f.GetCellValue(importer.SheetLists, "B2")
	vRegion, _ := f.GetCellValue(importer.SheetLists, "C2")
	if vProv == "" || vCountry == "" || vRegion != "JATIM" {
		t.Fatalf("Daftar values = %q, %q, %q", vProv, vCountry, vRegion)
	}
}

func TestLocationImport_CreateCanonicalizeReimportUnchangedAndPartialUpdate(t *testing.T) {
	ctx := context.Background()
	db, schema := openLocationImportDB(t)
	jatimID := addLocationRegion(t, db, "JATIM", "Region Jawa Timur")
	sgRegID := addLocationRegion(t, db, "SGP", "Region Singapore")

	content := buildLocationXLSX(t, stdLocationHeader, [][]any{
		{"Surabaya Branch", "Jl. Ahmad Yani No. 88", "Surabaya", "jawa timur", "60234", nil, "JATIM", -7.2575, 112.7521, "Ya"},
		{"SG Office", "10 Marina Blvd", "Singapore", "Central Region", "018983", "sg", "Region Singapore", 1.2804, 103.854, "Tidak"},
	})
	parsed, ferr := importer.ReadWorkbook(content, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}

	prev, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil || prev.Create != 2 || prev.Invalid != 0 {
		t.Fatalf("preview: err=%v rep=%+v", err, prev)
	}

	rep, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep.Create != 2 {
		t.Fatalf("commit: err=%v rep=%+v", err, rep)
	}

	var sby, sg models.Location
	db.First(&sby, "name = ?", "Surabaya Branch")
	db.First(&sg, "name = ?", "SG Office")
	if sby.City != "Kota Surabaya" || sby.Province != "Jawa Timur" || sby.Country != "Indonesia" ||
		sby.RegionID == nil || *sby.RegionID != jatimID ||
		sby.Latitude == nil || *sby.Latitude != -7.2575 || sby.Longitude == nil || *sby.Longitude != 112.7521 || !sby.IsActive {
		t.Fatalf("sby = %+v", sby)
	}
	if sg.Country != "Singapore" || sg.City != "Singapore" || sg.Province != "Central Region" ||
		sg.RegionID == nil || *sg.RegionID != sgRegID || sg.IsActive {
		t.Fatalf("sg = %+v", sg)
	}

	// Re-importing identical rows produces Unchanged.
	rep2, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep2.Unchanged != 2 || rep2.Create != 0 || rep2.Update != 0 {
		t.Fatalf("re-import: err=%v rep=%+v", err, rep2)
	}

	// Partial update preserving optional fields left blank (and matching "Surabaya" against canonical "Kota Surabaya").
	updBytes := buildLocationXLSX(t, []any{"Nama Lokasi *", "Alamat *", "Kota / Kabupaten *"}, [][]any{
		{"surabaya branch", "Jl. Ahmad Yani No. 99", "Surabaya"},
		{"SG Office", "10 Marina Blvd", "Singapore"},
	})
	updParsed, ferr := importer.ReadWorkbook(updBytes, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("upd ReadWorkbook: %v", ferr)
	}
	rep3, err := importer.Run(ctx, schema, updParsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep3.Update != 1 || rep3.Unchanged != 1 {
		t.Fatalf("partial update: err=%v rep=%+v", err, rep3)
	}
	var sbyAfter models.Location
	db.First(&sbyAfter, "name = ?", "Surabaya Branch")
	if sbyAfter.Address != "Jl. Ahmad Yani No. 99" || sbyAfter.City != "Kota Surabaya" ||
		sbyAfter.Province != "Jawa Timur" || sbyAfter.PostalCode != "60234" || sbyAfter.Country != "Indonesia" ||
		sbyAfter.RegionID == nil || *sbyAfter.RegionID != jatimID ||
		sbyAfter.Latitude == nil || *sbyAfter.Latitude != -7.2575 || !sbyAfter.IsActive {
		t.Fatalf("optional fields not preserved: %+v", sbyAfter)
	}
}

func TestLocationImport_LegacyCityAndValidationErrors(t *testing.T) {
	ctx := context.Background()
	db, schema := openLocationImportDB(t)
	now := time.Now()

	// Legacy location saved before reference validation.
	_ = db.Exec(`INSERT INTO locations (id, name, address, city, province, country, is_active, office_function, created_at, updated_at) VALUES (?, 'Legacy HQ', 'Jl. Sudirman 1', 'Jakarta Selatan', 'DKI Jakarta', 'Indonesia', 1, 'operational', ?, ?)`,
		uuid.NewString(), now, now).Error

	// Duplicate existing location name.
	_ = db.Exec(`INSERT INTO locations (id, name, address, city, province, country, is_active, office_function, created_at, updated_at) VALUES (?, 'Dup Branch', 'Addr 1', 'Kota Surabaya', 'Jawa Timur', 'Indonesia', 1, 'operational', ?, ?)`,
		uuid.NewString(), now, now).Error
	_ = db.Exec(`INSERT INTO locations (id, name, address, city, province, country, is_active, office_function, created_at, updated_at) VALUES (?, 'Dup Branch', 'Addr 2', 'Kota Surabaya', 'Jawa Timur', 'Indonesia', 1, 'operational', ?, ?)`,
		uuid.NewString(), now, now).Error

	// Two active regions with the same display name.
	addLocationRegion(t, db, "SAME-1", "Same Region")
	addLocationRegion(t, db, "SAME-2", "Same Region")

	content := buildLocationXLSX(t, stdLocationHeader, [][]any{
		{"Legacy HQ", "Jl. Sudirman No. 2", "Jakarta Selatan", "DKI Jakarta", nil, "Indonesia", nil, nil, nil, "Ya"},  // row 2: valid legacy update
		{"Bandung Amb", "Jl. Asia Afrika", "Bandung", "Jawa Barat", nil, "Indonesia", nil, nil, nil, nil},            // row 3: AMBIGUOUS_CITY
		{"Mismatch Loc", "Jl. Tunjungan", "Kota Bandung", "Jawa Timur", nil, "Indonesia", nil, nil, nil, nil},        // row 4: REFERENCE_MISMATCH
		{"Bad City", "Jl. Gotham", "Gotham", "Jawa Timur", nil, "Indonesia", nil, nil, nil, nil},                     // row 5: INVALID_OPTION (unknown city)
		{"No Prov Short", "Jl. Basuki", "Surabaya", nil, nil, "Indonesia", nil, nil, nil, nil},                       // row 6: INVALID_OPTION (short city needs province)
		{"Bad Prov", "Jl. Antah", "Kota Surabaya", "Wakanda", nil, "Indonesia", nil, nil, nil, nil},                  // row 7: INVALID_OPTION (unknown province)
		{"Bad Country", "Jl. Atlantis", "Atlantis", nil, nil, "Atlantis", nil, nil, nil, nil},                        // row 8: INVALID_OPTION (unknown country)
		{"Bad Region", "Jl. Reg", "Kota Surabaya", "Jawa Timur", nil, "Indonesia", "NO-REG", nil, nil, nil},          // row 9: REFERENCE_NOT_FOUND
		{"Amb Region", "Jl. Reg 2", "Kota Surabaya", "Jawa Timur", nil, "Indonesia", "Same Region", nil, nil, nil},   // row 10: AMBIGUOUS_REFERENCE
		{"Dup Branch", "Jl. Dup", "Kota Surabaya", "Jawa Timur", nil, "Indonesia", nil, nil, nil, nil},               // row 11: AMBIGUOUS_REFERENCE
		{"Bad Lat", "Jl. Lat", "Kota Surabaya", "Jawa Timur", nil, "Indonesia", nil, 95.5, 112.0, nil},               // row 12: OUT_OF_RANGE
		{"Bad Lng", "Jl. Lng", "Kota Surabaya", "Jawa Timur", nil, "Indonesia", nil, -7.2, -185.0, nil},              // row 13: OUT_OF_RANGE
	})
	parsed, ferr := importer.ReadWorkbook(content, schema, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}
	rep, err := importer.Run(ctx, schema, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("Run preview: %v", err)
	}
	if rep.Update != 1 || rep.Invalid != 11 {
		t.Fatalf("report = %+v", rep)
	}
	byRow := map[int]importer.CellError{}
	for _, e := range rep.Errors {
		byRow[e.Row] = e
	}
	want := map[int]string{
		3:  "AMBIGUOUS_CITY",
		4:  "REFERENCE_MISMATCH",
		5:  "INVALID_OPTION",
		6:  "INVALID_OPTION",
		7:  "INVALID_OPTION",
		8:  "INVALID_OPTION",
		9:  "REFERENCE_NOT_FOUND",
		10: "AMBIGUOUS_REFERENCE",
		11: "AMBIGUOUS_REFERENCE",
		12: "OUT_OF_RANGE",
		13: "OUT_OF_RANGE",
	}
	for row, wantCode := range want {
		if byRow[row].Code != wantCode {
			t.Errorf("row %d code = %q, want %q (err=%+v)", row, byRow[row].Code, wantCode, byRow[row])
		}
	}
	if !strings.Contains(byRow[3].Message, "Kabupaten Bandung") || !strings.Contains(byRow[3].Message, "Kota Bandung") {
		t.Errorf("AMBIGUOUS_CITY message should list candidates, got %q", byRow[3].Message)
	}
}
