package location

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"master-service/models"
	"master-service/pkg/base"
	locationRepo "master-service/repositories/location"
	locationSvc "master-service/services/location"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// captureSvc records what the controller hands to the service.
type captureSvc struct {
	loc    *models.Location
	sent   locationSvc.UpdateFields
	filter locationRepo.LocationFilter
}

func (c *captureSvc) FindAll(_ *base.BaseService, f locationRepo.LocationFilter) (*[]models.Location, error) {
	c.filter = f
	return &[]models.Location{}, nil
}
func (c *captureSvc) FindById(*base.BaseService, string) (*models.Location, error) {
	return &models.Location{}, nil
}
func (c *captureSvc) Create(_ *base.BaseService, l *models.Location) (*models.Location, error) {
	c.loc = l
	return l, nil
}
func (c *captureSvc) Update(_ *base.BaseService, _ string, l *models.Location, sent locationSvc.UpdateFields) (*models.Location, error) {
	c.loc, c.sent = l, sent
	return l, nil
}
func (c *captureSvc) Delete(*base.BaseService, string) error { return nil }

func newRouter(svc locationSvc.LocationServiceInterface) *gin.Engine {
	gin.SetMode(gin.TestMode)
	ctrl := NewLocationController(svc, nil)
	r := gin.New()
	r.GET("/locations", ctrl.FindAll)
	r.POST("/locations", ctrl.Create)
	r.PUT("/locations/:id", ctrl.Update)
	return r
}

func do(r *gin.Engine, method, path, body string) (int, map[string]any) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// docs/region-master-plan.md 3.1 and 2.4: on PUT an omitted latitude,
// longitude or region_id keeps the stored value, null clears it, a value sets it.
func TestUpdate_OptionalKeysOmittedNullValue(t *testing.T) {
	region := uuid.New()
	cases := []struct {
		name     string
		extra    string
		sent     locationSvc.UpdateFields
		lat, lng *float64
		regionID *uuid.UUID
	}{
		{name: "omitted", extra: ``},
		{name: "null", extra: `,"latitude":null,"longitude":null,"region_id":null`,
			sent: locationSvc.UpdateFields{Latitude: true, Longitude: true, RegionID: true}},
		{name: "empty region string clears", extra: `,"region_id":""`,
			sent: locationSvc.UpdateFields{RegionID: true}},
		{name: "value", extra: `,"latitude":-7.25,"longitude":112.75,"region_id":"` + region.String() + `"`,
			sent: locationSvc.UpdateFields{Latitude: true, Longitude: true, RegionID: true},
			lat:  ptr(-7.25), lng: ptr(112.75), regionID: &region},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &captureSvc{}
			status, body := do(newRouter(svc), http.MethodPut, "/locations/"+uuid.NewString(),
				`{"name":"SBY","address":"Jl. A","city":"Kota Surabaya","province":"Jawa Timur","country":"Indonesia","is_active":true`+tc.extra+`}`)
			if status != http.StatusOK {
				t.Fatalf("status %d %v", status, body)
			}
			if svc.sent != tc.sent {
				t.Fatalf("sent = %+v, want %+v", svc.sent, tc.sent)
			}
			if !eqF(svc.loc.Latitude, tc.lat) || !eqF(svc.loc.Longitude, tc.lng) {
				t.Fatalf("coordinates = %v / %v", svc.loc.Latitude, svc.loc.Longitude)
			}
			if (svc.loc.RegionID == nil) != (tc.regionID == nil) || (tc.regionID != nil && *svc.loc.RegionID != *tc.regionID) {
				t.Fatalf("region_id = %v, want %v", svc.loc.RegionID, tc.regionID)
			}
			if svc.loc.Name != "SBY" || svc.loc.City != "Kota Surabaya" {
				t.Fatalf("embedded fields not bound: %+v", svc.loc)
			}
		})
	}
}

func TestRegionIDFormatValidated(t *testing.T) {
	svc := &captureSvc{}
	r := newRouter(svc)
	status, body := do(r, http.MethodPost, "/locations", `{"name":"X","region_id":"not-a-uuid"}`)
	if status != http.StatusBadRequest || body["code"] != "VALIDATION_FAILED" {
		t.Fatalf("create: %d %v", status, body)
	}
	if svc.loc != nil {
		t.Fatal("service called with an invalid region_id")
	}

	status, body = do(r, http.MethodGet, "/locations?region_id=nope", "")
	if status != http.StatusBadRequest || body["code"] != "VALIDATION_FAILED" {
		t.Fatalf("list: %d %v", status, body)
	}
	id := uuid.New()
	if status, _ = do(r, http.MethodGet, "/locations?region_id="+id.String(), ""); status != http.StatusOK {
		t.Fatalf("list status %d", status)
	}
	if svc.filter.RegionID == nil || *svc.filter.RegionID != id {
		t.Fatalf("filter = %+v", svc.filter)
	}
}

func ptr(v float64) *float64 { return &v }

func eqF(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
