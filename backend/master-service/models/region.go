package models

import (
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Region scopes (docs/region-master-plan.md R2).
const (
	RegionScopeDomestic      = "DOMESTIC"
	RegionScopeInternational = "INTERNATIONAL"
)

// RegionCodeIndex is the partial unique index on live region codes (also in
// pkg/errors/constraints.go).
const RegionCodeIndex = "uq_regions_code_live"

// NormalizeRegionScope upper-cases and trims scope; ok is false when it is not
// DOMESTIC or INTERNATIONAL.
func NormalizeRegionScope(scope string) (string, bool) {
	s := strings.ToUpper(strings.TrimSpace(scope))
	return s, s == RegionScopeDomestic || s == RegionScopeInternational
}

// NormalizeRegionCode is the stored form of a region code: trimmed, upper-case.
func NormalizeRegionCode(code string) string {
	return strings.ToUpper(strings.TrimSpace(code))
}

// Region is a tenant-wide grouping of branches (locations), domestic or
// international (docs/region-master-plan.md section 1.1). A location belongs to
// at most one region (locations.region_id).
type Region struct {
	ID             uuid.UUID      `gorm:"type:uuid;primary_key;default:gen_random_uuid()" json:"id"`
	Code           string         `gorm:"type:varchar(30);not null;uniqueIndex:uq_regions_code_live,where:deleted_at IS NULL" json:"code"`
	Name           string         `gorm:"type:varchar(100);not null" json:"name"`
	Scope          string         `gorm:"type:varchar(20);not null;default:'DOMESTIC'" json:"scope"`
	Description    *string        `gorm:"type:text" json:"description"`
	HeadEmployeeID *uuid.UUID     `gorm:"type:uuid;index" json:"head_employee_id"`
	SortOrder      int            `gorm:"type:int;not null;default:0" json:"sort_order"`
	IsActive       bool           `gorm:"default:true" json:"is_active"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	DeletedAt      gorm.DeletedAt `gorm:"index" json:"-"`
}

// RegionView is the API region object (section 2.1).
type RegionView struct {
	Region
	HeadEmployeeName *string `json:"head_employee_name"`
	BranchCount      int64   `json:"branch_count"`
}

// RegionBranch is one location of a region in GET /regions/:id.
type RegionBranch struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	City     string    `json:"city"`
	Province string    `json:"province"`
	Country  string    `json:"country"`
	IsActive bool      `json:"is_active"`
}

// RegionDetail is GET /regions/:id: the region object plus its branches.
type RegionDetail struct {
	RegionView
	Branches []RegionBranch `json:"branches"`
}
