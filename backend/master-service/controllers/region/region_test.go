package region

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"master-service/internal/regiontest"
	regionRepo "master-service/repositories/region"
	regionSvc "master-service/services/region"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type envelope struct {
	Success bool            `json:"success"`
	Code    string          `json:"code"`
	Data    json.RawMessage `json:"data"`
	Error   *struct {
		Code   string            `json:"code"`
		Fields map[string]string `json:"fields"`
	} `json:"error"`
}

type regionJSON struct {
	ID               string  `json:"id"`
	Code             string  `json:"code"`
	Name             string  `json:"name"`
	Scope            string  `json:"scope"`
	Description      *string `json:"description"`
	HeadEmployeeID   *string `json:"head_employee_id"`
	HeadEmployeeName *string `json:"head_employee_name"`
	SortOrder        int     `json:"sort_order"`
	IsActive         bool    `json:"is_active"`
	BranchCount      int64   `json:"branch_count"`
	CreatedAt        string  `json:"created_at"`
	UpdatedAt        string  `json:"updated_at"`
	Branches         []struct {
		ID, Name, City, Province, Country string
		IsActive                          bool `json:"is_active"`
	} `json:"branches"`
}

func newRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db := regiontest.Open(t)
	ctrl := NewRegionController(regionSvc.NewService(regionRepo.NewRegionRepository(db)), nil)
	r := gin.New()
	r.GET("/regions", ctrl.List)
	r.GET("/regions/:id", ctrl.FindById)
	r.POST("/regions", ctrl.Create)
	r.PUT("/regions/:id", ctrl.Update)
	r.DELETE("/regions/:id", ctrl.Delete)
	return r, db
}

func do(t *testing.T, r *gin.Engine, method, path, body string) (int, envelope) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var env envelope
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("%s %s: decode %q: %v", method, path, w.Body.String(), err)
	}
	return w.Code, env
}

func decode[T any](t *testing.T, env envelope) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(env.Data, &v); err != nil {
		t.Fatalf("decode data %s: %v", env.Data, err)
	}
	return v
}

func create(t *testing.T, r *gin.Engine, body string) regionJSON {
	t.Helper()
	status, env := do(t, r, http.MethodPost, "/regions", body)
	if status != http.StatusCreated || !env.Success {
		t.Fatalf("create %s: %d %+v", body, status, env)
	}
	return decode[regionJSON](t, env)
}

func TestRegionCRUD(t *testing.T) {
	r, db := newRouter(t)
	head := regiontest.AddEmployee(t, db, "Budi Santoso")

	jatim := create(t, r, `{"code":" jatim ","name":"Region Surabaya","scope":"DOMESTIC","description":"East Java",
		"head_employee_id":"`+head.String()+`","sort_order":10}`)
	if jatim.Code != "JATIM" || jatim.Scope != "DOMESTIC" || !jatim.IsActive || jatim.SortOrder != 10 ||
		jatim.HeadEmployeeName == nil || *jatim.HeadEmployeeName != "Budi Santoso" || jatim.BranchCount != 0 ||
		jatim.CreatedAt == "" || jatim.UpdatedAt == "" {
		t.Fatalf("created %+v", jatim)
	}
	inactive := create(t, r, `{"code":"ASIA_TIMUR","name":"Asia Timur","scope":"international","is_active":false,"sort_order":0}`)
	if inactive.IsActive || inactive.Scope != "INTERNATIONAL" {
		t.Fatalf("is_active=false or scope not stored: %+v", inactive)
	}
	create(t, r, `{"code":"JABAR","name":"Region Bandung","scope":"DOMESTIC","sort_order":10}`)

	// Errors (section 2.3).
	if status, env := do(t, r, http.MethodPost, "/regions", `{"code":"Jatim","name":"Dup","scope":"DOMESTIC"}`); status != http.StatusConflict || env.Code != "REGION_CODE_TAKEN" {
		t.Fatalf("duplicate code: %d %+v", status, env)
	}
	if status, env := do(t, r, http.MethodPost, "/regions", `{"code":"X","name":"X","scope":"PLANET"}`); status != http.StatusUnprocessableEntity || env.Code != "REGION_SCOPE_INVALID" {
		t.Fatalf("bad scope: %d %+v", status, env)
	}
	if status, env := do(t, r, http.MethodPost, "/regions", `{"code":"X","name":"X","scope":"DOMESTIC","head_employee_id":"`+uuid.NewString()+`"}`); status != http.StatusUnprocessableEntity || env.Code != "REGION_HEAD_NOT_FOUND" {
		t.Fatalf("unknown head: %d %+v", status, env)
	}
	if status, env := do(t, r, http.MethodPost, "/regions", `{"code":"X","name":"X","scope":"DOMESTIC","head_employee_id":"zzz"}`); status != http.StatusBadRequest || env.Error.Fields["head_employee_id"] != "INVALID_FORMAT" {
		t.Fatalf("malformed head: %d %+v", status, env)
	}
	if status, env := do(t, r, http.MethodGet, "/regions/"+uuid.NewString(), ""); status != http.StatusNotFound || env.Code != "REGION_NOT_FOUND" {
		t.Fatalf("unknown id: %d %+v", status, env)
	}

	// List: sorted by sort_order then name; filters.
	status, env := do(t, r, http.MethodGet, "/regions", "")
	list := decode[[]regionJSON](t, env)
	if status != http.StatusOK || len(list) != 3 || list[0].Code != "ASIA_TIMUR" || list[1].Code != "JABAR" || list[2].Code != "JATIM" {
		t.Fatalf("list order: %d %+v", status, list)
	}
	for query, want := range map[string]int{
		"?scope=domestic": 2, "?scope=INTERNATIONAL": 1, "?is_active=true": 2, "?is_active=false": 1,
		"?q=surabaya": 1, "?q=ja": 2, "?q=asia_": 1, "?q=%25": 0, "?q=jatim&scope=DOMESTIC&is_active=true": 1,
	} {
		_, env := do(t, r, http.MethodGet, "/regions"+query, "")
		if got := decode[[]regionJSON](t, env); len(got) != want {
			t.Errorf("GET /regions%s = %d regions, want %d", query, len(got), want)
		}
	}
	if status, env := do(t, r, http.MethodGet, "/regions?scope=x", ""); status != http.StatusUnprocessableEntity || env.Code != "REGION_SCOPE_INVALID" {
		t.Errorf("bad scope filter: %d %+v", status, env)
	}
	if status, _ := do(t, r, http.MethodGet, "/regions?is_active=maybe", ""); status != http.StatusBadRequest {
		t.Errorf("bad is_active filter: %d", status)
	}

	// Detail with branches sorted by name; deleted branches excluded.
	jatimID := uuid.MustParse(jatim.ID)
	regiontest.AddLocation(t, db, "KC Surabaya Tunjungan", &jatimID)
	regiontest.AddLocation(t, db, "KC Surabaya Darmo", &jatimID)
	gone := regiontest.AddLocation(t, db, "KC Closed", &jatimID)
	regiontest.AddLocation(t, db, "KC Elsewhere", nil)
	if err := db.Exec(`UPDATE locations SET deleted_at = CURRENT_TIMESTAMP WHERE id = ?`, gone).Error; err != nil {
		t.Fatal(err)
	}
	_, env = do(t, r, http.MethodGet, "/regions/"+jatim.ID, "")
	detail := decode[regionJSON](t, env)
	if detail.BranchCount != 2 || len(detail.Branches) != 2 || detail.Branches[0].Name != "KC Surabaya Darmo" ||
		detail.Branches[0].City != "Kota Surabaya" || detail.Branches[0].Province != "Jawa Timur" || detail.Branches[0].Country != "Indonesia" {
		t.Fatalf("detail: %+v", detail)
	}

	// PUT is partial; null clears head and description.
	status, env = do(t, r, http.MethodPut, "/regions/"+jatim.ID, `{"name":"Regional Surabaya"}`)
	upd := decode[regionJSON](t, env)
	if status != http.StatusOK || upd.Name != "Regional Surabaya" || upd.Code != "JATIM" || upd.SortOrder != 10 ||
		upd.HeadEmployeeID == nil || upd.Description == nil || *upd.Description != "East Java" || upd.BranchCount != 2 {
		t.Fatalf("partial update: %d %+v", status, upd)
	}
	_, env = do(t, r, http.MethodPut, "/regions/"+jatim.ID, `{"head_employee_id":null,"description":null,"is_active":false}`)
	upd = decode[regionJSON](t, env)
	if upd.HeadEmployeeID != nil || upd.HeadEmployeeName != nil || upd.Description != nil || upd.IsActive {
		t.Fatalf("null did not clear: %+v", upd)
	}
	if status, env := do(t, r, http.MethodPut, "/regions/"+jatim.ID, `{"code":"jabar"}`); status != http.StatusConflict || env.Code != "REGION_CODE_TAKEN" {
		t.Fatalf("update to taken code: %d %+v", status, env)
	}

	// Delete: refused while branches reference it, then allowed; the code is free again.
	if status, env := do(t, r, http.MethodDelete, "/regions/"+jatim.ID, ""); status != http.StatusConflict || env.Code != "REGION_IN_USE" {
		t.Fatalf("delete in use: %d %+v", status, env)
	}
	if err := db.Exec(`UPDATE locations SET region_id = NULL`).Error; err != nil {
		t.Fatal(err)
	}
	if status, env := do(t, r, http.MethodDelete, "/regions/"+jatim.ID, ""); status != http.StatusOK || !env.Success {
		t.Fatalf("delete: %d %+v", status, env)
	}
	if status, _ := do(t, r, http.MethodGet, "/regions/"+jatim.ID, ""); status != http.StatusNotFound {
		t.Fatalf("deleted region still readable: %d", status)
	}
	create(t, r, `{"code":"JATIM","name":"Region Surabaya","scope":"DOMESTIC"}`)
}
