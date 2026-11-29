// Package region is the region master (docs/region-master-plan.md sections
// 1.1 and 2.1-2.3): tenant-wide, domestic or international groupings of
// branches with an optional head employee.
package region

import (
	"strings"
	"unicode/utf8"

	"master-service/models"
	"master-service/pkg/base"
	apperrors "master-service/pkg/errors"
	repo "master-service/repositories/region"

	"github.com/google/uuid"
)

// Column sizes of models.Region.
const (
	MaxCodeLength = 30
	MaxNameLength = 100
)

// CreateInput is the POST /regions body after decoding.
type CreateInput struct {
	Code           string
	Name           string
	Scope          string
	Description    *string
	HeadEmployeeID *uuid.UUID
	SortOrder      *int
	IsActive       *bool
}

// UpdateInput is the PUT /regions/:id body after decoding. A nil pointer
// keeps the stored value. Description and head employee distinguish an absent
// key (Set=false, keep) from null (Set=true, nil value, clear).
type UpdateInput struct {
	Code              *string
	Name              *string
	Scope             *string
	DescriptionSet    bool
	Description       *string
	HeadEmployeeIDSet bool
	HeadEmployeeID    *uuid.UUID
	SortOrder         *int
	IsActive          *bool
}

// ListQuery is the GET /regions query. Scope is matched case-insensitively.
type ListQuery struct {
	Scope    string
	IsActive *bool
	Q        string
}

type ServiceInterface interface {
	List(ctx *base.BaseService, q ListQuery) ([]models.RegionView, error)
	Get(ctx *base.BaseService, id string) (*models.RegionDetail, error)
	Create(ctx *base.BaseService, in CreateInput) (*models.RegionView, error)
	Update(ctx *base.BaseService, id string, in UpdateInput) (*models.RegionView, error)
	Delete(ctx *base.BaseService, id string) error
}

type Service struct {
	repo repo.IRegionRepository
}

func NewService(r repo.IRegionRepository) ServiceInterface {
	return &Service{repo: r}
}

func parseID(id string) (uuid.UUID, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return uuid.Nil, apperrors.InvalidID(err)
	}
	return parsed, nil
}

func (s *Service) load(id string) (*models.Region, error) {
	regionID, err := parseID(id)
	if err != nil {
		return nil, err
	}
	region, err := s.repo.FindByID(regionID)
	if err != nil {
		if err == apperrors.ErrNotFound {
			return nil, apperrors.ErrRegionNotFound
		}
		return nil, apperrors.DB(err, apperrors.OpRead, "Failed to load the region.")
	}
	return region, nil
}

// normalizeDescription trims; an empty description is stored as NULL.
func normalizeDescription(d *string) *string {
	if d == nil {
		return nil
	}
	t := strings.TrimSpace(*d)
	if t == "" {
		return nil
	}
	return &t
}

// checkText validates code and name after normalisation.
func checkText(code, name string) error {
	fields := map[string]string{}
	switch {
	case code == "":
		fields["code"] = apperrors.FieldRequired
	case utf8.RuneCountInString(code) > MaxCodeLength:
		fields["code"] = apperrors.FieldOutOfRange
	}
	switch {
	case name == "":
		fields["name"] = apperrors.FieldRequired
	case utf8.RuneCountInString(name) > MaxNameLength:
		fields["name"] = apperrors.FieldOutOfRange
	}
	if len(fields) > 0 {
		return apperrors.ValidationFailed("", fields)
	}
	return nil
}

// checkScope returns the stored scope. An empty scope is a missing required
// field; any other value outside DOMESTIC/INTERNATIONAL is REGION_SCOPE_INVALID.
func checkScope(scope string) (string, error) {
	if strings.TrimSpace(scope) == "" {
		return "", apperrors.ValidationFailed("", map[string]string{"scope": apperrors.FieldRequired})
	}
	s, ok := models.NormalizeRegionScope(scope)
	if !ok {
		return "", apperrors.ErrRegionScopeInvalid
	}
	return s, nil
}

// checkCodeFree refuses a code used by another live region.
func (s *Service) checkCodeFree(code string, self uuid.UUID) error {
	existing, err := s.repo.FindByCode(code)
	if err == apperrors.ErrNotFound {
		return nil
	}
	if err != nil {
		return apperrors.DB(err, apperrors.OpRead, "Failed to validate the region code.")
	}
	if existing.ID != self {
		return apperrors.ErrRegionCodeTaken
	}
	return nil
}

func (s *Service) checkHead(id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	ok, err := s.repo.EmployeeExists(*id)
	if err != nil {
		return apperrors.DB(err, apperrors.OpRead, "Failed to validate the region head.")
	}
	if !ok {
		return apperrors.ErrRegionHeadNotFound
	}
	return nil
}

// views adds head_employee_name and branch_count to regions.
func (s *Service) views(regions []models.Region) ([]models.RegionView, error) {
	ids := make([]uuid.UUID, 0, len(regions))
	var heads []uuid.UUID
	for _, r := range regions {
		ids = append(ids, r.ID)
		if r.HeadEmployeeID != nil {
			heads = append(heads, *r.HeadEmployeeID)
		}
	}
	counts, err := s.repo.CountBranches(ids)
	if err != nil {
		return nil, apperrors.DB(err, apperrors.OpRead, "Failed to count the region branches.")
	}
	names, err := s.repo.EmployeeNames(heads)
	if err != nil {
		return nil, apperrors.DB(err, apperrors.OpRead, "Failed to load the region heads.")
	}
	out := make([]models.RegionView, 0, len(regions))
	for _, r := range regions {
		v := models.RegionView{Region: r, BranchCount: counts[r.ID]}
		if r.HeadEmployeeID != nil {
			if n, ok := names[*r.HeadEmployeeID]; ok {
				name := n
				v.HeadEmployeeName = &name
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Service) view(r *models.Region) (*models.RegionView, error) {
	views, err := s.views([]models.Region{*r})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

func (s *Service) List(ctx *base.BaseService, q ListQuery) ([]models.RegionView, error) {
	filter := repo.Filter{IsActive: q.IsActive, Q: strings.TrimSpace(q.Q)}
	if strings.TrimSpace(q.Scope) != "" {
		scope, ok := models.NormalizeRegionScope(q.Scope)
		if !ok {
			return nil, apperrors.ErrRegionScopeInvalid
		}
		filter.Scope = scope
	}
	regions, err := s.repo.List(filter)
	if err != nil {
		return nil, apperrors.DB(err, apperrors.OpRead, "Failed to load regions.")
	}
	return s.views(regions)
}

func (s *Service) Get(ctx *base.BaseService, id string) (*models.RegionDetail, error) {
	region, err := s.load(id)
	if err != nil {
		return nil, err
	}
	v, err := s.view(region)
	if err != nil {
		return nil, err
	}
	branches, err := s.repo.Branches(region.ID)
	if err != nil {
		return nil, apperrors.DB(err, apperrors.OpRead, "Failed to load the region branches.")
	}
	return &models.RegionDetail{RegionView: *v, Branches: branches}, nil
}

func (s *Service) Create(ctx *base.BaseService, in CreateInput) (*models.RegionView, error) {
	region := models.Region{
		ID:             uuid.New(),
		Code:           models.NormalizeRegionCode(in.Code),
		Name:           strings.TrimSpace(in.Name),
		Description:    normalizeDescription(in.Description),
		HeadEmployeeID: in.HeadEmployeeID,
		IsActive:       true,
	}
	if err := checkText(region.Code, region.Name); err != nil {
		return nil, err
	}
	scope, err := checkScope(in.Scope)
	if err != nil {
		return nil, err
	}
	region.Scope = scope
	if in.SortOrder != nil {
		region.SortOrder = *in.SortOrder
	}
	if in.IsActive != nil {
		region.IsActive = *in.IsActive
	}
	if err := s.checkCodeFree(region.Code, uuid.Nil); err != nil {
		return nil, err
	}
	if err := s.checkHead(region.HeadEmployeeID); err != nil {
		return nil, err
	}
	if err := s.repo.Create(&region); err != nil {
		return nil, apperrors.DB(err, apperrors.OpCreate, "Failed to create the region.")
	}
	return s.view(&region)
}

func (s *Service) Update(ctx *base.BaseService, id string, in UpdateInput) (*models.RegionView, error) {
	region, err := s.load(id)
	if err != nil {
		return nil, err
	}
	if in.Code != nil {
		region.Code = models.NormalizeRegionCode(*in.Code)
	}
	if in.Name != nil {
		region.Name = strings.TrimSpace(*in.Name)
	}
	if err := checkText(region.Code, region.Name); err != nil {
		return nil, err
	}
	if in.Scope != nil {
		scope, err := checkScope(*in.Scope)
		if err != nil {
			return nil, err
		}
		region.Scope = scope
	}
	if in.DescriptionSet {
		region.Description = normalizeDescription(in.Description)
	}
	headChanged := false
	if in.HeadEmployeeIDSet {
		headChanged = in.HeadEmployeeID != nil &&
			(region.HeadEmployeeID == nil || *region.HeadEmployeeID != *in.HeadEmployeeID)
		region.HeadEmployeeID = in.HeadEmployeeID
	}
	if in.SortOrder != nil {
		region.SortOrder = *in.SortOrder
	}
	if in.IsActive != nil {
		region.IsActive = *in.IsActive
	}
	if err := s.checkCodeFree(region.Code, region.ID); err != nil {
		return nil, err
	}
	// An unchanged head is not re-checked, so a region whose head employee was
	// removed can still be edited without touching the head.
	if headChanged {
		if err := s.checkHead(region.HeadEmployeeID); err != nil {
			return nil, err
		}
	}
	if err := s.repo.Update(region); err != nil {
		return nil, apperrors.DB(err, apperrors.OpUpdate, "Failed to update the region.")
	}
	return s.view(region)
}

func (s *Service) Delete(ctx *base.BaseService, id string) error {
	region, err := s.load(id)
	if err != nil {
		return err
	}
	counts, err := s.repo.CountBranches([]uuid.UUID{region.ID})
	if err != nil {
		return apperrors.DB(err, apperrors.OpRead, "Failed to count the region branches.")
	}
	if n := counts[region.ID]; n > 0 {
		return apperrors.ErrRegionInUse.WithData(map[string]any{"branch_count": n})
	}
	if err := s.repo.Delete(region.ID); err != nil {
		return apperrors.DB(err, apperrors.OpDelete, "Failed to delete the region.")
	}
	return nil
}
