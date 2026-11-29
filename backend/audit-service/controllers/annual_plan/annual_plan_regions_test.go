package annualplan_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	ctrlAnnualPlan "audit-service/controllers/annual_plan"
	"audit-service/controllers/crud"
	"audit-service/models"
	"audit-service/pkg/activitycode/sqlitetest"
	applogger "audit-service/pkg/logger"
	"audit-service/pkg/masterclient"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	regionSurabaya = "1c9d4a52-6f0e-4b8a-9d3c-5a1e2f3b4c01"
	regionMakassar = "1c9d4a52-6f0e-4b8a-9d3c-5a1e2f3b4c02"
	regionAsiaTmr  = "1c9d4a52-6f0e-4b8a-9d3c-5a1e2f3b4c03"
	regionOld      = "1c9d4a52-6f0e-4b8a-9d3c-5a1e2f3b4c04"
	regionUnknown  = "1c9d4a52-6f0e-4b8a-9d3c-5a1e2f3b4c99"
	testBearer     = "Bearer test-caller-token"
)

// fakeRegions stands in for master-service GET /api/v1/regions/:id.
type fakeRegions struct {
	mu      sync.Mutex
	regions map[string]masterclient.Region
	fail    error // returned for every call when set
	calls   []string
	auth    []string
}

func newFakeRegions() *fakeRegions {
	return &fakeRegions{regions: map[string]masterclient.Region{
		regionSurabaya: {ID: regionSurabaya, Code: "JATIM", Name: "Region Surabaya", Scope: "DOMESTIC", IsActive: true},
		regionMakassar: {ID: regionMakassar, Code: "SULSEL", Name: "Region Makassar", Scope: "DOMESTIC", IsActive: true},
		regionAsiaTmr:  {ID: regionAsiaTmr, Code: "ASTIM", Name: "Asia Timur", Scope: "INTERNATIONAL", IsActive: true},
		regionOld:      {ID: regionOld, Code: "OLD", Name: "Region Lama", Scope: "DOMESTIC", IsActive: false},
	}}
}

func (f *fakeRegions) GetRegion(_ context.Context, authorization, id string) (*masterclient.Region, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, id)
	f.auth = append(f.auth, authorization)
	if f.fail != nil {
		return nil, f.fail
	}
	r, ok := f.regions[id]
	if !ok {
		// what masterclient.getData reports for a 404 answer
		return nil, fmt.Errorf("master-service answered 404 for /api/v1/regions/%s", id)
	}
	return &r, nil
}

func (f *fakeRegions) takeCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.calls
	f.calls = nil
	return c
}

func (f *fakeRegions) set(id string, mutate func(*masterclient.Region)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.regions[id]
	mutate(&r)
	f.regions[id] = r
}

// regionRouter is activityRouter with the fake as the region source.
func regionRouter(t *testing.T, regions ctrlAnnualPlan.RegionGetter) (*gin.Engine, *gorm.DB) {
	t.Helper()
	applogger.Log = zap.NewNop()
	gin.SetMode(gin.TestMode)
	db := sqlitetest.Open(t, &models.ActivityCodeSequence{}, &models.AuditAnnual{}, &models.AnnualSnapshotRef{},
		&models.ActivityPlan{}, &models.AuditActivity{}, &models.AuditExecution{})
	db.Logger = logger.Discard
	r := gin.New()
	g := r.Group("/annual-audit-plans")
	g.GET("/:id", ctrlAnnualPlan.GetByID(db))
	g.POST("", crud.CreateWithHook(db, "AuditAnnual", func() interface{} { return &models.AuditAnnual{} }, ctrlAnnualPlan.PrepareOnCreateWith(regions)))
	g.PUT("/:id", crud.UpdateWithHooks(db, "AuditAnnual", func() interface{} { return &models.AuditAnnual{} }, ctrlAnnualPlan.PrepareOnUpdateWith(regions), ctrlAnnualPlan.RefreshSnapshotsAfterUpdate))
	return r, db
}

func doAuthJSON(t *testing.T, r *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", testBearer)
	r.ServeHTTP(w, req)
	return w
}

// regionRow is a PKAT row body; id "" leaves it out, regionIds nil leaves the
// key out.
func regionRow(id string, regionIDs []string, extra map[string]interface{}) map[string]interface{} {
	row := map[string]interface{}{
		"itemNumber": "1", "name": "Audit Cabang", "category": "Assurance",
		"timelineText": "Q2", "auditorCount": 2, "totalMandays": 20, "supervisorName": "Budi",
	}
	if id != "" {
		row["id"] = id
	}
	if regionIDs != nil {
		row["regionIds"] = regionIDs
	}
	for k, v := range extra {
		row[k] = v
	}
	return row
}

func planJSON(t *testing.T, rows ...map[string]interface{}) string {
	t.Helper()
	b, err := json.Marshal(map[string]interface{}{"year": 2026, "title": "PKAT Region", "activities": rows})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func activitiesJSON(t *testing.T, rows ...map[string]interface{}) string {
	t.Helper()
	b, err := json.Marshal(map[string]interface{}{"activities": rows})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func strs(v interface{}) []string {
	if v == nil {
		return nil
	}
	list, _ := v.([]interface{})
	out := make([]string, 0, len(list))
	for _, x := range list {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

type errorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Details string `json:"details"`
	} `json:"error"`
}

func errorOf(t *testing.T, w *httptest.ResponseRecorder) errorEnvelope {
	t.Helper()
	var env errorEnvelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error: %v: %s", err, w.Body.String())
	}
	return env
}

func planCount(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var n int64
	if err := db.Model(&models.AuditAnnual{}).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

// A create de-duplicates regionIds (case and spacing do not make a new id,
// empty entries are dropped), checks each distinct id once with the caller's
// token, and writes regionNames from master-service in the same order,
// ignoring the names the client sent.
func TestCreateValidatesDedupesAndNamesRegions(t *testing.T) {
	fake := newFakeRegions()
	r, _ := regionRouter(t, fake)

	body := planJSON(t,
		regionRow("", []string{regionMakassar, " " + strings.ToUpper(regionSurabaya) + " ", regionMakassar, ""},
			map[string]interface{}{"regionNames": []string{"Client Name", "Other"}}),
		regionRow("", []string{regionSurabaya}, nil),
		regionRow("", nil, nil),
	)
	w := doAuthJSON(t, r, http.MethodPost, "/annual-audit-plans", body)
	if w.Code != http.StatusCreated {
		t.Fatalf("POST: %d %s", w.Code, w.Body.String())
	}
	calls := fake.takeCalls()
	if len(calls) != 2 {
		t.Errorf("want one lookup per distinct region (2), got %v", calls)
	}
	for _, a := range fake.auth {
		if a != testBearer {
			t.Errorf("lookup did not forward the caller's Authorization: %q", a)
		}
	}

	id, _ := dataOf(t, w)["id"].(string)
	acts := getPlan(t, r, id)["activities"].([]interface{})
	want := []struct{ ids, names []string }{
		{[]string{regionMakassar, regionSurabaya}, []string{"Region Makassar", "Region Surabaya"}},
		{[]string{regionSurabaya}, []string{"Region Surabaya"}},
		{[]string{}, []string{}},
	}
	for i, wnt := range want {
		row := acts[i].(map[string]interface{})
		if got := strs(row["regionIds"]); !reflect.DeepEqual(got, wnt.ids) {
			t.Errorf("row %d regionIds = %v, want %v", i+1, got, wnt.ids)
		}
		if got := strs(row["regionNames"]); !reflect.DeepEqual(got, wnt.names) {
			t.Errorf("row %d regionNames = %v, want %v", i+1, got, wnt.names)
		}
	}
}

// An unknown id, an id that is not a UUID and an inactive region are each
// refused with 422 PKAT_REGION_NOT_FOUND naming the row and the id; nothing
// is stored.
func TestCreateRejectsUnknownOrInactiveRegion(t *testing.T) {
	cases := []struct {
		name      string
		ids       []string
		regionID  string
		wantCalls int
	}{
		{"unknown", []string{regionSurabaya, regionUnknown}, regionUnknown, 2},
		{"inactive", []string{regionOld}, regionOld, 1},
		{"not a uuid", []string{"JATIM"}, "JATIM", 0},
		{"zero uuid", []string{"00000000-0000-0000-0000-000000000000"}, "00000000-0000-0000-0000-000000000000", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeRegions()
			r, db := regionRouter(t, fake)
			body := planJSON(t, regionRow("", nil, nil), regionRow("", tc.ids, nil))
			w := doAuthJSON(t, r, http.MethodPost, "/annual-audit-plans", body)
			if w.Code != http.StatusUnprocessableEntity {
				t.Fatalf("POST: %d %s, want 422", w.Code, w.Body.String())
			}
			env := errorOf(t, w)
			if env.Error.Code != "PKAT_REGION_NOT_FOUND" {
				t.Fatalf("code = %q, want PKAT_REGION_NOT_FOUND", env.Error.Code)
			}
			var det struct {
				Field    string `json:"field"`
				Row      int    `json:"row"`
				RegionID string `json:"regionId"`
			}
			if err := json.Unmarshal([]byte(env.Error.Details), &det); err != nil {
				t.Fatalf("details %q: %v", env.Error.Details, err)
			}
			if det.Field != "regionIds" || det.Row != 2 || det.RegionID != tc.regionID {
				t.Errorf("details = %+v, want regionIds row 2 %s", det, tc.regionID)
			}
			if n := len(fake.takeCalls()); n != tc.wantCalls {
				t.Errorf("lookups = %d, want %d", n, tc.wantCalls)
			}
			if n := planCount(t, db); n != 0 {
				t.Errorf("%d plans stored after a refused create", n)
			}
		})
	}
}

// When master-service cannot be asked, a new region cannot be checked: 503.
func TestCreateRegionMasterUnavailable(t *testing.T) {
	fake := newFakeRegions()
	fake.fail = errors.New("dial tcp: connection refused")
	r, db := regionRouter(t, fake)
	w := doAuthJSON(t, r, http.MethodPost, "/annual-audit-plans", planJSON(t, regionRow("", []string{regionSurabaya}, nil)))
	if w.Code != http.StatusServiceUnavailable || errorOf(t, w).Error.Code != ctrlAnnualPlan.ErrCodeRegionMasterUnavailable {
		t.Fatalf("POST: %d %s, want 503 %s", w.Code, w.Body.String(), ctrlAnnualPlan.ErrCodeRegionMasterUnavailable)
	}
	if n := planCount(t, db); n != 0 {
		t.Errorf("%d plans stored", n)
	}

	// A plan without regions does not need master-service at all.
	w = doAuthJSON(t, r, http.MethodPost, "/annual-audit-plans", planJSON(t, regionRow("", nil, nil)))
	if w.Code != http.StatusCreated {
		t.Fatalf("POST without regions: %d %s", w.Code, w.Body.String())
	}
}

// On update a row keeps the stored names of the regions it already holds
// (no lookup, even when the region was since deactivated, renamed or
// master-service is down), new regions are checked, a row sent without the
// regionIds key keeps its regions, and [] clears them.
func TestUpdateKeepsHeldRegionsAndChecksNewOnes(t *testing.T) {
	fake := newFakeRegions()
	r, _ := regionRouter(t, fake)

	w := doAuthJSON(t, r, http.MethodPost, "/annual-audit-plans", planJSON(t, regionRow("", []string{regionSurabaya}, nil)))
	if w.Code != http.StatusCreated {
		t.Fatalf("POST: %d %s", w.Code, w.Body.String())
	}
	planID := dataOf(t, w)["id"].(string)
	rowID := firstRow(t, getPlan(t, r, planID))["id"].(string)
	fake.takeCalls()

	// Surabaya is deactivated and renamed in the master afterwards.
	fake.set(regionSurabaya, func(x *masterclient.Region) { x.IsActive = false; x.Name = "Renamed" })

	put := func(body string) *httptest.ResponseRecorder {
		t.Helper()
		return doAuthJSON(t, r, http.MethodPut, "/annual-audit-plans/"+planID, body)
	}
	regionsOf := func() ([]string, []string) {
		t.Helper()
		row := firstRow(t, getPlan(t, r, planID))
		return strs(row["regionIds"]), strs(row["regionNames"])
	}

	// Unchanged regionIds (client names ignored): no lookup, stored name kept.
	w = put(activitiesJSON(t, regionRow(rowID, []string{regionSurabaya}, map[string]interface{}{"regionNames": []string{"Hacked"}})))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT unchanged: %d %s", w.Code, w.Body.String())
	}
	if calls := fake.takeCalls(); len(calls) != 0 {
		t.Errorf("unchanged regions looked up again: %v", calls)
	}
	if ids, names := regionsOf(); !reflect.DeepEqual(ids, []string{regionSurabaya}) || !reflect.DeepEqual(names, []string{"Region Surabaya"}) {
		t.Errorf("after unchanged PUT: %v %v", ids, names)
	}

	// Add Asia Timur in front: only the new id is looked up.
	w = put(activitiesJSON(t, regionRow(rowID, []string{regionAsiaTmr, regionSurabaya}, nil)))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT add: %d %s", w.Code, w.Body.String())
	}
	if calls := fake.takeCalls(); !reflect.DeepEqual(calls, []string{regionAsiaTmr}) {
		t.Errorf("lookups = %v, want only %s", calls, regionAsiaTmr)
	}
	if ids, names := regionsOf(); !reflect.DeepEqual(ids, []string{regionAsiaTmr, regionSurabaya}) ||
		!reflect.DeepEqual(names, []string{"Asia Timur", "Region Surabaya"}) {
		t.Errorf("after add: %v %v", ids, names)
	}

	// Reorder while master-service is down: no lookup needed, names follow.
	fake.fail = errors.New("timeout")
	w = put(activitiesJSON(t, regionRow(rowID, []string{regionSurabaya, regionAsiaTmr}, nil)))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT reorder: %d %s", w.Code, w.Body.String())
	}
	if ids, names := regionsOf(); !reflect.DeepEqual(ids, []string{regionSurabaya, regionAsiaTmr}) ||
		!reflect.DeepEqual(names, []string{"Region Surabaya", "Asia Timur"}) {
		t.Errorf("after reorder: %v %v", ids, names)
	}
	fake.fail = nil
	fake.takeCalls()

	// A new row may not pick the now inactive region; nothing changes.
	w = put(activitiesJSON(t, regionRow(rowID, []string{regionSurabaya}, nil), regionRow("", []string{regionSurabaya}, nil)))
	if w.Code != http.StatusUnprocessableEntity || errorOf(t, w).Error.Code != "PKAT_REGION_NOT_FOUND" {
		t.Fatalf("PUT new row with inactive region: %d %s, want 422", w.Code, w.Body.String())
	}
	if acts := getPlan(t, r, planID)["activities"].([]interface{}); len(acts) != 1 {
		t.Fatalf("refused PUT changed the plan: %d rows", len(acts))
	}

	// An unknown id on an existing row is refused as well.
	w = put(activitiesJSON(t, regionRow(rowID, []string{regionSurabaya, regionUnknown}, nil)))
	if w.Code != http.StatusUnprocessableEntity || errorOf(t, w).Error.Code != "PKAT_REGION_NOT_FOUND" {
		t.Fatalf("PUT unknown region: %d %s, want 422", w.Code, w.Body.String())
	}

	// A row sent without the regionIds key (a client that does not know the
	// field) keeps its regions.
	w = put(activitiesJSON(t, regionRow(rowID, nil, map[string]interface{}{"name": "Audit Cabang (revisi)"})))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT without regionIds: %d %s", w.Code, w.Body.String())
	}
	if ids, names := regionsOf(); !reflect.DeepEqual(ids, []string{regionSurabaya, regionAsiaTmr}) ||
		!reflect.DeepEqual(names, []string{"Region Surabaya", "Asia Timur"}) {
		t.Errorf("regions lost by a PUT without regionIds: %v %v", ids, names)
	}

	// [] clears them.
	w = put(activitiesJSON(t, regionRow(rowID, []string{}, nil)))
	if w.Code != http.StatusOK {
		t.Fatalf("PUT clear: %d %s", w.Code, w.Body.String())
	}
	if ids, names := regionsOf(); len(ids) != 0 || len(names) != 0 || ids == nil || names == nil {
		t.Errorf("after clear: %#v %#v, want [] []", ids, names)
	}

	// Once cleared, the inactive region cannot come back.
	w = put(activitiesJSON(t, regionRow(rowID, []string{regionSurabaya}, nil)))
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("PUT re-adding an inactive region: %d %s, want 422", w.Code, w.Body.String())
	}
}
