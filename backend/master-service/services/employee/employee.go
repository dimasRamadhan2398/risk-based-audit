package employee

import (
	stderrors "errors"
	"fmt"
	"master-service/models"
	"master-service/pkg/authclient"
	"master-service/pkg/base"
	apperrors "master-service/pkg/errors"
	"master-service/pkg/logger"
	repo "master-service/repositories/employee"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"go.uber.org/zap"
)

type EmployeeServiceInterface interface {
	FindAll(ctx *base.BaseService) (*[]models.Employee, error)
	FindPage(ctx *base.BaseService, page, pageSize int, filter repo.EmployeeListFilter) (*EmployeePage, error)
	FindById(ctx *base.BaseService, id string) (*models.Employee, error)
	FindByCode(ctx *base.BaseService, code string) (*models.Employee, error)
	Create(ctx *base.BaseService, employee *models.Employee) (*models.Employee, error)
	NextEmployeeCode(ctx *base.BaseService) (string, error)
	Update(ctx *base.BaseService, id string, employee *models.Employee) (*models.Employee, error)
	Delete(ctx *base.BaseService, id string, hard bool) error
	ProvisionLoginAccount(ctx *base.BaseService, id, accessRole string) (*models.EmployeeAccount, error)
}

type EmployeeService struct {
	employeeRepo repo.IEmployeeRepository
	// accounts creates the login account of every new employee. Nil when
	// auth-service is not configured; creates are then refused up front.
	accounts AccountClient
	// skipAccounts is true only for NewEmployeeService (no auth-service wired,
	// used by tests and tools). The server always builds the service with
	// accounts, so a create never silently skips the account there.
	skipAccounts bool
	// jobRoles supplies the job role's default_access_role when provisioning.
	// Nil = every account gets models.DefaultLoginAccessRole.
	jobRoles JobRoleLookup
}

func NewEmployeeService(employeeRepo repo.IEmployeeRepository) EmployeeServiceInterface {
	return &EmployeeService{employeeRepo: employeeRepo, skipAccounts: true}
}

// NewEmployeeServiceWithAccounts builds the employee service with the
// auth-service client used to provision login accounts.
func NewEmployeeServiceWithAccounts(employeeRepo repo.IEmployeeRepository, accounts AccountClient) EmployeeServiceInterface {
	return &EmployeeService{
		employeeRepo: employeeRepo,
		accounts:     accounts,
	}
}

// NewEmployeeServiceWithAccess is NewEmployeeServiceWithAccounts plus the job
// role lookup that picks the login role from the employee's job role.
func NewEmployeeServiceWithAccess(employeeRepo repo.IEmployeeRepository, accounts AccountClient, jobRoles JobRoleLookup) EmployeeServiceInterface {
	return &EmployeeService{employeeRepo: employeeRepo, accounts: accounts, jobRoles: jobRoles}
}

// AccountsConfigured reports whether auth-service login provisioning is wired.
func (s *EmployeeService) AccountsConfigured() bool {
	return s.accounts != nil
}

// Pagination limits for the employee list. An out-of-range page_size is clamped
// rather than rejected, so a caller asking for "everything" still gets a page.
const (
	defaultEmployeePageSize = 10
	maxEmployeePageSize     = 100
)

// EmployeePage is one page of the employee list. Page and PageSize are the
// normalized values actually used, not the raw request values.
type EmployeePage struct {
	Employees  []models.Employee
	Page       int
	PageSize   int
	Total      int64
	TotalPages int
}

var (
	errEmployeeCodeExists = apperrors.New(apperrors.CodeEmployeeCodeAlreadyExists,
		"An employee with this employee code already exists.", http.StatusConflict).
		WithFields(map[string]string{"employee_code": apperrors.FieldAlreadyExists})
	errEmployeeEmailExists = apperrors.New(apperrors.CodeEmployeeEmailAlreadyExists,
		"An employee with this email already exists.", http.StatusConflict).
		WithFields(map[string]string{"email": apperrors.FieldAlreadyExists})
)

const (
	// employeeCodePrefix and employeeCodeDigits define the generated format,
	// e.g. "EMP-0001". Numbers past 9999 simply gain digits ("EMP-10000").
	employeeCodePrefix = "EMP-"
	employeeCodeDigits = 4
	// legacyEmployeeCodePrefix is the pre-canonical format, e.g. "EMP001". It is
	// read when computing the next number so that existing legacy codes are not
	// reused, but it is never generated.
	legacyEmployeeCodePrefix = "EMP"
	// employeeCodeMaxAttempts bounds the regenerate-on-conflict loop used when
	// two creates race for the same next number.
	employeeCodeMaxAttempts = 5
	// defaultLevelGrade is stored when a create omits level_grade.
	defaultLevelGrade = 1
)

// employeeCodeConstraints are the unique indexes on employee_code. GORM's
// uniqueIndex creates the first name; the bare column UNIQUE from the SQL
// migration creates the second.
var employeeCodeConstraints = map[string]bool{
	"idx_employees_employee_code": true,
	"employees_employee_code_key": true,
}

// nextEmployeeCode returns the canonical code after the highest employee number
// in existing. Both "EMP-<n>" (canonical) and "EMP<n>" (legacy) codes count
// towards the maximum; the result is always "EMP-%04d". Gaps are not filled and
// codes in neither format are ignored. With no matching codes it returns "EMP-0001".
func nextEmployeeCode(existing []string) string {
	highest := 0
	for _, code := range existing {
		n, ok := employeeCodeNumber(code)
		if ok && n > highest {
			highest = n
		}
	}
	return fmt.Sprintf("%s%0*d", employeeCodePrefix, employeeCodeDigits, highest+1)
}

// employeeCodeNumber parses the number out of a canonical or legacy employee
// code. It reports false for anything else, including lower-case prefixes,
// signed or non-digit suffixes and numbers that overflow int.
func employeeCodeNumber(code string) (int, bool) {
	suffix, ok := strings.CutPrefix(code, employeeCodePrefix)
	if !ok {
		suffix, ok = strings.CutPrefix(code, legacyEmployeeCodePrefix)
		if !ok {
			return 0, false
		}
	}
	if !isDigits(suffix) {
		return 0, false
	}
	n, err := strconv.Atoi(suffix)
	if err != nil {
		return 0, false // overflow: not a code we would have generated
	}
	return n, true
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// isEmployeeCodeConflict reports whether err is the unique-index violation on
// employee_code (as opposed to email or any other constraint).
func isEmployeeCodeConflict(err error) bool {
	var pgErr *pgconn.PgError
	return stderrors.As(err, &pgErr) && pgErr.Code == "23505" && employeeCodeConstraints[pgErr.ConstraintName]
}

// normalizeAndValidate trims input and reports all missing required fields at once.
// employee_code is only required when requireCode is true (update).
func normalizeAndValidate(employee *models.Employee, requireCode bool) error {
	employee.EmployeeCode = strings.TrimSpace(employee.EmployeeCode)
	employee.Email = strings.TrimSpace(strings.ToLower(employee.Email))

	fields := map[string]string{}
	if requireCode && employee.EmployeeCode == "" {
		fields["employee_code"] = apperrors.FieldRequired
	}
	if employee.Email == "" {
		fields["email"] = apperrors.FieldRequired
	}
	if len(fields) > 0 {
		return apperrors.ValidationFailed("", fields)
	}
	return nil
}

func (s *EmployeeService) Create(ctx *base.BaseService, employee *models.Employee) (*models.Employee, error) {
	if s.employeeRepo == nil {
		return nil, apperrors.Internal("", nil)
	}
	if employee == nil {
		return nil, apperrors.New(apperrors.CodeInvalidRequestBody, apperrors.MsgInvalidRequestBody, http.StatusBadRequest)
	}
	if err := normalizeAndValidate(employee, false); err != nil {
		return nil, err
	}
	if err := checkResidence(employee, nil); err != nil {
		return nil, err
	}
	if employee.LevelGrade == 0 {
		employee.LevelGrade = defaultLevelGrade
	}

	needsAccount := !s.skipAccounts && !employee.SkipLoginAccount
	if needsAccount {
		if err := s.checkLoginAccountPreflight(employee.Email, employee.AccessRole); err != nil {
			return nil, err
		}
	}

	generateCode := employee.EmployeeCode == ""
	if !generateCode {
		if _, err := s.employeeRepo.FindByCode(employee.EmployeeCode); err == nil {
			return nil, errEmployeeCodeExists
		} else if err != apperrors.ErrNotFound {
			return nil, apperrors.DB(err, apperrors.OpRead, "Failed to validate the employee code.")
		}
	}

	if _, err := s.employeeRepo.FindByEmail(employee.Email); err == nil {
		return nil, errEmployeeEmailExists
	} else if err != apperrors.ErrNotFound {
		return nil, apperrors.DB(err, apperrors.OpRead, "Failed to validate the employee email.")
	}

	if generateCode {
		created, err := s.createWithGeneratedCode(employee)
		if err != nil {
			return nil, err
		}
		employee = created
	} else if err := s.employeeRepo.Create(employee); err != nil {
		return nil, apperrors.DB(err, apperrors.OpCreate, "Failed to create the employee.")
	}

	if needsAccount {
		account, err := s.provisionLoginAccount(ctx, employee)
		if err != nil {
			return nil, err
		}
		employee.Account = account
	}

	return employee, nil
}

// createWithGeneratedCode assigns the next EMP-NNNN code and inserts. If a
// concurrent create takes the same number, the unique index rejects this
// insert and the code is recomputed from fresh data, up to employeeCodeMaxAttempts.
func (s *EmployeeService) createWithGeneratedCode(employee *models.Employee) (*models.Employee, error) {
	var lastErr error
	for attempt := 0; attempt < employeeCodeMaxAttempts; attempt++ {
		codes, err := s.employeeRepo.FindCodesWithPrefix(employeeCodePrefix)
		if err != nil {
			return nil, apperrors.DB(err, apperrors.OpRead, "Failed to generate the employee code.")
		}
		employee.EmployeeCode = nextEmployeeCode(codes)

		err = s.employeeRepo.Create(employee)
		if err == nil {
			return employee, nil
		}
		if !isEmployeeCodeConflict(err) {
			return nil, apperrors.DB(err, apperrors.OpCreate, "Failed to create the employee.")
		}
		lastErr = err
	}

	return nil, apperrors.Internal("Failed to generate a unique employee code. Please try again.", lastErr)
}

// NextEmployeeCode previews the code the next generated create would assign.
// It only reads; nothing is reserved, so a concurrent create may take the
// number first. Create still resolves that race on insert.
func (s *EmployeeService) NextEmployeeCode(ctx *base.BaseService) (string, error) {
	if s.employeeRepo == nil {
		return "", apperrors.Internal("", nil)
	}
	codes, err := s.employeeRepo.FindCodesWithPrefix(employeeCodePrefix)
	if err != nil {
		return "", apperrors.DB(err, apperrors.OpRead, "Failed to generate the employee code.")
	}
	return nextEmployeeCode(codes), nil
}

// Delete removes an employee. hard=false soft-deletes the row and deactivates
// its login account (the account row is kept, so both can be restored).
// hard=true deletes the row for good and hard-deletes the account; it is
// refused with 409 EMPLOYEE_IN_USE while other master-service rows reference
// the employee.
//
// Auth-service is called first because it can refuse (409 LAST_ADMIN); the
// database is written only after it agreed.
func (s *EmployeeService) Delete(ctx *base.BaseService, id string, hard bool) error {
	employeeID, err := uuid.Parse(id)
	if err != nil {
		return apperrors.InvalidID(err)
	}
	if hard {
		return s.hardDelete(ctx, employeeID)
	}

	emp, err := s.employeeRepo.FindByID(employeeID)
	if err != nil {
		if err == apperrors.ErrNotFound {
			return apperrors.ErrEmployeeNotFound
		}
		return apperrors.DB(err, apperrors.OpRead, "Failed to load the employee.")
	}

	user, appErr := s.linkedUser(ctx, emp)
	if appErr != nil {
		return appErr
	}
	if user != nil {
		if appErr := s.setUserActive(ctx, user, false); appErr != nil {
			return appErr
		}
	}

	if err := s.employeeRepo.Delete(employeeID); err != nil {
		if user != nil && user.IsActive {
			// Undo the deactivation so the login matches the employee that is still there.
			if undo := s.setUserActive(ctx, user, true); undo != nil {
				logger.Error("Employee delete failed and its login account could not be reactivated; reactivate it by hand",
					zap.String("employee_code", emp.EmployeeCode), zap.String("username", user.Username),
					zap.String("reason", undo.Code), zap.Error(err))
			}
		}
		return apperrors.DB(err, apperrors.OpDelete, "Failed to delete the employee.")
	}
	return nil
}

// hardDelete permanently deletes the employee (soft-deleted ones included) and
// its login account. Order: references are checked first (nothing changes on
// 409), then the account is deleted (auth may refuse with LAST_ADMIN), then the
// row. If the row delete fails after the account is gone, the error says so;
// repeating the request finishes it (no account is found the second time).
// The reverse order would be worse: a failed account delete would leave a
// working login for an employee that no longer exists.
func (s *EmployeeService) hardDelete(ctx *base.BaseService, employeeID uuid.UUID) error {
	emp, err := s.employeeRepo.FindByIDUnscoped(employeeID)
	if err != nil {
		if err == apperrors.ErrNotFound {
			return apperrors.ErrEmployeeNotFound
		}
		return apperrors.DB(err, apperrors.OpRead, "Failed to load the employee.")
	}

	refs, err := s.employeeRepo.FindReferences(employeeID)
	if err != nil {
		return apperrors.DB(err, apperrors.OpRead, "Failed to check where the employee is used.")
	}
	if len(refs) > 0 {
		return employeeInUse(refs)
	}

	user, appErr := s.linkedUser(ctx, emp)
	if appErr != nil {
		return appErr
	}
	if user != nil {
		if appErr := s.deleteUser(ctx, user); appErr != nil {
			return appErr
		}
	}

	if err := s.employeeRepo.HardDelete(employeeID); err != nil {
		if user != nil {
			logger.Error("Login account was deleted but the employee row could not be; repeat the hard delete",
				zap.String("employee_code", emp.EmployeeCode), zap.String("username", user.Username), zap.Error(err))
			return apperrors.Wrap(apperrors.CodeEmployeeDeleteIncomplete,
				"The login account was deleted but employee "+emp.EmployeeCode+" could not be. Repeat the permanent delete to finish.",
				http.StatusInternalServerError, err)
		}
		return apperrors.DB(err, apperrors.OpDelete, "Failed to delete the employee.")
	}
	logger.Info("Employee deleted permanently",
		zap.String("employee_code", emp.EmployeeCode), zap.Bool("login_account_deleted", user != nil))
	return nil
}

func (s *EmployeeService) FindAll(ctx *base.BaseService) (*[]models.Employee, error) {
	employees, err := s.employeeRepo.FindAll()
	if err != nil {
		return nil, apperrors.DB(err, apperrors.OpRead, "Failed to load employees.")
	}

	result := make([]models.Employee, 0, len(employees))
	for _, employee := range employees {
		if employee != nil {
			result = append(result, *employee)
		}
	}

	return &result, nil
}

// FindPage returns one page of employees matching search. A page below 1 becomes
// 1, a page_size below 1 becomes the default (10) and above 100 becomes 100.
// TotalPages is computed from the filtered total, so it is 0 when nothing matches.
func (s *EmployeeService) FindPage(ctx *base.BaseService, page, pageSize int, filter repo.EmployeeListFilter) (*EmployeePage, error) {
	if s.employeeRepo == nil {
		return nil, apperrors.Internal("", nil)
	}
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = defaultEmployeePageSize
	}
	if pageSize > maxEmployeePageSize {
		pageSize = maxEmployeePageSize
	}
	filter.Search = strings.TrimSpace(filter.Search)

	total, err := s.employeeRepo.Count(filter)
	if err != nil {
		return nil, apperrors.DB(err, apperrors.OpRead, "Failed to load employees.")
	}
	rows, err := s.employeeRepo.FindPage((page-1)*pageSize, pageSize, filter)
	if err != nil {
		return nil, apperrors.DB(err, apperrors.OpRead, "Failed to load employees.")
	}

	employees := make([]models.Employee, 0, len(rows))
	for _, employee := range rows {
		if employee != nil {
			employees = append(employees, *employee)
		}
	}

	return &EmployeePage{
		Employees:  employees,
		Page:       page,
		PageSize:   pageSize,
		Total:      total,
		TotalPages: int((total + int64(pageSize) - 1) / int64(pageSize)),
	}, nil
}

func (s *EmployeeService) FindById(ctx *base.BaseService, id string) (*models.Employee, error) {
	employeeID, err := uuid.Parse(id)
	if err != nil {
		return nil, apperrors.InvalidID(err)
	}

	employee, err := s.employeeRepo.FindByID(employeeID)
	if err != nil {
		if err == apperrors.ErrNotFound {
			return nil, apperrors.ErrEmployeeNotFound
		}
		return nil, apperrors.DB(err, apperrors.OpRead, "Failed to load the employee.")
	}

	return employee, nil
}

// FindByCode returns the employee with the given employee_code. Auth-service
// uses it to resolve a login account's employee_id link (users.employee_id).
func (s *EmployeeService) FindByCode(ctx *base.BaseService, code string) (*models.Employee, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, apperrors.ErrEmployeeNotFound
	}

	employee, err := s.employeeRepo.FindByCode(code)
	if err != nil {
		if err == apperrors.ErrNotFound {
			return nil, apperrors.ErrEmployeeNotFound
		}
		return nil, apperrors.DB(err, apperrors.OpRead, "Failed to load the employee.")
	}

	return employee, nil
}

func (s *EmployeeService) Update(ctx *base.BaseService, id string, employee *models.Employee) (*models.Employee, error) {
	if s.employeeRepo == nil {
		return nil, apperrors.Internal("", nil)
	}
	if employee == nil {
		return nil, apperrors.New(apperrors.CodeInvalidRequestBody, apperrors.MsgInvalidRequestBody, http.StatusBadRequest)
	}
	if err := normalizeAndValidate(employee, true); err != nil {
		return nil, err
	}

	employeeID, err := uuid.Parse(id)
	if err != nil {
		return nil, apperrors.InvalidID(err)
	}

	existingEmployee, err := s.employeeRepo.FindByID(employeeID)
	if err != nil {
		if err == apperrors.ErrNotFound {
			return nil, apperrors.ErrEmployeeNotFound
		}
		return nil, apperrors.DB(err, apperrors.OpRead, "Failed to load the employee.")
	}

	if err := checkResidence(employee, existingEmployee); err != nil {
		return nil, err
	}

	// original is the stored row, restored if auth-service refuses the login
	// status change that goes with an is_active change.
	original := *existingEmployee

	if existingEmployee.EmployeeCode != employee.EmployeeCode {
		if _, err := s.employeeRepo.FindByCode(employee.EmployeeCode); err == nil {
			return nil, errEmployeeCodeExists
		} else if err != apperrors.ErrNotFound {
			return nil, apperrors.DB(err, apperrors.OpRead, "Failed to validate the employee code.")
		}
	}

	if existingEmployee.Email != employee.Email {
		if _, err := s.employeeRepo.FindByEmail(employee.Email); err == nil {
			return nil, errEmployeeEmailExists
		} else if err != apperrors.ErrNotFound {
			return nil, apperrors.DB(err, apperrors.OpRead, "Failed to validate the employee email.")
		}
	}

	// Fields whose zero value is never a valid stored value (not-null columns and
	// FKs, join_date) keep the stored value when the request omits them. Optional
	// fields (phone, residence_*, work_location_id, manager_id) are still replaced,
	// because sending them empty is how the form clears them.
	existingEmployee.EmployeeCode = employee.EmployeeCode
	if strings.TrimSpace(employee.FullName) != "" {
		existingEmployee.FullName = employee.FullName
	}
	existingEmployee.Email = employee.Email
	existingEmployee.Phone = employee.Phone
	if employee.CompanyID != uuid.Nil {
		existingEmployee.CompanyID = employee.CompanyID
	}
	if employee.DepartmentID != uuid.Nil {
		existingEmployee.DepartmentID = employee.DepartmentID
	}
	if employee.JobRoleID != uuid.Nil {
		existingEmployee.JobRoleID = employee.JobRoleID
	}
	if employee.LevelGrade != 0 {
		existingEmployee.LevelGrade = employee.LevelGrade // omitted level_grade keeps the stored value
	}
	existingEmployee.WorkLocationID = employee.WorkLocationID
	existingEmployee.ResidenceAddress = employee.ResidenceAddress
	existingEmployee.ResidenceCity = employee.ResidenceCity
	existingEmployee.ResidenceProvince = employee.ResidenceProvince
	existingEmployee.ResidencePostal = employee.ResidencePostal
	existingEmployee.ManagerID = employee.ManagerID
	existingEmployee.IsActive = employee.IsActive
	if !employee.JoinDate.IsZero() {
		existingEmployee.JoinDate = employee.JoinDate // omitted join_date keeps the stored value
	}

	// An is_active change is applied to the linked login account too. The
	// account is looked up before anything is written (an unreachable
	// auth-service changes nothing).
	statusChanged := original.IsActive != existingEmployee.IsActive
	var user *authclient.User
	if statusChanged {
		var appErr *apperrors.AppError
		if user, appErr = s.linkedUser(ctx, &original); appErr != nil {
			return nil, appErr
		}
	}

	if err := s.employeeRepo.Update(existingEmployee); err != nil {
		return nil, apperrors.DB(err, apperrors.OpUpdate, "Failed to update the employee.")
	}

	// The row is written first and put back if auth-service refuses (409
	// SEAT_LIMIT_REACHED / LAST_ADMIN or any failure): undoing a local write is
	// more reliable than undoing a remote status change after a failed update.
	if user != nil {
		if appErr := s.setUserActive(ctx, user, existingEmployee.IsActive); appErr != nil {
			if err := s.employeeRepo.Update(&original); err != nil {
				logger.Error("Login status change was refused and the employee change could not be undone",
					zap.String("employee_code", original.EmployeeCode), zap.String("reason", appErr.Code), zap.Error(err))
				return nil, apperrors.Wrap(apperrors.CodeEmployeeRollbackFailed,
					"The login account was not changed ("+appErr.Code+") but the employee change could not be undone. Check employee "+original.EmployeeCode+" and set is_active back by hand.",
					http.StatusInternalServerError, err)
			}
			logger.Warn("Employee status change rolled back: login account change refused",
				zap.String("employee_code", original.EmployeeCode), zap.String("reason", appErr.Code))
			return nil, appErr
		}
		logger.Info("Login account status follows employee",
			zap.String("employee_code", existingEmployee.EmployeeCode), zap.Bool("is_active", existingEmployee.IsActive))
	}

	return existingEmployee, nil
}
