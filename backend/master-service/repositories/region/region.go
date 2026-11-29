package region

import (
	"strings"

	"master-service/models"
	apperrors "master-service/pkg/errors"
	"master-service/repositories"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Filter narrows GET /regions. The zero value lists every live region.
// Scope and IsActive are exact matches when set; Q matches code or name
// (case-insensitive substring).
type Filter struct {
	Scope    string
	IsActive *bool
	Q        string
}

type IRegionRepository interface {
	Create(region *models.Region) error
	Update(region *models.Region) error
	Delete(id uuid.UUID) error
	FindByID(id uuid.UUID) (*models.Region, error)
	// FindByCode finds a live region by its stored (upper-case) code.
	FindByCode(code string) (*models.Region, error)
	// CodeUsed reports whether any region, soft-deleted included, has code.
	// The preset seed uses it so a region an admin deleted is not re-created.
	CodeUsed(code string) (bool, error)
	List(filter Filter) ([]models.Region, error)
	// CountBranches counts live locations per region id.
	CountBranches(ids []uuid.UUID) (map[uuid.UUID]int64, error)
	// Branches lists the live locations of a region, sorted by name.
	Branches(id uuid.UUID) ([]models.RegionBranch, error)
	// NamesByIDs returns the names of live regions.
	NamesByIDs(ids []uuid.UUID) (map[uuid.UUID]string, error)
	EmployeeExists(id uuid.UUID) (bool, error)
	// EmployeeNames returns full_name of live employees.
	EmployeeNames(ids []uuid.UUID) (map[uuid.UUID]string, error)
}

type RegionRepository struct {
	*repositories.BaseRepository
}

func NewRegionRepository(db *gorm.DB) IRegionRepository {
	return &RegionRepository{BaseRepository: repositories.NewBaseRepository(db)}
}

// Create inserts the region. GORM replaces a zero value by the column default
// (is_active default true), so an inactive region is written in the same
// transaction with an explicit is_active=false.
func (r *RegionRepository) Create(region *models.Region) error {
	if region.ID == uuid.Nil {
		region.ID = uuid.New()
	}
	active := region.IsActive
	return r.WithTx(func(tx *gorm.DB) error {
		if err := r.CreateTx(tx, region); err != nil {
			return err
		}
		if !active {
			if err := tx.Model(&models.Region{}).Where("id = ?", region.ID).Update("is_active", false).Error; err != nil {
				return err
			}
			region.IsActive = false
		}
		return nil
	})
}

func (r *RegionRepository) Update(region *models.Region) error {
	return r.BaseRepository.Update(region)
}

func (r *RegionRepository) Delete(id uuid.UUID) error {
	return r.BaseRepository.Delete(&models.Region{ID: id})
}

func (r *RegionRepository) FindByID(id uuid.UUID) (*models.Region, error) {
	var region models.Region
	if err := r.GetDB().First(&region, "id = ?", id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, apperrors.ErrNotFound
		}
		return nil, err
	}
	return &region, nil
}

func (r *RegionRepository) FindByCode(code string) (*models.Region, error) {
	var region models.Region
	if err := r.FindOne(&region, "code = ?", code); err != nil {
		return nil, err
	}
	return &region, nil
}

func (r *RegionRepository) CodeUsed(code string) (bool, error) {
	var n int64
	if err := r.GetDB().Unscoped().Model(&models.Region{}).Where("code = ?", code).Count(&n).Error; err != nil {
		return false, err
	}
	return n > 0, nil
}

// likePattern escapes LIKE wildcards in a user-typed search term.
func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(strings.ToLower(q)) + "%"
}

func (r *RegionRepository) List(filter Filter) ([]models.Region, error) {
	query := r.GetDB().Model(&models.Region{})
	if filter.Scope != "" {
		query = query.Where("scope = ?", filter.Scope)
	}
	if filter.IsActive != nil {
		query = query.Where("is_active = ?", *filter.IsActive)
	}
	if q := strings.TrimSpace(filter.Q); q != "" {
		p := likePattern(q)
		query = query.Where(`(LOWER(code) LIKE ? ESCAPE '\' OR LOWER(name) LIKE ? ESCAPE '\')`, p, p)
	}
	query = query.Order(clause.OrderBy{Columns: []clause.OrderByColumn{
		{Column: clause.Column{Name: "sort_order"}},
		{Column: clause.Column{Name: "name"}},
	}})
	var rows []models.Region
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *RegionRepository) CountBranches(ids []uuid.UUID) (map[uuid.UUID]int64, error) {
	out := make(map[uuid.UUID]int64, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		RegionID uuid.UUID
		N        int64
	}
	if err := r.GetDB().Model(&models.Location{}).
		Select("region_id, COUNT(*) AS n").
		Where("region_id IN ?", ids).
		Group("region_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.RegionID] = row.N
	}
	return out, nil
}

func (r *RegionRepository) Branches(id uuid.UUID) ([]models.RegionBranch, error) {
	var locations []models.Location
	if err := r.GetDB().
		Where("region_id = ?", id).
		Order(clause.OrderByColumn{Column: clause.Column{Name: "name"}}).
		Find(&locations).Error; err != nil {
		return nil, err
	}
	out := make([]models.RegionBranch, 0, len(locations))
	for _, l := range locations {
		out = append(out, models.RegionBranch{
			ID: l.ID, Name: l.Name, City: l.City, Province: l.Province, Country: l.Country, IsActive: l.IsActive,
		})
	}
	return out, nil
}

func (r *RegionRepository) NamesByIDs(ids []uuid.UUID) (map[uuid.UUID]string, error) {
	out := make(map[uuid.UUID]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []models.Region
	if err := r.GetDB().Select("id", "name").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row.Name
	}
	return out, nil
}

func (r *RegionRepository) EmployeeExists(id uuid.UUID) (bool, error) {
	return r.Exists(&models.Employee{}, "id = ?", id)
}

func (r *RegionRepository) EmployeeNames(ids []uuid.UUID) (map[uuid.UUID]string, error) {
	out := make(map[uuid.UUID]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []models.Employee
	if err := r.GetDB().Select("id", "full_name").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row.FullName
	}
	return out, nil
}
