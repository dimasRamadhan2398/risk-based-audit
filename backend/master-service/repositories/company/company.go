package company

import (
	"master-service/models"
	apperrors "master-service/pkg/errors"
	"master-service/repositories"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ICompanyRepository interface {
	Create(company *models.Company) error
	Update(company *models.Company) error
	Delete(id uuid.UUID) error
	FindByID(id uuid.UUID) (*models.Company, error)
	FindByCode(code string) (*models.Company, error)
	FindAll() ([]*models.Company, error)
	FindPage(offset, limit int, search string) ([]*models.Company, int64, error)
}
type CompanyRepository struct{ *repositories.BaseRepository }

func NewCompanyRepository(db *gorm.DB) ICompanyRepository {
	return &CompanyRepository{BaseRepository: repositories.NewBaseRepository(db)}
}
func (r *CompanyRepository) Create(company *models.Company) error {
	return r.BaseRepository.Create(company)
}
func (r *CompanyRepository) Update(company *models.Company) error {
	return r.BaseRepository.Update(company)
}
func (r *CompanyRepository) Delete(id uuid.UUID) error {
	return r.BaseRepository.Delete(&models.Company{ID: id})
}
func (r *CompanyRepository) FindByID(id uuid.UUID) (*models.Company, error) {
	var company models.Company
	if err := r.GetDB().First(&company, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, apperrors.ErrNotFound
		}
		return nil, err
	}
	return &company, nil
}
func (r *CompanyRepository) FindByCode(code string) (*models.Company, error) {
	var company models.Company
	if err := r.GetDB().Where("company_code = ?", code).First(&company).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, apperrors.ErrNotFound
		}
		return nil, err
	}
	return &company, nil
}
func (r *CompanyRepository) FindAll() ([]*models.Company, error) {
	var companies []*models.Company
	if err := r.GetDB().Order("company_code ASC, id ASC").Find(&companies).Error; err != nil {
		return nil, err
	}
	return companies, nil
}

func (r *CompanyRepository) FindPage(offset, limit int, search string) ([]*models.Company, int64, error) {
	query := r.GetDB().Model(&models.Company{})
	if s := strings.TrimSpace(search); s != "" {
		pattern := "%" + strings.ToLower(s) + "%"
		query = query.Where(
			"LOWER(company_code) LIKE ? OR LOWER(company_name) LIKE ? OR LOWER(legal_name) LIKE ? OR LOWER(tax_id) LIKE ?",
			pattern, pattern, pattern, pattern,
		)
	}

	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var companies []*models.Company
	if err := query.Order("company_code ASC, id ASC").Offset(offset).Limit(limit).Find(&companies).Error; err != nil {
		return nil, 0, err
	}
	return companies, total, nil
}
