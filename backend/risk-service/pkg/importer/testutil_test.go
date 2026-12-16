package importer

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

// fakeHandler is an in-memory module: items keyed by lower-case "code".
type fakeHandler struct {
	mu       sync.Mutex
	items    map[string]map[string]any // code -> values
	failOn   string                    // code whose Create/Update fails
	rejected map[string]string         // code -> Validate error message
	calls    []string
}

func newFakeHandler() *fakeHandler {
	return &fakeHandler{items: map[string]map[string]any{}, rejected: map[string]string{}}
}

func (h *fakeHandler) Find(_ context.Context, r Row) (string, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	code := strings.ToLower(r.String("code"))
	_, ok := h.items[code]
	return code, ok, nil
}

func (h *fakeHandler) Validate(_ context.Context, r Row, _ bool) []CellError {
	if msg, bad := h.rejected[strings.ToLower(r.String("code"))]; bad {
		return []CellError{{Column: "code", Header: "Code", Code: "BUSINESS_RULE", Message: msg}}
	}
	return nil
}

func (h *fakeHandler) Create(_ context.Context, r Row) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	code := strings.ToLower(r.String("code"))
	if code == h.failOn {
		return fmt.Errorf("boom")
	}
	h.calls = append(h.calls, "create:"+code)
	h.items[code] = copyValues(r.Values)
	return nil
}

func (h *fakeHandler) Update(_ context.Context, id string, r Row) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if id == h.failOn {
		return false, fmt.Errorf("boom")
	}
	same := fmt.Sprint(h.items[id]) == fmt.Sprint(r.Values)
	h.calls = append(h.calls, "update:"+id)
	h.items[id] = copyValues(r.Values)
	return !same, nil
}

func copyValues(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func fptr(f float64) *float64 { return &f }

// testSchema is a small module touching every column type.
func testSchema(h Handler) *Schema {
	return &Schema{
		Module: "test.thing", Title: "Things", Group: "Test", Version: 1,
		KeyColumns: []string{"code"},
		Roles:      []string{"ADMIN", "AUDITOR"},
		Handler:    h,
		Columns: []Column{
			{Key: "code", Header: "Code", Aliases: []string{"Kode"}, Type: TypeString, Required: true, MaxLen: 10, Help: "Unique code", Example: "T-01"},
			{Key: "name", Header: "Name", Aliases: []string{"Nama"}, Type: TypeString, Required: true, MaxLen: 50},
			{Key: "kind", Header: "Kind", Type: TypeEnum, Required: true, Enum: []string{"ALPHA", "BETA"}},
			{Key: "qty", Header: "Quantity", Type: TypeInt, Min: fptr(0), Max: fptr(1000)},
			{Key: "rate", Header: "Rate", Type: TypeDecimal, Min: fptr(0), Max: fptr(1)},
			{Key: "since", Header: "Since", Type: TypeDate},
			{Key: "active", Header: "Active", Type: TypeBool},
			{Key: "dept", Header: "Department", Type: TypeString, MaxLen: 50,
				Options: func(context.Context) ([]string, error) { return []string{"Finance", "IT"}, nil }},
		},
	}
}

// buildXLSX creates a workbook with the given header and rows on sheet "Data".
func buildXLSX(t *testing.T, header []any, rows [][]any, mutate ...func(f *excelize.File)) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	_ = f.SetSheetName("Sheet1", SheetData)
	put := func(r int, vals []any) {
		for i, v := range vals {
			if v == nil {
				continue
			}
			cell, _ := excelize.CoordinatesToCellName(i+1, r)
			if err := f.SetCellValue(SheetData, cell, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	put(1, header)
	for i, r := range rows {
		put(i+2, r)
	}
	for _, m := range mutate {
		m(f)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

var stdHeader = []any{"Code *", "Name *", "Kind *", "Quantity", "Rate", "Since", "Active", "Department"}

// memStore is an in-memory JobStore and ProfileStore.
type memStore struct {
	mu       sync.Mutex
	jobs     map[uuid.UUID]*Job
	profiles map[uuid.UUID]*MappingProfile
}

func newMemStore() *memStore {
	return &memStore{
		jobs:     map[uuid.UUID]*Job{},
		profiles: map[uuid.UUID]*MappingProfile{},
	}
}

func (m *memStore) Create(_ context.Context, j *Job) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := *j
	m.jobs[j.ID] = &c
	return nil
}

func (m *memStore) Get(_ context.Context, id uuid.UUID) (*Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok {
		return nil, ErrJobNotFound
	}
	c := *j
	return &c, nil
}

func (m *memStore) List(_ context.Context, modules []string, limit int) ([]Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Job
	for _, j := range m.jobs {
		for _, mod := range modules {
			if j.Module == mod {
				c := *j
				c.FileContent, c.Report = nil, nil
				out = append(out, c)
			}
		}
	}
	return out, nil
}

func (m *memStore) Claim(_ context.Context, id uuid.UUID, actor string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	if !ok || j.Status != StatusPreviewed {
		return false, nil
	}
	j.Status, j.CommittedBy = StatusCommitting, actor
	return true, nil
}

func (m *memStore) Save(_ context.Context, j *Job) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := *j
	m.jobs[j.ID] = &c
	return nil
}

func (m *memStore) PurgePreviews(_ context.Context, before time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, j := range m.jobs {
		if j.Status == StatusPreviewed && j.CreatedAt.Before(before) {
			delete(m.jobs, id)
		}
	}
	return nil
}

func (m *memStore) CreateProfile(_ context.Context, p *MappingProfile) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p.Name = strings.TrimSpace(p.Name)
	for _, existing := range m.profiles {
		if existing.Module == p.Module && strings.EqualFold(existing.Name, p.Name) {
			return ErrProfileNameTaken
		}
	}
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	cp := *p
	m.profiles[p.ID] = &cp
	return nil
}

func (m *memStore) UpdateProfile(_ context.Context, p *MappingProfile) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.profiles[p.ID]; !ok {
		return ErrProfileNotFound
	}
	p.Name = strings.TrimSpace(p.Name)
	for _, existing := range m.profiles {
		if existing.ID != p.ID && existing.Module == p.Module && strings.EqualFold(existing.Name, p.Name) {
			return ErrProfileNameTaken
		}
	}
	cp := *p
	m.profiles[p.ID] = &cp
	return nil
}

func (m *memStore) DeleteProfile(_ context.Context, id uuid.UUID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.profiles[id]; !ok {
		return ErrProfileNotFound
	}
	delete(m.profiles, id)
	return nil
}

func (m *memStore) GetProfile(_ context.Context, id uuid.UUID) (*MappingProfile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.profiles[id]
	if !ok {
		return nil, ErrProfileNotFound
	}
	cp := *p
	return &cp, nil
}

func (m *memStore) ListProfiles(_ context.Context, module string) ([]MappingProfile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []MappingProfile
	for _, p := range m.profiles {
		if p.Module == module {
			out = append(out, *p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}
