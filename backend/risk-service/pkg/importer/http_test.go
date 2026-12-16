package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type httpEnv struct {
	r     *gin.Engine
	h     *fakeHandler
	store *memStore
	now   time.Time
}

// newHTTPEnv mounts the endpoints; the caller identity comes from the headers
// X-User and X-Roles so each test can act as different users.
func newHTTPEnv(t *testing.T, scan func(string, []byte) error) *httpEnv {
	t.Helper()
	gin.SetMode(gin.TestMode)
	env := &httpEnv{h: newFakeHandler(), store: newMemStore(), now: time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)}
	reg := NewRegistry()
	reg.Register(testSchema(env.h))
	env.r = gin.New()
	cfg := Config{
		Registry: reg, Store: env.store, Limits: DefaultLimits(),
		Roles: func(c *gin.Context) []string {
			if v := c.GetHeader("X-Roles"); v != "" {
				return strings.Split(v, ",")
			}
			return nil
		},
		UserID: func(c *gin.Context) string { return c.GetHeader("X-User") },
		Now:    func() time.Time { return env.now },
	}
	if scan != nil {
		cfg.Scan = func(_ context.Context, name string, b []byte) error { return scan(name, b) }
	}
	Mount(env.r.Group("/imports"), cfg)
	return env
}

func (e *httpEnv) do(method, path, user, roles string, body []byte, contentType string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if user != "" {
		req.Header.Set("X-User", user)
	}
	if roles != "" {
		req.Header.Set("X-Roles", roles)
	}
	w := httptest.NewRecorder()
	e.r.ServeHTTP(w, req)
	return w
}

func upload(t *testing.T, env *httpEnv, module, user, roles, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", filename)
	_, _ = fw.Write(content)
	_ = mw.Close()
	return env.do(http.MethodPost, "/imports/modules/"+module+"/preview", user, roles, buf.Bytes(), mw.FormDataContentType())
}

type envelope struct {
	Success bool            `json:"success"`
	Code    string          `json:"code"`
	Data    json.RawMessage `json:"data"`
}

func decode(t *testing.T, w *httptest.ResponseRecorder) envelope {
	t.Helper()
	var e envelope
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil {
		t.Fatalf("bad JSON (%d): %s", w.Code, w.Body.String())
	}
	return e
}

func goodFile(t *testing.T) []byte {
	return buildXLSX(t, stdHeader, [][]any{{"T-01", "One", "ALPHA"}, {"T-02", "Two", "BETA"}})
}

func previewJobID(t *testing.T, env *httpEnv, user string) string {
	t.Helper()
	w := upload(t, env, "test.thing", user, "AUDITOR", "things.xlsx", goodFile(t))
	if w.Code != 200 {
		t.Fatalf("preview = %d %s", w.Code, w.Body.String())
	}
	var d struct {
		JobID string `json:"job_id"`
	}
	_ = json.Unmarshal(decode(t, w).Data, &d)
	return d.JobID
}

func TestHTTP_RolesGateEveryEndpoint(t *testing.T) {
	env := newHTTPEnv(t, nil)
	for _, tc := range []struct {
		name, roles string
		want        int
	}{
		{"viewer", "VIEWER", 403},
		{"auditee", "AUDITEE", 403},
		{"admin", "ADMIN", 200},
		{"auditor+viewer", "VIEWER,AUDITOR", 200},
	} {
		if w := env.do("GET", "/imports/modules/test.thing/template", "u1", tc.roles, nil, ""); w.Code != tc.want {
			t.Errorf("%s template = %d, want %d", tc.name, w.Code, tc.want)
		}
		if w := upload(t, env, "test.thing", "u1", tc.roles, "a.xlsx", goodFile(t)); (w.Code == 200) != (tc.want == 200) {
			t.Errorf("%s preview = %d", tc.name, w.Code)
		}
	}
	if w := env.do("GET", "/imports/modules/test.thing/template", "", "ADMIN", nil, ""); w.Code != 401 {
		t.Errorf("no user = %d, want 401", w.Code)
	}
	if w := env.do("GET", "/imports/modules/nope/template", "u1", "ADMIN", nil, ""); w.Code != 404 {
		t.Errorf("unknown module = %d, want 404", w.Code)
	}
}

func TestHTTP_ModulesListFiltersByRole(t *testing.T) {
	env := newHTTPEnv(t, nil)
	var mods []moduleInfo
	w := env.do("GET", "/imports/modules", "u1", "AUDITOR", nil, "")
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("modules Cache-Control = %q, want no-store", w.Header().Get("Cache-Control"))
	}
	_ = json.Unmarshal(decode(t, w).Data, &mods)
	if len(mods) != 1 || mods[0].Module != "test.thing" || len(mods[0].Columns) != 8 || mods[0].Limits.MaxRows != 5000 {
		t.Fatalf("modules = %+v", mods)
	}
	w = env.do("GET", "/imports/modules", "u1", "AUDITEE", nil, "")
	_ = json.Unmarshal(decode(t, w).Data, &mods)
	if len(mods) != 0 {
		t.Fatalf("auditee sees %d modules", len(mods))
	}
}

func TestHTTP_TemplateDownload(t *testing.T) {
	env := newHTTPEnv(t, nil)
	w := env.do("GET", "/imports/modules/test.thing/template", "u1", "ADMIN", nil, "")
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Disposition"), "template-test-thing.xlsx") ||
		w.Header().Get("Content-Type") != xlsxMime || !bytes.HasPrefix(w.Body.Bytes(), []byte("PK")) {
		t.Fatalf("template response: %d %v", w.Code, w.Header())
	}
}

func TestHTTP_PreviewThenCommit(t *testing.T) {
	env := newHTTPEnv(t, nil)
	id := previewJobID(t, env, "u1")
	if len(env.h.items) != 0 {
		t.Fatal("preview must not write")
	}

	w := env.do("POST", "/imports/jobs/"+id+"/commit", "u1", "AUDITOR", []byte(`{}`), "application/json")
	if w.Code != 200 {
		t.Fatalf("commit = %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Status string `json:"status"`
		Report Report `json:"report"`
	}
	_ = json.Unmarshal(decode(t, w).Data, &out)
	if out.Status != "completed" || out.Report.Create != 2 || len(env.h.items) != 2 {
		t.Fatalf("commit result = %+v items=%d", out, len(env.h.items))
	}

	// The job log keeps the audit trail but not the file.
	w = env.do("GET", "/imports/jobs/"+id, "u2", "ADMIN", nil, "")
	var job Job
	_ = json.Unmarshal(decode(t, w).Data, &job)
	if job.Status != StatusCompleted || job.CreatedBy != "u1" || job.FileSHA256 == "" || job.Created != 2 {
		t.Errorf("job = %+v", job)
	}
	if stored, _ := env.store.Get(context.Background(), job.ID); len(stored.FileContent) != 0 {
		t.Error("file content must be dropped after commit")
	}

	// Confirming twice is refused.
	w = env.do("POST", "/imports/jobs/"+id+"/commit", "u1", "AUDITOR", nil, "")
	if w.Code != 409 {
		t.Errorf("second commit = %d, want 409", w.Code)
	}
}

func TestHTTP_CommitOnlyByUploader(t *testing.T) {
	env := newHTTPEnv(t, nil)
	id := previewJobID(t, env, "u1")
	if w := env.do("POST", "/imports/jobs/"+id+"/commit", "u2", "ADMIN", nil, ""); w.Code != 403 {
		t.Errorf("other user commit = %d, want 403", w.Code)
	}
	if w := env.do("POST", "/imports/jobs/"+id+"/commit", "u1", "VIEWER", nil, ""); w.Code != 403 {
		t.Errorf("viewer commit = %d, want 403", w.Code)
	}
	if len(env.h.items) != 0 {
		t.Error("nothing may be written by refused commits")
	}
}

func TestHTTP_PreviewExpires(t *testing.T) {
	env := newHTTPEnv(t, nil)
	id := previewJobID(t, env, "u1")
	env.now = env.now.Add(31 * time.Minute)
	if w := env.do("POST", "/imports/jobs/"+id+"/commit", "u1", "AUDITOR", nil, ""); w.Code != 410 {
		t.Errorf("expired commit = %d, want 410", w.Code)
	}
}

func TestHTTP_CommitWithErrorsNeedsSkipInvalid(t *testing.T) {
	env := newHTTPEnv(t, nil)
	file := buildXLSX(t, stdHeader, [][]any{{"T-01", "One", "ALPHA"}, {"T-02", "Two", "WRONG"}})
	w := upload(t, env, "test.thing", "u1", "AUDITOR", "x.xlsx", file)
	var d struct {
		JobID  string `json:"job_id"`
		Report Report `json:"report"`
	}
	_ = json.Unmarshal(decode(t, w).Data, &d)
	if d.Report.Invalid != 1 || d.Report.Create != 1 {
		t.Fatalf("preview report = %+v", d.Report)
	}

	w = env.do("POST", "/imports/jobs/"+d.JobID+"/commit", "u1", "AUDITOR", []byte(`{"skip_invalid":false}`), "application/json")
	if w.Code != 422 || decode(t, w).Code != "HAS_ERRORS" || len(env.h.items) != 0 {
		t.Fatalf("commit with errors = %d %s items=%d", w.Code, w.Body.String(), len(env.h.items))
	}
	// The job is pending again: retry with skip_invalid.
	w = env.do("POST", "/imports/jobs/"+d.JobID+"/commit", "u1", "AUDITOR", []byte(`{"skip_invalid":true}`), "application/json")
	if w.Code != 200 || len(env.h.items) != 1 {
		t.Fatalf("skip_invalid commit = %d items=%d", w.Code, len(env.h.items))
	}
	var out struct{ Status string }
	_ = json.Unmarshal(decode(t, w).Data, &out)
	if out.Status != "partial" {
		t.Errorf("status = %q, want partial (one row skipped)", out.Status)
	}

	// Error report is downloadable.
	w = env.do("GET", "/imports/jobs/"+d.JobID+"/errors.xlsx", "u1", "AUDITOR", nil, "")
	if w.Code != 200 || !bytes.HasPrefix(w.Body.Bytes(), []byte("PK")) {
		t.Errorf("errors.xlsx = %d", w.Code)
	}
}

func TestHTTP_UploadRejections(t *testing.T) {
	var scanned bool
	env := newHTTPEnv(t, func(name string, _ []byte) error {
		scanned = true
		if name == "virus.xlsx" {
			return errors.New("infected")
		}
		if name == "down.xlsx" {
			return ErrScanUnavailable
		}
		return nil
	})
	cases := []struct {
		name     string
		filename string
		content  []byte
		want     int
		code     string
	}{
		{"wrong extension", "data.csv", []byte("a,b"), 422, FileNotXLSX},
		{"renamed non-xlsx", "data.xlsx", []byte("a,b,c"), 422, FileNotXLSX},
		{"scanner rejects", "virus.xlsx", goodFile(t), 422, "FILE_REJECTED"},
		{"scanner unavailable", "down.xlsx", goodFile(t), 503, "SCANNER_UNAVAILABLE"},
		{"wrong columns", "x.xlsx", buildXLSX(t, []any{"foo"}, [][]any{{"1"}}), 422, FileMissingCols},
	}
	for _, c := range cases {
		w := upload(t, env, "test.thing", "u1", "ADMIN", c.filename, c.content)
		if w.Code != c.want || decode(t, w).Code != c.code {
			t.Errorf("%s: got %d %s", c.name, w.Code, w.Body.String())
		}
	}
	if !scanned {
		t.Error("scanner was never called")
	}
	// No multipart body at all.
	if w := env.do("POST", "/imports/modules/test.thing/preview", "u1", "ADMIN", nil, ""); w.Code != 400 {
		t.Errorf("no file = %d, want 400", w.Code)
	}
}

func TestHTTP_OversizedUpload(t *testing.T) {
	env := newHTTPEnv(t, nil)
	big := make([]byte, 11<<20)
	copy(big, "PK\x03\x04")
	w := upload(t, env, "test.thing", "u1", "ADMIN", "big.xlsx", big)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized = %d, want 413 (%s)", w.Code, w.Body.String())
	}
}

func TestHTTP_JobsListScopedToAllowedModules(t *testing.T) {
	env := newHTTPEnv(t, nil)
	previewJobID(t, env, "u1")
	var jobs []Job
	wJobs := env.do("GET", "/imports/jobs", "u1", "ADMIN", nil, "")
	if wJobs.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("jobs Cache-Control = %q, want no-store", wJobs.Header().Get("Cache-Control"))
	}
	_ = json.Unmarshal(decode(t, wJobs).Data, &jobs)
	if len(jobs) != 1 || jobs[0].FileContent != nil || jobs[0].Report != nil {
		t.Fatalf("jobs = %+v", jobs)
	}
	_ = json.Unmarshal(decode(t, env.do("GET", "/imports/jobs", "u1", "AUDITEE", nil, "")).Data, &jobs)
	if len(jobs) != 0 {
		t.Errorf("auditee sees %d jobs", len(jobs))
	}
	if w := env.do("GET", "/imports/jobs/"+jobs0ID(t, env), "u1", "AUDITEE", nil, ""); w.Code != 404 {
		t.Errorf("auditee job detail = %d, want 404", w.Code)
	}
}

func jobs0ID(t *testing.T, env *httpEnv) string {
	t.Helper()
	for id := range env.store.jobs {
		return id.String()
	}
	t.Fatal("no jobs")
	return ""
}

func uploadMultipart(t *testing.T, env *httpEnv, path, user, roles, filename string, content []byte, fields map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", filename)
	_, _ = fw.Write(content)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	_ = mw.Close()
	return env.do(http.MethodPost, path, user, roles, buf.Bytes(), mw.FormDataContentType())
}

func TestHTTP_InspectPreviewCommitAndProfiles(t *testing.T) {
	env := newHTTPEnv(t, nil)

	customFile := buildCustomSheetXLSX(t, "CustomData", [][]any{
		{"EXPORT SISTEM LAMA"},
		{nil},
		{"Jenis Barang", "Nama Barang", "Kode Barang"},
		{"ALPHA", "Satu", "C-01"},
		{"BETA", "Dua", "C-02"},
	})

	// 1. Inspect detects header_row=3 and suggests mappings.
	wInsp := uploadMultipart(t, env, "/imports/modules/test.thing/inspect", "u1", "AUDITOR", "old.xlsx", customFile, nil)
	if wInsp.Code != http.StatusOK {
		t.Fatalf("inspect = %d %s", wInsp.Code, wInsp.Body.String())
	}
	var inspRes InspectResult
	_ = json.Unmarshal(decode(t, wInsp).Data, &inspRes)
	if inspRes.HeaderRow != 3 || inspRes.SelectedSheet != "CustomData" || len(inspRes.MissingRequired) != 0 {
		t.Fatalf("inspect result = %+v", inspRes)
	}

	// 2. Preview with custom mapping JSON + commit persists and uses job.Mapping.
	spec := MappingSpec{
		Sheet:     "CustomData",
		HeaderRow: 3,
		Columns: []ColumnMapping{
			{ColumnKey: "code", SourceHeader: "Kode Barang"},
			{ColumnKey: "name", SourceHeader: "Nama Barang"},
			{ColumnKey: "kind", SourceHeader: "Jenis Barang"},
		},
	}
	specBytes, _ := json.Marshal(spec)
	wPrev := uploadMultipart(t, env, "/imports/modules/test.thing/preview", "u1", "AUDITOR", "old.xlsx", customFile, map[string]string{
		"mapping": string(specBytes),
	})
	if wPrev.Code != http.StatusOK {
		t.Fatalf("mapped preview = %d %s", wPrev.Code, wPrev.Body.String())
	}
	var prevOut struct {
		JobID  string `json:"job_id"`
		Report Report `json:"report"`
	}
	_ = json.Unmarshal(decode(t, wPrev).Data, &prevOut)
	if prevOut.Report.Create != 2 || prevOut.Report.Invalid != 0 {
		t.Fatalf("mapped preview report = %+v", prevOut.Report)
	}

	wCommit := env.do(http.MethodPost, "/imports/jobs/"+prevOut.JobID+"/commit", "u1", "AUDITOR", []byte(`{}`), "application/json")
	if wCommit.Code != http.StatusOK || len(env.h.items) != 2 {
		t.Fatalf("mapped commit = %d items=%d body=%s", wCommit.Code, len(env.h.items), wCommit.Body.String())
	}

	// 3. Profile CRUD + RBAC + duplicate name 409 + invalid mapping 422.
	profPayload, _ := json.Marshal(map[string]any{
		"name":        "Format Lama",
		"description": "Dari Excel lama",
		"mapping":     spec,
	})
	// VIEWER & AUDITEE refused.
	if w := env.do(http.MethodPost, "/imports/modules/test.thing/mappings", "u1", "VIEWER", profPayload, "application/json"); w.Code != 403 {
		t.Errorf("viewer create profile = %d", w.Code)
	}
	if w := env.do(http.MethodPost, "/imports/modules/test.thing/mappings", "u1", "AUDITEE", profPayload, "application/json"); w.Code != 403 {
		t.Errorf("auditee create profile = %d", w.Code)
	}

	wCreate := env.do(http.MethodPost, "/imports/modules/test.thing/mappings", "u1", "AUDITOR", profPayload, "application/json")
	if wCreate.Code != http.StatusCreated {
		t.Fatalf("create profile = %d %s", wCreate.Code, wCreate.Body.String())
	}
	var created MappingProfile
	_ = json.Unmarshal(decode(t, wCreate).Data, &created)
	if created.HeaderSignature == "" {
		t.Fatal("HeaderSignature must be computed")
	}

	// Duplicate name -> 409.
	wDup := env.do(http.MethodPost, "/imports/modules/test.thing/mappings", "u1", "ADMIN", profPayload, "application/json")
	if wDup.Code != http.StatusConflict {
		t.Errorf("duplicate profile = %d, want 409", wDup.Code)
	}

	// Invalid mapping -> 422.
	if wBad := env.do(http.MethodPost, "/imports/modules/test.thing/mappings", "u1", "ADMIN", []byte(`{"name":"Bad","mapping":{"columns":[]}}`), "application/json"); wBad.Code != 422 {
		t.Errorf("invalid profile = %d, want 422", wBad.Code)
	}

	// List -> 200.
	var listed []MappingProfile
	_ = json.Unmarshal(decode(t, env.do(http.MethodGet, "/imports/modules/test.thing/mappings", "u1", "ADMIN", nil, "")).Data, &listed)
	if len(listed) != 1 || listed[0].ID != created.ID {
		t.Fatalf("listed profiles = %+v", listed)
	}

	// Inspect reordered file auto-matches saved profile.
	reordered := buildCustomSheetXLSX(t, "CustomData", [][]any{
		{"Nama Barang", "Kode Barang", "Jenis Barang"},
		{"Tiga", "C-03", "ALPHA"},
	})
	wInsp2 := uploadMultipart(t, env, "/imports/modules/test.thing/inspect", "u1", "ADMIN", "reordered.xlsx", reordered, nil)
	var insp2 InspectResult
	_ = json.Unmarshal(decode(t, wInsp2).Data, &insp2)
	if insp2.MatchedProfile == nil || insp2.MatchedProfile.ID != created.ID || !insp2.MatchedProfile.ExactSignature {
		t.Fatalf("reordered inspect did not match profile: %+v", insp2.MatchedProfile)
	}

	// Update & delete profile.
	updPayload, _ := json.Marshal(map[string]any{"name": "Format Lama v2", "mapping": spec})
	if wUpd := env.do(http.MethodPut, "/imports/mappings/"+created.ID.String(), "u1", "ADMIN", updPayload, "application/json"); wUpd.Code != http.StatusOK {
		t.Errorf("update profile = %d %s", wUpd.Code, wUpd.Body.String())
	}
	if wDel := env.do(http.MethodDelete, "/imports/mappings/"+created.ID.String(), "u1", "ADMIN", nil, ""); wDel.Code != http.StatusOK {
		t.Errorf("delete profile = %d", wDel.Code)
	}
}

func TestHTTP_TemplateEnrichesContextForOptions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	type authKey struct{}
	var seenAuth string
	h := newFakeHandler()
	s := testSchema(h)
	s.Columns[1].Options = func(ctx context.Context) ([]string, error) {
		seenAuth, _ = ctx.Value(authKey{}).(string)
		return []string{"Opt A"}, nil
	}
	reg := NewRegistry()
	reg.Register(s)
	r := gin.New()
	Mount(r.Group("/imports"), Config{
		Registry: reg,
		Store:    newMemStore(),
		Limits:   DefaultLimits(),
		Roles:    func(*gin.Context) []string { return []string{"ADMIN"} },
		UserID:   func(*gin.Context) string { return "u1" },
		EnrichContext: func(ctx context.Context, c *gin.Context) context.Context {
			return context.WithValue(ctx, authKey{}, c.GetHeader("Authorization"))
		},
	})

	req := httptest.NewRequest(http.MethodGet, "/imports/modules/test.thing/template", nil)
	req.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("template = %d %s", w.Code, w.Body.String())
	}
	if seenAuth != "Bearer test-token" {
		t.Fatalf("Options saw auth=%q, want Bearer test-token", seenAuth)
	}
}
