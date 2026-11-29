package location

import (
	"strings"

	"master-service/models"
	"master-service/pkg/base"
	apperrors "master-service/pkg/errors"
	"master-service/pkg/optional"
	"master-service/pkg/response"
	"master-service/pkg/validations"
	locationRepo "master-service/repositories/location"
	locationSvc "master-service/services/location"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// LocationRequest is the POST/PUT /locations body: the location fields, with
// region_id, latitude and longitude decoded so an absent key can be told apart
// from null (docs/region-master-plan.md 2.4 and 3.1). On PUT an absent key
// keeps the stored value and null clears it.
type LocationRequest struct {
	models.Location
	RegionID  optional.String  `json:"region_id"`
	Latitude  optional.Float64 `json:"latitude"`
	Longitude optional.Float64 `json:"longitude"`
}

// toLocation returns the location to save and which optional keys were sent.
func (r *LocationRequest) toLocation() (*models.Location, locationSvc.UpdateFields, error) {
	loc := r.Location
	regionID, ok := optional.UUID(r.RegionID)
	if !ok {
		return nil, locationSvc.UpdateFields{}, apperrors.ValidationFailed("",
			map[string]string{"region_id": apperrors.FieldInvalidFormat})
	}
	loc.RegionID = regionID
	loc.Latitude = r.Latitude.Ptr()
	loc.Longitude = r.Longitude.Ptr()
	loc.RegionName = nil
	return &loc, locationSvc.UpdateFields{
		RegionID:  r.RegionID.Set,
		Latitude:  r.Latitude.Set,
		Longitude: r.Longitude.Set,
	}, nil
}

type LocationControllerInterface interface {
	FindAll(ctx *gin.Context)
	FindById(ctx *gin.Context)
	Create(ctx *gin.Context)
	Update(ctx *gin.Context)
	Delete(ctx *gin.Context)
}

type LocationController struct {
	*base.BaseController
	locationSvc locationSvc.LocationServiceInterface
}

func NewLocationController(locationSvc locationSvc.LocationServiceInterface, validator *validations.Validator) LocationControllerInterface {
	if validator == nil {
		validator = validations.New()
	}
	return &LocationController{
		BaseController: base.NewBaseController(validator),
		locationSvc:    locationSvc,
	}
}

func (d *LocationController) FindAll(ctx *gin.Context) {
	baseService := base.NewBaseService().WithContext(ctx.Request.Context())

	var filter locationRepo.LocationFilter
	if raw := strings.TrimSpace(ctx.Query("region_id")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			d.RespondError(ctx, apperrors.ValidationFailed("", map[string]string{"region_id": apperrors.FieldInvalidFormat}))
			return
		}
		filter.RegionID = &id
	}

	locations, err := d.locationSvc.FindAll(baseService, filter)
	if err != nil {
		d.RespondError(ctx, err)
		return
	}

	response.OK(ctx, "Locations fetched successfully", locations)
}

func (d *LocationController) FindById(ctx *gin.Context) {
	baseService := base.NewBaseService().WithContext(ctx.Request.Context())
	id := ctx.Param("id")

	location, err := d.locationSvc.FindById(baseService, id)
	if err != nil {
		d.RespondError(ctx, err)
		return
	}

	response.OK(ctx, "Location fetched successfully", location)
}

func (d *LocationController) Create(ctx *gin.Context) {
	var req LocationRequest
	if !d.ValidateRequest(ctx, &req) {
		return
	}
	loc, _, err := req.toLocation()
	if err != nil {
		d.RespondError(ctx, err)
		return
	}

	baseService := base.NewBaseService().WithContext(ctx.Request.Context())
	location, err := d.locationSvc.Create(baseService, loc)
	if err != nil {
		d.RespondError(ctx, err)
		return
	}

	response.Created(ctx, "Location created successfully", location)
}

func (d *LocationController) Update(ctx *gin.Context) {
	var req LocationRequest
	if !d.ValidateRequest(ctx, &req) {
		return
	}
	loc, sent, err := req.toLocation()
	if err != nil {
		d.RespondError(ctx, err)
		return
	}

	baseService := base.NewBaseService().WithContext(ctx.Request.Context())
	id := ctx.Param("id")

	location, err := d.locationSvc.Update(baseService, id, loc, sent)
	if err != nil {
		d.RespondError(ctx, err)
		return
	}

	response.OK(ctx, "Location updated successfully", location)
}

func (d *LocationController) Delete(ctx *gin.Context) {
	baseService := base.NewBaseService().WithContext(ctx.Request.Context())
	id := ctx.Param("id")

	if err := d.locationSvc.Delete(baseService, id); err != nil {
		d.RespondError(ctx, err)
		return
	}

	response.OK(ctx, "Location deleted successfully", nil)
}
