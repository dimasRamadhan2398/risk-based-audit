package imports

import (
	"context"
	"errors"
	"strings"

	"master-service/models"
	"master-service/pkg/base"
	"master-service/pkg/importer"
	jobRoleSvc "master-service/services/job_role"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func newJobRoleSchema(db *gorm.DB, svc jobRoleSvc.JobRoleServiceInterface) *importer.Schema {
	h := &jobRoleHandler{db: db, svc: svc}
	return &importer.Schema{
		Module:     "master.job_role",
		Title:      "Job Role",
		Group:      "Master Data",
		Version:    1,
		KeyColumns: []string{"job_role_code"},
		Roles:      DefaultImportRoles,
		Notes: []string{
			"Upsert menggunakan Kode Jabatan (job_role_code) sebagai kunci alami (tidak peka huruf besar/kecil).",
			"Nama Jabatan (job_role_name) bersifat unik di database; pastikan tidak ada duplikasi antar baris atau dengan jabatan lain.",
			"Hak Akses Default bersifat opsional (jika dikosongkan pada data baru, tetap tidak dipetakan dan fallback ke AUDITEE saat pembuatan akun login); peran ADMIN tidak diizinkan melalui pemetaan jabatan.",
			"Pada pembaruan data yang sudah ada, kolom opsional yang dikosongkan akan mempertahankan nilai sebelumnya.",
		},
		Columns: []importer.Column{
			{
				Key:      "job_role_code",
				Header:   "Kode Jabatan",
				Aliases:  []string{"Code", "Job Role Code", "Role Code", "Kode", "Kode Role"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   50,
				Help:     "Kode unik jabatan (maks. 50 karakter).",
				Example:  "JR-AUD-01",
			},
			{
				Key:      "job_role_name",
				Header:   "Nama Jabatan",
				Aliases:  []string{"Name", "Job Role Name", "Role Name", "Jabatan", "Nama Role"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   100,
				Help:     "Nama unik jabatan (maks. 100 karakter).",
				Example:  "Senior Internal Auditor",
			},
			{
				Key:      "job_position_type",
				Header:   "Tipe Posisi",
				Aliases:  []string{"Position Type", "Job Position Type", "Jenis Posisi", "Posisi", "Level Jabatan"},
				Type:     importer.TypeEnum,
				Required: true,
				Enum: []string{
					string(models.PositionTypeStaff),
					string(models.PositionTypeSupervisor),
					string(models.PositionTypeManager),
					string(models.PositionTypeSeniorManager),
					string(models.PositionTypeGeneralManager),
					string(models.PositionTypeDirector),
					string(models.PositionTypeCommissioner),
					string(models.PositionTypeAuditCommittee),
					string(models.PositionTypeChiefAuditExec),
					string(models.PositionTypeExternalAuditor),
				},
				Help:    "STAFF, SUPERVISOR, MANAGER, SENIOR_MANAGER, GENERAL_MANAGER, DIRECTOR, COMMISSIONER, AUDIT_COMMITTEE, CHIEF_AUDIT_EXECUTIVE, atau EXTERNAL_AUDITOR.",
				Example: "SENIOR_MANAGER",
			},
			{
				Key:     "default_access_role",
				Header:  "Hak Akses Default",
				Aliases: []string{"Default Access Role", "Access Role", "Hak Akses", "Role Akses", "System Role"},
				Type:    importer.TypeEnum,
				Enum:    models.AllowedAccessRoles(),
				Help:    "Opsional: AUDITOR, EXECUTIVE, AUDITEE, VIEWER, atau DEPARTMENT_HEAD (ADMIN tidak diizinkan).",
				Example: "AUDITOR",
			},
			{
				Key:     "job_role_description",
				Header:  "Deskripsi",
				Aliases: []string{"Description", "Job Role Description", "Keterangan", "Uraian"},
				Type:    importer.TypeString,
				MaxLen:  2000,
				Help:    "Uraian tugas dan tanggung jawab jabatan.",
				Example: "Melaksanakan audit operasional dan kepatuhan",
			},
			{
				Key:     "is_active",
				Header:  "Aktif",
				Aliases: []string{"Is Active", "Active", "Status Aktif", "Status"},
				Type:    importer.TypeBool,
				Help:    "Ya atau Tidak (default Ya untuk data baru).",
				Example: "Ya",
			},
		},
		Handler: h,
	}
}

type jobRoleHandler struct {
	db  *gorm.DB
	svc jobRoleSvc.JobRoleServiceInterface
}

func (h *jobRoleHandler) Find(ctx context.Context, row importer.Row) (string, bool, error) {
	code := strings.TrimSpace(row.String("job_role_code"))
	var existing models.JobRole
	err := h.db.WithContext(ctx).
		Where("LOWER(job_role_code) = LOWER(?)", code).
		First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return existing.ID.String(), true, nil
}

func (h *jobRoleHandler) Validate(ctx context.Context, row importer.Row, _ bool) []importer.CellError {
	var errs []importer.CellError
	roleCode := strings.TrimSpace(row.String("job_role_code"))
	roleName := strings.TrimSpace(row.String("job_role_name"))
	if roleName == "" {
		return errs
	}

	dupInBatch := false
	for _, br := range importer.BatchRows(ctx) {
		if br.Num == row.Num {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(br.String("job_role_name")), roleName) {
			dupInBatch = true
			break
		}
	}
	if dupInBatch {
		errs = append(errs, importer.CellError{
			Column:  "job_role_name",
			Header:  "Nama Jabatan",
			Code:    "DUPLICATE_VALUE",
			Message: "Duplicate job role name within the uploaded file",
			Value:   roleName,
		})
		return errs
	}

	var cnt int64
	if err := h.db.WithContext(ctx).Table("job_roles").
		Where("deleted_at IS NULL AND LOWER(job_role_name) = LOWER(?) AND LOWER(job_role_code) <> LOWER(?)", roleName, roleCode).
		Count(&cnt).Error; err == nil && cnt > 0 {
		errs = append(errs, importer.CellError{
			Column:  "job_role_name",
			Header:  "Nama Jabatan",
			Code:    "ALREADY_EXISTS",
			Message: "Job role name is already used by another job role",
			Value:   roleName,
		})
	}
	return errs
}

func (h *jobRoleHandler) Create(ctx context.Context, row importer.Row) error {
	isActive := true
	if b, ok := row.Bool("is_active"); ok {
		isActive = b
	}
	accessRole := ""
	if row.Has("default_access_role") {
		accessRole = strings.ToUpper(strings.TrimSpace(row.String("default_access_role")))
	}
	role := &models.JobRole{
		ID:                 uuid.New(),
		JobRoleCode:        strings.TrimSpace(row.String("job_role_code")),
		JobRoleName:        strings.TrimSpace(row.String("job_role_name")),
		JobRoleDescription: strings.TrimSpace(row.String("job_role_description")),
		JobPositionType:    models.JobPositionType(strings.ToUpper(strings.TrimSpace(row.String("job_position_type")))),
		DefaultAccessRole:  accessRole,
		IsActive:           isActive,
	}

	created, err := h.svc.Create(base.NewBaseService().WithContext(ctx), role)
	if err != nil {
		return err
	}
	// GORM default:true drops false on INSERT without RETURNING in some dialects;
	// persist false explicitly when requested.
	if !isActive {
		created.IsActive = false
		_, err = h.svc.Update(base.NewBaseService().WithContext(ctx), created.ID.String(), created)
	}
	return err
}

func (h *jobRoleHandler) Update(ctx context.Context, id string, row importer.Row) (bool, error) {
	var existing models.JobRole
	if err := h.db.WithContext(ctx).First(&existing, "id = ?", id).Error; err != nil {
		return false, err
	}

	updated := existing
	code := strings.TrimSpace(row.String("job_role_code"))
	if !strings.EqualFold(existing.JobRoleCode, code) {
		updated.JobRoleCode = code
	}
	updated.JobRoleName = strings.TrimSpace(row.String("job_role_name"))
	updated.JobPositionType = models.JobPositionType(strings.ToUpper(strings.TrimSpace(row.String("job_position_type"))))

	if row.Has("default_access_role") {
		updated.DefaultAccessRole = strings.ToUpper(strings.TrimSpace(row.String("default_access_role")))
	}
	if row.Has("job_role_description") {
		updated.JobRoleDescription = strings.TrimSpace(row.String("job_role_description"))
	}
	if b, ok := row.Bool("is_active"); ok {
		updated.IsActive = b
	}

	changed := updated.JobRoleCode != existing.JobRoleCode ||
		updated.JobRoleName != existing.JobRoleName ||
		updated.JobPositionType != existing.JobPositionType ||
		updated.DefaultAccessRole != existing.DefaultAccessRole ||
		updated.JobRoleDescription != existing.JobRoleDescription ||
		updated.IsActive != existing.IsActive

	if !changed {
		return false, nil
	}
	_, err := h.svc.Update(base.NewBaseService().WithContext(ctx), id, &updated)
	return true, err
}
