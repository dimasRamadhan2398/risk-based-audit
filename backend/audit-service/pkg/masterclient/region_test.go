package masterclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// GetRegion reads GET /api/v1/regions/:id with the caller's token; a 404 or an
// empty data object is "not found", anything else non-200 is a plain error.
func TestGetRegion(t *testing.T) {
	const id = "1c9d4a52-6f0e-4b8a-9d3c-5a1e2f3b4c01"
	var gotAuth, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/regions/" + id:
			_, _ = w.Write([]byte(`{"success":true,"data":{"id":"` + id + `","code":"JATIM","name":"Region Surabaya","scope":"DOMESTIC","head_employee_id":null,"is_active":false,"branch_count":3,"branches":[]}}`))
		case "/api/v1/regions/empty":
			_, _ = w.Write([]byte(`{"success":true,"data":{}}`))
		case "/api/v1/regions/broken":
			w.WriteHeader(http.StatusBadGateway)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"success":false,"code":"REGION_NOT_FOUND"}`))
		}
	}))
	defer srv.Close()
	c := New(srv.URL, srv.Client())
	ctx := context.Background()

	r, err := c.GetRegion(ctx, "Bearer tok", id)
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer tok" || gotPath != "/api/v1/regions/"+id {
		t.Errorf("request: auth=%q path=%q", gotAuth, gotPath)
	}
	if r.ID != id || r.Name != "Region Surabaya" || r.Code != "JATIM" || r.Scope != "DOMESTIC" || r.IsActive {
		t.Errorf("region = %+v", r)
	}

	if _, err := c.GetRegion(ctx, "Bearer tok", "missing"); !IsNotFound(err) {
		t.Errorf("404: err = %v, want not found", err)
	}
	if _, err := c.GetRegion(ctx, "Bearer tok", "empty"); !errors.Is(err, ErrNotFound) || !IsNotFound(err) {
		t.Errorf("empty data: err = %v, want ErrNotFound", err)
	}
	if _, err := c.GetRegion(ctx, "Bearer tok", "broken"); err == nil || IsNotFound(err) {
		t.Errorf("502: err = %v, want a non-not-found error", err)
	}
	if _, err := c.GetRegion(ctx, "", id); !errors.Is(err, ErrNoAuthorization) || IsNotFound(err) {
		t.Errorf("no token: err = %v, want ErrNoAuthorization", err)
	}
}
