package region

import (
	"net/http"
	"testing"

	"master-service/models"
	"master-service/pkg/base"
	apperrors "master-service/pkg/errors"
	repo "master-service/repositories/region"

	"github.com/google/uuid"
)

// fakeRepo is an in-memory IRegionRepository. deleted holds soft-deleted rows.
type fakeRepo struct {
	rows      map[uuid.UUID]models.Region
	deleted   map[uuid.UUID]models.Region
	branches  map[uuid.UUID]int64
	employees map[uuid.UUID]string
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		rows: map[uuid.UUID]models.Region{}, deleted: map[uuid.UUID]models.Region{},
		branches: map[uuid.UUID]int64{}, employees: map[uuid.UUID]string{},
	}
}

func (f *fakeRepo) Create(r *models.Region) error {
	if r.ID == uuid.Nil {
		r.ID = uuid.New()
	}
	f.rows[r.ID] = *r
	return nil
}
func (f *fakeRepo) Update(r *models.Region) error { f.rows[r.ID] = *r; return nil }
func (f *fakeRepo) Delete(id uuid.UUID) error {
	f.deleted[id] = f.rows[id]
	delete(f.rows, id)
	return nil
}
func (f *fakeRepo) FindByID(id uuid.UUID) (*models.Region, error) {
	r, ok := f.rows[id]
	if !ok {
		return nil, apperrors.ErrNotFound
	}
	return &r, nil
}
func (f *fakeRepo) FindByCode(code string) (*models.Region, error) {
	for _, r := range f.rows {
		if r.Code == code {
			cp := r
			return &cp, nil
		}
	}
	return nil, apperrors.ErrNotFound
}
func (f *fakeRepo) CodeUsed(code string) (bool, error) {
	if _, err := f.FindByCode(code); err == nil {
		return true, nil
	}
	for _, r := range f.deleted {
		if r.Code == code {
			return true, nil
		}
	}
	return false, nil
}
func (f *fakeRepo) List(filter repo.Filter) ([]models.Region, error) {
	var out []models.Region
	for _, r := range f.rows {
		if filter.Scope != "" && r.Scope != filter.Scope {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}
func (f *fakeRepo) CountBranches(ids []uuid.UUID) (map[uuid.UUID]int64, error) {
	out := map[uuid.UUID]int64{}
	for _, id := range ids {
		if n := f.branches[id]; n > 0 {
			out[id] = n
		}
	}
	return out, nil
}
func (f *fakeRepo) Branches(uuid.UUID) ([]models.RegionBranch, error) {
	return []models.RegionBranch{}, nil
}
func (f *fakeRepo) NamesByIDs([]uuid.UUID) (map[uuid.UUID]string, error) {
	return map[uuid.UUID]string{}, nil
}
func (f *fakeRepo) EmployeeExists(id uuid.UUID) (bool, error) {
	_, ok := f.employees[id]
	return ok, nil
}
func (f *fakeRepo) EmployeeNames(ids []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	for _, id := range ids {
		if n, ok := f.employees[id]; ok {
			out[id] = n
		}
	}
	return out, nil
}

func ctx() *base.BaseService { return base.NewBaseService() }
func strp(s string) *string  { return &s }
func intp(i int) *int        { return &i }
func boolp(b bool) *bool     { return &b }

func wantCode(t *testing.T, err error, code string, status int) {
	t.Helper()
	appErr, ok := apperrors.As(err)
	if !ok || appErr.Code != code || appErr.StatusCode != status {
		t.Fatalf("err = %v, want %s %d", err, code, status)
	}
}

func TestCreate_NormalisesAndDefaults(t *testing.T) {
	f := newFakeRepo()
	head := uuid.New()
	f.employees[head] = "Budi Santoso"
	svc := NewService(f)

	got, err := svc.Create(ctx(), CreateInput{
		Code: "  jatim ", Name: " Region Surabaya ", Scope: "domestic",
		Description: strp("  "), HeadEmployeeID: &head,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got.Code != "JATIM" || got.Name != "Region Surabaya" || got.Scope != models.RegionScopeDomestic {
		t.Fatalf("stored %q / %q / %q", got.Code, got.Name, got.Scope)
	}
	if got.Description != nil || !got.IsActive || got.SortOrder != 0 {
		t.Fatalf("defaults: description=%v active=%v sort=%d", got.Description, got.IsActive, got.SortOrder)
	}
	if got.HeadEmployeeName == nil || *got.HeadEmployeeName != "Budi Santoso" || got.BranchCount != 0 {
		t.Fatalf("view: head=%v branches=%d", got.HeadEmployeeName, got.BranchCount)
	}

	got, err = svc.Create(ctx(), CreateInput{Code: "INT", Name: "Asia", Scope: "INTERNATIONAL", SortOrder: intp(5), IsActive: boolp(false)})
	if err != nil || got.IsActive || got.SortOrder != 5 || got.HeadEmployeeName != nil {
		t.Fatalf("explicit is_active/sort_order: %v %+v", err, got)
	}
}

func TestCreate_Rules(t *testing.T) {
	f := newFakeRepo()
	svc := NewService(f)
	if _, err := svc.Create(ctx(), CreateInput{Code: "JATIM", Name: "Region Surabaya", Scope: "DOMESTIC"}); err != nil {
		t.Fatal(err)
	}

	_, err := svc.Create(ctx(), CreateInput{Code: "jatim", Name: "Other", Scope: "DOMESTIC"})
	wantCode(t, err, apperrors.CodeRegionCodeTaken, http.StatusConflict)

	_, err = svc.Create(ctx(), CreateInput{Code: "X", Name: "X", Scope: "LOCAL"})
	wantCode(t, err, apperrors.CodeRegionScopeInvalid, http.StatusUnprocessableEntity)

	_, err = svc.Create(ctx(), CreateInput{Code: "X", Name: "X", Scope: ""})
	wantCode(t, err, apperrors.CodeValidationFailed, http.StatusBadRequest)

	unknown := uuid.New()
	_, err = svc.Create(ctx(), CreateInput{Code: "X", Name: "X", Scope: "DOMESTIC", HeadEmployeeID: &unknown})
	wantCode(t, err, apperrors.CodeRegionHeadNotFound, http.StatusUnprocessableEntity)

	_, err = svc.Create(ctx(), CreateInput{Code: " ", Name: "", Scope: "DOMESTIC"})
	wantCode(t, err, apperrors.CodeValidationFailed, http.StatusBadRequest)
	if e, _ := apperrors.As(err); e.Fields["code"] != apperrors.FieldRequired || e.Fields["name"] != apperrors.FieldRequired {
		t.Fatalf("fields = %v", e.Fields)
	}

	_, err = svc.Create(ctx(), CreateInput{Code: "ABCDEFGHIJKLMNOPQRSTUVWXYZ12345", Name: "X", Scope: "DOMESTIC"})
	wantCode(t, err, apperrors.CodeValidationFailed, http.StatusBadRequest)

	if len(f.rows) != 1 {
		t.Fatalf("refused creates were stored: %d rows", len(f.rows))
	}
}

func TestUpdate_PartialAndClears(t *testing.T) {
	f := newFakeRepo()
	head, other := uuid.New(), uuid.New()
	f.employees[head], f.employees[other] = "Budi", "Sari"
	svc := NewService(f)
	created, err := svc.Create(ctx(), CreateInput{
		Code: "JATIM", Name: "Region Surabaya", Scope: "DOMESTIC", Description: strp("East Java"),
		HeadEmployeeID: &head, SortOrder: intp(40),
	})
	if err != nil {
		t.Fatal(err)
	}
	id := created.ID.String()

	// Only the name: everything else keeps its value.
	got, err := svc.Update(ctx(), id, UpdateInput{Name: strp("Regional Surabaya")})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got.Name != "Regional Surabaya" || got.Code != "JATIM" || got.SortOrder != 40 || !got.IsActive ||
		got.Description == nil || *got.Description != "East Java" || got.HeadEmployeeID == nil || *got.HeadEmployeeID != head {
		t.Fatalf("partial update changed other fields: %+v", got)
	}

	got, err = svc.Update(ctx(), id, UpdateInput{HeadEmployeeIDSet: true, HeadEmployeeID: &other, IsActive: boolp(false)})
	if err != nil || *got.HeadEmployeeID != other || *got.HeadEmployeeName != "Sari" || got.IsActive {
		t.Fatalf("head change: %v %+v", err, got)
	}

	got, err = svc.Update(ctx(), id, UpdateInput{HeadEmployeeIDSet: true, DescriptionSet: true})
	if err != nil || got.HeadEmployeeID != nil || got.HeadEmployeeName != nil || got.Description != nil {
		t.Fatalf("null did not clear: %v %+v", err, got)
	}

	unknown := uuid.New()
	_, err = svc.Update(ctx(), id, UpdateInput{HeadEmployeeIDSet: true, HeadEmployeeID: &unknown})
	wantCode(t, err, apperrors.CodeRegionHeadNotFound, http.StatusUnprocessableEntity)

	_, err = svc.Update(ctx(), id, UpdateInput{Scope: strp("galactic")})
	wantCode(t, err, apperrors.CodeRegionScopeInvalid, http.StatusUnprocessableEntity)

	// Own code (any case) is not "taken"; another region's code is.
	if _, err := svc.Update(ctx(), id, UpdateInput{Code: strp("jatim")}); err != nil {
		t.Fatalf("own code: %v", err)
	}
	if _, err := svc.Create(ctx(), CreateInput{Code: "JABAR", Name: "Region Bandung", Scope: "DOMESTIC"}); err != nil {
		t.Fatal(err)
	}
	_, err = svc.Update(ctx(), id, UpdateInput{Code: strp("jabar")})
	wantCode(t, err, apperrors.CodeRegionCodeTaken, http.StatusConflict)

	_, err = svc.Update(ctx(), uuid.NewString(), UpdateInput{})
	wantCode(t, err, apperrors.CodeRegionNotFound, http.StatusNotFound)
	_, err = svc.Update(ctx(), "nope", UpdateInput{})
	wantCode(t, err, apperrors.CodeInvalidID, http.StatusBadRequest)
}

// A head employee that was removed later does not block unrelated edits.
func TestUpdate_UnchangedMissingHeadNotRechecked(t *testing.T) {
	f := newFakeRepo()
	head := uuid.New()
	f.employees[head] = "Budi"
	svc := NewService(f)
	created, _ := svc.Create(ctx(), CreateInput{Code: "A", Name: "A", Scope: "DOMESTIC", HeadEmployeeID: &head})
	delete(f.employees, head)
	if _, err := svc.Update(ctx(), created.ID.String(), UpdateInput{Name: strp("B"), HeadEmployeeIDSet: true, HeadEmployeeID: &head}); err != nil {
		t.Fatalf("Update: %v", err)
	}
}

func TestDelete_InUseRefused(t *testing.T) {
	f := newFakeRepo()
	svc := NewService(f)
	created, _ := svc.Create(ctx(), CreateInput{Code: "A", Name: "A", Scope: "DOMESTIC"})
	f.branches[created.ID] = 2

	err := svc.Delete(ctx(), created.ID.String())
	wantCode(t, err, apperrors.CodeRegionInUse, http.StatusConflict)
	if e, _ := apperrors.As(err); e.Data["branch_count"] != int64(2) {
		t.Fatalf("data = %v", e.Data)
	}
	if _, ok := f.rows[created.ID]; !ok {
		t.Fatal("region in use was deleted")
	}

	f.branches[created.ID] = 0
	if err := svc.Delete(ctx(), created.ID.String()); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	wantCode(t, svc.Delete(ctx(), created.ID.String()), apperrors.CodeRegionNotFound, http.StatusNotFound)
}

func TestList_ScopeFilter(t *testing.T) {
	f := newFakeRepo()
	svc := NewService(f)
	_, _ = svc.Create(ctx(), CreateInput{Code: "A", Name: "A", Scope: "DOMESTIC"})
	_, _ = svc.Create(ctx(), CreateInput{Code: "B", Name: "B", Scope: "INTERNATIONAL"})

	got, err := svc.List(ctx(), ListQuery{Scope: "international"})
	if err != nil || len(got) != 1 || got[0].Code != "B" {
		t.Fatalf("List: %v %+v", err, got)
	}
	_, err = svc.List(ctx(), ListQuery{Scope: "x"})
	wantCode(t, err, apperrors.CodeRegionScopeInvalid, http.StatusUnprocessableEntity)
}

func TestPreset(t *testing.T) {
	for preset, want := range map[string]int{
		"domestic": len(DomesticPreset), "INTERNATIONAL": len(InternationalPreset),
		"mixed": len(DomesticPreset) + len(InternationalPreset), "none": 0,
	} {
		got, err := Preset(preset)
		if err != nil || len(got) != want {
			t.Errorf("%s: %d regions, err %v; want %d", preset, len(got), err, want)
		}
	}
	if _, err := Preset("galaxy"); err == nil {
		t.Error("unknown preset accepted")
	}
	if _, err := Preset(""); err == nil {
		t.Error("empty preset accepted")
	}

	seen := map[string]bool{}
	mixed, _ := Preset(PresetMixed)
	for _, p := range mixed {
		if seen[p.Code] {
			t.Errorf("duplicate preset code %s", p.Code)
		}
		seen[p.Code] = true
		if p.Code != models.NormalizeRegionCode(p.Code) || len(p.Code) > MaxCodeLength || len(p.Name) > MaxNameLength {
			t.Errorf("preset %s is not storable as is", p.Code)
		}
		if _, ok := models.NormalizeRegionScope(p.Scope); !ok {
			t.Errorf("preset %s has scope %q", p.Code, p.Scope)
		}
	}
	for _, p := range DomesticPreset {
		if p.Scope != models.RegionScopeDomestic {
			t.Errorf("domestic preset %s is %s", p.Code, p.Scope)
		}
	}
	for _, p := range InternationalPreset {
		if p.Scope != models.RegionScopeInternational {
			t.Errorf("international preset %s is %s", p.Code, p.Scope)
		}
	}
}

func TestSeedPreset_IdempotentByCode(t *testing.T) {
	f := newFakeRepo()
	// An admin edit and an admin delete must both survive a re-run.
	edited := models.Region{ID: uuid.New(), Code: "JATIM", Name: "Renamed by admin", Scope: models.RegionScopeDomestic}
	f.rows[edited.ID] = edited
	gone := models.Region{ID: uuid.New(), Code: "PAPUA", Name: "Region Jayapura", Scope: models.RegionScopeDomestic}
	f.deleted[gone.ID] = gone

	res, err := SeedPreset(f, PresetDomestic)
	if err != nil {
		t.Fatal(err)
	}
	if res.Created != len(DomesticPreset)-2 || res.Skipped != 2 {
		t.Fatalf("first run: %+v", res)
	}
	if f.rows[edited.ID].Name != "Renamed by admin" {
		t.Fatal("existing region was changed")
	}
	if _, err := f.FindByCode("PAPUA"); err == nil {
		t.Fatal("soft-deleted region was re-created")
	}

	res, err = SeedPreset(f, PresetMixed)
	if err != nil || res.Created != len(InternationalPreset) || res.Skipped != len(DomesticPreset) {
		t.Fatalf("mixed after domestic: %+v %v", res, err)
	}
	res, err = SeedPreset(f, PresetMixed)
	if err != nil || res.Created != 0 {
		t.Fatalf("re-run created rows: %+v %v", res, err)
	}

	if _, err := SeedPreset(f, "galaxy"); err == nil {
		t.Fatal("unknown preset accepted")
	}
}
