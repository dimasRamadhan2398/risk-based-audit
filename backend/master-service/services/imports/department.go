package imports

import (
	"context"
	"errors"
	"strings"

	"master-service/models"
	"master-service/pkg/base"
	"master-service/pkg/importer"
	"master-service/pkg/orgmode"
	departmentSvc "master-service/services/department"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func newDepartmentSchema(db *gorm.DB, svc departmentSvc.DepartmentServiceInterface, mode orgmode.Mode) *importer.Schema {
	flexible := mode.IsFlexible()
	h := &departmentHandler{db: db, svc: svc, flexible: flexible}

	levelExample := "1"
	if flexible {
		levelExample = "10"
	}

	cols := []importer.Column{
		{
			Key:      "department_code",
			Header:   "Kode Departemen",
			Aliases:  []string{"Code", "Department Code", "Dept Code", "Kode", "Kode Unit"},
			Type:     importer.TypeString,
			Required: true,
			MaxLen:   50,
			Help:     "Kode unik departemen/unit organisasi (maks. 50 karakter).",
			Example:  "DEPT-IT",
		},
		{
			Key:      "department_name",
			Header:   "Nama Departemen",
			Aliases:  []string{"Name", "Department Name", "Dept Name", "Nama", "Nama Unit"},
			Type:     importer.TypeString,
			Required: true,
			MaxLen:   100,
			Help:     "Nama departemen atau unit organisasi (maks. 100 karakter).",
			Example:  "Information Technology",
		},
		{
			Key:      "company",
			Header:   "Perusahaan",
			Aliases:  []string{"Company", "Company Code", "Company Name", "Kode Perusahaan", "Nama Perusahaan"},
			Type:     importer.TypeString,
			Required: true,
			MaxLen:   150,
			Help:     "Kode atau nama perusahaan pemilik departemen.",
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
			Key:      "level",
			Header:   "Level",
			Aliases:  []string{"Tingkat", "Org Level", "Level Organisasi"},
			Type:     importer.TypeInt,
			Required: true,
			Min:      intPtr(1),
			Max:      intPtr(999),
			Help:     "Angka level hierarki (pada mode fleksibel harus sesuai angka level aktif di pengaturan Organisasi).",
			Example:  levelExample,
		},
	}

	if flexible {
		cols = append(cols, importer.Column{
			Key:     "parent_department",
			Header:  "Induk Departemen",
			Aliases: []string{"Parent Department", "Parent", "Parent Code", "Kode Induk", "Unit Induk"},
			Type:    importer.TypeString,
			MaxLen:  150,
			Help:    "Kode atau nama unit induk di perusahaan yang sama (baris induk harus ditempatkan sebelum sub-unitnya).",
			Example: "DIR-001",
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
		})
	}

	cols = append(cols,
		importer.Column{
			Key:     "business_unit",
			Header:  "Unit Bisnis",
			Aliases: []string{"Business Unit", "BU", "Business Unit Code", "Kode Unit Bisnis"},
			Type:    importer.TypeString,
			MaxLen:  150,
			Help:    "Kode atau nama unit bisnis (opsional, harus milik perusahaan yang sama).",
			Example: "BU-001",
			Options: func(ctx context.Context) ([]string, error) {
				var codes []string
				err := db.WithContext(ctx).
					Table("business_units").
					Select("business_unit_code").
					Where("deleted_at IS NULL AND business_unit_code IS NOT NULL AND business_unit_code <> ''").
					Order("business_unit_code ASC").
					Limit(5000).
					Pluck("business_unit_code", &codes).Error
				if err != nil {
					return nil, nil
				}
				return codes, nil
			},
		},
		importer.Column{
			Key:     "pic",
			Header:  "PIC",
			Aliases: []string{"PIC Employee", "Head", "Department Head", "Kepala Departemen", "Kode PIC", "Employee Code"},
			Type:    importer.TypeString,
			MaxLen:  150,
			Help:    "Kode atau nama karyawan penanggung jawab / PIC (opsional, harus milik perusahaan yang sama).",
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
		importer.Column{
			Key:     "department_description",
			Header:  "Deskripsi",
			Aliases: []string{"Description", "Department Description", "Keterangan", "Uraian"},
			Type:    importer.TypeString,
			MaxLen:  2000,
			Help:    "Deskripsi tugas atau fungsi departemen.",
			Example: "Bertanggung jawab atas infrastruktur dan aplikasi TI",
		},
		importer.Column{
			Key:     "is_active",
			Header:  "Aktif",
			Aliases: []string{"Is Active", "Active", "Status Aktif", "Status"},
			Type:    importer.TypeBool,
			Help:    "Ya atau Tidak (default Ya untuk data baru).",
			Example: "Ya",
		},
	)

	notes := []string{
		"Upsert menggunakan Kode Departemen (department_code) sebagai kunci alami (tidak peka huruf besar/kecil).",
		"Perusahaan wajib diisi (kode atau nama perusahaan). Unit Bisnis dan PIC bersifat opsional dan harus berada di perusahaan yang sama.",
		"Pada pembaruan data yang sudah ada, kolom opsional yang dikosongkan akan mempertahankan nilai sebelumnya.",
	}
	if flexible {
		notes = append(notes,
			"Mode struktur organisasi fleksibel aktif: isi Level sesuai angka level organisasi aktif (mis. 10, 20, 30) dan tempatkan baris Induk Departemen sebelum sub-unit di bawahnya (kedalaman maks. 6 level).",
		)
	}

	return &importer.Schema{
		Module:     "master.department",
		Title:      "Department",
		Group:      "Master Data",
		Version:    1,
		KeyColumns: []string{"department_code"},
		Roles:      DefaultImportRoles,
		Notes:      notes,
		Columns:    cols,
		Handler:    h,
	}
}

type departmentHandler struct {
	db       *gorm.DB
	svc      departmentSvc.DepartmentServiceInterface
	flexible bool
}

type deptParentInfo struct {
	ID        uuid.UUID
	CompanyID uuid.UUID
	Level     int
	Code      string
}

func (h *departmentHandler) Find(ctx context.Context, row importer.Row) (string, bool, error) {
	code := strings.TrimSpace(row.String("department_code"))
	var existing models.Department
	err := h.db.WithContext(ctx).
		Where("LOWER(department_code) = LOWER(?)", code).
		First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return existing.ID.String(), true, nil
}

func (h *departmentHandler) resolveCompany(ctx context.Context, raw string) (*uuid.UUID, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, &importer.CellError{
			Column: "company", Header: "Perusahaan",
			Code: importer.CodeRequired, Message: "Company is required", Value: raw,
		}
	}
	if parsed, err := uuid.Parse(trimmed); err == nil {
		var idStr string
		qerr := h.db.WithContext(ctx).Table("companies").
			Select("id").
			Where("deleted_at IS NULL AND id = ?", parsed.String()).
			Limit(1).Scan(&idStr).Error
		if qerr != nil {
			return nil, &importer.CellError{
				Column: "company", Header: "Perusahaan",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify company reference", Value: raw,
			}
		}
		if idStr == "" {
			return nil, &importer.CellError{
				Column: "company", Header: "Perusahaan",
				Code: "REFERENCE_NOT_FOUND", Message: "Company not found", Value: raw,
			}
		}
		return &parsed, nil
	}

	var codeMatches []string
	if err := h.db.WithContext(ctx).Table("companies").
		Select("id").
		Where("deleted_at IS NULL AND LOWER(company_code) = LOWER(?)", trimmed).
		Limit(2).Pluck("id", &codeMatches).Error; err != nil {
		return nil, &importer.CellError{
			Column: "company", Header: "Perusahaan",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify company reference", Value: raw,
		}
	}
	if len(codeMatches) == 1 {
		if id, err := uuid.Parse(codeMatches[0]); err == nil {
			return &id, nil
		}
	}

	var nameMatches []string
	if err := h.db.WithContext(ctx).Table("companies").
		Select("id").
		Where("deleted_at IS NULL AND LOWER(company_name) = LOWER(?)", trimmed).
		Limit(2).Pluck("id", &nameMatches).Error; err != nil {
		return nil, &importer.CellError{
			Column: "company", Header: "Perusahaan",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify company reference", Value: raw,
		}
	}
	if len(nameMatches) > 1 {
		return nil, &importer.CellError{
			Column: "company", Header: "Perusahaan",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one company has this name; use company code instead", Value: raw,
		}
	}
	if len(nameMatches) == 1 {
		if id, err := uuid.Parse(nameMatches[0]); err == nil {
			return &id, nil
		}
	}

	return nil, &importer.CellError{
		Column: "company", Header: "Perusahaan",
		Code: "REFERENCE_NOT_FOUND", Message: "Company not found", Value: raw,
	}
}

func (h *departmentHandler) resolveBusinessUnit(ctx context.Context, raw string) (*uuid.UUID, *uuid.UUID, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil, nil
	}
	type ref struct {
		ID        string
		CompanyID string
	}
	toPtrs := func(r ref) (*uuid.UUID, *uuid.UUID, bool) {
		id, err := uuid.Parse(r.ID)
		if err != nil {
			return nil, nil, false
		}
		cid, err := uuid.Parse(r.CompanyID)
		if err != nil {
			return &id, nil, true
		}
		return &id, &cid, true
	}

	if parsed, err := uuid.Parse(trimmed); err == nil {
		var r ref
		qerr := h.db.WithContext(ctx).Table("business_units").
			Select("id, company_id").
			Where("deleted_at IS NULL AND id = ?", parsed.String()).
			Limit(1).Scan(&r).Error
		if qerr != nil {
			return nil, nil, &importer.CellError{
				Column: "business_unit", Header: "Unit Bisnis",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify business unit reference", Value: raw,
			}
		}
		if r.ID == "" {
			return nil, nil, &importer.CellError{
				Column: "business_unit", Header: "Unit Bisnis",
				Code: "REFERENCE_NOT_FOUND", Message: "Business unit not found", Value: raw,
			}
		}
		id, cid, ok := toPtrs(r)
		if !ok {
			return nil, nil, &importer.CellError{
				Column: "business_unit", Header: "Unit Bisnis",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Invalid business unit ID", Value: raw,
			}
		}
		return id, cid, nil
	}

	var codeMatches []ref
	if err := h.db.WithContext(ctx).Table("business_units").
		Select("id, company_id").
		Where("deleted_at IS NULL AND LOWER(business_unit_code) = LOWER(?)", trimmed).
		Limit(2).Find(&codeMatches).Error; err != nil {
		return nil, nil, &importer.CellError{
			Column: "business_unit", Header: "Unit Bisnis",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify business unit reference", Value: raw,
		}
	}
	if len(codeMatches) > 1 {
		return nil, nil, &importer.CellError{
			Column: "business_unit", Header: "Unit Bisnis",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one business unit has this code", Value: raw,
		}
	}
	if len(codeMatches) == 1 {
		if id, cid, ok := toPtrs(codeMatches[0]); ok {
			return id, cid, nil
		}
	}

	var nameMatches []ref
	if err := h.db.WithContext(ctx).Table("business_units").
		Select("id, company_id").
		Where("deleted_at IS NULL AND LOWER(business_unit_name) = LOWER(?)", trimmed).
		Limit(2).Find(&nameMatches).Error; err != nil {
		return nil, nil, &importer.CellError{
			Column: "business_unit", Header: "Unit Bisnis",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify business unit reference", Value: raw,
		}
	}
	if len(nameMatches) > 1 {
		return nil, nil, &importer.CellError{
			Column: "business_unit", Header: "Unit Bisnis",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one business unit has this name; use business unit code instead", Value: raw,
		}
	}
	if len(nameMatches) == 1 {
		if id, cid, ok := toPtrs(nameMatches[0]); ok {
			return id, cid, nil
		}
	}

	return nil, nil, &importer.CellError{
		Column: "business_unit", Header: "Unit Bisnis",
		Code: "REFERENCE_NOT_FOUND", Message: "Business unit not found", Value: raw,
	}
}

func (h *departmentHandler) resolveEmployee(ctx context.Context, raw string) (*uuid.UUID, *uuid.UUID, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil, nil
	}
	type ref struct {
		ID        string
		CompanyID *string
	}
	toPtrs := func(r ref) (*uuid.UUID, *uuid.UUID, bool) {
		id, err := uuid.Parse(r.ID)
		if err != nil {
			return nil, nil, false
		}
		var cid *uuid.UUID
		if r.CompanyID != nil && strings.TrimSpace(*r.CompanyID) != "" {
			if parsed, err := uuid.Parse(*r.CompanyID); err == nil {
				cid = &parsed
			}
		}
		return &id, cid, true
	}

	if parsed, err := uuid.Parse(trimmed); err == nil {
		var r ref
		qerr := h.db.WithContext(ctx).Table("employees").
			Select("id, company_id").
			Where("deleted_at IS NULL AND id = ?", parsed.String()).
			Limit(1).Scan(&r).Error
		if qerr != nil {
			return nil, nil, &importer.CellError{
				Column: "pic", Header: "PIC",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify PIC employee reference", Value: raw,
			}
		}
		if r.ID == "" {
			return nil, nil, &importer.CellError{
				Column: "pic", Header: "PIC",
				Code: "REFERENCE_NOT_FOUND", Message: "PIC employee not found", Value: raw,
			}
		}
		id, cid, ok := toPtrs(r)
		if !ok {
			return nil, nil, &importer.CellError{
				Column: "pic", Header: "PIC",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Invalid PIC employee ID", Value: raw,
			}
		}
		return id, cid, nil
	}

	var codeMatches []ref
	if err := h.db.WithContext(ctx).Table("employees").
		Select("id, company_id").
		Where("deleted_at IS NULL AND LOWER(employee_code) = LOWER(?)", trimmed).
		Limit(2).Find(&codeMatches).Error; err != nil {
		return nil, nil, &importer.CellError{
			Column: "pic", Header: "PIC",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify PIC employee reference", Value: raw,
		}
	}
	if len(codeMatches) > 1 {
		return nil, nil, &importer.CellError{
			Column: "pic", Header: "PIC",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one employee has this code", Value: raw,
		}
	}
	if len(codeMatches) == 1 {
		if id, cid, ok := toPtrs(codeMatches[0]); ok {
			return id, cid, nil
		}
	}

	var nameMatches []ref
	if err := h.db.WithContext(ctx).Table("employees").
		Select("id, company_id").
		Where("deleted_at IS NULL AND LOWER(full_name) = LOWER(?)", trimmed).
		Limit(2).Find(&nameMatches).Error; err != nil {
		return nil, nil, &importer.CellError{
			Column: "pic", Header: "PIC",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify PIC employee reference", Value: raw,
		}
	}
	if len(nameMatches) > 1 {
		return nil, nil, &importer.CellError{
			Column: "pic", Header: "PIC",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one employee has this name; use employee code instead", Value: raw,
		}
	}
	if len(nameMatches) == 1 {
		if id, cid, ok := toPtrs(nameMatches[0]); ok {
			return id, cid, nil
		}
	}

	return nil, nil, &importer.CellError{
		Column: "pic", Header: "PIC",
		Code: "REFERENCE_NOT_FOUND", Message: "PIC employee not found", Value: raw,
	}
}

func (h *departmentHandler) resolveParentDepartment(ctx context.Context, raw string, companyID *uuid.UUID) (*deptParentInfo, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	type ref struct {
		ID             string
		CompanyID      string
		Level          int
		DepartmentCode string
	}
	toInfo := func(r ref) (*deptParentInfo, bool) {
		id, err1 := uuid.Parse(r.ID)
		cid, err2 := uuid.Parse(r.CompanyID)
		if err1 != nil || err2 != nil {
			return nil, false
		}
		return &deptParentInfo{ID: id, CompanyID: cid, Level: r.Level, Code: r.DepartmentCode}, true
	}

	if parsed, err := uuid.Parse(trimmed); err == nil {
		var r ref
		qerr := h.db.WithContext(ctx).Table("departments").
			Select("id, company_id, level, department_code").
			Where("deleted_at IS NULL AND id = ?", parsed.String()).
			Limit(1).Scan(&r).Error
		if qerr != nil {
			return nil, &importer.CellError{
				Column: "parent_department", Header: "Induk Departemen",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify parent department", Value: raw,
			}
		}
		if r.ID == "" {
			return nil, &importer.CellError{
				Column: "parent_department", Header: "Induk Departemen",
				Code: "REFERENCE_NOT_FOUND", Message: "Parent department not found", Value: raw,
			}
		}
		info, ok := toInfo(r)
		if !ok {
			return nil, &importer.CellError{
				Column: "parent_department", Header: "Induk Departemen",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Invalid parent department record", Value: raw,
			}
		}
		return info, nil
	}

	queryByField := func(field string, scoped bool) ([]ref, error) {
		var matches []ref
		q := h.db.WithContext(ctx).Table("departments").
			Select("id, company_id, level, department_code").
			Where("deleted_at IS NULL AND LOWER("+field+") = LOWER(?)", trimmed)
		if scoped && companyID != nil {
			q = q.Where("company_id = ?", companyID.String())
		}
		err := q.Limit(2).Find(&matches).Error
		return matches, err
	}

	// Prefer code matches (scoped to company first if multiple exist).
	if companyID != nil {
		matches, err := queryByField("department_code", true)
		if err != nil {
			return nil, &importer.CellError{
				Column: "parent_department", Header: "Induk Departemen",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify parent department", Value: raw,
			}
		}
		if len(matches) == 1 {
			if info, ok := toInfo(matches[0]); ok {
				return info, nil
			}
		}
	}
	codeMatches, err := queryByField("department_code", false)
	if err != nil {
		return nil, &importer.CellError{
			Column: "parent_department", Header: "Induk Departemen",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify parent department", Value: raw,
		}
	}
	if len(codeMatches) > 1 {
		return nil, &importer.CellError{
			Column: "parent_department", Header: "Induk Departemen",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one department has this code", Value: raw,
		}
	}
	if len(codeMatches) == 1 {
		if info, ok := toInfo(codeMatches[0]); ok {
			return info, nil
		}
	}

	// Name lookup (prefer within company first so duplicate names across companies/trees resolve unambiguously).
	if companyID != nil {
		matches, err := queryByField("department_name", true)
		if err != nil {
			return nil, &importer.CellError{
				Column: "parent_department", Header: "Induk Departemen",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify parent department", Value: raw,
			}
		}
		if len(matches) > 1 {
			return nil, &importer.CellError{
				Column: "parent_department", Header: "Induk Departemen",
				Code: "AMBIGUOUS_REFERENCE", Message: "More than one department has this name; use department code instead", Value: raw,
			}
		}
		if len(matches) == 1 {
			if info, ok := toInfo(matches[0]); ok {
				return info, nil
			}
		}
	}
	nameMatches, err := queryByField("department_name", false)
	if err != nil {
		return nil, &importer.CellError{
			Column: "parent_department", Header: "Induk Departemen",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify parent department", Value: raw,
		}
	}
	if len(nameMatches) > 1 {
		return nil, &importer.CellError{
			Column: "parent_department", Header: "Induk Departemen",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one department has this name; use department code instead", Value: raw,
		}
	}
	if len(nameMatches) == 1 {
		if info, ok := toInfo(nameMatches[0]); ok {
			return info, nil
		}
	}

	return nil, &importer.CellError{
		Column: "parent_department", Header: "Induk Departemen",
		Code: "REFERENCE_NOT_FOUND", Message: "Parent department not found", Value: raw,
	}
}

func (h *departmentHandler) hasDeptCycle(ctx context.Context, selfID, parentID uuid.UUID) (bool, error) {
	visited := map[uuid.UUID]bool{selfID: true}
	cur := parentID
	for hop := 0; hop < 30; hop++ {
		if visited[cur] {
			return true, nil
		}
		visited[cur] = true
		var row struct {
			ParentDepartmentID *string
		}
		if err := h.db.WithContext(ctx).Table("departments").
			Select("parent_department_id").
			Where("deleted_at IS NULL AND id = ?", cur.String()).
			Limit(1).Scan(&row).Error; err != nil {
			return false, err
		}
		if row.ParentDepartmentID == nil || strings.TrimSpace(*row.ParentDepartmentID) == "" {
			return false, nil
		}
		next, err := uuid.Parse(*row.ParentDepartmentID)
		if err != nil {
			return false, nil
		}
		cur = next
	}
	return false, nil
}

func (h *departmentHandler) dbDepth(ctx context.Context, id uuid.UUID) int {
	visited := map[uuid.UUID]bool{}
	depth := 0
	cur := id
	for hop := 0; hop < 30; hop++ {
		if visited[cur] {
			break
		}
		visited[cur] = true
		var row struct {
			ID                 string
			ParentDepartmentID *string
		}
		if err := h.db.WithContext(ctx).Table("departments").
			Select("id, parent_department_id").
			Where("deleted_at IS NULL AND id = ?", cur.String()).
			Limit(1).Scan(&row).Error; err != nil || row.ID == "" {
			break
		}
		depth++
		if row.ParentDepartmentID == nil || strings.TrimSpace(*row.ParentDepartmentID) == "" {
			break
		}
		next, err := uuid.Parse(*row.ParentDepartmentID)
		if err != nil {
			break
		}
		cur = next
	}
	return depth
}

func (h *departmentHandler) dbSubtreeHeight(ctx context.Context, rootID uuid.UUID) int {
	visited := map[uuid.UUID]bool{rootID: true}
	frontier := []string{rootID.String()}
	height := 1
	for hop := 0; hop < 30 && len(frontier) > 0; hop++ {
		var childIDs []string
		if err := h.db.WithContext(ctx).Table("departments").
			Select("id").
			Where("deleted_at IS NULL AND parent_department_id IN ?", frontier).
			Pluck("id", &childIDs).Error; err != nil || len(childIDs) == 0 {
			break
		}
		var next []string
		for _, cidStr := range childIDs {
			cid, err := uuid.Parse(cidStr)
			if err != nil || visited[cid] {
				continue
			}
			visited[cid] = true
			next = append(next, cid.String())
		}
		if len(next) == 0 {
			break
		}
		height++
		frontier = next
	}
	return height
}

func (h *departmentHandler) findBatchParentRow(row importer.Row, parentRaw string, companyID *uuid.UUID, batch []importer.Row) (importer.Row, int) {
	// Prefer department_code match first across all other rows.
	for _, br := range batch {
		if br.Num == row.Num {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(br.String("department_code")), parentRaw) {
			return br, br.Num
		}
	}
	// Then match department_name within the same resolved company.
	if companyID != nil {
		for _, br := range batch {
			if br.Num == row.Num {
				continue
			}
			if !strings.EqualFold(strings.TrimSpace(br.String("department_name")), parentRaw) {
				continue
			}
			brCID, ce := h.resolveCompany(context.Background(), br.String("company"))
			if ce == nil && brCID != nil && *brCID == *companyID {
				return br, br.Num
			}
		}
	}
	return importer.Row{}, 0
}

func (h *departmentHandler) combinedBatchDepth(ctx context.Context, start importer.Row, batch []importer.Row) int {
	depth := 1
	visited := map[int]bool{start.Num: true}
	cur := start
	for hop := 0; hop < 30; hop++ {
		if !cur.Has("parent_department") {
			break
		}
		pRaw := strings.TrimSpace(cur.String("parent_department"))
		if pRaw == "" {
			break
		}
		curCID, _ := h.resolveCompany(ctx, cur.String("company"))
		if p, pce := h.resolveParentDepartment(ctx, pRaw, curCID); pce == nil && p != nil {
			depth += h.dbDepth(ctx, p.ID)
			break
		}
		prev, matchedRow := h.findBatchParentRow(cur, pRaw, curCID, batch)
		if matchedRow <= 0 || matchedRow >= cur.Num || visited[matchedRow] {
			break
		}
		visited[matchedRow] = true
		depth++
		cur = prev
	}
	return depth
}

func (h *departmentHandler) effectiveParentKey(ctx context.Context, row importer.Row, existing *models.Department, companyID *uuid.UUID, batch []importer.Row) string {
	if !row.Has("parent_department") {
		if existing != nil && existing.ParentDepartmentID != nil {
			return "db:" + existing.ParentDepartmentID.String()
		}
		return "root"
	}
	pRaw := strings.TrimSpace(row.String("parent_department"))
	if pRaw == "" {
		return "root"
	}
	if p, ce := h.resolveParentDepartment(ctx, pRaw, companyID); ce == nil && p != nil {
		return "db:" + p.ID.String()
	}
	if prev, matchedRow := h.findBatchParentRow(row, pRaw, companyID, batch); matchedRow > 0 {
		return "batch:" + strings.ToLower(strings.TrimSpace(prev.String("department_code")))
	}
	return "raw:" + strings.ToLower(pRaw)
}

func (h *departmentHandler) Validate(ctx context.Context, row importer.Row, found bool) []importer.CellError {
	var errs []importer.CellError
	batch := importer.BatchRows(ctx)
	selfCode := strings.TrimSpace(row.String("department_code"))
	deptName := strings.TrimSpace(row.String("department_name"))

	companyID, compErr := h.resolveCompany(ctx, row.String("company"))
	if compErr != nil {
		errs = append(errs, *compErr)
	}

	if row.Has("business_unit") {
		_, buCompID, buErr := h.resolveBusinessUnit(ctx, row.String("business_unit"))
		if buErr != nil {
			errs = append(errs, *buErr)
		} else if companyID != nil && (buCompID == nil || *buCompID != *companyID) {
			errs = append(errs, importer.CellError{
				Column: "business_unit", Header: "Unit Bisnis",
				Code: "REFERENCE_MISMATCH", Message: "Business unit does not belong to the selected company", Value: row.String("business_unit"),
			})
		}
	}

	if row.Has("pic") {
		_, empCompID, empErr := h.resolveEmployee(ctx, row.String("pic"))
		if empErr != nil {
			errs = append(errs, *empErr)
		} else if companyID != nil && (empCompID == nil || *empCompID != *companyID) {
			errs = append(errs, importer.CellError{
				Column: "pic", Header: "PIC",
				Code: "REFERENCE_MISMATCH", Message: "PIC employee does not belong to the selected company", Value: row.String("pic"),
			})
		}
	}

	if !h.flexible {
		if deptName != "" {
			dupInBatch := false
			for _, br := range batch {
				if br.Num == row.Num {
					continue
				}
				if strings.EqualFold(strings.TrimSpace(br.String("department_name")), deptName) {
					dupInBatch = true
					break
				}
			}
			if dupInBatch {
				errs = append(errs, importer.CellError{
					Column: "department_name", Header: "Nama Departemen",
					Code: "DUPLICATE_VALUE", Message: "Duplicate department name within the uploaded file", Value: deptName,
				})
			} else {
				var cnt int64
				if err := h.db.WithContext(ctx).Table("departments").
					Where("deleted_at IS NULL AND LOWER(department_name) = LOWER(?) AND LOWER(department_code) <> LOWER(?)", deptName, selfCode).
					Count(&cnt).Error; err == nil && cnt > 0 {
					errs = append(errs, importer.CellError{
						Column: "department_name", Header: "Nama Departemen",
						Code: "ALREADY_EXISTS", Message: "Department name is already used by another department", Value: deptName,
					})
				}
			}
		}
		return errs
	}

	// Flexible org-structure validation.
	rowLevelInt, _ := row.Int("level")
	rowLevel := int(rowLevelInt)

	var lvlCnt int64
	if err := h.db.WithContext(ctx).Table("org_levels").
		Where("deleted_at IS NULL AND is_active = ? AND level = ?", true, rowLevel).
		Count(&lvlCnt).Error; err == nil && lvlCnt == 0 {
		errs = append(errs, importer.CellError{
			Column: "level", Header: "Level",
			Code: "INVALID_OPTION", Message: "The selected level is not an active organisation level", Value: row.String("level"),
		})
	}

	var existing *models.Department
	if found {
		var rec models.Department
		if err := h.db.WithContext(ctx).
			Where("LOWER(department_code) = LOWER(?)", selfCode).
			First(&rec).Error; err == nil {
			if loaded, lerr := h.svc.FindById(base.NewBaseService().WithContext(ctx), rec.ID.String()); lerr == nil {
				existing = loaded
			}
		}
	}

	subtreeHeight := 1
	if existing != nil {
		type childInfo struct {
			Level int
		}
		var children []childInfo
		if err := h.db.WithContext(ctx).Table("departments").
			Select("level").
			Where("deleted_at IS NULL AND parent_department_id = ?", existing.ID.String()).
			Find(&children).Error; err == nil && len(children) > 0 {
			if companyID != nil && *companyID != existing.CompanyID {
				errs = append(errs, importer.CellError{
					Column: "company", Header: "Perusahaan",
					Code: "REFERENCE_MISMATCH", Message: "A unit with sub-units cannot move to another company", Value: row.String("company"),
				})
			}
			for _, ch := range children {
				if ch.Level <= rowLevel {
					errs = append(errs, importer.CellError{
						Column: "level", Header: "Level",
						Code: "LEVEL_HIERARCHY", Message: "Every sub-unit must stay at a lower level than this unit", Value: row.String("level"),
					})
					break
				}
			}
		}
		subtreeHeight = h.dbSubtreeHeight(ctx, existing.ID)
	}

	if row.Has("parent_department") {
		parentRaw := strings.TrimSpace(row.String("parent_department"))
		if strings.EqualFold(parentRaw, selfCode) {
			errs = append(errs, importer.CellError{
				Column: "parent_department", Header: "Induk Departemen",
				Code: "SELF_REFERENCE", Message: "A department cannot be its own parent", Value: parentRaw,
			})
		} else {
			p, pce := h.resolveParentDepartment(ctx, parentRaw, companyID)
			switch {
			case pce == nil && p != nil:
				if strings.EqualFold(p.Code, selfCode) || (existing != nil && p.ID == existing.ID) {
					errs = append(errs, importer.CellError{
						Column: "parent_department", Header: "Induk Departemen",
						Code: "SELF_REFERENCE", Message: "A department cannot be its own parent", Value: parentRaw,
					})
				} else {
					if companyID != nil && p.CompanyID != *companyID {
						errs = append(errs, importer.CellError{
							Column: "parent_department", Header: "Induk Departemen",
							Code: "REFERENCE_MISMATCH", Message: "The parent unit belongs to another company", Value: parentRaw,
						})
					}
					cyclic := false
					if existing != nil {
						if cyc, cerr := h.hasDeptCycle(ctx, existing.ID, p.ID); cerr == nil && cyc {
							cyclic = true
							errs = append(errs, importer.CellError{
								Column: "parent_department", Header: "Induk Departemen",
								Code: "CIRCULAR_REFERENCE", Message: "Parent department creates a circular hierarchy", Value: parentRaw,
							})
						}
					}
					if !cyclic {
						if p.Level >= rowLevel {
							errs = append(errs, importer.CellError{
								Column: "level", Header: "Level",
								Code: "LEVEL_HIERARCHY", Message: "A unit must be at a lower level than its parent", Value: row.String("level"),
							})
						}
						if h.dbDepth(ctx, p.ID)+subtreeHeight > orgmode.MaxLevels {
							errs = append(errs, importer.CellError{
								Column: "parent_department", Header: "Induk Departemen",
								Code: "DEPTH_EXCEEDED", Message: "The organisation tree cannot be deeper than 6 levels", Value: parentRaw,
							})
						}
					}
				}
			case pce != nil && pce.Code == "REFERENCE_NOT_FOUND":
				prev, matchedRow := h.findBatchParentRow(row, parentRaw, companyID, batch)
				switch {
				case matchedRow > 0 && matchedRow < row.Num:
					prevCID, prevCompErr := h.resolveCompany(ctx, prev.String("company"))
					if companyID != nil && prevCompErr == nil && (prevCID == nil || *prevCID != *companyID) {
						errs = append(errs, importer.CellError{
							Column: "parent_department", Header: "Induk Departemen",
							Code: "REFERENCE_MISMATCH", Message: "The parent unit belongs to another company", Value: parentRaw,
						})
					}
					prevLvlInt, _ := prev.Int("level")
					if int(prevLvlInt) >= rowLevel {
						errs = append(errs, importer.CellError{
							Column: "level", Header: "Level",
							Code: "LEVEL_HIERARCHY", Message: "A unit must be at a lower level than its parent", Value: row.String("level"),
						})
					}
					if h.combinedBatchDepth(ctx, prev, batch)+subtreeHeight > orgmode.MaxLevels {
						errs = append(errs, importer.CellError{
							Column: "parent_department", Header: "Induk Departemen",
							Code: "DEPTH_EXCEEDED", Message: "The organisation tree cannot be deeper than 6 levels", Value: parentRaw,
						})
					}
				case matchedRow > row.Num:
					errs = append(errs, importer.CellError{
						Column: "parent_department", Header: "Induk Departemen",
						Code: "PARENT_ORDER", Message: "Parent department appears on a later row; place parent rows before child rows", Value: parentRaw,
					})
				default:
					errs = append(errs, *pce)
				}
			case pce != nil:
				errs = append(errs, *pce)
			}
		}
	} else if existing != nil && existing.ParentDepartmentID != nil {
		// Preserving existing parent on update: validate level against parent if not moved.
		if p, err := h.resolveParentDepartment(ctx, existing.ParentDepartmentID.String(), nil); err == nil && p != nil {
			if p.Level >= rowLevel {
				errs = append(errs, importer.CellError{
					Column: "level", Header: "Level",
					Code: "LEVEL_HIERARCHY", Message: "A unit must be at a lower level than its parent", Value: row.String("level"),
				})
			}
		}
	}

	// Check scoped department_name uniqueness per (company_id, effectiveParent, LOWER(department_name)).
	if deptName != "" && companyID != nil {
		parentKey := h.effectiveParentKey(ctx, row, existing, companyID, batch)
		dupInBatch := false
		for _, br := range batch {
			if br.Num == row.Num {
				continue
			}
			if !strings.EqualFold(strings.TrimSpace(br.String("department_name")), deptName) {
				continue
			}
			brCID, brCompErr := h.resolveCompany(ctx, br.String("company"))
			if brCompErr != nil || brCID == nil || *brCID != *companyID {
				continue
			}
			var brExisting *models.Department
			var brRec models.Department
			if err := h.db.WithContext(ctx).
				Where("LOWER(department_code) = LOWER(?)", strings.TrimSpace(br.String("department_code"))).
				First(&brRec).Error; err == nil {
				if loaded, lerr := h.svc.FindById(base.NewBaseService().WithContext(ctx), brRec.ID.String()); lerr == nil {
					brExisting = loaded
				}
			}
			if h.effectiveParentKey(ctx, br, brExisting, brCID, batch) == parentKey {
				dupInBatch = true
				break
			}
		}
		if dupInBatch {
			errs = append(errs, importer.CellError{
				Column: "department_name", Header: "Nama Departemen",
				Code: "DUPLICATE_VALUE", Message: "Duplicate department name under the same parent within the uploaded file", Value: deptName,
			})
		} else if parentKey == "root" || strings.HasPrefix(parentKey, "db:") {
			q := h.db.WithContext(ctx).Table("departments").
				Where("deleted_at IS NULL AND company_id = ? AND LOWER(department_name) = LOWER(?) AND LOWER(department_code) <> LOWER(?)",
					companyID.String(), deptName, selfCode)
			if parentKey == "root" {
				q = q.Where("parent_department_id IS NULL")
			} else {
				q = q.Where("parent_department_id = ?", strings.TrimPrefix(parentKey, "db:"))
			}
			var cnt int64
			if err := q.Count(&cnt).Error; err == nil && cnt > 0 {
				errs = append(errs, importer.CellError{
					Column: "department_name", Header: "Nama Departemen",
					Code: "ALREADY_EXISTS", Message: "A unit with this name already exists under the same parent", Value: deptName,
				})
			}
		}
	}

	return errs
}

func (h *departmentHandler) Create(ctx context.Context, row importer.Row) error {
	compID, compErr := h.resolveCompany(ctx, row.String("company"))
	if compErr != nil {
		return errors.New(compErr.Message)
	}
	lvl, _ := row.Int("level")
	isActive := true
	if b, ok := row.Bool("is_active"); ok {
		isActive = b
	}

	dept := &models.Department{
		ID:                    uuid.New(),
		DepartmentCode:        strings.TrimSpace(row.String("department_code")),
		DepartmentName:        strings.TrimSpace(row.String("department_name")),
		DepartmentDescription: strings.TrimSpace(row.String("department_description")),
		CompanyID:             *compID,
		Level:                 int(lvl),
		IsActive:              isActive,
	}

	if row.Has("business_unit") {
		buID, _, buErr := h.resolveBusinessUnit(ctx, row.String("business_unit"))
		if buErr != nil {
			return errors.New(buErr.Message)
		}
		dept.BusinessUnitID = buID
	}
	if row.Has("pic") {
		picID, _, picErr := h.resolveEmployee(ctx, row.String("pic"))
		if picErr != nil {
			return errors.New(picErr.Message)
		}
		dept.PicID = picID
	}
	if h.flexible && row.Has("parent_department") {
		p, pce := h.resolveParentDepartment(ctx, row.String("parent_department"), compID)
		if pce != nil {
			return errors.New(pce.Message)
		}
		if p != nil {
			dept.ParentDepartmentID = &p.ID
		}
	}

	created, err := h.svc.Create(base.NewBaseService().WithContext(ctx), dept)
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

func (h *departmentHandler) Update(ctx context.Context, id string, row importer.Row) (bool, error) {
	// Always load through h.svc.FindById so ParentDepartmentID is hydrated in flexible mode.
	existing, err := h.svc.FindById(base.NewBaseService().WithContext(ctx), id)
	if err != nil {
		return false, err
	}

	updated := *existing
	updated.Company = models.Company{}
	updated.BusinessUnit = nil

	code := strings.TrimSpace(row.String("department_code"))
	if !strings.EqualFold(existing.DepartmentCode, code) {
		updated.DepartmentCode = code
	}
	updated.DepartmentName = strings.TrimSpace(row.String("department_name"))

	compID, compErr := h.resolveCompany(ctx, row.String("company"))
	if compErr != nil {
		return false, errors.New(compErr.Message)
	}
	updated.CompanyID = *compID

	lvl, _ := row.Int("level")
	updated.Level = int(lvl)

	if h.flexible && row.Has("parent_department") {
		p, pce := h.resolveParentDepartment(ctx, row.String("parent_department"), compID)
		if pce != nil {
			return false, errors.New(pce.Message)
		}
		if p != nil {
			updated.ParentDepartmentID = &p.ID
		}
	}
	if row.Has("business_unit") {
		buID, _, buErr := h.resolveBusinessUnit(ctx, row.String("business_unit"))
		if buErr != nil {
			return false, errors.New(buErr.Message)
		}
		updated.BusinessUnitID = buID
	}
	if row.Has("pic") {
		picID, _, picErr := h.resolveEmployee(ctx, row.String("pic"))
		if picErr != nil {
			return false, errors.New(picErr.Message)
		}
		updated.PicID = picID
	}
	if row.Has("department_description") {
		updated.DepartmentDescription = strings.TrimSpace(row.String("department_description"))
	}
	if b, ok := row.Bool("is_active"); ok {
		updated.IsActive = b
	}

	changed := updated.DepartmentCode != existing.DepartmentCode ||
		updated.DepartmentName != existing.DepartmentName ||
		updated.DepartmentDescription != existing.DepartmentDescription ||
		updated.CompanyID != existing.CompanyID ||
		updated.Level != existing.Level ||
		updated.IsActive != existing.IsActive ||
		!uuidPtrEqual(existing.BusinessUnitID, updated.BusinessUnitID) ||
		!uuidPtrEqual(existing.PicID, updated.PicID) ||
		(h.flexible && !uuidPtrEqual(existing.ParentDepartmentID, updated.ParentDepartmentID))

	if !changed {
		return false, nil
	}
	_, err = h.svc.Update(base.NewBaseService().WithContext(ctx), id, &updated)
	return true, err
}
