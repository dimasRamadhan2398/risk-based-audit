package importer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

const xlsxMime = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

// ErrScanUnavailable is returned by Config.Scan when the malware scanner is
// unreachable or fails transiently (resulting in HTTP 503 instead of 422).
var ErrScanUnavailable = errors.New("importer: security scanner unavailable")

// Config wires the endpoints into a service.
type Config struct {
	Registry *Registry
	Store    JobStore
	// Profiles persists reusable custom mapping profiles. When nil and Store
	// implements ProfileStore (such as *GormStore), Mount wires it automatically.
	Profiles ProfileStore
	Limits   Limits
	// Roles returns the caller's roles (from the service's auth middleware).
	Roles func(*gin.Context) []string
	// UserID returns the caller's id; an empty id is refused.
	UserID func(*gin.Context) string
	// EnrichContext optionally derives the request context passed to preview/commit
	// (for example to forward caller Authorization headers to downstream services).
	EnrichContext func(context.Context, *gin.Context) context.Context
	// Scan, when set, inspects an uploaded file (type check / antivirus) before
	// it is read. A returned error rejects the upload.
	Scan func(ctx context.Context, fileName string, content []byte) error
	// PreviewTTL is how long a preview may be committed (default 30 minutes).
	PreviewTTL time.Duration
	// Now is overridable in tests.
	Now func() time.Time
}

type handlers struct{ Config }

// Mount registers the import endpoints on g, which the service creates under
// its own gateway prefix (for example /api/v1/master-imports). The caller must
// already apply authentication and reject VIEWER on g.
//
//	GET  /modules                        importable modules for the caller
//	GET  /modules/:module/template       download the .xlsx template
//	POST /modules/:module/inspect        multipart "file" -> auto-detect headers & suggest mapping
//	POST /modules/:module/preview        multipart "file" -> validate, no write
//	GET  /modules/:module/mappings       list saved mapping profiles
//	POST /modules/:module/mappings       save a mapping profile
//	PUT  /mappings/:id                   update a saved mapping profile
//	DELETE /mappings/:id                 delete a saved mapping profile
//	POST /jobs/:id/commit                {"skip_invalid":false} -> write
//	GET  /jobs                           recent jobs
//	GET  /jobs/:id                       one job with its report
//	GET  /jobs/:id/errors.xlsx           error report of a job
func Mount(g *gin.RouterGroup, cfg Config) {
	if cfg.Profiles == nil {
		if ps, ok := cfg.Store.(ProfileStore); ok {
			cfg.Profiles = ps
		}
	}
	if cfg.Limits.MaxFileBytes == 0 {
		cfg.Limits = DefaultLimits()
	}
	if cfg.PreviewTTL == 0 {
		cfg.PreviewTTL = 30 * time.Minute
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	h := &handlers{cfg}
	g.GET("/modules", h.modules)
	g.GET("/modules/:module/template", h.template)
	g.POST("/modules/:module/inspect", h.inspect)
	g.POST("/modules/:module/preview", h.preview)
	g.GET("/modules/:module/mappings", h.listProfiles)
	g.POST("/modules/:module/mappings", h.createProfile)
	g.PUT("/mappings/:id", h.updateProfile)
	g.DELETE("/mappings/:id", h.deleteProfile)
	g.POST("/jobs/:id/commit", h.commit)
	g.GET("/jobs", h.listJobs)
	g.GET("/jobs/:id", h.getJob)
	g.GET("/jobs/:id/errors.xlsx", h.errorsXLSX)
}

// ---- responses (same envelope as the services' response packages) ----

func respond(c *gin.Context, status int, data any) {
	c.Header("Cache-Control", "no-store")
	c.JSON(status, gin.H{"success": true, "data": data})
}

func fail(c *gin.Context, status int, code, msg string, details any) {
	e := gin.H{"code": code, "message": msg}
	if details != nil {
		e["details"] = details
	}
	c.JSON(status, gin.H{"success": false, "code": code, "message": msg, "error": e})
}

func (h *handlers) actor(c *gin.Context) (string, bool) {
	id := strings.TrimSpace(h.UserID(c))
	if id == "" {
		fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "Authentication required", nil)
		return "", false
	}
	return id, true
}

// schemaFor resolves :module and enforces the schema's role list.
func (h *handlers) schemaFor(c *gin.Context) (*Schema, bool) {
	s, ok := h.Registry.Get(c.Param("module"))
	if !ok {
		fail(c, http.StatusNotFound, "MODULE_NOT_FOUND", "Unknown import module", nil)
		return nil, false
	}
	if !s.AllowedFor(h.Roles(c)) {
		fail(c, http.StatusForbidden, "FORBIDDEN", "Your role is not permitted to import this module", nil)
		return nil, false
	}
	return s, true
}

// ---- modules ----

type columnInfo struct {
	Key      string   `json:"key"`
	Header   string   `json:"header"`
	Type     string   `json:"type"`
	Required bool     `json:"required"`
	MaxLen   int      `json:"max_len,omitempty"`
	Enum     []string `json:"enum,omitempty"`
	Help     string   `json:"help,omitempty"`
	Example  string   `json:"example,omitempty"`
}

type moduleInfo struct {
	Module     string       `json:"module"`
	Title      string       `json:"title"`
	Group      string       `json:"group"`
	Version    int          `json:"version"`
	KeyColumns []string     `json:"key_columns"`
	Columns    []columnInfo `json:"columns"`
	Limits     struct {
		MaxFileBytes int64 `json:"max_file_bytes"`
		MaxRows      int   `json:"max_rows"`
	} `json:"limits"`
}

func (h *handlers) modules(c *gin.Context) {
	if _, ok := h.actor(c); !ok {
		return
	}
	roles := h.Roles(c)
	out := []moduleInfo{}
	for _, s := range h.Registry.List() {
		if !s.AllowedFor(roles) {
			continue
		}
		mi := moduleInfo{Module: s.Module, Title: s.Title, Group: s.Group, Version: s.Version, KeyColumns: s.KeyColumns}
		mi.Limits.MaxFileBytes, mi.Limits.MaxRows = h.Limits.MaxFileBytes, h.Limits.MaxRows
		for _, col := range s.Columns {
			mi.Columns = append(mi.Columns, columnInfo{Key: col.Key, Header: col.Header, Type: string(col.Type),
				Required: col.Required, MaxLen: col.MaxLen, Enum: col.Enum, Help: col.Help, Example: col.Example})
		}
		out = append(out, mi)
	}
	respond(c, http.StatusOK, out)
}

func (h *handlers) template(c *gin.Context) {
	if _, ok := h.actor(c); !ok {
		return
	}
	s, ok := h.schemaFor(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	if h.EnrichContext != nil {
		ctx = h.EnrichContext(ctx, c)
	}
	b, err := BuildTemplate(ctx, s, h.Limits)
	if err != nil {
		fail(c, http.StatusInternalServerError, "TEMPLATE_FAILED", "The template could not be generated", nil)
		return
	}
	name := "template-" + strings.ReplaceAll(s.Module, ".", "-") + ".xlsx"
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, xlsxMime, b)
}

// ---- inspect & preview ----

func baseFileName(raw string) string {
	if i := strings.LastIndexAny(raw, `/\`); i >= 0 {
		raw = raw[i+1:]
	}
	return filepath.Base(raw)
}

func (h *handlers) readUploadedXLSX(c *gin.Context) (string, []byte, bool) {
	// Bound the body before parsing the multipart form.
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, h.Limits.MaxFileBytes+(1<<20))
	fh, err := c.FormFile("file")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			fail(c, http.StatusRequestEntityTooLarge, FileTooLarge,
				fmt.Sprintf("File is larger than %d MB", h.Limits.MaxFileBytes>>20), nil)
			return "", nil, false
		}
		fail(c, http.StatusBadRequest, "FILE_REQUIRED", `Upload the workbook in the multipart field "file"`, nil)
		return "", nil, false
	}
	name := baseFileName(fh.Filename)
	if !strings.EqualFold(filepath.Ext(name), ".xlsx") {
		fail(c, http.StatusUnprocessableEntity, FileNotXLSX, "Only .xlsx files are accepted", nil)
		return "", nil, false
	}
	if fh.Size > h.Limits.MaxFileBytes {
		fail(c, http.StatusRequestEntityTooLarge, FileTooLarge,
			fmt.Sprintf("File is larger than %d MB", h.Limits.MaxFileBytes>>20), nil)
		return "", nil, false
	}
	f, err := fh.Open()
	if err != nil {
		fail(c, http.StatusBadRequest, "FILE_UNREADABLE", "The upload could not be read", nil)
		return "", nil, false
	}
	defer f.Close()
	content, err := io.ReadAll(io.LimitReader(f, h.Limits.MaxFileBytes+1))
	if err != nil {
		fail(c, http.StatusBadRequest, "FILE_UNREADABLE", "The upload could not be read", nil)
		return "", nil, false
	}
	if int64(len(content)) > h.Limits.MaxFileBytes {
		fail(c, http.StatusRequestEntityTooLarge, FileTooLarge,
			fmt.Sprintf("File is larger than %d MB", h.Limits.MaxFileBytes>>20), nil)
		return "", nil, false
	}
	if len(content) < 4 || !bytes.HasPrefix(content, []byte("PK\x03\x04")) {
		fail(c, http.StatusUnprocessableEntity, FileNotXLSX, "The file is not an .xlsx workbook", nil)
		return "", nil, false
	}
	ctx := c.Request.Context()
	if h.Scan != nil {
		if err := h.Scan(ctx, name, content); err != nil {
			if errors.Is(err, ErrScanUnavailable) {
				fail(c, http.StatusServiceUnavailable, "SCANNER_UNAVAILABLE", "The file could not be checked for malware right now. Please try again later.", nil)
				return "", nil, false
			}
			fail(c, http.StatusUnprocessableEntity, "FILE_REJECTED", "The file was rejected by the security scan", nil)
			return "", nil, false
		}
	}
	return name, content, true
}

func (h *handlers) inspect(c *gin.Context) {
	if _, ok := h.actor(c); !ok {
		return
	}
	s, ok := h.schemaFor(c)
	if !ok {
		return
	}
	_, content, ok := h.readUploadedXLSX(c)
	if !ok {
		return
	}

	opts := InspectOptions{
		Sheet: strings.TrimSpace(c.PostForm("sheet")),
	}
	if hrRaw := strings.TrimSpace(c.PostForm("header_row")); hrRaw != "" {
		hr, err := strconv.Atoi(hrRaw)
		if err != nil || hr < 0 || hr > 50 {
			fail(c, http.StatusBadRequest, "INVALID_HEADER_ROW", "header_row must be an integer between 0 and 50", nil)
			return
		}
		opts.HeaderRow = hr
	}
	if pidRaw := strings.TrimSpace(c.PostForm("profile_id")); pidRaw != "" {
		pid, err := uuid.Parse(pidRaw)
		if err != nil {
			fail(c, http.StatusBadRequest, "INVALID_PROFILE_ID", "Invalid profile_id", nil)
			return
		}
		opts.PreferredProfileID = &pid
	}

	ctx := c.Request.Context()
	if h.EnrichContext != nil {
		ctx = h.EnrichContext(ctx, c)
	}
	if h.Profiles != nil {
		profiles, err := h.Profiles.ListProfiles(ctx, s.Module)
		if err != nil {
			fail(c, http.StatusInternalServerError, "PROFILE_LOAD_FAILED", "Saved mapping profiles could not be loaded", nil)
			return
		}
		opts.Profiles = profiles
	}

	res, ferr := InspectWorkbook(ctx, content, s, h.Limits, opts)
	if ferr != nil {
		fail(c, http.StatusUnprocessableEntity, ferr.Code, ferr.Message, ferr.Details)
		return
	}
	respond(c, http.StatusOK, res)
}

func (h *handlers) preview(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	s, ok := h.schemaFor(c)
	if !ok {
		return
	}
	name, content, ok := h.readUploadedXLSX(c)
	if !ok {
		return
	}

	ctx := WithActorRoles(c.Request.Context(), h.Roles(c))
	if h.EnrichContext != nil {
		ctx = h.EnrichContext(ctx, c)
	}
	var spec *MappingSpec
	if mappingJSON := strings.TrimSpace(c.PostForm("mapping")); mappingJSON != "" {
		var parsedSpec MappingSpec
		if err := json.Unmarshal([]byte(mappingJSON), &parsedSpec); err != nil {
			fail(c, http.StatusUnprocessableEntity, "INVALID_MAPPING", "The mapping JSON could not be parsed", nil)
			return
		}
		if err := ValidateMappingSpec(s, &parsedSpec, false); err != nil {
			fail(c, http.StatusUnprocessableEntity, "INVALID_MAPPING", err.Error(), nil)
			return
		}
		spec = &parsedSpec
	} else if pidRaw := strings.TrimSpace(c.PostForm("profile_id")); pidRaw != "" {
		pid, err := uuid.Parse(pidRaw)
		if err != nil {
			fail(c, http.StatusBadRequest, "INVALID_PROFILE_ID", "Invalid profile_id", nil)
			return
		}
		if h.Profiles == nil {
			fail(c, http.StatusNotFound, "PROFILE_NOT_FOUND", "Mapping profile not found", nil)
			return
		}
		prof, err := h.Profiles.GetProfile(ctx, pid)
		if err != nil {
			h.profileLookupFailed(c, err)
			return
		}
		if prof.Module != s.Module {
			fail(c, http.StatusNotFound, "PROFILE_NOT_FOUND", "Mapping profile not found", nil)
			return
		}
		copied := prof.Mapping
		spec = &copied
	}

	parsed, ferr := ReadWorkbookWithMapping(content, s, h.Limits, spec)
	if ferr != nil {
		fail(c, http.StatusUnprocessableEntity, ferr.Code, ferr.Message, ferr.Details)
		return
	}
	rep, err := Run(ctx, s, parsed, h.Limits, RunOptions{DryRun: true})
	if err != nil {
		fail(c, http.StatusInternalServerError, "PREVIEW_FAILED", "The file could not be validated", nil)
		return
	}

	sum := sha256.Sum256(content)
	now := h.Now()
	// Stale previews hold a copy of a file; drop them opportunistically.
	_ = h.Store.PurgePreviews(ctx, now.Add(-2*h.PreviewTTL))
	job := &Job{
		ID: uuid.New(), Module: s.Module, FileName: name, FileSHA256: hex.EncodeToString(sum[:]),
		FileSize: int64(len(content)), Status: StatusPreviewed, CreatedBy: actor, Mapping: spec, FileContent: content,
		CreatedAt: now, UpdatedAt: now,
	}
	job.applyReport(rep)
	if err := h.Store.Create(ctx, job); err != nil {
		fail(c, http.StatusInternalServerError, "JOB_FAILED", "The preview could not be saved", nil)
		return
	}
	out := gin.H{
		"job_id": job.ID, "module": s.Module, "file_name": name, "status": job.Status,
		"expires_at": now.Add(h.PreviewTTL), "report": rep,
	}
	if spec != nil {
		out["mapping"] = spec
	}
	respond(c, http.StatusOK, out)
}

// ---- commit ----

type commitRequest struct {
	SkipInvalid bool `json:"skip_invalid"`
}

func (h *handlers) commit(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		fail(c, http.StatusBadRequest, "INVALID_ID", "Invalid job id", nil)
		return
	}
	var req commitRequest
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, "INVALID_BODY", "Invalid request body", nil)
			return
		}
	}
	ctx := c.Request.Context()
	job, err := h.Store.Get(ctx, id)
	if err != nil {
		h.jobLookupFailed(c, err)
		return
	}
	s, ok := h.Registry.Get(job.Module)
	if !ok || !s.AllowedFor(h.Roles(c)) {
		fail(c, http.StatusForbidden, "FORBIDDEN", "Your role is not permitted to import this module", nil)
		return
	}
	if job.CreatedBy != actor {
		fail(c, http.StatusForbidden, "NOT_JOB_OWNER", "Only the user who uploaded the file can confirm the import", nil)
		return
	}
	if job.Status != StatusPreviewed {
		fail(c, http.StatusConflict, "JOB_NOT_PENDING", "This import was already confirmed or has finished", nil)
		return
	}
	if h.Now().Sub(job.CreatedAt) > h.PreviewTTL {
		fail(c, http.StatusGone, "PREVIEW_EXPIRED", "The preview expired; upload the file again", nil)
		return
	}
	claimed, err := h.Store.Claim(ctx, id, actor)
	if err != nil {
		fail(c, http.StatusInternalServerError, "JOB_FAILED", "The import could not be started", nil)
		return
	}
	if !claimed {
		fail(c, http.StatusConflict, "JOB_NOT_PENDING", "This import was already confirmed or has finished", nil)
		return
	}

	// A commit must finish even if the browser disconnects: stopping halfway
	// would leave a partial import nobody asked for.
	baseCtx := WithActorRoles(ctx, h.Roles(c))
	if h.EnrichContext != nil {
		baseCtx = h.EnrichContext(baseCtx, c)
	}
	runCtx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), 10*time.Minute)
	defer cancel()

	parsed, ferr := ReadWorkbookWithMapping(job.FileContent, s, h.Limits, job.Mapping)
	if ferr != nil { // cannot happen for a file that previewed, but never write on doubt
		h.finishJob(runCtx, job, nil, StatusFailed, actor)
		fail(c, http.StatusUnprocessableEntity, ferr.Code, ferr.Message, ferr.Details)
		return
	}
	rep, runErr := Run(runCtx, s, parsed, h.Limits, RunOptions{SkipInvalid: req.SkipInvalid})
	job.SkipInvalid = req.SkipInvalid

	switch {
	case errors.Is(runErr, ErrHasErrors):
		// Nothing was written: put the job back so the user can fix and retry
		// with skip_invalid, within the same preview window.
		job.Status = StatusPreviewed
		job.CommittedBy = ""
		job.applyReport(rep)
		_ = h.Store.Save(runCtx, job)
		c.JSON(http.StatusUnprocessableEntity, gin.H{"success": false, "code": "HAS_ERRORS",
			"message": "The file has rows with errors; fix them or confirm with skip_invalid",
			"error":   gin.H{"code": "HAS_ERRORS", "message": "The file has rows with errors"},
			"data":    gin.H{"job_id": job.ID, "report": rep}})
		return
	case rep == nil: // lookup/DB failure before any write
		h.finishJob(runCtx, job, nil, StatusFailed, actor)
		fail(c, http.StatusInternalServerError, "IMPORT_FAILED", "The import could not be completed", nil)
		return
	}

	status := StatusCompleted
	written := rep.Create + rep.Update + rep.Unchanged
	switch {
	case runErr != nil && written == 0:
		status = StatusFailed
	case runErr != nil || rep.Skipped > 0 || rep.Failed > 0:
		status = StatusPartial
	}
	h.finishJob(runCtx, job, rep, status, actor)
	out := gin.H{"job_id": job.ID, "module": s.Module, "status": status, "report": rep}
	if len(rep.Transient) > 0 {
		out["extras"] = rep.Transient
	}
	respond(c, http.StatusOK, out)
}

func (h *handlers) finishJob(ctx context.Context, job *Job, rep *Report, status JobStatus, actor string) {
	now := h.Now()
	if rep != nil {
		job.applyReport(rep)
	}
	job.Status, job.CommittedBy, job.FinishedAt, job.UpdatedAt = status, actor, &now, now
	job.FileContent = nil // the file is no longer needed once the import ended
	_ = h.Store.Save(ctx, job)
}

// ---- jobs ----

func (h *handlers) jobLookupFailed(c *gin.Context, err error) {
	if errors.Is(err, ErrJobNotFound) {
		fail(c, http.StatusNotFound, "JOB_NOT_FOUND", "Import job not found", nil)
		return
	}
	fail(c, http.StatusInternalServerError, "JOB_FAILED", "The import job could not be loaded", nil)
}

// visibleJob loads :id and checks the caller may see its module.
func (h *handlers) visibleJob(c *gin.Context) (*Job, bool) {
	if _, ok := h.actor(c); !ok {
		return nil, false
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		fail(c, http.StatusBadRequest, "INVALID_ID", "Invalid job id", nil)
		return nil, false
	}
	job, err := h.Store.Get(c.Request.Context(), id)
	if err != nil {
		h.jobLookupFailed(c, err)
		return nil, false
	}
	if s, ok := h.Registry.Get(job.Module); !ok || !s.AllowedFor(h.Roles(c)) {
		// Same answer as an unknown id: do not reveal jobs of other modules.
		fail(c, http.StatusNotFound, "JOB_NOT_FOUND", "Import job not found", nil)
		return nil, false
	}
	return job, true
}

func (h *handlers) getJob(c *gin.Context) {
	if job, ok := h.visibleJob(c); ok {
		if job.Report != nil {
			if job.Report.Errors == nil {
				job.Report.Errors = []CellError{}
			}
			if job.Report.Rows == nil {
				job.Report.Rows = []RowResult{}
			}
		}
		respond(c, http.StatusOK, job)
	}
}

func (h *handlers) listJobs(c *gin.Context) {
	if _, ok := h.actor(c); !ok {
		return
	}
	roles := h.Roles(c)
	var modules []string
	for _, s := range h.Registry.List() {
		if s.AllowedFor(roles) && (c.Query("module") == "" || c.Query("module") == s.Module) {
			modules = append(modules, s.Module)
		}
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	jobs, err := h.Store.List(c.Request.Context(), modules, limit)
	if err != nil {
		fail(c, http.StatusInternalServerError, "JOB_FAILED", "The import jobs could not be loaded", nil)
		return
	}
	if jobs == nil {
		jobs = []Job{}
	}
	respond(c, http.StatusOK, jobs)
}

func (h *handlers) errorsXLSX(c *gin.Context) {
	job, ok := h.visibleJob(c)
	if !ok {
		return
	}
	if job.Report == nil || len(job.Report.Errors) == 0 {
		fail(c, http.StatusNotFound, "NO_ERRORS", "This import has no errors", nil)
		return
	}
	b, err := errorReport(job)
	if err != nil {
		fail(c, http.StatusInternalServerError, "REPORT_FAILED", "The error report could not be generated", nil)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="import-errors-`+job.ID.String()[:8]+`.xlsx"`)
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, xlsxMime, b)
}

// errorReport renders the errors of a job as a workbook. Cell text is written
// as-is by excelize as a string, never as a formula, so values echoed from the
// uploaded file cannot execute.
func errorReport(job *Job) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := "Errors"
	_ = f.SetSheetName("Sheet1", sheet)
	heads := []string{"Row", "Column", "Code", "Message", "Value"}
	for i, h := range heads {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellStr(sheet, cell, h)
	}
	for i, e := range job.Report.Errors {
		r := i + 2
		_ = f.SetCellInt(sheet, fmt.Sprintf("A%d", r), int64(e.Row))
		col := e.Header
		if col == "" {
			col = e.Column
		}
		_ = f.SetCellStr(sheet, fmt.Sprintf("B%d", r), col)
		_ = f.SetCellStr(sheet, fmt.Sprintf("C%d", r), e.Code)
		_ = f.SetCellStr(sheet, fmt.Sprintf("D%d", r), e.Message)
		_ = f.SetCellStr(sheet, fmt.Sprintf("E%d", r), e.Value)
	}
	_ = f.SetColWidth(sheet, "A", "A", 8)
	_ = f.SetColWidth(sheet, "B", "C", 24)
	_ = f.SetColWidth(sheet, "D", "E", 60)
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ---- saved mapping profiles ----

type profileRequest struct {
	Name          string      `json:"name"`
	Description   string      `json:"description"`
	Mapping       MappingSpec `json:"mapping"`
	SourceHeaders []string    `json:"source_headers,omitempty"`
}

func (h *handlers) profileLookupFailed(c *gin.Context, err error) {
	if errors.Is(err, ErrProfileNotFound) {
		fail(c, http.StatusNotFound, "PROFILE_NOT_FOUND", "Mapping profile not found", nil)
		return
	}
	fail(c, http.StatusInternalServerError, "PROFILE_FAILED", "The mapping profile could not be loaded", nil)
}

func (h *handlers) requireProfileStore(c *gin.Context) bool {
	if h.Profiles == nil {
		fail(c, http.StatusNotImplemented, "PROFILES_NOT_SUPPORTED", "Saved mapping profiles are not configured", nil)
		return false
	}
	return true
}

func (h *handlers) listProfiles(c *gin.Context) {
	if _, ok := h.actor(c); !ok {
		return
	}
	s, ok := h.schemaFor(c)
	if !ok {
		return
	}
	if !h.requireProfileStore(c) {
		return
	}
	profiles, err := h.Profiles.ListProfiles(c.Request.Context(), s.Module)
	if err != nil {
		fail(c, http.StatusInternalServerError, "PROFILE_FAILED", "Mapping profiles could not be loaded", nil)
		return
	}
	if profiles == nil {
		profiles = []MappingProfile{}
	}
	respond(c, http.StatusOK, profiles)
}

func validateProfileRequest(s *Schema, req *profileRequest) (name, desc string, cleanSpec MappingSpec, sig string, errMsg string) {
	name = strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return "", "", MappingSpec{}, "", "Profile name is required and must be at most 120 characters"
	}
	desc = strings.TrimSpace(req.Description)
	if utf8.RuneCountInString(desc) > 500 {
		return "", "", MappingSpec{}, "", "Profile description must be at most 500 characters"
	}
	if err := ValidateMappingSpec(s, &req.Mapping, true); err != nil {
		return "", "", MappingSpec{}, "", err.Error()
	}
	cleanSpec = stripProfileIndices(req.Mapping)
	sig = profileSignatureFromSpec(&cleanSpec)
	if len(req.SourceHeaders) > 0 {
		if s2 := ComputeHeaderSignature(req.SourceHeaders); s2 != "" {
			sig = s2
		}
	}
	return name, desc, cleanSpec, sig, ""
}

func (h *handlers) createProfile(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	s, ok := h.schemaFor(c)
	if !ok {
		return
	}
	if !h.requireProfileStore(c) {
		return
	}
	var req profileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "INVALID_BODY", "Invalid request body", nil)
		return
	}
	name, desc, cleanSpec, sig, errMsg := validateProfileRequest(s, &req)
	if errMsg != "" {
		fail(c, http.StatusUnprocessableEntity, "INVALID_MAPPING", errMsg, nil)
		return
	}
	now := h.Now()
	p := &MappingProfile{
		ID:              uuid.New(),
		Module:          s.Module,
		Name:            name,
		Description:     desc,
		HeaderSignature: sig,
		Mapping:         cleanSpec,
		CreatedBy:       actor,
		UpdatedBy:       actor,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := h.Profiles.CreateProfile(c.Request.Context(), p); err != nil {
		if errors.Is(err, ErrProfileNameTaken) {
			fail(c, http.StatusConflict, "PROFILE_NAME_TAKEN", "A mapping profile with this name already exists", nil)
			return
		}
		fail(c, http.StatusInternalServerError, "PROFILE_FAILED", "Mapping profile could not be saved", nil)
		return
	}
	respond(c, http.StatusCreated, p)
}

func (h *handlers) updateProfile(c *gin.Context) {
	actor, ok := h.actor(c)
	if !ok {
		return
	}
	if !h.requireProfileStore(c) {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		fail(c, http.StatusBadRequest, "INVALID_ID", "Invalid profile id", nil)
		return
	}
	ctx := c.Request.Context()
	existing, err := h.Profiles.GetProfile(ctx, id)
	if err != nil {
		h.profileLookupFailed(c, err)
		return
	}
	s, ok := h.Registry.Get(existing.Module)
	if !ok || !s.AllowedFor(h.Roles(c)) {
		fail(c, http.StatusNotFound, "PROFILE_NOT_FOUND", "Mapping profile not found", nil)
		return
	}
	var req profileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "INVALID_BODY", "Invalid request body", nil)
		return
	}
	name, desc, cleanSpec, sig, errMsg := validateProfileRequest(s, &req)
	if errMsg != "" {
		fail(c, http.StatusUnprocessableEntity, "INVALID_MAPPING", errMsg, nil)
		return
	}
	existing.Name = name
	existing.Description = desc
	existing.HeaderSignature = sig
	existing.Mapping = cleanSpec
	existing.UpdatedBy = actor
	existing.UpdatedAt = h.Now()
	if err := h.Profiles.UpdateProfile(ctx, existing); err != nil {
		if errors.Is(err, ErrProfileNameTaken) {
			fail(c, http.StatusConflict, "PROFILE_NAME_TAKEN", "A mapping profile with this name already exists", nil)
			return
		}
		if errors.Is(err, ErrProfileNotFound) {
			fail(c, http.StatusNotFound, "PROFILE_NOT_FOUND", "Mapping profile not found", nil)
			return
		}
		fail(c, http.StatusInternalServerError, "PROFILE_FAILED", "Mapping profile could not be updated", nil)
		return
	}
	respond(c, http.StatusOK, existing)
}

func (h *handlers) deleteProfile(c *gin.Context) {
	if _, ok := h.actor(c); !ok {
		return
	}
	if !h.requireProfileStore(c) {
		return
	}
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		fail(c, http.StatusBadRequest, "INVALID_ID", "Invalid profile id", nil)
		return
	}
	ctx := c.Request.Context()
	existing, err := h.Profiles.GetProfile(ctx, id)
	if err != nil {
		h.profileLookupFailed(c, err)
		return
	}
	if s, ok := h.Registry.Get(existing.Module); !ok || !s.AllowedFor(h.Roles(c)) {
		fail(c, http.StatusNotFound, "PROFILE_NOT_FOUND", "Mapping profile not found", nil)
		return
	}
	if err := h.Profiles.DeleteProfile(ctx, id); err != nil {
		h.profileLookupFailed(c, err)
		return
	}
	respond(c, http.StatusOK, gin.H{"deleted": true})
}
