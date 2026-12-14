package imports

import (
	"context"
	"errors"
	"strings"

	"master-service/models"
	"master-service/pkg/base"
	"master-service/pkg/importer"
	regionSvc "master-service/services/region"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func intPtr(v float64) *float64 { return &v }

func newRegionSchema(db *gorm.DB, svc regionSvc.ServiceInterface) *importer.Schema {
	h := &regionHandler{db: db, svc: svc}
	return &importer.Schema{
		Module:     "master.region",
		Title:      "Region",
		Group:      "Master Data",
		Version:    1,
		KeyColumns: []string{"code"},
		Roles:      DefaultImportRoles,
		Notes: []string{
			"Pada pembaruan data yang sudah ada, kolom opsional yang dikosongkan akan mempertahankan nilai sebelumnya.",
			"Kepala Region dapat diisi kode karyawan (mis. EMP-0001) atau nama lengkap karyawan aktif.",
		},
		Columns: []importer.Column{
			{
				Key:      "code",
				Header:   "Kode Region",
				Aliases:  []string{"Code", "Region Code", "Kode"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   regionSvc.MaxCodeLength,
				Help:     "Kode unik region (otomatis diubah ke huruf kapital).",
				Example:  "JATIM",
			},
			{
				Key:      "name",
				Header:   "Nama Region",
				Aliases:  []string{"Name", "Region Name", "Nama"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   regionSvc.MaxNameLength,
				Help:     "Nama tampilan region.",
				Example:  "Region Surabaya",
			},
			{
				Key:      "scope",
				Header:   "Cakupan",
				Aliases:  []string{"Scope", "Region Scope", "Lingkup"},
				Type:     importer.TypeEnum,
				Required: true,
				Enum:     []string{models.RegionScopeDomestic, models.RegionScopeInternational},
				Help:     "DOMESTIC atau INTERNATIONAL.",
				Example:  "DOMESTIC",
			},
			{
				Key:     "description",
				Header:  "Deskripsi",
				Aliases: []string{"Description", "Keterangan"},
				Type:    importer.TypeString,
				MaxLen:  1000,
				Help:    "Keterangan tambahan region.",
				Example: "Wilayah Jawa Timur",
			},
			{
				Key:     "head_employee",
				Header:  "Kepala Region",
				Aliases: []string{"Head Employee", "Head", "Kode Kepala Region", "Head Employee Code"},
				Type:    importer.TypeString,
				MaxLen:  100,
				Help:    "Kode karyawan (mis. EMP-0001) atau nama lengkap karyawan aktif.",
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
						// Tolerate missing/empty table in stripped test environments.
						return nil, nil
					}
					return codes, nil
				},
			},
			{
				Key:     "sort_order",
				Header:  "Urutan",
				Aliases: []string{"Sort Order", "Order", "No Urut"},
				Type:    importer.TypeInt,
				Min:     intPtr(0),
				Max:     intPtr(9999),
				Help:    "Urutan tampilan (0 s/d 9999).",
				Example: "10",
			},
			{
				Key:     "is_active",
				Header:  "Aktif",
				Aliases: []string{"Is Active", "Active", "Status Aktif"},
				Type:    importer.TypeBool,
				Help:    "Ya atau Tidak (default Ya untuk data baru).",
				Example: "Ya",
			},
		},
		Handler: h,
	}
}

type regionHandler struct {
	db  *gorm.DB
	svc regionSvc.ServiceInterface
}

func (h *regionHandler) Find(ctx context.Context, row importer.Row) (string, bool, error) {
	code := models.NormalizeRegionCode(row.String("code"))
	var existing models.Region
	err := h.db.WithContext(ctx).Where("code = ?", code).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return existing.ID.String(), true, nil
}

func (h *regionHandler) resolveHeadEmployee(ctx context.Context, raw string) (*uuid.UUID, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if parsed, err := uuid.Parse(trimmed); err == nil {
		var idStr string
		qerr := h.db.WithContext(ctx).
			Table("employees").
			Select("id").
			Where("deleted_at IS NULL AND id = ?", parsed.String()).
			Limit(1).
			Scan(&idStr).Error
		if qerr != nil {
			return nil, &importer.CellError{
				Column: "head_employee", Header: "Kepala Region",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify employee reference", Value: raw,
			}
		}
		if idStr == "" {
			return nil, &importer.CellError{
				Column: "head_employee", Header: "Kepala Region",
				Code: "REFERENCE_NOT_FOUND", Message: "Employee not found", Value: raw,
			}
		}
		return &parsed, nil
	}

	// Prefer unique employee_code match first.
	var codeMatches []string
	if err := h.db.WithContext(ctx).
		Table("employees").
		Select("id").
		Where("deleted_at IS NULL AND LOWER(employee_code) = LOWER(?)", trimmed).
		Limit(2).
		Pluck("id", &codeMatches).Error; err != nil {
		return nil, &importer.CellError{
			Column: "head_employee", Header: "Kepala Region",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify employee reference", Value: raw,
		}
	}
	if len(codeMatches) == 1 {
		id, err := uuid.Parse(codeMatches[0])
		if err == nil {
			return &id, nil
		}
	}

	// Fallback to exact case-insensitive full_name match.
	var nameMatches []string
	if err := h.db.WithContext(ctx).
		Table("employees").
		Select("id").
		Where("deleted_at IS NULL AND LOWER(full_name) = LOWER(?)", trimmed).
		Limit(2).
		Pluck("id", &nameMatches).Error; err != nil {
		return nil, &importer.CellError{
			Column: "head_employee", Header: "Kepala Region",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify employee reference", Value: raw,
		}
	}
	if len(nameMatches) > 1 {
		return nil, &importer.CellError{
			Column: "head_employee", Header: "Kepala Region",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one employee has this name; use employee_code instead", Value: raw,
		}
	}
	if len(nameMatches) == 1 {
		id, err := uuid.Parse(nameMatches[0])
		if err == nil {
			return &id, nil
		}
	}

	return nil, &importer.CellError{
		Column: "head_employee", Header: "Kepala Region",
		Code: "REFERENCE_NOT_FOUND", Message: "Employee not found", Value: raw,
	}
}

func (h *regionHandler) Validate(ctx context.Context, row importer.Row, _ bool) []importer.CellError {
	if row.Has("head_employee") {
		if _, ce := h.resolveHeadEmployee(ctx, row.String("head_employee")); ce != nil {
			return []importer.CellError{*ce}
		}
	}
	return nil
}

func (h *regionHandler) Create(ctx context.Context, row importer.Row) error {
	in := regionSvc.CreateInput{
		Code:  models.NormalizeRegionCode(row.String("code")),
		Name:  strings.TrimSpace(row.String("name")),
		Scope: row.String("scope"),
	}
	if row.Has("description") {
		desc := strings.TrimSpace(row.String("description"))
		in.Description = &desc
	}
	if row.Has("head_employee") {
		empID, ce := h.resolveHeadEmployee(ctx, row.String("head_employee"))
		if ce != nil {
			return errors.New(ce.Message)
		}
		in.HeadEmployeeID = empID
	}
	if v, ok := row.Int("sort_order"); ok {
		so := int(v)
		in.SortOrder = &so
	}
	if b, ok := row.Bool("is_active"); ok {
		in.IsActive = &b
	}
	_, err := h.svc.Create(base.NewBaseService().WithContext(ctx), in)
	return err
}

func (h *regionHandler) Update(ctx context.Context, id string, row importer.Row) (bool, error) {
	var existing models.Region
	if err := h.db.WithContext(ctx).First(&existing, "id = ?", id).Error; err != nil {
		return false, err
	}

	code := models.NormalizeRegionCode(row.String("code"))
	name := strings.TrimSpace(row.String("name"))
	scope, _ := models.NormalizeRegionScope(row.String("scope"))

	changed := existing.Code != code || existing.Name != name || existing.Scope != scope
	in := regionSvc.UpdateInput{
		Code:  &code,
		Name:  &name,
		Scope: &scope,
	}

	if row.Has("description") {
		desc := strings.TrimSpace(row.String("description"))
		in.DescriptionSet = true
		in.Description = &desc
		prevDesc := ""
		if existing.Description != nil {
			prevDesc = *existing.Description
		}
		if prevDesc != desc {
			changed = true
		}
	}

	if row.Has("head_employee") {
		empID, ce := h.resolveHeadEmployee(ctx, row.String("head_employee"))
		if ce != nil {
			return false, errors.New(ce.Message)
		}
		in.HeadEmployeeIDSet = true
		in.HeadEmployeeID = empID
		if !uuidPtrEqual(existing.HeadEmployeeID, empID) {
			changed = true
		}
	}

	if v, ok := row.Int("sort_order"); ok {
		so := int(v)
		in.SortOrder = &so
		if existing.SortOrder != so {
			changed = true
		}
	}

	if b, ok := row.Bool("is_active"); ok {
		in.IsActive = &b
		if existing.IsActive != b {
			changed = true
		}
	}

	if !changed {
		return false, nil
	}
	_, err := h.svc.Update(base.NewBaseService().WithContext(ctx), id, in)
	return true, err
}

func uuidPtrEqual(a, b *uuid.UUID) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
