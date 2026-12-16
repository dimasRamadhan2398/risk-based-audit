package masterclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestEmployeeClient_PaginatesCachesAndForwardsAuth(t *testing.T) {
	var hits atomic.Int32
	var seenAuth string
	var status atomic.Int32
	status.Store(http.StatusOK)

	id1 := uuid.New()
	id2 := uuid.New()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		seenAuth = r.Header.Get("Authorization")
		if s := int(status.Load()); s != http.StatusOK {
			w.WriteHeader(s)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		page := r.URL.Query().Get("page")
		if page == "1" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"data": map[string]any{
					"employees": []Employee{
						{ID: id1, Code: "EMP-001", FullName: "Budi Hartanto", Email: "budi@example.com", IsActive: true},
					},
					"pagination": map[string]any{"total": 2, "total_pages": 2},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": true,
			"data": map[string]any{
				"employees": []Employee{
					{ID: id2, Code: "EMP-002", FullName: "Carolina Wijaya", Email: "carolina@example.com", IsActive: true},
				},
				"pagination": map[string]any{"total": 2, "total_pages": 2},
			},
		})
	}))
	defer srv.Close()

	client := NewEmployeeClient(srv.URL, 2*time.Second, time.Minute)
	ctx := WithAuthorization(context.Background(), "Bearer tok-123")

	list, err := client.ListEmployees(ctx)
	if err != nil {
		t.Fatalf("ListEmployees: %v", err)
	}
	if len(list) != 2 || list[0].Code != "EMP-001" || list[1].Code != "EMP-002" {
		t.Fatalf("unexpected employees: %+v", list)
	}
	if seenAuth != "Bearer tok-123" {
		t.Fatalf("auth header = %q, want Bearer tok-123", seenAuth)
	}
	if hits.Load() != 2 {
		t.Fatalf("expected 2 paginated calls, got %d", hits.Load())
	}

	// Second call within TTL serves from cache without HTTP hits.
	list2, err := client.ListEmployees(ctx)
	if err != nil || len(list2) != 2 {
		t.Fatalf("cached call: err=%v len=%d", err, len(list2))
	}
	if hits.Load() != 2 {
		t.Fatalf("expected cached reuse (hits still 2), got %d", hits.Load())
	}

	// Expired TTL hits error -> ErrEmployeesUnavailable.
	status.Store(http.StatusInternalServerError)
	errClient := NewEmployeeClient(srv.URL, 2*time.Second, time.Nanosecond)
	_, err = errClient.ListEmployees(ctx)
	if !errors.Is(err, ErrEmployeesUnavailable) {
		t.Fatalf("err = %v, want ErrEmployeesUnavailable", err)
	}
}
