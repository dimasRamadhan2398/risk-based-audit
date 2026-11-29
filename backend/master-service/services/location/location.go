package location

import (
	"master-service/models"
	"master-service/pkg/base"
	apperrors "master-service/pkg/errors"
	"master-service/pkg/reference"
	repo "master-service/repositories/location"

	"github.com/google/uuid"
)

type LocationServiceInterface interface {
	FindAll(ctx *base.BaseService, filter repo.LocationFilter) (*[]models.Location, error)
	FindById(ctx *base.BaseService, id string) (*models.Location, error)
	Create(ctx *base.BaseService, location *models.Location) (*models.Location, error)
	Update(ctx *base.BaseService, id string, location *models.Location, sent UpdateFields) (*models.Location, error)
	Delete(ctx *base.BaseService, id string) error
}

// UpdateFields says which optional keys a PUT /locations/:id body carried. An
// absent key keeps the stored value; a present key (null included) replaces
// it, so null clears region_id, latitude or longitude.
type UpdateFields struct {
	RegionID  bool
	Latitude  bool
	Longitude bool
}

// RegionLookup is the part of the region repository the location service
// uses (repositories/region implements it).
type RegionLookup interface {
	FindByID(id uuid.UUID) (*models.Region, error)
	NamesByIDs(ids []uuid.UUID) (map[uuid.UUID]string, error)
}

type LocationService struct {
	locationRepo repo.ILocationRepository
	regions      RegionLookup
}

func NewLocationService(locationRepo repo.ILocationRepository, regions RegionLookup) LocationServiceInterface {
	return &LocationService{
		locationRepo: locationRepo,
		regions:      regions,
	}
}

const msgLocationRegionInvalid = "Country, province and city must be chosen from the reference list (GET /api/v1/reference/...), and the city must be in the chosen province."

// checkLocationNames validates country, province and city against the embedded
// reference data and replaces them with the canonical names. existing is the
// stored record on update (nil on create): its unchanged values are accepted
// as they are. Province/city are only checked for Indonesia (or an empty
// country, which the column defaults to Indonesia). A short city name that
// matches exactly one kabupaten/kota of the province is accepted ("Surabaya"
// -> "Kota Surabaya"); an ambiguous one is refused with a message naming the
// candidates. See pkg/reference/validate.go.
func checkLocationNames(location, existing *models.Location) error {
	ref := reference.MustDefault()
	country := reference.NameField{Key: "country", Value: &location.Country}
	province := reference.NameField{Key: "province", Value: &location.Province}
	city := reference.NameField{Key: "city", Value: &location.City}
	if existing != nil {
		country.Stored = &existing.Country
		province.Stored = &existing.Province
		city.Stored = &existing.City
	}
	fields := map[string]string{}
	var ambiguous *reference.Ambiguity
	if isIndonesia, _ := ref.CheckCountry(country, fields); isIndonesia {
		ambiguous = ref.CheckRegion(province, city, fields)
	}
	if len(fields) > 0 {
		msg := msgLocationRegionInvalid
		if ambiguous != nil {
			msg = ambiguous.Message()
		}
		return apperrors.ValidationFailed(msg, fields)
	}
	return nil
}

// checkRegion refuses a region_id that is not a live region.
func (s *LocationService) checkRegion(id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	if s.regions == nil {
		return apperrors.Internal("", nil)
	}
	if _, err := s.regions.FindByID(*id); err != nil {
		if err == apperrors.ErrNotFound {
			return apperrors.ErrLocationRegionNotFound
		}
		return apperrors.DB(err, apperrors.OpRead, "Failed to validate the region.")
	}
	return nil
}

// withRegionNames fills RegionName for the response.
func (s *LocationService) withRegionNames(locations ...*models.Location) error {
	if s.regions == nil {
		return nil
	}
	var ids []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, l := range locations {
		if l.RegionID != nil && !seen[*l.RegionID] {
			seen[*l.RegionID] = true
			ids = append(ids, *l.RegionID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	names, err := s.regions.NamesByIDs(ids)
	if err != nil {
		return apperrors.DB(err, apperrors.OpRead, "Failed to load the region names.")
	}
	for _, l := range locations {
		l.RegionName = nil
		if l.RegionID != nil {
			if n, ok := names[*l.RegionID]; ok {
				name := n
				l.RegionName = &name
			}
		}
	}
	return nil
}

func (s *LocationService) Create(ctx *base.BaseService, location *models.Location) (*models.Location, error) {
	if err := checkLocationNames(location, nil); err != nil {
		return nil, err
	}
	if err := s.checkRegion(location.RegionID); err != nil {
		return nil, err
	}
	if err := s.locationRepo.Create(location); err != nil {
		return nil, apperrors.Wrap("DATABASE_ERROR", "Failed to create location", 500, err)
	}
	if err := s.withRegionNames(location); err != nil {
		return nil, err
	}
	return location, nil
}

func (s *LocationService) Delete(ctx *base.BaseService, id string) error {
	locationID, err := uuid.Parse(id)
	if err != nil {
		return apperrors.Wrap("INVALID_LOCATION_ID", "Invalid location ID format", 400, err)
	}

	if _, err := s.locationRepo.FindByID(locationID); err != nil {
		if err == apperrors.ErrNotFound {
			return err
		}
		return apperrors.Wrap("DATABASE_ERROR", "Failed to find location", 500, err)
	}

	if err := s.locationRepo.Delete(locationID); err != nil {
		return apperrors.Wrap("DATABASE_ERROR", "Failed to delete location", 500, err)
	}

	return nil
}

func (s *LocationService) FindAll(ctx *base.BaseService, filter repo.LocationFilter) (*[]models.Location, error) {
	locations, err := s.locationRepo.FindAll(filter)
	if err != nil {
		return nil, apperrors.Wrap("DATABASE_ERROR", "Failed to fetch locations", 500, err)
	}

	result := make([]models.Location, 0, len(locations))
	for _, location := range locations {
		if location != nil {
			result = append(result, *location)
		}
	}
	ptrs := make([]*models.Location, len(result))
	for i := range result {
		ptrs[i] = &result[i]
	}
	if err := s.withRegionNames(ptrs...); err != nil {
		return nil, err
	}

	return &result, nil
}

func (s *LocationService) FindById(ctx *base.BaseService, id string) (*models.Location, error) {
	locationID, err := uuid.Parse(id)
	if err != nil {
		return nil, apperrors.Wrap("INVALID_LOCATION_ID", "Invalid location ID format", 400, err)
	}

	location, err := s.locationRepo.FindByID(locationID)
	if err != nil {
		if err == apperrors.ErrNotFound {
			return nil, err
		}
		return nil, apperrors.Wrap("DATABASE_ERROR", "Failed to fetch location", 500, err)
	}
	if err := s.withRegionNames(location); err != nil {
		return nil, err
	}

	return location, nil
}

func (s *LocationService) Update(ctx *base.BaseService, id string, location *models.Location, sent UpdateFields) (*models.Location, error) {
	locationID, err := uuid.Parse(id)
	if err != nil {
		return nil, apperrors.Wrap("INVALID_LOCATION_ID", "Invalid location ID format", 400, err)
	}

	existingLocation, err := s.locationRepo.FindByID(locationID)
	if err != nil {
		if err == apperrors.ErrNotFound {
			return nil, err
		}
		return nil, apperrors.Wrap("DATABASE_ERROR", "Failed to fetch location", 500, err)
	}

	if err := checkLocationNames(location, existingLocation); err != nil {
		return nil, err
	}
	if sent.RegionID {
		if err := s.checkRegion(location.RegionID); err != nil {
			return nil, err
		}
	}

	existingLocation.Name = location.Name
	existingLocation.Address = location.Address
	existingLocation.City = location.City
	existingLocation.Province = location.Province
	existingLocation.PostalCode = location.PostalCode
	existingLocation.Country = location.Country
	// Omitted coordinates keep the stored ones (docs/region-master-plan.md 3.1).
	if sent.Latitude {
		existingLocation.Latitude = location.Latitude
	}
	if sent.Longitude {
		existingLocation.Longitude = location.Longitude
	}
	if sent.RegionID {
		existingLocation.RegionID = location.RegionID
	}
	existingLocation.IsActive = location.IsActive

	if err := s.locationRepo.Update(existingLocation); err != nil {
		return nil, apperrors.Wrap("DATABASE_ERROR", "Failed to update location", 500, err)
	}
	if err := s.withRegionNames(existingLocation); err != nil {
		return nil, err
	}

	return existingLocation, nil
}
