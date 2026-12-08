package actiontakenreport

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"audit-service/models"
	"audit-service/pkg/response"
	"audit-service/pkg/upload"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AllowedEvidenceExtensions are the file types accepted as evidence
var AllowedEvidenceExtensions = map[string]bool{
	".pdf": true, ".doc": true, ".docx": true, ".xls": true, ".xlsx": true,
	".ppt": true, ".pptx": true, ".csv": true, ".txt": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
	".zip": true,
}

// errUnsafePath is returned for a stored name that would leave the evidence
// directory or does not name a regular file
var errUnsafePath = errors.New("unsafe evidence path")

// displayFileName cleans a client file name for storing and showing: the base
// name only, no control characters, at most 200 characters
func displayFileName(name string) string {
	name = strings.ReplaceAll(name, `\`, "/")
	name = filepath.Base(name)
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '"' || r == '/' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if r := []rune(name); len(r) > 200 {
		ext := filepath.Ext(name)
		if len([]rune(ext)) > 20 {
			ext = ""
		}
		name = string(r[:200-len([]rune(ext))]) + ext
	}
	if name == "" || name == "." || name == ".." {
		return "evidence"
	}
	return name
}

// storageSafeName keeps only [A-Za-z0-9._-] of name (others become "_"),
// at most 120 characters, never starting with a dot
func storageSafeName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	s := strings.TrimLeft(b.String(), ".")
	if len(s) > 120 {
		ext := filepath.Ext(s)
		if len(ext) > 20 {
			ext = ""
		}
		s = s[:120-len(ext)] + ext
	}
	if s == "" {
		s = "evidence"
	}
	return s
}

// ResolveEvidencePath returns the absolute path of stored inside dir. stored
// must be a plain file name (no separators, not "." or ".."); the joined path
// must stay inside dir and be a regular file (symlinks are refused).
func ResolveEvidencePath(dir, stored string) (string, error) {
	if stored == "" || stored == "." || stored == ".." ||
		strings.ContainsAny(stored, `/\`) || strings.ContainsRune(stored, 0) ||
		stored != filepath.Base(stored) {
		return "", errUnsafePath
	}
	base, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	full := filepath.Join(base, stored)
	rel, err := filepath.Rel(base, full)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", errUnsafePath
	}
	info, err := os.Lstat(full)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errUnsafePath
	}
	return full, nil
}

// UploadEvidence stores a file (multipart field "file") for the ATR. The PIC
// or an admin; PLANNED/IN_PROGRESS only. The file is written as
// "<evidence uuid>-<safe name>" in the evidence directory, never served
// statically.
func (ctl *Controller) UploadEvidence(c *gin.Context) {
	a := actor(c)
	r, ok := ctl.load(c)
	if !ok {
		return
	}
	if !a.CanActAsPIC(r) {
		forbidden(c, "Only the assigned PIC can upload evidence")
		return
	}
	if !statusIn(r.Status, models.ATRStatusPlanned, models.ATRStatusInProgress) {
		conflict(c, "Evidence cannot be added while the action taken report is "+r.Status)
		return
	}

	evidenceID := uuid.New()
	file, ok := ReceiveEvidence(c, ctl.EvidenceDir, ctl.MaxEvidenceBytes, evidenceID, "ATR evidence")
	if !ok {
		return
	}

	ev := models.ActionTakenReportEvidence{
		ID:                  evidenceID,
		ActionTakenReportID: r.ID,
		FileName:            file.Name,
		StoredName:          file.StoredName,
		ContentType:         file.ContentType,
		FileSize:            file.Size,
		UploadedBy:          a.DisplayName(),
		UploadedByUserID:    a.UserID,
		UploadedAt:          ctl.now(),
	}
	if err := ctl.DB.Create(&ev).Error; err != nil {
		_ = os.Remove(file.Path)
		response.InternalServerError(c, "Failed to save the evidence record")
		return
	}
	ctl.respondOne(c, a, r.ID, "Evidence uploaded")
}

// ReceivedEvidence is an uploaded file that passed every check and was stored
type ReceivedEvidence struct {
	Name        string // cleaned client name, for display
	StoredName  string
	Path        string
	ContentType string
	Size        int64
}

// ReceiveEvidence applies the evidence upload rules (size, types, content,
// malware scan) to the multipart field "file" and stores it in dir as
// "<id>-<safe name>". On failure the error response has been written. label
// names the upload in the scanner log. Shared with AOI evidence.
func ReceiveEvidence(c *gin.Context, dir string, maxBytes int64, id uuid.UUID, label string) (*ReceivedEvidence, bool) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxEvidenceBytes
	}
	tooLarge := func() {
		response.Error(c, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", fmt.Sprintf("File exceeds the maximum size of %d MB", maxBytes>>20), "")
	}
	// Room for the multipart envelope on top of the file itself
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes+1<<20)
	fh, err := c.FormFile("file")
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			tooLarge()
			return nil, false
		}
		invalid(c, "A file is required (multipart field \"file\")")
		return nil, false
	}
	if fh.Size > maxBytes {
		tooLarge()
		return nil, false
	}
	if fh.Size == 0 {
		invalid(c, "The file is empty")
		return nil, false
	}
	name := displayFileName(fh.Filename)
	ext := strings.ToLower(filepath.Ext(name))
	if !AllowedEvidenceExtensions[ext] {
		invalid(c, "File type not allowed. Allowed: pdf, doc, docx, xls, xlsx, ppt, pptx, csv, txt, png, jpg, jpeg, gif, webp, zip")
		return nil, false
	}

	src, err := fh.Open()
	if err != nil {
		response.InternalServerError(c, "Failed to read the uploaded file")
		return nil, false
	}
	defer src.Close()

	if err := os.MkdirAll(dir, 0o750); err != nil {
		response.InternalServerError(c, "Failed to prepare evidence storage")
		return nil, false
	}
	stored := id.String() + "-" + storageSafeName(name)
	path := filepath.Join(dir, stored)
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		response.InternalServerError(c, "Failed to store the file")
		return nil, false
	}
	written, copyErr := io.Copy(dst, io.LimitReader(src, maxBytes+1))
	closeErr := dst.Close()
	if copyErr != nil || closeErr != nil || written > maxBytes {
		_ = os.Remove(path)
		if written > maxBytes {
			tooLarge()
			return nil, false
		}
		response.InternalServerError(c, "Failed to store the file")
		return nil, false
	}

	// Content must match the extension, and the file must pass the malware
	// scan, before the evidence row (and with it the download) exists.
	if e := checkStoredEvidence(c, path, ext, label+" "+name); e != nil {
		_ = os.Remove(path)
		upload.Respond(c, e)
		return nil, false
	}

	contentType := fh.Header.Get("Content-Type")
	if len(contentType) > 150 {
		contentType = ""
	}
	return &ReceivedEvidence{Name: name, StoredName: stored, Path: path, ContentType: contentType, Size: written}, true
}

// checkStoredEvidence checks the magic bytes of the written file against its
// extension and streams it through the malware scanner.
func checkStoredEvidence(c *gin.Context, path, ext, label string) *upload.Error {
	f, err := os.Open(path)
	if err != nil {
		return &upload.Error{Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR", Message: "Failed to store the file"}
	}
	defer f.Close()
	head := make([]byte, 1024)
	n, _ := io.ReadFull(f, head)
	if e := upload.CheckContent(ext, head[:n]); e != nil {
		return e
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return &upload.Error{Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR", Message: "Failed to store the file"}
	}
	return upload.ScanReader(c.Request.Context(), label, f)
}

// DownloadEvidence sends an evidence file to a caller who may view the ATR.
// It is always sent as an attachment with a generic content type.
func (ctl *Controller) DownloadEvidence(c *gin.Context) {
	a := actor(c)
	r, ok := ctl.loadVisible(c, a)
	if !ok {
		return
	}
	evidenceID, err := uuid.Parse(c.Param("evidenceId"))
	if err != nil {
		response.BadRequest(c, "Invalid evidence ID")
		return
	}
	var ev models.ActionTakenReportEvidence
	err = ctl.DB.Where("id = ? AND action_taken_report_id = ?", evidenceID, r.ID).First(&ev).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		response.NotFound(c, "Evidence not found")
		return
	}
	if err != nil {
		response.InternalServerError(c, "Failed to fetch evidence")
		return
	}

	SendEvidence(c, ctl.EvidenceDir, ev.StoredName, ev.FileName)
}

// SendEvidence streams a stored evidence file as an attachment with a generic
// content type. The caller has already authorised the request.
func SendEvidence(c *gin.Context, dir, storedName, fileName string) {
	path, err := ResolveEvidencePath(dir, storedName)
	if errors.Is(err, errUnsafePath) {
		forbidden(c, "Evidence file path is not allowed")
		return
	}
	if err != nil {
		response.NotFound(c, "Evidence file not found on the server")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		response.NotFound(c, "Evidence file not found on the server")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		response.InternalServerError(c, "Failed to read evidence file")
		return
	}

	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": fileName})
	if disposition == "" {
		disposition = `attachment; filename="evidence"`
	}
	c.DataFromReader(http.StatusOK, info.Size(), "application/octet-stream", f, map[string]string{
		"Content-Disposition":    disposition,
		"X-Content-Type-Options": "nosniff",
		"Cache-Control":          "private, no-store",
	})
}
