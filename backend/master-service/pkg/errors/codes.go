package errors

import "net/http"

// Stable error codes returned in API error responses. The frontend translates
// these under errors.codes.<CODE>; do not rename existing values.
const (
	// Generic
	CodeValidationFailed    = "VALIDATION_FAILED"
	CodeInvalidRequestBody  = "INVALID_REQUEST_BODY"
	CodeInvalidID           = "INVALID_ID"
	CodeValueTooLong        = "VALUE_TOO_LONG"
	CodeNotFound            = "NOT_FOUND"
	CodeDuplicateEntry      = "DUPLICATE_ENTRY"
	CodeReferenceNotFound   = "REFERENCE_NOT_FOUND"
	CodeForeignKeyViolation = "FOREIGN_KEY_VIOLATION"
	CodeUnauthorized        = "UNAUTHORIZED"
	CodeForbidden           = "FORBIDDEN"
	CodeInternal            = "INTERNAL_ERROR"

	// Resource specific
	CodeEmployeeNotFound           = "EMPLOYEE_NOT_FOUND"
	CodeEmployeeCodeAlreadyExists  = "EMPLOYEE_CODE_ALREADY_EXISTS"
	CodeEmployeeEmailAlreadyExists = "EMPLOYEE_EMAIL_ALREADY_EXISTS"
	// CodeEmployeeInUse refuses a hard delete of an employee other rows still
	// reference; data.references lists where.
	CodeEmployeeInUse = "EMPLOYEE_IN_USE"
	// CodeEmployeeDeleteIncomplete: the login account was hard-deleted but the
	// employee row could not be; repeating the delete finishes it.
	CodeEmployeeDeleteIncomplete = "EMPLOYEE_DELETE_INCOMPLETE"
	// CodeEmployeeRollbackFailed: auth-service refused a status change and
	// the employee change could not be undone.
	CodeEmployeeRollbackFailed = "EMPLOYEE_ROLLBACK_FAILED"

	// Passed through unchanged from auth-service (409).
	CodeSeatLimitReached = "SEAT_LIMIT_REACHED"
	CodeLastAdmin        = "LAST_ADMIN"

	CodeDepartmentNotFound          = "DEPARTMENT_NOT_FOUND"
	CodeDepartmentCodeAlreadyExists = "DEPARTMENT_CODE_ALREADY_EXISTS"
	CodeDepartmentNameAlreadyExists = "DEPARTMENT_NAME_ALREADY_EXISTS"

	CodeCompanyNotFound           = "COMPANY_NOT_FOUND"
	CodeCompanyCodeAlreadyExists  = "COMPANY_CODE_ALREADY_EXISTS"
	CodeCompanyTaxIDAlreadyExists = "COMPANY_TAX_ID_ALREADY_EXISTS"

	CodeBusinessUnitNotFound        = "BUSINESS_UNIT_NOT_FOUND"
	CodeBusinessUnitCompanyMismatch = "BUSINESS_UNIT_COMPANY_MISMATCH"
	CodePICNotFound                 = "PIC_NOT_FOUND"
	CodePICCompanyMismatch          = "PIC_COMPANY_MISMATCH"

	// Organisation structure (flexible tenants, docs/org-structure-model-plan.md)
	CodeOrgStructureNotEnabled            = "ORG_STRUCTURE_NOT_ENABLED"
	CodeOrgLevelInvalid                   = "ORG_LEVEL_INVALID"
	CodeParentDepartmentNotFound          = "PARENT_DEPARTMENT_NOT_FOUND"
	CodeParentDepartmentCompanyMismatch   = "PARENT_DEPARTMENT_COMPANY_MISMATCH"
	CodeDepartmentLevelNotBelowParent     = "DEPARTMENT_LEVEL_NOT_BELOW_PARENT"
	CodeDepartmentLevelChildConflict      = "DEPARTMENT_LEVEL_CHILD_CONFLICT"
	CodeDepartmentParentCycle             = "DEPARTMENT_PARENT_CYCLE"
	CodeDepartmentHasChildren             = "DEPARTMENT_HAS_CHILDREN"
	CodeDepartmentChildrenCompanyMismatch = "DEPARTMENT_CHILDREN_COMPANY_MISMATCH"
	CodeOrgDepthExceeded                  = "ORG_DEPTH_EXCEEDED"
	CodeOrgLevelAlreadyExists             = "ORG_LEVEL_ALREADY_EXISTS"
	CodeOrgLevelNameAlreadyExists         = "ORG_LEVEL_NAME_ALREADY_EXISTS"
	CodeOrgLevelsVersionConflict          = "ORG_LEVELS_VERSION_CONFLICT"
	CodeOrgLevelChangeInvalid             = "ORG_LEVEL_CHANGE_INVALID"

	// Office structure (all tenants, docs/office-structure-plan.md 2.4). 422
	// unless noted.
	CodeOfficeCompanyRequired    = "OFFICE_COMPANY_REQUIRED"
	CodeOfficeParentOtherCompany = "OFFICE_PARENT_OTHER_COMPANY"
	CodeOfficeParentLevel        = "OFFICE_PARENT_LEVEL"
	CodeOfficeCycle              = "OFFICE_CYCLE"
	CodeOfficeDepth              = "OFFICE_DEPTH"
	CodeOfficeLevelUnknown       = "OFFICE_LEVEL_UNKNOWN"
	CodeOfficeHeadOfficeExists   = "OFFICE_HEAD_OFFICE_EXISTS"
	CodeOfficeCodeTaken          = "OFFICE_CODE_TAKEN"
	CodeOfficeHasChildren        = "OFFICE_HAS_CHILDREN"
	// CodeOfficeLevelInUse (409): a scheme change would leave offices on a
	// level their company's effective scheme no longer has.
	CodeOfficeLevelInUse = "OFFICE_LEVEL_IN_USE"
	// CodeCompanyTypeRetired: company_type=branch is no longer accepted on
	// create/update (branches are offices now, D6).
	CodeCompanyTypeRetired = "COMPANY_TYPE_RETIRED"

	// Region master (docs/region-master-plan.md 2.3).
	CodeRegionNotFound         = "REGION_NOT_FOUND"          // 404
	CodeRegionCodeTaken        = "REGION_CODE_TAKEN"         // 409
	CodeRegionScopeInvalid     = "REGION_SCOPE_INVALID"      // 422
	CodeRegionHeadNotFound     = "REGION_HEAD_NOT_FOUND"     // 422
	CodeRegionInUse            = "REGION_IN_USE"             // 409
	CodeLocationRegionNotFound = "LOCATION_REGION_NOT_FOUND" // 422

	// Step-up (re-entered password) for privileged changes
	CodeStepUpRequired    = "STEP_UP_REQUIRED"
	CodeStepUpInvalid     = "STEP_UP_INVALID"
	CodeStepUpUnavailable = "STEP_UP_UNAVAILABLE"
)

// Field-level codes used in the `fields` map of VALIDATION_FAILED responses.
const (
	FieldRequired      = "REQUIRED"
	FieldInvalidFormat = "INVALID_FORMAT"
	FieldInvalidType   = "INVALID_TYPE"
	FieldInvalidOption = "INVALID_OPTION"
	FieldOutOfRange    = "OUT_OF_RANGE"
	FieldInvalid       = "INVALID"
	FieldAlreadyExists = "ALREADY_EXISTS"
	FieldNotFound      = "NOT_FOUND"
	FieldMismatch      = "MISMATCH"
)

// Default English messages for generic codes.
const (
	MsgValidationFailed    = "Some fields are missing or invalid. Please check the form and try again."
	MsgInvalidRequestBody  = "The submitted data could not be read. Please check the form and try again."
	MsgInvalidID           = "The provided ID is not valid."
	MsgValueTooLong        = "One of the values is longer than allowed."
	MsgNotFound            = "The requested record was not found."
	MsgDuplicateEntry      = "A record with the same value already exists."
	MsgReferenceNotFound   = "A selected related record does not exist or has been removed."
	MsgForeignKeyViolation = "This record cannot be deleted because it is still used by other records."
	MsgInternal            = "An unexpected error occurred. Please try again later."
)

// Resource-specific sentinels. Callers should return these (optionally via
// WithErr/WithFields, which copy) rather than the generic ErrNotFound.
var (
	ErrEmployeeNotFound   = New(CodeEmployeeNotFound, "Employee not found.", http.StatusNotFound)
	ErrDepartmentNotFound = New(CodeDepartmentNotFound, "Department not found.", http.StatusNotFound)
	ErrCompanyNotFound    = New(CodeCompanyNotFound, "Company not found.", http.StatusNotFound)

	// ErrOrgStructureNotEnabled: a flexible-only route or field on a legacy tenant.
	ErrOrgStructureNotEnabled = New(CodeOrgStructureNotEnabled,
		"The organisation structure is not enabled for this tenant.", http.StatusNotFound)

	// Region master (docs/region-master-plan.md 2.3).
	ErrRegionNotFound  = New(CodeRegionNotFound, "Region not found.", http.StatusNotFound)
	ErrRegionCodeTaken = New(CodeRegionCodeTaken, msgRegionCodeTaken, http.StatusConflict).
				WithFields(map[string]string{"code": FieldAlreadyExists})
	ErrRegionScopeInvalid = New(CodeRegionScopeInvalid, "Scope must be DOMESTIC or INTERNATIONAL.", http.StatusUnprocessableEntity).
				WithFields(map[string]string{"scope": FieldInvalidOption})
	ErrRegionHeadNotFound = New(CodeRegionHeadNotFound, "The selected region head is not an existing employee.", http.StatusUnprocessableEntity).
				WithFields(map[string]string{"head_employee_id": FieldNotFound})
	ErrRegionInUse = New(CodeRegionInUse,
		"This region still has branches. Move or remove its branches before deleting it.", http.StatusConflict)
	ErrLocationRegionNotFound = New(CodeLocationRegionNotFound, msgLocationRegionNotFound, http.StatusUnprocessableEntity).
					WithFields(map[string]string{"region_id": FieldNotFound})
)

const (
	msgRegionCodeTaken        = "A region with this code already exists."
	msgLocationRegionNotFound = "The selected region does not exist or has been removed."
)

// InvalidID builds a 400 for a malformed path ID.
func InvalidID(err error) *AppError {
	return Wrap(CodeInvalidID, MsgInvalidID, http.StatusBadRequest, err)
}

// ValidationFailed builds a 400 VALIDATION_FAILED with optional field codes.
// message may be empty to use the default.
func ValidationFailed(message string, fields map[string]string) *AppError {
	if message == "" {
		message = MsgValidationFailed
	}
	e := New(CodeValidationFailed, message, http.StatusBadRequest)
	e.Fields = fields
	return e
}

// Internal builds a 500 INTERNAL_ERROR with a human-readable message and the
// technical cause kept for logging only.
func Internal(message string, err error) *AppError {
	if message == "" {
		message = MsgInternal
	}
	return Wrap(CodeInternal, message, http.StatusInternalServerError, err)
}
