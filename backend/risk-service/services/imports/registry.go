package imports

import (
	"risk-service/middleware"
	"risk-service/pkg/importer"
	"risk-service/pkg/kafka"
	"risk-service/pkg/masterclient"
	"risk-service/services"

	"gorm.io/gorm"
)

// DefaultImportRoles lists the roles allowed to import risk data.
// Product decision: ADMIN and AUDITOR may import; VIEWER is always refused.
var DefaultImportRoles = []string{middleware.RoleAdmin, middleware.RoleAuditor}

// Deps holds dependencies needed by the risk-service import schemas.
type Deps struct {
	DB                *gorm.DB
	RiskService       services.IRiskService
	MitigationService services.IMitigationService
	Departments       masterclient.DepartmentLister
	Locations         masterclient.LocationSource
	Employees         masterclient.EmployeeLister
	UniverseEvents    *kafka.Publisher
}

// NewRegistry builds the risk-service import registry with all supported module schemas.
func NewRegistry(deps Deps) *importer.Registry {
	reg := importer.NewRegistry()
	reg.Register(newCorporateRiskProfileSchema(deps.DB, deps.RiskService, deps.Locations))
	reg.Register(newRiskAppetiteSchema(deps.DB))
	reg.Register(newRCMSchema(deps.DB, deps.Departments, deps.Locations))
	reg.Register(newAuditUniverseSchema(deps.DB, deps.Departments, deps.UniverseEvents))
	reg.Register(newRiskFactorSchema(deps.DB))
	reg.Register(newRiskMitigationSchema(deps.DB, deps.MitigationService, deps.Departments, deps.Employees))
	return reg
}
