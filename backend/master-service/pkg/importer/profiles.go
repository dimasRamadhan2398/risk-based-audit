package importer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const maxValueMapEntries = 500

var (
	// ErrProfileNotFound is returned when a saved mapping profile does not exist.
	ErrProfileNotFound = errors.New("importer: mapping profile not found")
	// ErrProfileNameTaken is returned when a mapping profile name already exists in the module.
	ErrProfileNameTaken = errors.New("importer: mapping profile name already exists for this module")
)

// ColumnMapping maps one Excel source column to one schema Column.Key.
type ColumnMapping struct {
	ColumnKey    string `json:"column_key"`
	SourceHeader string `json:"source_header,omitempty"`
	SourceIndex  *int   `json:"source_index,omitempty"`
}

// MappingSpec describes how a workbook is read and mapped onto a Schema.
type MappingSpec struct {
	Sheet     string                       `json:"sheet,omitempty"`
	HeaderRow int                          `json:"header_row,omitempty"` // 1-based; 0 = auto-detect
	Columns   []ColumnMapping              `json:"columns"`
	ValueMaps map[string]map[string]string `json:"value_maps,omitempty"`
}

// MappingProfile is a persisted team mapping preset for custom Excel layouts.
type MappingProfile struct {
	ID              uuid.UUID   `gorm:"type:uuid;primaryKey" json:"id"`
	Module          string      `gorm:"size:100;not null;index" json:"module"`
	Name            string      `gorm:"size:120;not null" json:"name"`
	Description     string      `gorm:"size:500" json:"description,omitempty"`
	HeaderSignature string      `gorm:"size:64;index" json:"header_signature"`
	Mapping         MappingSpec `gorm:"type:text;serializer:json" json:"mapping"`
	CreatedBy       string      `gorm:"size:64;index" json:"created_by"`
	UpdatedBy       string      `gorm:"size:64" json:"updated_by,omitempty"`
	CreatedAt       time.Time   `json:"created_at"`
	UpdatedAt       time.Time   `json:"updated_at"`
}

// TableName is the table for persisted mapping profiles.
func (MappingProfile) TableName() string { return "import_mapping_profiles" }

// ProfileStore persists reusable mapping profiles.
type ProfileStore interface {
	CreateProfile(ctx context.Context, p *MappingProfile) error
	UpdateProfile(ctx context.Context, p *MappingProfile) error
	DeleteProfile(ctx context.Context, id uuid.UUID) error
	GetProfile(ctx context.Context, id uuid.UUID) (*MappingProfile, error)
	ListProfiles(ctx context.Context, module string) ([]MappingProfile, error)
}

// ValidateMappingSpec verifies that spec is structurally valid for schema s.
// When requireSourceHeader is true (for saved profiles), every mapped column
// must specify a non-empty SourceHeader so the profile stays order-independent.
func ValidateMappingSpec(s *Schema, spec *MappingSpec, requireSourceHeader bool) error {
	if s == nil {
		return fmt.Errorf("schema is required")
	}
	if spec == nil || len(spec.Columns) == 0 {
		return fmt.Errorf("mapping must define at least one column")
	}
	if spec.HeaderRow < 0 || spec.HeaderRow > 50 {
		return fmt.Errorf("header_row must be between 0 and 50")
	}

	mappedKeys := map[string]bool{}
	seenIndices := map[int]string{}
	seenHeaders := map[string]string{}

	for _, cm := range spec.Columns {
		col := s.column(cm.ColumnKey)
		if col == nil {
			return fmt.Errorf("unknown schema column %q", cm.ColumnKey)
		}
		if mappedKeys[cm.ColumnKey] {
			return fmt.Errorf("column %q is mapped more than once", cm.ColumnKey)
		}
		mappedKeys[cm.ColumnKey] = true

		hdr := strings.TrimSpace(cm.SourceHeader)
		hasIdx := cm.SourceIndex != nil
		if hasIdx && *cm.SourceIndex < 0 {
			return fmt.Errorf("source_index for %q must be non-negative", cm.ColumnKey)
		}
		if requireSourceHeader && hdr == "" {
			return fmt.Errorf("source_header is required for %q when saving a profile", cm.ColumnKey)
		}
		if hdr == "" && !hasIdx {
			return fmt.Errorf("column %q must specify source_header or source_index", cm.ColumnKey)
		}

		if hasIdx {
			if prev, dup := seenIndices[*cm.SourceIndex]; dup {
				return fmt.Errorf("source_index %d is assigned to both %q and %q", *cm.SourceIndex, prev, cm.ColumnKey)
			}
			seenIndices[*cm.SourceIndex] = cm.ColumnKey
		}

		if hdr != "" {
			nh := NormalizeHeader(hdr)
			if nh == "" {
				return fmt.Errorf("source_header for %q has no recognizable characters", cm.ColumnKey)
			}
			if prev, dup := seenHeaders[nh]; dup {
				// Allow identical header text only when distinct source indices disambiguate them.
				if !hasIdx {
					return fmt.Errorf("source_header %q is assigned to both %q and %q", hdr, prev, cm.ColumnKey)
				}
				// Even with source_index, check if the previous owner had no index.
				prevHasIdx := false
				for _, other := range spec.Columns {
					if other.ColumnKey == prev && other.SourceIndex != nil {
						prevHasIdx = true
						break
					}
				}
				if !prevHasIdx {
					return fmt.Errorf("source_header %q is assigned to both %q and %q", hdr, prev, cm.ColumnKey)
				}
			}
			seenHeaders[nh] = cm.ColumnKey
		}
	}

	for _, col := range s.Columns {
		if col.Required && !mappedKeys[col.Key] {
			return fmt.Errorf("required column %q (%s) must be mapped", col.Key, col.Header)
		}
	}

	totalVals := 0
	for colKey, vm := range spec.ValueMaps {
		if s.column(colKey) == nil {
			return fmt.Errorf("value_maps references unknown column %q", colKey)
		}
		for src, dst := range vm {
			totalVals++
			if totalVals > maxValueMapEntries {
				return fmt.Errorf("value_maps exceeds maximum of %d entries", maxValueMapEntries)
			}
			if strings.TrimSpace(src) == "" || strings.TrimSpace(dst) == "" {
				return fmt.Errorf("value_maps for %q must not contain empty keys or values", colKey)
			}
		}
	}
	return nil
}

// ComputeHeaderSignature produces an order-independent SHA-256 fingerprint of a
// set of source headers.
func ComputeHeaderSignature(headers []string) string {
	seen := map[string]bool{}
	var norm []string
	for _, h := range headers {
		nh := NormalizeHeader(h)
		if nh == "" || seen[nh] {
			continue
		}
		seen[nh] = true
		norm = append(norm, nh)
	}
	sort.Strings(norm)
	sum := sha256.Sum256([]byte(strings.Join(norm, "\x1f")))
	return hex.EncodeToString(sum[:])
}

func stripProfileIndices(spec MappingSpec) MappingSpec {
	cols := make([]ColumnMapping, len(spec.Columns))
	for i, c := range spec.Columns {
		cols[i] = ColumnMapping{
			ColumnKey:    c.ColumnKey,
			SourceHeader: strings.TrimSpace(c.SourceHeader),
		}
	}
	spec.Columns = cols
	return spec
}

func profileSignatureFromSpec(spec *MappingSpec) string {
	headers := make([]string, 0, len(spec.Columns))
	for _, c := range spec.Columns {
		if strings.TrimSpace(c.SourceHeader) != "" {
			headers = append(headers, c.SourceHeader)
		}
	}
	return ComputeHeaderSignature(headers)
}

func (s *GormStore) CreateProfile(ctx context.Context, p *MappingProfile) error {
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	p.Name = strings.TrimSpace(p.Name)
	var cnt int64
	if err := s.db.WithContext(ctx).Model(&MappingProfile{}).
		Where("module = ? AND LOWER(name) = LOWER(?)", p.Module, p.Name).
		Count(&cnt).Error; err != nil {
		return err
	}
	if cnt > 0 {
		return ErrProfileNameTaken
	}
	return s.db.WithContext(ctx).Create(p).Error
}

func (s *GormStore) UpdateProfile(ctx context.Context, p *MappingProfile) error {
	p.Name = strings.TrimSpace(p.Name)
	var existing MappingProfile
	if err := s.db.WithContext(ctx).First(&existing, "id = ?", p.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrProfileNotFound
		}
		return err
	}
	var cnt int64
	if err := s.db.WithContext(ctx).Model(&MappingProfile{}).
		Where("module = ? AND LOWER(name) = LOWER(?) AND id <> ?", p.Module, p.Name, p.ID).
		Count(&cnt).Error; err != nil {
		return err
	}
	if cnt > 0 {
		return ErrProfileNameTaken
	}
	return s.db.WithContext(ctx).Save(p).Error
}

func (s *GormStore) DeleteProfile(ctx context.Context, id uuid.UUID) error {
	res := s.db.WithContext(ctx).Delete(&MappingProfile{}, "id = ?", id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrProfileNotFound
	}
	return nil
}

func (s *GormStore) GetProfile(ctx context.Context, id uuid.UUID) (*MappingProfile, error) {
	var p MappingProfile
	err := s.db.WithContext(ctx).First(&p, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrProfileNotFound
	}
	return &p, err
}

func (s *GormStore) ListProfiles(ctx context.Context, module string) ([]MappingProfile, error) {
	var out []MappingProfile
	err := s.db.WithContext(ctx).
		Where("module = ?", module).
		Order("updated_at DESC, name ASC").
		Find(&out).Error
	return out, err
}
