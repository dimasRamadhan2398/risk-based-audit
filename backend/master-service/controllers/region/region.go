package region

import (
	"strconv"
	"strings"

	"master-service/pkg/base"
	apperrors "master-service/pkg/errors"
	"master-service/pkg/optional"
	"master-service/pkg/response"
	"master-service/pkg/validations"
	regionSvc "master-service/services/region"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// CreateRegionRequest is the POST /regions body (docs/region-master-plan.md 2.2).
type CreateRegionRequest struct {
	Code           string  `json:"code"`
	Name           string  `json:"name"`
	Scope          string  `json:"scope"`
	Description    *string `json:"description"`
	HeadEmployeeID *string `json:"head_employee_id"`
	SortOrder      *int    `json:"sort_order"`
	IsActive       *bool   `json:"is_active"`
}

// UpdateRegionRequest is the PUT /regions/:id body: omitted fields keep their
// value; head_employee_id and description null (or "") clear them.
type UpdateRegionRequest struct {
	Code           *string         `json:"code"`
	Name           *string         `json:"name"`
	Scope          *string         `json:"scope"`
	Description    optional.String `json:"description"`
	HeadEmployeeID optional.String `json:"head_employee_id"`
	SortOrder      *int            `json:"sort_order"`
	IsActive       *bool           `json:"is_active"`
}

type RegionControllerInterface interface {
	List(ctx *gin.Context)
	FindById(ctx *gin.Context)
	Create(ctx *gin.Context)
	Update(ctx *gin.Context)
	Delete(ctx *gin.Context)
}

type RegionController struct {
	*base.BaseController
	svc regionSvc.ServiceInterface
}

func NewRegionController(svc regionSvc.ServiceInterface, validator *validations.Validator) RegionControllerInterface {
	if validator == nil {
		validator = validations.New()
	}
	return &RegionController{BaseController: base.NewBaseController(validator), svc: svc}
}

func invalidField(field, code string) error {
	return apperrors.ValidationFailed("", map[string]string{field: code})
}

func headID(raw *string) (*uuid.UUID, error) {
	if raw == nil {
		return nil, nil
	}
	id, ok := optional.UUID(optional.String{Set: true, V: *raw})
	if !ok {
		return nil, invalidField("head_employee_id", apperrors.FieldInvalidFormat)
	}
	return id, nil
}

func (c *RegionController) List(ctx *gin.Context) {
	q := regionSvc.ListQuery{Scope: ctx.Query("scope"), Q: ctx.Query("q")}
	if raw := strings.TrimSpace(ctx.Query("is_active")); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			c.RespondError(ctx, invalidField("is_active", apperrors.FieldInvalidType))
			return
		}
		q.IsActive = &v
	}
	regions, err := c.svc.List(base.NewBaseService().WithContext(ctx.Request.Context()), q)
	if err != nil {
		c.RespondError(ctx, err)
		return
	}
	response.OK(ctx, "Regions fetched successfully", regions)
}

func (c *RegionController) FindById(ctx *gin.Context) {
	region, err := c.svc.Get(base.NewBaseService().WithContext(ctx.Request.Context()), ctx.Param("id"))
	if err != nil {
		c.RespondError(ctx, err)
		return
	}
	response.OK(ctx, "Region fetched successfully", region)
}

func (c *RegionController) Create(ctx *gin.Context) {
	var req CreateRegionRequest
	if !c.ValidateRequest(ctx, &req) {
		return
	}
	head, err := headID(req.HeadEmployeeID)
	if err != nil {
		c.RespondError(ctx, err)
		return
	}
	region, err := c.svc.Create(base.NewBaseService().WithContext(ctx.Request.Context()), regionSvc.CreateInput{
		Code:           req.Code,
		Name:           req.Name,
		Scope:          req.Scope,
		Description:    req.Description,
		HeadEmployeeID: head,
		SortOrder:      req.SortOrder,
		IsActive:       req.IsActive,
	})
	if err != nil {
		c.RespondError(ctx, err)
		return
	}
	response.Created(ctx, "Region created successfully", region)
}

func (c *RegionController) Update(ctx *gin.Context) {
	var req UpdateRegionRequest
	if !c.ValidateRequest(ctx, &req) {
		return
	}
	in := regionSvc.UpdateInput{
		Code:           req.Code,
		Name:           req.Name,
		Scope:          req.Scope,
		DescriptionSet: req.Description.Set,
		Description:    req.Description.Ptr(),
		SortOrder:      req.SortOrder,
		IsActive:       req.IsActive,
	}
	if req.HeadEmployeeID.Set {
		head, ok := optional.UUID(req.HeadEmployeeID)
		if !ok {
			c.RespondError(ctx, invalidField("head_employee_id", apperrors.FieldInvalidFormat))
			return
		}
		in.HeadEmployeeIDSet, in.HeadEmployeeID = true, head
	}
	region, err := c.svc.Update(base.NewBaseService().WithContext(ctx.Request.Context()), ctx.Param("id"), in)
	if err != nil {
		c.RespondError(ctx, err)
		return
	}
	response.OK(ctx, "Region updated successfully", region)
}

func (c *RegionController) Delete(ctx *gin.Context) {
	if err := c.svc.Delete(base.NewBaseService().WithContext(ctx.Request.Context()), ctx.Param("id")); err != nil {
		c.RespondError(ctx, err)
		return
	}
	response.OK(ctx, "Region deleted successfully", nil)
}
