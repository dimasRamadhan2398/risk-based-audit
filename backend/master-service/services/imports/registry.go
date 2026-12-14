package imports

import (
	"master-service/pkg/importer"
	"master-service/pkg/middleware"
	"master-service/services"

	"gorm.io/gorm"
)

// DefaultImportRoles lists the roles allowed to import data.
// Product decision: ADMIN and AUDITOR may import; VIEWER is always refused.
var DefaultImportRoles = []string{middleware.RoleAdmin, middleware.RoleAuditor}

// NewRegistry builds the master-service import registry with all supported
// module schemas.
func NewRegistry(db *gorm.DB, svc services.IServiceRegistry) *importer.Registry {
	reg := importer.NewRegistry()
	reg.Register(newRegionSchema(db, svc.GetRegion()))
	reg.Register(newCompanySchema(db, svc.GetCompany()))
	reg.Register(newLocationSchema(db, svc.GetLocation()))
	reg.Register(newJobRoleSchema(db, svc.GetJobRole()))
	reg.Register(newDepartmentSchema(db, svc.GetDepartment(), svc.GetOrgMode()))
	reg.Register(newEmployeeSchema(db, svc.GetEmployee()))
	return reg
}
