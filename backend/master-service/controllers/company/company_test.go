package company

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"master-service/models"
	apperrors "master-service/pkg/errors"
	companyRepo "master-service/repositories/company"
	companySvc "master-service/services/company"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

type fakeRepo struct {
	findByIDErr error
	createErr   error
}

func (f *fakeRepo) Create(*models.Company) error { return f.createErr }
func (f *fakeRepo) Update(*models.Company) error { return nil }
func (f *fakeRepo) Delete(uuid.UUID) error       { return nil }
func (f *fakeRepo) FindByID(id uuid.UUID) (*models.Company, error) {
	if f.findByIDErr != nil {
		return nil, f.findByIDErr
	}
	return &models.Company{ID: id}, nil
}
func (f *fakeRepo) FindByCode(string) (*models.Company, error) { return nil, apperrors.ErrNotFound }
func (f *fakeRepo) FindAll() ([]*models.Company, error)        { return nil, nil }
func (f *fakeRepo) FindPage(int, int, string) ([]*models.Company, int64, error) {
	return nil, 0, nil
}

func router(repo *fakeRepo) *gin.Engine {
	gin.SetMode(gin.TestMode)
	ctrl := NewCompanyController(companySvc.NewCompanyService(repo), nil)
	r := gin.New()
	r.GET("/companies/:id", ctrl.FindById)
	r.POST("/companies", ctrl.Create)
	return r
}

type body struct {
	Code  string `json:"code"`
	Error struct {
		Code   string            `json:"code"`
		Fields map[string]string `json:"fields"`
	} `json:"error"`
}

func call(t *testing.T, r *gin.Engine, method, path, payload string) (int, body, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var b body
	if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil {
		t.Fatalf("invalid json %s", w.Body.String())
	}
	return w.Code, b, w.Body.String()
}

// tax_id has a unique index but no service pre-check, so the DB error used to
// reach the client verbatim.
func TestCreateCompany_TaxIDUniqueViolationFromDB(t *testing.T) {
	pg := &pgconn.PgError{Severity: "ERROR", Code: "23505", ConstraintName: "idx_companies_tax_id",
		Message: `duplicate key value violates unique constraint "idx_companies_tax_id"`}
	repo := &fakeRepo{createErr: fmt.Errorf("%w: %w", apperrors.ErrDatabase, pg)}

	status, b, raw := call(t, router(repo), http.MethodPost, "/companies", `{"code":"HLD-001","name":"Holding","company_type":"HOLDING","tax_id":""}`)
	if status != http.StatusConflict || b.Code != "COMPANY_TAX_ID_ALREADY_EXISTS" || b.Error.Fields["tax_id"] != "ALREADY_EXISTS" {
		t.Fatalf("got %d %s", status, raw)
	}
	if strings.Contains(raw, "duplicate key") || strings.Contains(raw, "SQLSTATE") {
		t.Fatalf("leak: %s", raw)
	}
}

func TestCreateCompany_MissingCode(t *testing.T) {
	status, b, raw := call(t, router(&fakeRepo{}), http.MethodPost, "/companies", `{"name":"Holding"}`)
	if status != http.StatusBadRequest || b.Error.Code != "VALIDATION_FAILED" || b.Error.Fields["code"] != "REQUIRED" {
		t.Fatalf("got %d %s", status, raw)
	}
}

func TestFindCompany_NotFound(t *testing.T) {
	status, b, raw := call(t, router(&fakeRepo{findByIDErr: apperrors.ErrNotFound}), http.MethodGet, "/companies/"+uuid.NewString(), "")
	if status != http.StatusNotFound || b.Error.Code != "COMPANY_NOT_FOUND" {
		t.Fatalf("got %d %s", status, raw)
	}
}

func TestFindAllCompanies_PaginationAndSearch(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE companies (
		id TEXT PRIMARY KEY,
		company_code TEXT NOT NULL,
		company_name TEXT NOT NULL,
		legal_name TEXT,
		tax_id TEXT,
		company_type TEXT NOT NULL,
		parent_id TEXT,
		location_id TEXT,
		phone TEXT,
		email TEXT,
		website TEXT,
		is_active BOOLEAN DEFAULT true,
		established_at DATETIME,
		created_at DATETIME,
		updated_at DATETIME,
		deleted_at DATETIME
	)`).Error; err != nil {
		t.Fatal(err)
	}

	for i := 1; i <= 5; i++ {
		c := &models.Company{
			ID:          uuid.New(),
			CompanyCode: fmt.Sprintf("CMP-%02d", i),
			CompanyName: fmt.Sprintf("Company %02d", i),
			LegalName:   fmt.Sprintf("PT Company %02d Tbk", i),
			TaxID:       fmt.Sprintf("TAX-%02d", i),
			CompanyType: models.CompanyTypeSubsidiary,
			IsActive:    true,
		}
		if err := db.Create(c).Error; err != nil {
			t.Fatal(err)
		}
	}

	gin.SetMode(gin.TestMode)
	ctrl := NewCompanyController(companySvc.NewCompanyService(companyRepo.NewCompanyRepository(db)), nil)
	r := gin.New()
	r.GET("/companies", ctrl.FindAll)

	type pagedResp struct {
		Data struct {
			Companies  []models.Company `json:"companies"`
			Pagination struct {
				Page       int   `json:"page"`
				PageSize   int   `json:"page_size"`
				Total      int64 `json:"total"`
				TotalPages int   `json:"total_pages"`
			} `json:"pagination"`
		} `json:"data"`
	}

	getPage := func(query string) pagedResp {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/companies?"+query, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET /companies?%s: got %d %s", query, w.Code, w.Body.String())
		}
		var out pagedResp
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("invalid json: %v (%s)", err, w.Body.String())
		}
		return out
	}

	p1 := getPage("page=1&page_size=2")
	p2 := getPage("page=2&page_size=2")
	p3 := getPage("page=3&page_size=2")

	if p1.Data.Pagination.Total != 5 || p1.Data.Pagination.TotalPages != 3 {
		t.Fatalf("unexpected p1 pagination: %+v", p1.Data.Pagination)
	}
	if len(p1.Data.Companies) != 2 || p1.Data.Companies[0].CompanyCode != "CMP-01" || p1.Data.Companies[1].CompanyCode != "CMP-02" {
		t.Fatalf("unexpected p1 items: %+v", p1.Data.Companies)
	}
	if len(p2.Data.Companies) != 2 || p2.Data.Companies[0].CompanyCode != "CMP-03" || p2.Data.Companies[1].CompanyCode != "CMP-04" {
		t.Fatalf("unexpected p2 items: %+v", p2.Data.Companies)
	}
	if len(p3.Data.Companies) != 1 || p3.Data.Companies[0].CompanyCode != "CMP-05" {
		t.Fatalf("unexpected p3 items: %+v", p3.Data.Companies)
	}

	searched := getPage("page=1&page_size=10&search=cmp-04")
	if searched.Data.Pagination.Total != 1 || len(searched.Data.Companies) != 1 || searched.Data.Companies[0].CompanyCode != "CMP-04" {
		t.Fatalf("unexpected search result: %+v", searched.Data)
	}

	// Legacy unpaged call (no page/page_size/search) still returns flat ordered array.
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/companies", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("legacy GET /companies: got %d %s", w.Code, w.Body.String())
	}
	var legacy struct {
		Data []models.Company `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &legacy); err != nil {
		t.Fatalf("legacy json: %v (%s)", err, w.Body.String())
	}
	if len(legacy.Data) != 5 || legacy.Data[0].CompanyCode != "CMP-01" || legacy.Data[4].CompanyCode != "CMP-05" {
		t.Fatalf("unexpected legacy list: %+v", legacy.Data)
	}
}
