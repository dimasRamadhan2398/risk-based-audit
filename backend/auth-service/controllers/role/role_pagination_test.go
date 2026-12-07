package role

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"auth-service/models"
	"auth-service/pkg/validations"
	roleService "auth-service/services/role"

	"github.com/gin-gonic/gin"
)

type spyRoleService struct {
	roleService.IRoleService
	gotOffset int
	gotLimit  int
	gotSearch string
}

func (s *spyRoleService) GetRoles(_ context.Context, offset, limit int, search string) (*models.PaginatedResponse, error) {
	s.gotOffset = offset
	s.gotLimit = limit
	s.gotSearch = search
	return &models.PaginatedResponse{
		Data:   []*models.Role{},
		Total:  0,
		Offset: offset,
		Limit:  limit,
	}, nil
}

func TestGetRoles_ValidatesAndClampsPaginationParams(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, tc := range []struct {
		name       string
		query      string
		wantOffset int
		wantLimit  int
	}{
		{"defaults", "", 0, 10},
		{"page 2 size 5", "?page=2&page_size=5", 5, 5},
		{"page 0 clamped to 1", "?page=0&page_size=10", 0, 10},
		{"negative page clamped to 1", "?page=-3&page_size=10", 0, 10},
		{"zero page_size defaults to 10", "?page=2&page_size=0", 10, 10},
		{"negative page_size defaults to 10", "?page=2&page_size=-5", 10, 10},
		{"oversized page_size clamped to 100", "?page=2&page_size=5000", 100, 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &spyRoleService{}
			ctrl := NewRoleController(validations.New(), svc)
			r := gin.New()
			r.GET("/roles", ctrl.GetRoles)

			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/roles"+tc.query, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("got %d: %s", w.Code, w.Body.String())
			}
			var body map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if svc.gotOffset != tc.wantOffset || svc.gotLimit != tc.wantLimit {
				t.Errorf("offset=%d limit=%d, want offset=%d limit=%d", svc.gotOffset, svc.gotLimit, tc.wantOffset, tc.wantLimit)
			}
		})
	}
}
