package importer

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// JobStatus is the lifecycle of an import job.
type JobStatus string

const (
	// StatusPreviewed: validated, file kept, waiting for the user to confirm.
	StatusPreviewed JobStatus = "previewed"
	// StatusCommitting: confirmed and being written.
	StatusCommitting JobStatus = "committing"
	// StatusCompleted: every planned row was written.
	StatusCompleted JobStatus = "completed"
	// StatusPartial: some rows were written, others skipped or failed.
	StatusPartial JobStatus = "partial"
	// StatusFailed: nothing was written.
	StatusFailed JobStatus = "failed"
)

// ErrJobNotFound is returned by JobStore.Get.
var ErrJobNotFound = errors.New("importer: job not found")

// Job is the persisted record of one import: audit trail (who, when, which
// file by hash, what happened) and, until committed, the uploaded file.
type Job struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	Module      string    `gorm:"size:100;not null;index" json:"module"`
	FileName    string    `gorm:"size:255" json:"file_name"`
	FileSHA256  string    `gorm:"size:64" json:"file_sha256"`
	FileSize    int64     `json:"file_size"`
	Status      JobStatus `gorm:"size:20;not null;index" json:"status"`
	CreatedBy   string    `gorm:"size:64;index" json:"created_by"`
	CommittedBy string    `gorm:"size:64" json:"committed_by,omitempty"`
	SkipInvalid bool      `json:"skip_invalid"`

	Total     int `gorm:"column:rows_total" json:"total"`
	Created   int `gorm:"column:rows_created" json:"created"`
	Updated   int `gorm:"column:rows_updated" json:"updated"`
	Unchanged int `gorm:"column:rows_unchanged" json:"unchanged"`
	Invalid   int `gorm:"column:rows_invalid" json:"invalid"`
	Failed    int `gorm:"column:rows_failed" json:"failed"`
	Skipped   int `gorm:"column:rows_skipped" json:"skipped"`

	Report *Report `gorm:"type:text;serializer:json" json:"report,omitempty"`
	// Mapping records the custom MappingSpec used for this job, if any.
	Mapping *MappingSpec `gorm:"type:text;serializer:json" json:"mapping,omitempty"`
	// FileContent is kept only while the job is previewed.
	FileContent []byte `json:"-"`

	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// TableName is the table of the job log.
func (Job) TableName() string { return "import_jobs" }

// applyReport copies the counters of rep onto the job.
func (j *Job) applyReport(rep *Report) {
	j.Report = rep
	if rep == nil {
		return
	}
	j.Total, j.Created, j.Updated, j.Unchanged = rep.Total, rep.Create, rep.Update, rep.Unchanged
	j.Invalid, j.Failed, j.Skipped = rep.Invalid, rep.Failed, rep.Skipped
}

// JobStore persists jobs.
type JobStore interface {
	Create(ctx context.Context, j *Job) error
	// Get loads a job including its file and report.
	Get(ctx context.Context, id uuid.UUID) (*Job, error)
	// List returns job summaries (no file, no report), newest first.
	List(ctx context.Context, modules []string, limit int) ([]Job, error)
	// Claim atomically moves a previewed job to committing; false when it was
	// not previewed any more (already claimed or finished).
	Claim(ctx context.Context, id uuid.UUID, actor string) (bool, error)
	// Save writes the whole job back.
	Save(ctx context.Context, j *Job) error
	// PurgePreviews deletes previewed jobs created before t.
	PurgePreviews(ctx context.Context, before time.Time) error
}

// GormStore is the database-backed JobStore.
type GormStore struct{ db *gorm.DB }

// NewGormStore wraps db. Call Migrate once at start-up.
func NewGormStore(db *gorm.DB) *GormStore { return &GormStore{db: db} }

// Migrate creates/updates the import_jobs and import_mapping_profiles tables.
func (s *GormStore) Migrate() error { return s.db.AutoMigrate(&Job{}, &MappingProfile{}) }

func (s *GormStore) Create(ctx context.Context, j *Job) error {
	if j.ID == uuid.Nil {
		j.ID = uuid.New()
	}
	return s.db.WithContext(ctx).Create(j).Error
}

func (s *GormStore) Get(ctx context.Context, id uuid.UUID) (*Job, error) {
	var j Job
	err := s.db.WithContext(ctx).First(&j, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrJobNotFound
	}
	return &j, err
}

func (s *GormStore) List(ctx context.Context, modules []string, limit int) ([]Job, error) {
	if len(modules) == 0 {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var out []Job
	err := s.db.WithContext(ctx).Omit("file_content", "report", "mapping").
		Where("module IN ?", modules).Order("created_at DESC").Limit(limit).Find(&out).Error
	return out, err
}

func (s *GormStore) Claim(ctx context.Context, id uuid.UUID, actor string) (bool, error) {
	res := s.db.WithContext(ctx).Model(&Job{}).
		Where("id = ? AND status = ?", id, StatusPreviewed).
		Updates(map[string]any{"status": StatusCommitting, "committed_by": actor, "updated_at": time.Now()})
	return res.RowsAffected == 1, res.Error
}

func (s *GormStore) Save(ctx context.Context, j *Job) error {
	return s.db.WithContext(ctx).Save(j).Error
}

func (s *GormStore) PurgePreviews(ctx context.Context, before time.Time) error {
	return s.db.WithContext(ctx).
		Where("status = ? AND created_at < ?", StatusPreviewed, before).Delete(&Job{}).Error
}
