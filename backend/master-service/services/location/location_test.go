package location

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"master-service/models"
	"master-service/pkg/base"
	apperrors "master-service/pkg/errors"
	repo "master-service/repositories/location"

	"github.com/google/uuid"
)

// fakeRegions is an in-memory RegionLookup.
type fakeRegions map[uuid.UUID]string

func (f fakeRegions) FindByID(id uuid.UUID) (*models.Region, error) {
	name, ok := f[id]
	if !ok {
		return nil, apperrors.ErrNotFound
	}
	return &models.Region{ID: id, Name: name}, nil
}
func (f fakeRegions) NamesByIDs(ids []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	for _, id := range ids {
		if n, ok := f[id]; ok {
			out[id] = n
		}
	}
	return out, nil
}

func newSvc(r *fakeLocationRepo) LocationServiceInterface {
	return NewLocationService(r, fakeRegions{})
}

type fakeLocationRepo struct {
	rows map[uuid.UUID]models.Location
}

func newFakeLocationRepo(seed ...models.Location) *fakeLocationRepo {
	f := &fakeLocationRepo{rows: map[uuid.UUID]models.Location{}}
	for _, l := range seed {
		f.rows[l.ID] = l
	}
	return f
}

func (f *fakeLocationRepo) Create(l *models.Location) error {
	if l.ID == uuid.Nil {
		l.ID = uuid.New()
	}
	f.rows[l.ID] = *l
	return nil
}
func (f *fakeLocationRepo) Update(l *models.Location) error { f.rows[l.ID] = *l; return nil }
func (f *fakeLocationRepo) Delete(id uuid.UUID) error       { delete(f.rows, id); return nil }
func (f *fakeLocationRepo) FindByID(id uuid.UUID) (*models.Location, error) {
	l, ok := f.rows[id]
	if !ok {
		return nil, apperrors.ErrNotFound
	}
	return &l, nil
}
func (f *fakeLocationRepo) FindByName(string) (*models.Location, error) {
	return nil, apperrors.ErrNotFound
}
func (f *fakeLocationRepo) FindByResourceAndAction(string, string) (*models.Location, error) {
	return nil, apperrors.ErrNotFound
}
func (f *fakeLocationRepo) FindAll(filter repo.LocationFilter) ([]*models.Location, error) {
	var out []*models.Location
	for id := range f.rows {
		l := f.rows[id]
		if filter.RegionID != nil && (l.RegionID == nil || *l.RegionID != *filter.RegionID) {
			continue
		}
		out = append(out, &l)
	}
	return out, nil
}
func (f *fakeLocationRepo) FindMany(int, int, string) ([]*models.Location, error) { return nil, nil }
func (f *fakeLocationRepo) Count(string) (int64, error)                           { return 0, nil }

func validationFields(t *testing.T, err error) map[string]string {
	t.Helper()
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.Code != apperrors.CodeValidationFailed {
		t.Fatalf("err = %v, want VALIDATION_FAILED", err)
	}
	return appErr.Fields
}

func f64(v float64) *float64 { return &v }

func TestCreate_ValidNamesCanonicalised(t *testing.T) {
	svc := newSvc(newFakeLocationRepo())
	got, err := svc.Create(base.NewBaseService(), &models.Location{
		Name: "HQ", Address: "Jl. Asia Afrika", City: "kota bandung", Province: "JAWA BARAT", Country: "indonesia",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got.City != "Kota Bandung" || got.Province != "Jawa Barat" || got.Country != "Indonesia" {
		t.Fatalf("stored %q / %q / %q", got.City, got.Province, got.Country)
	}
}

// An empty country is Indonesia, so province/city are still checked.
func TestCreate_EmptyCountryIsIndonesia(t *testing.T) {
	svc := newSvc(newFakeLocationRepo())
	_, err := svc.Create(base.NewBaseService(), &models.Location{Name: "HQ", City: "Gotham", Province: "Jawa Timur"})
	if f := validationFields(t, err); f["city"] != apperrors.FieldInvalidOption {
		t.Fatalf("fields = %v", f)
	}
	got, err := svc.Create(base.NewBaseService(), &models.Location{Name: "HQ", City: "Surabaya", Province: "Jawa Timur"})
	if err != nil || got.City != "Kota Surabaya" {
		t.Fatalf("short name with empty country: %v / %+v", err, got)
	}
}

func TestCreate_InvalidNamesRejected(t *testing.T) {
	svc := newSvc(newFakeLocationRepo())
	_, err := svc.Create(base.NewBaseService(), &models.Location{Name: "HQ", City: "Kota Bandung", Province: "Jawa Timur", Country: "Indonesia"})
	if f := validationFields(t, err); f["city"] != apperrors.FieldMismatch {
		t.Fatalf("city not in province: fields = %v", f)
	}
	_, err = svc.Create(base.NewBaseService(), &models.Location{Name: "HQ", Country: "Atlantis"})
	if f := validationFields(t, err); f["country"] != apperrors.FieldInvalidOption {
		t.Fatalf("unknown country: fields = %v", f)
	}
}

func TestCreate_NonIndonesiaSkipsRegionCheck(t *testing.T) {
	svc := newSvc(newFakeLocationRepo())
	got, err := svc.Create(base.NewBaseService(), &models.Location{
		Name: "SG Office", City: "Singapore", Province: "Central Region", Country: "sg",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got.Country != "Singapore" || got.City != "Singapore" || got.Province != "Central Region" {
		t.Fatalf("stored %q / %q / %q", got.City, got.Province, got.Country)
	}
}

// docs/region-master-plan.md 3.2: a short name that matches exactly one
// kabupaten/kota of the chosen province is stored in its canonical form.
func TestCreate_ShortCityNameResolved(t *testing.T) {
	svc := newSvc(newFakeLocationRepo())
	cases := []struct{ city, province, want string }{
		{"Surabaya", "Jawa Timur", "Kota Surabaya"},
		{"  surabaya ", "jawa timur", "Kota Surabaya"},
		{"Badung", "Bali", "Kabupaten Badung"},
		{"Kota Surabaya", "Jawa Timur", "Kota Surabaya"},
	}
	for _, tc := range cases {
		got, err := svc.Create(base.NewBaseService(), &models.Location{Name: "X", City: tc.city, Province: tc.province, Country: "Indonesia"})
		if err != nil {
			t.Fatalf("%q/%q: %v", tc.city, tc.province, err)
		}
		if got.City != tc.want {
			t.Errorf("%q/%q stored %q, want %q", tc.city, tc.province, got.City, tc.want)
		}
	}
}

func TestCreate_AmbiguousShortCityRejected(t *testing.T) {
	r := newFakeLocationRepo()
	svc := newSvc(r)
	_, err := svc.Create(base.NewBaseService(), &models.Location{Name: "X", City: "Bandung", Province: "Jawa Barat", Country: "Indonesia"})
	if f := validationFields(t, err); f["city"] != apperrors.FieldInvalidOption {
		t.Fatalf("fields = %v", f)
	}
	appErr, _ := apperrors.As(err)
	if !strings.Contains(appErr.Message, "Kabupaten Bandung") || !strings.Contains(appErr.Message, "Kota Bandung") {
		t.Fatalf("message does not name the candidates: %q", appErr.Message)
	}
	if len(r.rows) != 0 {
		t.Fatal("rejected location was stored")
	}
}

// Without a province there is no "chosen province" to resolve a short name in.
func TestCreate_ShortCityNeedsProvince(t *testing.T) {
	svc := newSvc(newFakeLocationRepo())
	_, err := svc.Create(base.NewBaseService(), &models.Location{Name: "X", City: "Surabaya", Country: "Indonesia"})
	if f := validationFields(t, err); f["city"] != apperrors.FieldInvalidOption {
		t.Fatalf("fields = %v", f)
	}
}

func TestUpdate_LegacyValuesAccepted(t *testing.T) {
	stored := models.Location{ID: uuid.New(), Name: "HQ", City: "Jakarta Selatan", Province: "DKI Jakarta", Country: "Indonesia"}
	svc := newSvc(newFakeLocationRepo(stored))

	got, err := svc.Update(base.NewBaseService(), stored.ID.String(), &models.Location{
		Name: "HQ Renamed", City: "Jakarta Selatan", Province: "DKI Jakarta", Country: "Indonesia", IsActive: true,
	}, UpdateFields{})
	if err != nil {
		t.Fatalf("Update with unchanged legacy values: %v", err)
	}
	if got.Name != "HQ Renamed" || got.City != "Jakarta Selatan" || got.Province != "DKI Jakarta" {
		t.Fatalf("got %+v", got)
	}

	_, err = svc.Update(base.NewBaseService(), stored.ID.String(), &models.Location{
		Name: "HQ", City: "Jakarta Timur", Province: "DKI Jakarta", Country: "Indonesia",
	}, UpdateFields{})
	if f := validationFields(t, err); f["city"] != apperrors.FieldInvalidOption {
		t.Fatalf("changed free-text city: fields = %v", f)
	}
}

// docs/region-master-plan.md 3.1: omitted coordinates keep the stored ones.
func TestUpdate_OmittedCoordinatesKept(t *testing.T) {
	stored := models.Location{ID: uuid.New(), Name: "SBY", City: "Kota Surabaya", Province: "Jawa Timur",
		Country: "Indonesia", Latitude: f64(-7.25), Longitude: f64(112.75)}
	r := newFakeLocationRepo(stored)
	svc := newSvc(r)
	body := func() *models.Location {
		return &models.Location{Name: "SBY 2", City: "Kota Surabaya", Province: "Jawa Timur", Country: "Indonesia", IsActive: true}
	}

	got, err := svc.Update(base.NewBaseService(), stored.ID.String(), body(), UpdateFields{})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got.Latitude == nil || *got.Latitude != -7.25 || got.Longitude == nil || *got.Longitude != 112.75 {
		t.Fatalf("coordinates lost: %v / %v", got.Latitude, got.Longitude)
	}
	if got.Name != "SBY 2" {
		t.Fatalf("name not updated: %q", got.Name)
	}

	b := body()
	b.Latitude, b.Longitude = f64(-7.3), f64(112.8)
	got, err = svc.Update(base.NewBaseService(), stored.ID.String(), b, UpdateFields{Latitude: true, Longitude: true})
	if err != nil || *got.Latitude != -7.3 || *got.Longitude != 112.8 {
		t.Fatalf("sent coordinates not stored: %v %v %v", err, got.Latitude, got.Longitude)
	}

	got, err = svc.Update(base.NewBaseService(), stored.ID.String(), body(), UpdateFields{Latitude: true, Longitude: true})
	if err != nil || got.Latitude != nil || got.Longitude != nil {
		t.Fatalf("null coordinates not cleared: %v %v %v", err, got.Latitude, got.Longitude)
	}
	if saved := r.rows[stored.ID]; saved.Latitude != nil {
		t.Fatal("stored row still has a latitude")
	}
}

func regionErrCode(t *testing.T, err error) (string, int) {
	t.Helper()
	appErr, ok := apperrors.As(err)
	if !ok {
		t.Fatalf("err = %v, want an AppError", err)
	}
	return appErr.Code, appErr.StatusCode
}

func TestCreate_RegionValidatedAndNamed(t *testing.T) {
	jatim := uuid.New()
	r := newFakeLocationRepo()
	svc := NewLocationService(r, fakeRegions{jatim: "Region Surabaya"})
	loc := func(region *uuid.UUID) *models.Location {
		return &models.Location{Name: "SBY", City: "Surabaya", Province: "Jawa Timur", Country: "Indonesia", RegionID: region}
	}

	unknown := uuid.New()
	_, err := svc.Create(base.NewBaseService(), loc(&unknown))
	if code, status := regionErrCode(t, err); code != apperrors.CodeLocationRegionNotFound || status != http.StatusUnprocessableEntity {
		t.Fatalf("unknown region: %s %d", code, status)
	}
	if len(r.rows) != 0 {
		t.Fatal("location with unknown region was stored")
	}

	got, err := svc.Create(base.NewBaseService(), loc(&jatim))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got.RegionID == nil || *got.RegionID != jatim || got.RegionName == nil || *got.RegionName != "Region Surabaya" {
		t.Fatalf("region = %v / %v", got.RegionID, got.RegionName)
	}

	got, err = svc.Create(base.NewBaseService(), loc(nil))
	if err != nil || got.RegionID != nil || got.RegionName != nil {
		t.Fatalf("no region: %v %+v", err, got)
	}
}

func TestUpdate_RegionKeptClearedOrChanged(t *testing.T) {
	jatim, jabar := uuid.New(), uuid.New()
	stored := models.Location{ID: uuid.New(), Name: "SBY", City: "Kota Surabaya", Province: "Jawa Timur", Country: "Indonesia", RegionID: &jatim}
	r := newFakeLocationRepo(stored)
	svc := NewLocationService(r, fakeRegions{jatim: "Region Surabaya", jabar: "Region Bandung"})
	body := func(region *uuid.UUID) *models.Location {
		return &models.Location{Name: "SBY", City: "Kota Surabaya", Province: "Jawa Timur", Country: "Indonesia", RegionID: region}
	}

	got, err := svc.Update(base.NewBaseService(), stored.ID.String(), body(nil), UpdateFields{})
	if err != nil || got.RegionID == nil || *got.RegionID != jatim || got.RegionName == nil || *got.RegionName != "Region Surabaya" {
		t.Fatalf("omitted region_id not kept: %v %+v", err, got)
	}

	got, err = svc.Update(base.NewBaseService(), stored.ID.String(), body(&jabar), UpdateFields{RegionID: true})
	if err != nil || got.RegionID == nil || *got.RegionID != jabar || *got.RegionName != "Region Bandung" {
		t.Fatalf("region not changed: %v %+v", err, got)
	}

	unknown := uuid.New()
	_, err = svc.Update(base.NewBaseService(), stored.ID.String(), body(&unknown), UpdateFields{RegionID: true})
	if code, _ := regionErrCode(t, err); code != apperrors.CodeLocationRegionNotFound {
		t.Fatalf("unknown region: %s", code)
	}
	if saved := r.rows[stored.ID]; saved.RegionID == nil || *saved.RegionID != jabar {
		t.Fatal("refused update changed the stored region")
	}

	got, err = svc.Update(base.NewBaseService(), stored.ID.String(), body(nil), UpdateFields{RegionID: true})
	if err != nil || got.RegionID != nil || got.RegionName != nil {
		t.Fatalf("null region_id not cleared: %v %+v", err, got)
	}
}

func TestFindAll_RegionFilterAndNames(t *testing.T) {
	jatim := uuid.New()
	a := models.Location{ID: uuid.New(), Name: "A", RegionID: &jatim}
	b := models.Location{ID: uuid.New(), Name: "B"}
	svc := NewLocationService(newFakeLocationRepo(a, b), fakeRegions{jatim: "Region Surabaya"})

	all, err := svc.FindAll(base.NewBaseService(), repo.LocationFilter{})
	if err != nil || len(*all) != 2 {
		t.Fatalf("FindAll: %v %v", err, all)
	}
	for _, l := range *all {
		if l.ID == a.ID && (l.RegionName == nil || *l.RegionName != "Region Surabaya") {
			t.Errorf("A region_name = %v", l.RegionName)
		}
		if l.ID == b.ID && l.RegionName != nil {
			t.Errorf("B region_name = %v", *l.RegionName)
		}
	}

	filtered, err := svc.FindAll(base.NewBaseService(), repo.LocationFilter{RegionID: &jatim})
	if err != nil || len(*filtered) != 1 || (*filtered)[0].ID != a.ID {
		t.Fatalf("filtered: %v %v", err, filtered)
	}

	one, err := svc.FindById(base.NewBaseService(), a.ID.String())
	if err != nil || one.RegionName == nil || *one.RegionName != "Region Surabaya" {
		t.Fatalf("FindById: %v %+v", err, one)
	}
}
