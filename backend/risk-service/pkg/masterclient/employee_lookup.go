package masterclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// ErrEmployeesUnavailable means master-service could not be asked for employees
// (network error, non-200 status, malformed body); writes must fail closed.
var ErrEmployeesUnavailable = errors.New("master-service employees unavailable")

// Employee is the subset of a master-service employee risk-service uses.
type Employee struct {
	ID       uuid.UUID `json:"id"`
	Code     string    `json:"employee_code"`
	FullName string    `json:"full_name"`
	Email    string    `json:"email"`
	IsActive bool      `json:"is_active"`
}

// EmployeeLister returns every live employee from master-service.
type EmployeeLister interface {
	ListEmployees(ctx context.Context) ([]Employee, error)
}

// EmployeeClient reads employees from master-service with a short in-memory TTL cache.
type EmployeeClient struct {
	baseURL    string
	httpClient *http.Client
	ttl        time.Duration
	now        func() time.Time

	mu            sync.Mutex
	listCached    []Employee
	listFetchedAt time.Time
}

// NewEmployeeClient builds an EmployeeClient for master-service at baseURL.
// Zero timeout or ttl fall back to 2s and 60s.
func NewEmployeeClient(baseURL string, timeout, ttl time.Duration) *EmployeeClient {
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if ttl <= 0 {
		ttl = defaultTTL
	}
	return &EmployeeClient{
		baseURL:    strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{Timeout: timeout},
		ttl:        ttl,
		now:        time.Now,
	}
}

// ListEmployees returns every employee (active and inactive) from
// GET /api/v1/employees, following its pagination. Any failure is
// ErrEmployeesUnavailable; a partial list is never returned.
func (c *EmployeeClient) ListEmployees(ctx context.Context) ([]Employee, error) {
	c.mu.Lock()
	if !c.listFetchedAt.IsZero() && c.now().Sub(c.listFetchedAt) < c.ttl {
		cp := append([]Employee(nil), c.listCached...)
		c.mu.Unlock()
		return cp, nil
	}
	c.mu.Unlock()

	var out []Employee
	for page := 1; page <= maxListPages; page++ {
		q := url.Values{}
		q.Set("page", strconv.Itoa(page))
		q.Set("page_size", strconv.Itoa(listPageSize))
		status, body, err := c.getRaw(ctx, "/api/v1/employees?"+q.Encode())
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrEmployeesUnavailable, err)
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("%w: GET /api/v1/employees: status %d", ErrEmployeesUnavailable, status)
		}
		var env struct {
			Success bool `json:"success"`
			Data    struct {
				Employees  []Employee `json:"employees"`
				Pagination struct {
					Total      int64 `json:"total"`
					TotalPages int64 `json:"total_pages"`
				} `json:"pagination"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			return nil, fmt.Errorf("%w: decode employees: %v", ErrEmployeesUnavailable, err)
		}
		if !env.Success {
			return nil, fmt.Errorf("%w: master-service reported success=false", ErrEmployeesUnavailable)
		}
		for _, emp := range env.Data.Employees {
			if emp.ID != uuid.Nil {
				out = append(out, emp)
			}
		}
		if int64(page) >= env.Data.Pagination.TotalPages || len(env.Data.Employees) == 0 {
			c.mu.Lock()
			c.listCached = append([]Employee(nil), out...)
			c.listFetchedAt = c.now()
			c.mu.Unlock()
			return append([]Employee(nil), out...), nil
		}
	}
	return nil, fmt.Errorf("%w: more than %d pages of employees", ErrEmployeesUnavailable, maxListPages)
}

func (c *EmployeeClient) getRaw(ctx context.Context, path string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Accept", "application/json")
	if auth, ok := ctx.Value(authKey{}).(string); ok && auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, body, nil
}
