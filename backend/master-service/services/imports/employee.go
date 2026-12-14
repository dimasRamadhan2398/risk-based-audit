package imports

import (
	"context"
	"errors"
	"strings"
	"time"

	"master-service/models"
	"master-service/pkg/base"
	apperrors "master-service/pkg/errors"
	"master-service/pkg/importer"
	"master-service/pkg/middleware"
	"master-service/pkg/reference"
	employeeSvc "master-service/services/employee"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type provisionedAccountExtra struct {
	Row               int      `json:"row"`
	EmployeeCode      string   `json:"employee_code"`
	FullName          string   `json:"full_name"`
	Email             string   `json:"email"`
	Status            string   `json:"status"`
	Username          string   `json:"username"`
	TemporaryPassword string   `json:"temporary_password,omitempty"`
	SeatDowngraded    bool     `json:"seat_downgraded"`
	RequestedRoles    []string `json:"requested_roles,omitempty"`
	AssignedRoles     []string `json:"assigned_roles,omitempty"`
}

func newEmployeeSchema(db *gorm.DB, svc employeeSvc.EmployeeServiceInterface) *importer.Schema {
	h := &employeeHandler{db: db, svc: svc}
	return &importer.Schema{
		Module:     "master.employee",
		Title:      "Employee",
		Group:      "Master Data",
		Version:    1,
		KeyColumns: []string{"employee_code"},
		Roles:      DefaultImportRoles,
		Notes: []string{
			"Upsert menggunakan Kode Karyawan (employee_code) sebagai kunci alami (tidak peka huruf besar/kecil).",
			"Email bersifat unik dan otomatis dinormalisasi ke huruf kecil. Jika Buat Akun Login = Ya, panjang email maksimal 50 karakter dan karyawan harus berstatus aktif.",
			"Pembuatan akun login (Buat Akun Login = Ya) hanya dapat dilakukan oleh peran ADMIN; password sementara hanya tampil sekali setelah konfirmasi impor dan tidak disimpan di riwayat.",
			"Urutkan baris Atasan Langsung sebelum bawahan bila keduanya baru diimpor pada file yang sama.",
			"Pada pembaruan data yang sudah ada, kolom opsional yang dikosongkan akan mempertahankan nilai sebelumnya.",
		},
		Columns: []importer.Column{
			{
				Key:      "employee_code",
				Header:   "Kode Karyawan",
				Aliases:  []string{"Code", "Employee Code", "NIP", "NIK", "No Karyawan", "Kode"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   50,
				Help:     "Kode unik karyawan (mis. EMP-0001).",
				Example:  "EMP-0001",
			},
			{
				Key:      "full_name",
				Header:   "Nama Lengkap",
				Aliases:  []string{"Full Name", "Name", "Employee Name", "Nama Karyawan", "Nama"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   100,
				Help:     "Nama lengkap karyawan.",
				Example:  "Budi Santoso",
			},
			{
				Key:      "email",
				Header:   "Email",
				Aliases:  []string{"Surel", "Email Karyawan", "Work Email"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   100,
				Help:     "Alamat email unik karyawan (maks. 50 karakter jika membuat akun login).",
				Example:  "budi.santoso@aifl.co.id",
			},
			{
				Key:      "company",
				Header:   "Perusahaan",
				Aliases:  []string{"Company", "Company Code", "Company Name", "Kode Perusahaan", "Nama Perusahaan"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   150,
				Help:     "Kode atau nama perusahaan tempat karyawan bekerja.",
				Example:  "HLD-001",
				Options: func(ctx context.Context) ([]string, error) {
					var codes []string
					err := db.WithContext(ctx).
						Table("companies").
						Select("company_code").
						Where("deleted_at IS NULL AND company_code IS NOT NULL AND company_code <> ''").
						Order("company_code ASC").
						Limit(5000).
						Pluck("company_code", &codes).Error
					if err != nil {
						return nil, nil
					}
					return codes, nil
				},
			},
			{
				Key:      "department",
				Header:   "Departemen",
				Aliases:  []string{"Department", "Department Code", "Department Name", "Kode Departemen", "Nama Departemen", "Dept", "Unit Kerja"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   150,
				Help:     "Kode atau nama departemen (harus milik perusahaan yang sama).",
				Example:  "DEPT-IT",
				Options: func(ctx context.Context) ([]string, error) {
					var codes []string
					err := db.WithContext(ctx).
						Table("departments").
						Select("department_code").
						Where("deleted_at IS NULL AND department_code IS NOT NULL AND department_code <> ''").
						Order("department_code ASC").
						Limit(5000).
						Pluck("department_code", &codes).Error
					if err != nil {
						return nil, nil
					}
					return codes, nil
				},
			},
			{
				Key:      "job_role",
				Header:   "Jabatan",
				Aliases:  []string{"Job Role", "Role", "Job Role Code", "Kode Jabatan", "Nama Jabatan", "Posisi"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   150,
				Help:     "Kode atau nama jabatan karyawan.",
				Example:  "JR-AUD-01",
				Options: func(ctx context.Context) ([]string, error) {
					var codes []string
					err := db.WithContext(ctx).
						Table("job_roles").
						Select("job_role_code").
						Where("deleted_at IS NULL AND is_active = ? AND job_role_code IS NOT NULL AND job_role_code <> ''", true).
						Order("job_role_code ASC").
						Limit(5000).
						Pluck("job_role_code", &codes).Error
					if err != nil {
						return nil, nil
					}
					return codes, nil
				},
			},
			{
				Key:     "phone",
				Header:  "Telepon",
				Aliases: []string{"Phone", "No Telp", "No HP", "HP", "Handphone", "Mobile"},
				Type:    importer.TypeString,
				MaxLen:  20,
				Help:    "Nomor telepon karyawan.",
				Example: "081234567890",
			},
			{
				Key:     "work_location",
				Header:  "Lokasi Kerja",
				Aliases: []string{"Work Location", "Location", "Cabang", "Branch", "Lokasi", "Kantor"},
				Type:    importer.TypeString,
				MaxLen:  150,
				Help:    "Nama atau kode lokasi kerja karyawan (opsional).",
				Example: "Surabaya Branch",
				Options: func(ctx context.Context) ([]string, error) {
					var names []string
					err := db.WithContext(ctx).
						Table("locations").
						Select("name").
						Where("deleted_at IS NULL AND name IS NOT NULL AND name <> ''").
						Order("name ASC").
						Limit(5000).
						Pluck("name", &names).Error
					if err != nil {
						return nil, nil
					}
					return names, nil
				},
			},
			{
				Key:     "manager",
				Header:  "Atasan Langsung",
				Aliases: []string{"Manager", "Direct Manager", "Supervisor", "Atasan", "Kode Atasan", "Manager Code"},
				Type:    importer.TypeString,
				MaxLen:  150,
				Help:    "Kode karyawan atau nama lengkap atasan langsung (opsional).",
				Example: "EMP-0001",
				Options: func(ctx context.Context) ([]string, error) {
					var codes []string
					err := db.WithContext(ctx).
						Table("employees").
						Select("employee_code").
						Where("deleted_at IS NULL AND employee_code IS NOT NULL AND employee_code <> ''").
						Order("employee_code ASC").
						Limit(5000).
						Pluck("employee_code", &codes).Error
					if err != nil {
						return nil, nil
					}
					return codes, nil
				},
			},
			{
				Key:     "join_date",
				Header:  "Tanggal Bergabung",
				Aliases: []string{"Join Date", "Hire Date", "Tgl Bergabung", "Tgl Masuk", "Start Date"},
				Type:    importer.TypeDate,
				Help:    "Tanggal bergabung karyawan (yyyy-mm-dd; default hari ini untuk data baru).",
				Example: "2024-01-15",
			},
			{
				Key:     "residence_address",
				Header:  "Alamat Domisili",
				Aliases: []string{"Residence Address", "Address", "Alamat"},
				Type:    importer.TypeString,
				MaxLen:  1000,
				Help:    "Alamat domisili karyawan.",
				Example: "Jl. Darmo No. 12",
			},
			{
				Key:     "residence_province",
				Header:  "Provinsi Domisili",
				Aliases: []string{"Residence Province", "Province", "Provinsi", "Propinsi"},
				Type:    importer.TypeString,
				MaxLen:  100,
				Help:    "Nama provinsi domisili resmi di Indonesia.",
				Example: "Jawa Timur",
				Options: func(ctx context.Context) ([]string, error) {
					provs := reference.MustDefault().Provinces(false)
					out := make([]string, 0, len(provs))
					for _, p := range provs {
						out = append(out, p.Name)
					}
					return out, nil
				},
			},
			{
				Key:     "residence_city",
				Header:  "Kota / Kabupaten Domisili",
				Aliases: []string{"Residence City", "City", "Kota", "Kabupaten", "Kab/Kota"},
				Type:    importer.TypeString,
				MaxLen:  100,
				Help:    "Nama resmi Kota/Kabupaten domisili di provinsi terpilih.",
				Example: "Kota Surabaya",
			},
			{
				Key:     "residence_postal_code",
				Header:  "Kode Pos Domisili",
				Aliases: []string{"Residence Postal Code", "Postal Code", "Kode Pos", "Zip"},
				Type:    importer.TypeString,
				MaxLen:  20,
				Help:    "Kode pos alamat domisili.",
				Example: "60264",
			},
			{
				Key:     "is_active",
				Header:  "Aktif",
				Aliases: []string{"Is Active", "Active", "Status Aktif", "Status"},
				Type:    importer.TypeBool,
				Help:    "Ya atau Tidak (default Ya untuk data baru).",
				Example: "Ya",
			},
			{
				Key:     "create_login_account",
				Header:  "Buat Akun Login",
				Aliases: []string{"Create Login Account", "Create Account", "Provision Account", "Akun Login", "Buat Akun"},
				Type:    importer.TypeBool,
				Help:    "Opsional: Ya atau Tidak (hanya ADMIN; default Tidak).",
				Example: "Tidak",
			},
			{
				Key:     "access_role",
				Header:  "Hak Akses Login",
				Aliases: []string{"Access Role", "Login Role", "Role Akses", "Hak Akses"},
				Type:    importer.TypeEnum,
				Enum:    models.AllowedAccessRoles(),
				Help:    "Opsional jika Buat Akun Login = Ya: AUDITOR, EXECUTIVE, AUDITEE, VIEWER, atau DEPARTMENT_HEAD (kosong = ikuti jabatan).",
				Example: "AUDITOR",
			},
		},
		Handler: h,
	}
}

type employeeHandler struct {
	db  *gorm.DB
	svc employeeSvc.EmployeeServiceInterface
}

func (h *employeeHandler) Find(ctx context.Context, row importer.Row) (string, bool, error) {
	code := strings.TrimSpace(row.String("employee_code"))
	var existing models.Employee
	err := h.db.WithContext(ctx).
		Where("LOWER(employee_code) = LOWER(?)", code).
		First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return existing.ID.String(), true, nil
}

func (h *employeeHandler) resolveCompany(ctx context.Context, raw string) (*uuid.UUID, *importer.CellError) {
	ce := (&departmentHandler{db: h.db}).resolveCompany
	return ce(ctx, raw)
}

func (h *employeeHandler) resolveDepartment(ctx context.Context, raw string, companyID *uuid.UUID) (*uuid.UUID, *uuid.UUID, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil, &importer.CellError{
			Column: "department", Header: "Departemen",
			Code: importer.CodeRequired, Message: "Department is required", Value: raw,
		}
	}
	type ref struct {
		ID        string
		CompanyID string
	}
	toPtrs := func(r ref) (*uuid.UUID, *uuid.UUID, bool) {
		id, err1 := uuid.Parse(r.ID)
		cid, err2 := uuid.Parse(r.CompanyID)
		if err1 != nil || err2 != nil {
			return nil, nil, false
		}
		return &id, &cid, true
	}

	if parsed, err := uuid.Parse(trimmed); err == nil {
		var r ref
		qerr := h.db.WithContext(ctx).Table("departments").
			Select("id, company_id").
			Where("deleted_at IS NULL AND id = ?", parsed.String()).
			Limit(1).Scan(&r).Error
		if qerr != nil {
			return nil, nil, &importer.CellError{
				Column: "department", Header: "Departemen",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify department", Value: raw,
			}
		}
		if r.ID == "" {
			return nil, nil, &importer.CellError{
				Column: "department", Header: "Departemen",
				Code: "REFERENCE_NOT_FOUND", Message: "Department not found", Value: raw,
			}
		}
		id, cid, ok := toPtrs(r)
		if !ok {
			return nil, nil, &importer.CellError{
				Column: "department", Header: "Departemen",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Invalid department record", Value: raw,
			}
		}
		return id, cid, nil
	}

	queryByField := func(field string, scoped bool) ([]ref, error) {
		var matches []ref
		q := h.db.WithContext(ctx).Table("departments").
			Select("id, company_id").
			Where("deleted_at IS NULL AND LOWER("+field+") = LOWER(?)", trimmed)
		if scoped && companyID != nil {
			q = q.Where("company_id = ?", companyID.String())
		}
		err := q.Limit(2).Find(&matches).Error
		return matches, err
	}

	if companyID != nil {
		if matches, err := queryByField("department_code", true); err != nil {
			return nil, nil, &importer.CellError{
				Column: "department", Header: "Departemen",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify department", Value: raw,
			}
		} else if len(matches) == 1 {
			if id, cid, ok := toPtrs(matches[0]); ok {
				return id, cid, nil
			}
		}
	}
	if codeMatches, err := queryByField("department_code", false); err != nil {
		return nil, nil, &importer.CellError{
			Column: "department", Header: "Departemen",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify department", Value: raw,
		}
	} else if len(codeMatches) > 1 {
		return nil, nil, &importer.CellError{
			Column: "department", Header: "Departemen",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one department has this code", Value: raw,
		}
	} else if len(codeMatches) == 1 {
		if id, cid, ok := toPtrs(codeMatches[0]); ok {
			return id, cid, nil
		}
	}

	if companyID != nil {
		if matches, err := queryByField("department_name", true); err != nil {
			return nil, nil, &importer.CellError{
				Column: "department", Header: "Departemen",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify department", Value: raw,
			}
		} else if len(matches) > 1 {
			return nil, nil, &importer.CellError{
				Column: "department", Header: "Departemen",
				Code: "AMBIGUOUS_REFERENCE", Message: "More than one department has this name; use department code instead", Value: raw,
			}
		} else if len(matches) == 1 {
			if id, cid, ok := toPtrs(matches[0]); ok {
				return id, cid, nil
			}
		}
	}
	if nameMatches, err := queryByField("department_name", false); err != nil {
		return nil, nil, &importer.CellError{
			Column: "department", Header: "Departemen",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify department", Value: raw,
		}
	} else if len(nameMatches) > 1 {
		return nil, nil, &importer.CellError{
			Column: "department", Header: "Departemen",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one department has this name; use department code instead", Value: raw,
		}
	} else if len(nameMatches) == 1 {
		if id, cid, ok := toPtrs(nameMatches[0]); ok {
			return id, cid, nil
		}
	}

	return nil, nil, &importer.CellError{
		Column: "department", Header: "Departemen",
		Code: "REFERENCE_NOT_FOUND", Message: "Department not found", Value: raw,
	}
}

func (h *employeeHandler) resolveJobRole(ctx context.Context, raw string) (*uuid.UUID, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, &importer.CellError{
			Column: "job_role", Header: "Jabatan",
			Code: importer.CodeRequired, Message: "Job role is required", Value: raw,
		}
	}
	if parsed, err := uuid.Parse(trimmed); err == nil {
		var idStr string
		qerr := h.db.WithContext(ctx).Table("job_roles").
			Select("id").
			Where("deleted_at IS NULL AND id = ?", parsed.String()).
			Limit(1).Scan(&idStr).Error
		if qerr != nil {
			return nil, &importer.CellError{
				Column: "job_role", Header: "Jabatan",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify job role", Value: raw,
			}
		}
		if idStr == "" {
			return nil, &importer.CellError{
				Column: "job_role", Header: "Jabatan",
				Code: "REFERENCE_NOT_FOUND", Message: "Job role not found", Value: raw,
			}
		}
		return &parsed, nil
	}

	var codeMatches []string
	if err := h.db.WithContext(ctx).Table("job_roles").
		Select("id").
		Where("deleted_at IS NULL AND LOWER(job_role_code) = LOWER(?)", trimmed).
		Limit(2).Pluck("id", &codeMatches).Error; err != nil {
		return nil, &importer.CellError{
			Column: "job_role", Header: "Jabatan",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify job role", Value: raw,
		}
	}
	if len(codeMatches) == 1 {
		if id, err := uuid.Parse(codeMatches[0]); err == nil {
			return &id, nil
		}
	}

	var nameMatches []string
	if err := h.db.WithContext(ctx).Table("job_roles").
		Select("id").
		Where("deleted_at IS NULL AND LOWER(job_role_name) = LOWER(?)", trimmed).
		Limit(2).Pluck("id", &nameMatches).Error; err != nil {
		return nil, &importer.CellError{
			Column: "job_role", Header: "Jabatan",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify job role", Value: raw,
		}
	}
	if len(nameMatches) > 1 {
		return nil, &importer.CellError{
			Column: "job_role", Header: "Jabatan",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one job role has this name; use job role code instead", Value: raw,
		}
	}
	if len(nameMatches) == 1 {
		if id, err := uuid.Parse(nameMatches[0]); err == nil {
			return &id, nil
		}
	}

	return nil, &importer.CellError{
		Column: "job_role", Header: "Jabatan",
		Code: "REFERENCE_NOT_FOUND", Message: "Job role not found", Value: raw,
	}
}

func (h *employeeHandler) resolveWorkLocation(ctx context.Context, raw string) (*uuid.UUID, *importer.CellError) {
	lid, ce := (&companyHandler{db: h.db}).resolveLocation(ctx, raw)
	if ce != nil {
		ce.Column = "work_location"
		ce.Header = "Lokasi Kerja"
		return nil, ce
	}
	return lid, nil
}

func (h *employeeHandler) resolveManager(ctx context.Context, raw string) (*uuid.UUID, string, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, "", nil
	}
	type ref struct {
		ID           string
		EmployeeCode string
	}
	if parsed, err := uuid.Parse(trimmed); err == nil {
		var r ref
		qerr := h.db.WithContext(ctx).Table("employees").
			Select("id, employee_code").
			Where("deleted_at IS NULL AND id = ?", parsed.String()).
			Limit(1).Scan(&r).Error
		if qerr != nil {
			return nil, "", &importer.CellError{
				Column: "manager", Header: "Atasan Langsung",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify manager", Value: raw,
			}
		}
		if r.ID == "" {
			return nil, "", &importer.CellError{
				Column: "manager", Header: "Atasan Langsung",
				Code: "REFERENCE_NOT_FOUND", Message: "Manager employee not found", Value: raw,
			}
		}
		return &parsed, r.EmployeeCode, nil
	}

	var codeMatches []ref
	if err := h.db.WithContext(ctx).Table("employees").
		Select("id, employee_code").
		Where("deleted_at IS NULL AND LOWER(employee_code) = LOWER(?)", trimmed).
		Limit(2).Find(&codeMatches).Error; err != nil {
		return nil, "", &importer.CellError{
			Column: "manager", Header: "Atasan Langsung",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify manager", Value: raw,
		}
	}
	if len(codeMatches) > 1 {
		return nil, "", &importer.CellError{
			Column: "manager", Header: "Atasan Langsung",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one employee has this code", Value: raw,
		}
	}
	if len(codeMatches) == 1 {
		if id, err := uuid.Parse(codeMatches[0].ID); err == nil {
			return &id, codeMatches[0].EmployeeCode, nil
		}
	}

	var nameMatches []ref
	if err := h.db.WithContext(ctx).Table("employees").
		Select("id, employee_code").
		Where("deleted_at IS NULL AND LOWER(full_name) = LOWER(?)", trimmed).
		Limit(2).Find(&nameMatches).Error; err != nil {
		return nil, "", &importer.CellError{
			Column: "manager", Header: "Atasan Langsung",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify manager", Value: raw,
		}
	}
	if len(nameMatches) > 1 {
		return nil, "", &importer.CellError{
			Column: "manager", Header: "Atasan Langsung",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one employee has this name; use employee code instead", Value: raw,
		}
	}
	if len(nameMatches) == 1 {
		if id, err := uuid.Parse(nameMatches[0].ID); err == nil {
			return &id, nameMatches[0].EmployeeCode, nil
		}
	}

	return nil, "", &importer.CellError{
		Column: "manager", Header: "Atasan Langsung",
		Code: "REFERENCE_NOT_FOUND", Message: "Manager employee not found", Value: raw,
	}
}

func (h *employeeHandler) hasManagerCycle(ctx context.Context, selfID, managerID uuid.UUID) (bool, error) {
	visited := map[uuid.UUID]bool{selfID: true}
	cur := managerID
	for hop := 0; hop < 30; hop++ {
		if visited[cur] {
			return true, nil
		}
		visited[cur] = true
		var row struct {
			ManagerID *string
		}
		if err := h.db.WithContext(ctx).Table("employees").
			Select("manager_id").
			Where("deleted_at IS NULL AND id = ?", cur.String()).
			Limit(1).Scan(&row).Error; err != nil {
			return false, err
		}
		if row.ManagerID == nil || strings.TrimSpace(*row.ManagerID) == "" {
			return false, nil
		}
		next, err := uuid.Parse(*row.ManagerID)
		if err != nil {
			return false, nil
		}
		cur = next
	}
	return false, nil
}

func (h *employeeHandler) checkResidenceNames(province, city *string, existing *models.Employee) []importer.CellError {
	origProv, origCity := *province, *city
	provField := reference.NameField{Key: "residence_province", Value: province}
	cityField := reference.NameField{Key: "residence_city", Value: city}
	if existing != nil {
		provField.Stored = &existing.ResidenceProvince
		cityField.Stored = &existing.ResidenceCity
	}
	fields := map[string]string{}
	ambiguous := reference.MustDefault().CheckRegion(provField, cityField, fields)
	if len(fields) == 0 {
		return nil
	}

	var errs []importer.CellError
	if _, bad := fields["residence_province"]; bad {
		errs = append(errs, importer.CellError{
			Column: "residence_province", Header: "Provinsi Domisili",
			Code: "INVALID_OPTION", Message: "Province was not found in the Indonesian reference list", Value: origProv,
		})
	}
	if code, bad := fields["residence_city"]; bad {
		if ambiguous != nil {
			errs = append(errs, importer.CellError{
				Column: "residence_city", Header: "Kota / Kabupaten Domisili",
				Code: "AMBIGUOUS_CITY", Message: ambiguous.Message(), Value: origCity,
			})
		} else if code == apperrors.FieldMismatch {
			errs = append(errs, importer.CellError{
				Column: "residence_city", Header: "Kota / Kabupaten Domisili",
				Code: "REFERENCE_MISMATCH", Message: "City does not belong to the chosen province", Value: origCity,
			})
		} else {
			errs = append(errs, importer.CellError{
				Column: "residence_city", Header: "Kota / Kabupaten Domisili",
				Code: "INVALID_OPTION", Message: "City/regency was not found in the Indonesian reference list", Value: origCity,
			})
		}
	}
	return errs
}

func hasAdminRole(roles []string) bool {
	for _, r := range roles {
		if strings.EqualFold(strings.TrimSpace(r), middleware.RoleAdmin) {
			return true
		}
	}
	return false
}

func (h *employeeHandler) Validate(ctx context.Context, row importer.Row, found bool) []importer.CellError {
	var errs []importer.CellError
	batch := importer.BatchRows(ctx)
	selfCode := strings.TrimSpace(row.String("employee_code"))
	rawEmail := strings.TrimSpace(row.String("email"))
	lowerEmail := strings.ToLower(rawEmail)

	var existing *models.Employee
	if found {
		var rec models.Employee
		if err := h.db.WithContext(ctx).
			Where("LOWER(employee_code) = LOWER(?)", selfCode).
			First(&rec).Error; err == nil {
			existing = &rec
		}
	}

	// 1. Email syntax and uniqueness.
	at := strings.Index(lowerEmail, "@")
	if at <= 0 || !strings.Contains(lowerEmail[at+1:], ".") {
		errs = append(errs, importer.CellError{
			Column: "email", Header: "Email",
			Code: "INVALID_FORMAT", Message: "Invalid email address format", Value: rawEmail,
		})
	} else {
		dupEmail := false
		for _, br := range batch {
			if br.Num == row.Num {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(br.String("email")), lowerEmail) {
				dupEmail = true
				break
			}
		}
		if dupEmail {
			errs = append(errs, importer.CellError{
				Column: "email", Header: "Email",
				Code: "DUPLICATE_VALUE", Message: "Duplicate email within the uploaded file", Value: rawEmail,
			})
		} else {
			var cnt int64
			if err := h.db.WithContext(ctx).Table("employees").
				Where("deleted_at IS NULL AND LOWER(email) = LOWER(?) AND LOWER(employee_code) <> LOWER(?)", lowerEmail, selfCode).
				Count(&cnt).Error; err == nil && cnt > 0 {
				errs = append(errs, importer.CellError{
					Column: "email", Header: "Email",
					Code: "ALREADY_EXISTS", Message: "Email is already used by another employee", Value: rawEmail,
				})
			}
		}
	}

	// 2. Company & Department (and cross-company check).
	compID, compErr := h.resolveCompany(ctx, row.String("company"))
	if compErr != nil {
		errs = append(errs, *compErr)
	}
	_, deptCompID, deptErr := h.resolveDepartment(ctx, row.String("department"), compID)
	if deptErr != nil {
		errs = append(errs, *deptErr)
	} else if compID != nil && (deptCompID == nil || *deptCompID != *compID) {
		errs = append(errs, importer.CellError{
			Column: "department", Header: "Departemen",
			Code: "REFERENCE_MISMATCH", Message: "Department does not belong to the selected company", Value: row.String("department"),
		})
	}

	// 3. Job Role.
	if _, jrErr := h.resolveJobRole(ctx, row.String("job_role")); jrErr != nil {
		errs = append(errs, *jrErr)
	}

	// 4. Work Location (optional).
	if row.Has("work_location") {
		if _, wlErr := h.resolveWorkLocation(ctx, row.String("work_location")); wlErr != nil {
			errs = append(errs, *wlErr)
		}
	}

	// 5. Manager (optional, self/cycle/intra-file ordering).
	if row.Has("manager") {
		mgrRaw := strings.TrimSpace(row.String("manager"))
		if strings.EqualFold(mgrRaw, selfCode) {
			errs = append(errs, importer.CellError{
				Column: "manager", Header: "Atasan Langsung",
				Code: "SELF_REFERENCE", Message: "An employee cannot be their own manager", Value: mgrRaw,
			})
		} else {
			mgrID, mgrCode, mgrErr := h.resolveManager(ctx, mgrRaw)
			if mgrErr == nil && mgrID != nil {
				if strings.EqualFold(mgrCode, selfCode) || (existing != nil && *mgrID == existing.ID) {
					errs = append(errs, importer.CellError{
						Column: "manager", Header: "Atasan Langsung",
						Code: "SELF_REFERENCE", Message: "An employee cannot be their own manager", Value: mgrRaw,
					})
				} else if existing != nil {
					if cyc, cerr := h.hasManagerCycle(ctx, existing.ID, *mgrID); cerr == nil && cyc {
						errs = append(errs, importer.CellError{
							Column: "manager", Header: "Atasan Langsung",
							Code: "CIRCULAR_REFERENCE", Message: "Manager selection creates a circular reporting hierarchy", Value: mgrRaw,
						})
					}
				}
			} else if mgrErr != nil && mgrErr.Code == "REFERENCE_NOT_FOUND" {
				matchedRow := 0
				for _, br := range batch {
					if br.Num == row.Num {
						continue
					}
					if strings.EqualFold(strings.TrimSpace(br.String("employee_code")), mgrRaw) ||
						strings.EqualFold(strings.TrimSpace(br.String("full_name")), mgrRaw) {
						matchedRow = br.Num
						break
					}
				}
				switch {
				case matchedRow > 0 && matchedRow < row.Num:
					// Valid: manager appears earlier in the file and commits first.
				case matchedRow > row.Num:
					errs = append(errs, importer.CellError{
						Column: "manager", Header: "Atasan Langsung",
						Code: "PARENT_ORDER", Message: "Manager appears on a later row; place manager rows before subordinates", Value: mgrRaw,
					})
				default:
					errs = append(errs, *mgrErr)
				}
			} else if mgrErr != nil {
				errs = append(errs, *mgrErr)
			}
		}
	}

	// 6. Residence province/city validation.
	provVal := strings.TrimSpace(row.String("residence_province"))
	cityVal := strings.TrimSpace(row.String("residence_city"))
	if existing != nil {
		if !row.Has("residence_province") {
			provVal = existing.ResidenceProvince
		}
		if !row.Has("residence_city") {
			cityVal = existing.ResidenceCity
		}
	}
	errs = append(errs, h.checkResidenceNames(&provVal, &cityVal, existing)...)

	// 7. Optional login account preflight.
	if createLogin, ok := row.Bool("create_login_account"); ok && createLogin {
		if roles := importer.ActorRoles(ctx); len(roles) > 0 && !hasAdminRole(roles) {
			errs = append(errs, importer.CellError{
				Column: "create_login_account", Header: "Buat Akun Login",
				Code: "ADMIN_REQUIRED", Message: "Only ADMIN users may provision login accounts during import", Value: row.String("create_login_account"),
			})
		}
		effectiveActive := true
		if existing != nil {
			effectiveActive = existing.IsActive
		}
		if b, bok := row.Bool("is_active"); bok {
			effectiveActive = b
		}
		if !effectiveActive {
			errs = append(errs, importer.CellError{
				Column: "create_login_account", Header: "Buat Akun Login",
				Code: "INACTIVE_LOGIN_ACCOUNT", Message: "Cannot provision a login account for an inactive employee", Value: row.String("create_login_account"),
			})
		}
		if len(lowerEmail) > 50 {
			errs = append(errs, importer.CellError{
				Column: "email", Header: "Email",
				Code: "LOGIN_EMAIL_TOO_LONG", Message: "Email exceeds 50 characters required for login account provisioning", Value: rawEmail,
			})
		}
		if avail, ok := h.svc.(interface{ AccountsConfigured() bool }); ok && !avail.AccountsConfigured() {
			errs = append(errs, importer.CellError{
				Column: "create_login_account", Header: "Buat Akun Login",
				Code: "LOGIN_ACCOUNT_NOT_CONFIGURED", Message: "Login account service (auth-service) is not configured on this server", Value: row.String("create_login_account"),
			})
		}
	}

	return errs
}

func (h *employeeHandler) Create(ctx context.Context, row importer.Row) error {
	compID, compErr := h.resolveCompany(ctx, row.String("company"))
	if compErr != nil {
		return errors.New(compErr.Message)
	}
	deptID, _, deptErr := h.resolveDepartment(ctx, row.String("department"), compID)
	if deptErr != nil {
		return errors.New(deptErr.Message)
	}
	jrID, jrErr := h.resolveJobRole(ctx, row.String("job_role"))
	if jrErr != nil {
		return errors.New(jrErr.Message)
	}

	isActive := true
	if b, ok := row.Bool("is_active"); ok {
		isActive = b
	}
	createLogin := false
	if b, ok := row.Bool("create_login_account"); ok {
		createLogin = b
	}

	now := time.Now().UTC()
	joinDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if t, ok := row.Values["join_date"].(time.Time); ok {
		joinDate = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	}

	emp := &models.Employee{
		ID:                uuid.New(),
		EmployeeCode:      strings.TrimSpace(row.String("employee_code")),
		FullName:          strings.TrimSpace(row.String("full_name")),
		Email:             strings.ToLower(strings.TrimSpace(row.String("email"))),
		Phone:             strings.TrimSpace(row.String("phone")),
		CompanyID:         *compID,
		DepartmentID:      *deptID,
		JobRoleID:         *jrID,
		ResidenceAddress:  strings.TrimSpace(row.String("residence_address")),
		ResidenceProvince: strings.TrimSpace(row.String("residence_province")),
		ResidenceCity:     strings.TrimSpace(row.String("residence_city")),
		ResidencePostal:   strings.TrimSpace(row.String("residence_postal_code")),
		IsActive:          isActive,
		JoinDate:          joinDate,
		SkipLoginAccount:  !createLogin,
	}
	if createLogin && row.Has("access_role") {
		emp.AccessRole = strings.ToUpper(strings.TrimSpace(row.String("access_role")))
	}
	if row.Has("work_location") {
		wlID, wlErr := h.resolveWorkLocation(ctx, row.String("work_location"))
		if wlErr != nil {
			return errors.New(wlErr.Message)
		}
		emp.WorkLocationID = wlID
	}
	if row.Has("manager") {
		mgrID, _, mgrErr := h.resolveManager(ctx, row.String("manager"))
		if mgrErr != nil {
			return errors.New(mgrErr.Message)
		}
		emp.ManagerID = mgrID
	}

	created, err := h.svc.Create(base.NewBaseService().WithContext(ctx), emp)
	if err != nil {
		return err
	}
	// Persist is_active=false directly on brand-new inactive rows without calling
	// auth-service unnecessarily (GORM default:true otherwise forces true).
	if !isActive {
		if uerr := h.db.WithContext(ctx).Model(&models.Employee{}).
			Where("id = ?", created.ID).Update("is_active", false).Error; uerr != nil {
			return uerr
		}
	}
	if createLogin && created.Account != nil {
		importer.AddCommitExtra(ctx, "provisioned_accounts", provisionedAccountExtra{
			Row:               row.Num,
			EmployeeCode:      created.EmployeeCode,
			FullName:          created.FullName,
			Email:             created.Email,
			Status:            created.Account.Status,
			Username:          created.Account.Username,
			TemporaryPassword: created.Account.TemporaryPassword,
			SeatDowngraded:    created.Account.SeatDowngraded,
			RequestedRoles:    created.Account.RequestedRoles,
			AssignedRoles:     created.Account.AssignedRoles,
		})
	}
	return nil
}

func (h *employeeHandler) Update(ctx context.Context, id string, row importer.Row) (bool, error) {
	var existing models.Employee
	if err := h.db.WithContext(ctx).First(&existing, "id = ?", id).Error; err != nil {
		return false, err
	}

	updated := existing
	updated.Company = models.Company{}
	updated.Department = models.Department{}
	updated.JobRole = models.JobRole{}
	updated.WorkLocation = nil
	updated.Manager = nil

	code := strings.TrimSpace(row.String("employee_code"))
	if !strings.EqualFold(existing.EmployeeCode, code) {
		updated.EmployeeCode = code
	}
	updated.FullName = strings.TrimSpace(row.String("full_name"))
	updated.Email = strings.ToLower(strings.TrimSpace(row.String("email")))

	compID, compErr := h.resolveCompany(ctx, row.String("company"))
	if compErr != nil {
		return false, errors.New(compErr.Message)
	}
	updated.CompanyID = *compID

	deptID, _, deptErr := h.resolveDepartment(ctx, row.String("department"), compID)
	if deptErr != nil {
		return false, errors.New(deptErr.Message)
	}
	updated.DepartmentID = *deptID

	jrID, jrErr := h.resolveJobRole(ctx, row.String("job_role"))
	if jrErr != nil {
		return false, errors.New(jrErr.Message)
	}
	updated.JobRoleID = *jrID

	if row.Has("phone") {
		updated.Phone = strings.TrimSpace(row.String("phone"))
	}
	if row.Has("work_location") {
		wlID, wlErr := h.resolveWorkLocation(ctx, row.String("work_location"))
		if wlErr != nil {
			return false, errors.New(wlErr.Message)
		}
		updated.WorkLocationID = wlID
	}
	if row.Has("manager") {
		mgrID, _, mgrErr := h.resolveManager(ctx, row.String("manager"))
		if mgrErr != nil {
			return false, errors.New(mgrErr.Message)
		}
		updated.ManagerID = mgrID
	}
	if t, ok := row.Values["join_date"].(time.Time); ok {
		updated.JoinDate = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	}
	if row.Has("residence_address") {
		updated.ResidenceAddress = strings.TrimSpace(row.String("residence_address"))
	}
	if row.Has("residence_province") {
		updated.ResidenceProvince = strings.TrimSpace(row.String("residence_province"))
	}
	if row.Has("residence_city") {
		updated.ResidenceCity = strings.TrimSpace(row.String("residence_city"))
	}
	if row.Has("residence_postal_code") {
		updated.ResidencePostal = strings.TrimSpace(row.String("residence_postal_code"))
	}
	if b, ok := row.Bool("is_active"); ok {
		updated.IsActive = b
	}

	// Canonicalize residence province/city before comparing so "Surabaya" matches "Kota Surabaya".
	if errs := h.checkResidenceNames(&updated.ResidenceProvince, &updated.ResidenceCity, &existing); len(errs) > 0 {
		return false, errors.New(errs[0].Message)
	}

	fieldsChanged := updated.EmployeeCode != existing.EmployeeCode ||
		updated.FullName != existing.FullName ||
		updated.Email != existing.Email ||
		updated.Phone != existing.Phone ||
		updated.CompanyID != existing.CompanyID ||
		updated.DepartmentID != existing.DepartmentID ||
		updated.JobRoleID != existing.JobRoleID ||
		!uuidPtrEqual(existing.WorkLocationID, updated.WorkLocationID) ||
		!uuidPtrEqual(existing.ManagerID, updated.ManagerID) ||
		!datePtrEqual(&existing.JoinDate, &updated.JoinDate) ||
		updated.ResidenceAddress != existing.ResidenceAddress ||
		updated.ResidenceProvince != existing.ResidenceProvince ||
		updated.ResidenceCity != existing.ResidenceCity ||
		updated.ResidencePostal != existing.ResidencePostal ||
		updated.IsActive != existing.IsActive

	if fieldsChanged {
		if _, err := h.svc.Update(base.NewBaseService().WithContext(ctx), id, &updated); err != nil {
			return false, err
		}
	}

	if createLogin, ok := row.Bool("create_login_account"); ok && createLogin {
		accessRole := ""
		if row.Has("access_role") {
			accessRole = strings.ToUpper(strings.TrimSpace(row.String("access_role")))
		}
		acc, err := h.svc.ProvisionLoginAccount(base.NewBaseService().WithContext(ctx), id, accessRole)
		if err != nil {
			return fieldsChanged, err
		}
		if acc != nil {
			importer.AddCommitExtra(ctx, "provisioned_accounts", provisionedAccountExtra{
				Row:               row.Num,
				EmployeeCode:      updated.EmployeeCode,
				FullName:          updated.FullName,
				Email:             updated.Email,
				Status:            acc.Status,
				Username:          acc.Username,
				TemporaryPassword: acc.TemporaryPassword,
				SeatDowngraded:    acc.SeatDowngraded,
				RequestedRoles:    acc.RequestedRoles,
				AssignedRoles:     acc.AssignedRoles,
			})
			if acc.Status == "created" || acc.Status == "linked" {
				fieldsChanged = true
			}
		}
	}

	return fieldsChanged, nil
}
