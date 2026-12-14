package imports

import (
	"context"
	"errors"
	"strings"
	"time"

	"master-service/models"
	"master-service/pkg/base"
	"master-service/pkg/importer"
	companySvc "master-service/services/company"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func newCompanySchema(db *gorm.DB, svc companySvc.CompanyServiceInterface) *importer.Schema {
	h := &companyHandler{db: db, svc: svc}
	return &importer.Schema{
		Module:     "master.company",
		Title:      "Company",
		Group:      "Master Data",
		Version:    1,
		KeyColumns: []string{"company_code"},
		Roles:      DefaultImportRoles,
		Notes: []string{
			"Urutkan perusahaan induk (HOLDING) pada baris sebelum anak perusahaan (SUBSIDIARY/BRANCH) agar referensi Induk Perusahaan terdeteksi.",
			"NPWP (Tax ID) bersifat unik di database; isi NPWP berbeda bila mengimpor lebih dari satu perusahaan baru.",
			"Pada pembaruan data yang sudah ada, kolom opsional yang dikosongkan akan mempertahankan nilai sebelumnya.",
		},
		Columns: []importer.Column{
			{
				Key:      "company_code",
				Header:   "Kode Perusahaan",
				Aliases:  []string{"Code", "Company Code", "Kode"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   20,
				Help:     "Kode unik perusahaan (maks. 20 karakter).",
				Example:  "HLD-001",
			},
			{
				Key:      "company_name",
				Header:   "Nama Perusahaan",
				Aliases:  []string{"Name", "Company Name", "Nama"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   150,
				Help:     "Nama tampilan perusahaan.",
				Example:  "PT AIFL Indonesia",
			},
			{
				Key:      "company_type",
				Header:   "Tipe Perusahaan",
				Aliases:  []string{"Type", "Company Type", "Jenis Perusahaan"},
				Type:     importer.TypeEnum,
				Required: true,
				Enum: []string{
					string(models.CompanyTypeHolding),
					string(models.CompanyTypeSubsidiary),
					string(models.CompanyTypeBranch),
				},
				Help:    "HOLDING, SUBSIDIARY, atau BRANCH.",
				Example: "HOLDING",
			},
			{
				Key:     "legal_name",
				Header:  "Nama Legal",
				Aliases: []string{"Legal Name", "Nama Resmi"},
				Type:    importer.TypeString,
				MaxLen:  200,
				Help:    "Nama resmi terdaftar perusahaan.",
				Example: "PT AIFL Indonesia Tbk",
			},
			{
				Key:     "tax_id",
				Header:  "NPWP",
				Aliases: []string{"Tax ID", "TaxID", "No NPWP"},
				Type:    importer.TypeString,
				MaxLen:  50,
				Help:    "Nomor NPWP unik perusahaan.",
				Example: "01.234.567.8-901.000",
			},
			{
				Key:     "parent_company",
				Header:  "Induk Perusahaan",
				Aliases: []string{"Parent Company", "Parent Code", "Kode Induk", "Parent"},
				Type:    importer.TypeString,
				MaxLen:  150,
				Help:    "Kode atau nama perusahaan induk yang sudah ada atau berada pada baris sebelumnya.",
				Example: "HLD-001",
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
				Key:     "location",
				Header:  "Lokasi Kantor Pusat",
				Aliases: []string{"Location", "HQ Location", "Lokasi", "Kode Lokasi"},
				Type:    importer.TypeString,
				MaxLen:  150,
				Help:    "Kode lokasi (office_code) atau nama lokasi kantor pusat.",
				Example: "HQ Jakarta",
				Options: func(ctx context.Context) ([]string, error) {
					var rows []struct {
						Name       string
						OfficeCode *string
					}
					err := db.WithContext(ctx).
						Table("locations").
						Select("name, office_code").
						Where("deleted_at IS NULL").
						Order("name ASC").
						Limit(5000).
						Find(&rows).Error
					if err != nil {
						return nil, nil
					}
					out := make([]string, 0, len(rows))
					for _, r := range rows {
						if r.OfficeCode != nil && strings.TrimSpace(*r.OfficeCode) != "" {
							out = append(out, strings.TrimSpace(*r.OfficeCode))
						} else if strings.TrimSpace(r.Name) != "" {
							out = append(out, strings.TrimSpace(r.Name))
						}
					}
					return out, nil
				},
			},
			{
				Key:     "phone",
				Header:  "Telepon",
				Aliases: []string{"Phone", "No Telp", "Telp"},
				Type:    importer.TypeString,
				MaxLen:  20,
				Help:    "Nomor telepon perusahaan.",
				Example: "+62-21-1234-5678",
			},
			{
				Key:     "email",
				Header:  "Email",
				Aliases: []string{"Surel", "Email Perusahaan"},
				Type:    importer.TypeString,
				MaxLen:  100,
				Help:    "Alamat email resmi perusahaan.",
				Example: "info@aifl.co.id",
			},
			{
				Key:     "website",
				Header:  "Website",
				Aliases: []string{"Situs", "URL"},
				Type:    importer.TypeString,
				MaxLen:  200,
				Help:    "Alamat situs web perusahaan.",
				Example: "https://aifl.co.id",
			},
			{
				Key:     "established_at",
				Header:  "Tanggal Berdiri",
				Aliases: []string{"Established At", "Established Date", "Tgl Berdiri"},
				Type:    importer.TypeDate,
				Help:    "Tanggal pendirian perusahaan (yyyy-mm-dd).",
				Example: "2015-01-15",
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

type companyHandler struct {
	db  *gorm.DB
	svc companySvc.CompanyServiceInterface
}

func (h *companyHandler) Find(ctx context.Context, row importer.Row) (string, bool, error) {
	code := strings.TrimSpace(row.String("company_code"))
	var existing models.Company
	err := h.db.WithContext(ctx).Where("LOWER(company_code) = LOWER(?)", code).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return existing.ID.String(), true, nil
}

func (h *companyHandler) resolveParentCompany(ctx context.Context, raw string) (*uuid.UUID, string, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, "", nil
	}
	type ref struct {
		ID          string
		CompanyCode string
	}
	if parsed, err := uuid.Parse(trimmed); err == nil {
		var r ref
		qerr := h.db.WithContext(ctx).Table("companies").
			Select("id, company_code").
			Where("deleted_at IS NULL AND id = ?", parsed.String()).
			Limit(1).Scan(&r).Error
		if qerr != nil {
			return nil, "", &importer.CellError{
				Column: "parent_company", Header: "Induk Perusahaan",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify parent company", Value: raw,
			}
		}
		if r.ID == "" {
			return nil, "", &importer.CellError{
				Column: "parent_company", Header: "Induk Perusahaan",
				Code: "REFERENCE_NOT_FOUND", Message: "Parent company not found", Value: raw,
			}
		}
		return &parsed, r.CompanyCode, nil
	}

	var codeMatches []ref
	if err := h.db.WithContext(ctx).Table("companies").
		Select("id, company_code").
		Where("deleted_at IS NULL AND LOWER(company_code) = LOWER(?)", trimmed).
		Limit(2).Find(&codeMatches).Error; err != nil {
		return nil, "", &importer.CellError{
			Column: "parent_company", Header: "Induk Perusahaan",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify parent company", Value: raw,
		}
	}
	if len(codeMatches) == 1 {
		id, err := uuid.Parse(codeMatches[0].ID)
		if err == nil {
			return &id, codeMatches[0].CompanyCode, nil
		}
	}

	var nameMatches []ref
	if err := h.db.WithContext(ctx).Table("companies").
		Select("id, company_code").
		Where("deleted_at IS NULL AND LOWER(company_name) = LOWER(?)", trimmed).
		Limit(2).Find(&nameMatches).Error; err != nil {
		return nil, "", &importer.CellError{
			Column: "parent_company", Header: "Induk Perusahaan",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify parent company", Value: raw,
		}
	}
	if len(nameMatches) > 1 {
		return nil, "", &importer.CellError{
			Column: "parent_company", Header: "Induk Perusahaan",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one company has this name; use company_code instead", Value: raw,
		}
	}
	if len(nameMatches) == 1 {
		id, err := uuid.Parse(nameMatches[0].ID)
		if err == nil {
			return &id, nameMatches[0].CompanyCode, nil
		}
	}

	return nil, "", &importer.CellError{
		Column: "parent_company", Header: "Induk Perusahaan",
		Code: "REFERENCE_NOT_FOUND", Message: "Parent company not found", Value: raw,
	}
}

func (h *companyHandler) hasParentCycle(ctx context.Context, selfID, parentID uuid.UUID) (bool, error) {
	visited := map[uuid.UUID]bool{selfID: true}
	cur := parentID
	for hop := 0; hop < 30; hop++ {
		if visited[cur] {
			return true, nil
		}
		visited[cur] = true
		var row struct {
			ParentID *string
		}
		if err := h.db.WithContext(ctx).Table("companies").
			Select("parent_id").
			Where("deleted_at IS NULL AND id = ?", cur.String()).
			Limit(1).Scan(&row).Error; err != nil {
			return false, err
		}
		if row.ParentID == nil || strings.TrimSpace(*row.ParentID) == "" {
			return false, nil
		}
		next, err := uuid.Parse(*row.ParentID)
		if err != nil {
			return false, nil
		}
		cur = next
	}
	return false, nil
}

func (h *companyHandler) resolveLocation(ctx context.Context, raw string) (*uuid.UUID, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if parsed, err := uuid.Parse(trimmed); err == nil {
		var idStr string
		qerr := h.db.WithContext(ctx).Table("locations").
			Select("id").
			Where("deleted_at IS NULL AND id = ?", parsed.String()).
			Limit(1).Scan(&idStr).Error
		if qerr != nil {
			return nil, &importer.CellError{
				Column: "location", Header: "Lokasi Kantor Pusat",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify location", Value: raw,
			}
		}
		if idStr == "" {
			return nil, &importer.CellError{
				Column: "location", Header: "Lokasi Kantor Pusat",
				Code: "REFERENCE_NOT_FOUND", Message: "Location not found", Value: raw,
			}
		}
		return &parsed, nil
	}

	var codeMatches []string
	if err := h.db.WithContext(ctx).Table("locations").
		Select("id").
		Where("deleted_at IS NULL AND office_code IS NOT NULL AND LOWER(office_code) = LOWER(?)", trimmed).
		Limit(2).Pluck("id", &codeMatches).Error; err != nil {
		return nil, &importer.CellError{
			Column: "location", Header: "Lokasi Kantor Pusat",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify location", Value: raw,
		}
	}
	if len(codeMatches) > 1 {
		return nil, &importer.CellError{
			Column: "location", Header: "Lokasi Kantor Pusat",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one location has this office code", Value: raw,
		}
	}
	if len(codeMatches) == 1 {
		id, err := uuid.Parse(codeMatches[0])
		if err == nil {
			return &id, nil
		}
	}

	var nameMatches []string
	if err := h.db.WithContext(ctx).Table("locations").
		Select("id").
		Where("deleted_at IS NULL AND LOWER(name) = LOWER(?)", trimmed).
		Limit(2).Pluck("id", &nameMatches).Error; err != nil {
		return nil, &importer.CellError{
			Column: "location", Header: "Lokasi Kantor Pusat",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify location", Value: raw,
		}
	}
	if len(nameMatches) > 1 {
		return nil, &importer.CellError{
			Column: "location", Header: "Lokasi Kantor Pusat",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one location has this name; use office_code instead", Value: raw,
		}
	}
	if len(nameMatches) == 1 {
		id, err := uuid.Parse(nameMatches[0])
		if err == nil {
			return &id, nil
		}
	}

	return nil, &importer.CellError{
		Column: "location", Header: "Lokasi Kantor Pusat",
		Code: "REFERENCE_NOT_FOUND", Message: "Location not found", Value: raw,
	}
}

func (h *companyHandler) Validate(ctx context.Context, row importer.Row, found bool) []importer.CellError {
	var errs []importer.CellError
	selfCode := strings.TrimSpace(row.String("company_code"))
	batch := importer.BatchRows(ctx)

	if row.Has("parent_company") {
		parentRaw := strings.TrimSpace(row.String("parent_company"))
		if strings.EqualFold(parentRaw, selfCode) {
			errs = append(errs, importer.CellError{
				Column: "parent_company", Header: "Induk Perusahaan",
				Code: "SELF_REFERENCE", Message: "A company cannot be its own parent", Value: parentRaw,
			})
		} else {
			parentID, resolvedCode, ce := h.resolveParentCompany(ctx, parentRaw)
			if ce == nil {
				if strings.EqualFold(resolvedCode, selfCode) {
					errs = append(errs, importer.CellError{
						Column: "parent_company", Header: "Induk Perusahaan",
						Code: "SELF_REFERENCE", Message: "A company cannot be its own parent", Value: parentRaw,
					})
				} else if found && parentID != nil {
					var self models.Company
					if err := h.db.WithContext(ctx).Select("id").Where("LOWER(company_code) = LOWER(?)", selfCode).First(&self).Error; err == nil {
						if cyclic, cerr := h.hasParentCycle(ctx, self.ID, *parentID); cerr == nil && cyclic {
							errs = append(errs, importer.CellError{
								Column: "parent_company", Header: "Induk Perusahaan",
								Code: "CIRCULAR_REFERENCE", Message: "Parent company creates a circular hierarchy", Value: parentRaw,
							})
						}
					}
				}
			} else if ce.Code == "REFERENCE_NOT_FOUND" {
				// Check whether the referenced parent is defined in the same file.
				matchedRow := 0
				for _, br := range batch {
					if br.Num == row.Num {
						continue
					}
					bCode := strings.TrimSpace(br.String("company_code"))
					bName := strings.TrimSpace(br.String("company_name"))
					if strings.EqualFold(bCode, parentRaw) || strings.EqualFold(bName, parentRaw) {
						matchedRow = br.Num
						break
					}
				}
				switch {
				case matchedRow > 0 && matchedRow < row.Num:
					// Valid: parent appears on an earlier row and will be committed first.
				case matchedRow > row.Num:
					errs = append(errs, importer.CellError{
						Column: "parent_company", Header: "Induk Perusahaan",
						Code: "PARENT_ORDER", Message: "Parent company appears on a later row; place parent rows before child rows", Value: parentRaw,
					})
				default:
					errs = append(errs, *ce)
				}
			} else {
				errs = append(errs, *ce)
			}
		}
	}

	if row.Has("location") {
		if _, ce := h.resolveLocation(ctx, row.String("location")); ce != nil {
			errs = append(errs, *ce)
		}
	}

	// Enforce TaxID uniqueness proactively (companies.tax_id has a unique index).
	taxID := strings.TrimSpace(row.String("tax_id"))
	if taxID != "" {
		dupInBatch := false
		for _, br := range batch {
			if br.Num == row.Num {
				continue
			}
			if strings.EqualFold(strings.TrimSpace(br.String("tax_id")), taxID) {
				dupInBatch = true
				break
			}
		}
		if dupInBatch {
			errs = append(errs, importer.CellError{
				Column: "tax_id", Header: "NPWP",
				Code: "DUPLICATE_VALUE", Message: "Duplicate Tax ID (NPWP) within the uploaded file", Value: taxID,
			})
		} else {
			var cnt int64
			if err := h.db.WithContext(ctx).Table("companies").
				Where("deleted_at IS NULL AND LOWER(tax_id) = LOWER(?) AND LOWER(company_code) <> LOWER(?)", taxID, selfCode).
				Count(&cnt).Error; err == nil && cnt > 0 {
				errs = append(errs, importer.CellError{
					Column: "tax_id", Header: "NPWP",
					Code: "ALREADY_EXISTS", Message: "Tax ID (NPWP) is already used by another company", Value: taxID,
				})
			}
		}
	} else if !found {
		var blankInDB int64
		_ = h.db.WithContext(ctx).Table("companies").
			Where("deleted_at IS NULL AND (tax_id IS NULL OR tax_id = '')").
			Count(&blankInDB).Error
		earlierBlankNew := false
		for _, br := range batch {
			if br.Num >= row.Num {
				continue
			}
			if strings.TrimSpace(br.String("tax_id")) == "" {
				var exCnt int64
				_ = h.db.WithContext(ctx).Table("companies").
					Where("deleted_at IS NULL AND LOWER(company_code) = LOWER(?)", strings.TrimSpace(br.String("company_code"))).
					Count(&exCnt).Error
				if exCnt == 0 {
					earlierBlankNew = true
					break
				}
			}
		}
		if blankInDB > 0 || earlierBlankNew {
			errs = append(errs, importer.CellError{
				Column: "tax_id", Header: "NPWP",
				Code: "DUPLICATE_VALUE", Message: "Tax ID (NPWP) must be unique; provide a distinct NPWP when creating multiple companies",
			})
		}
	}

	if row.Has("email") {
		email := strings.TrimSpace(row.String("email"))
		at := strings.Index(email, "@")
		if at <= 0 || !strings.Contains(email[at+1:], ".") {
			errs = append(errs, importer.CellError{
				Column: "email", Header: "Email",
				Code: "INVALID_FORMAT", Message: "Invalid email address format", Value: email,
			})
		}
	}

	return errs
}

func (h *companyHandler) Create(ctx context.Context, row importer.Row) error {
	isActive := true
	if b, ok := row.Bool("is_active"); ok {
		isActive = b
	}
	comp := &models.Company{
		ID:          uuid.New(),
		CompanyCode: strings.TrimSpace(row.String("company_code")),
		CompanyName: strings.TrimSpace(row.String("company_name")),
		CompanyType: models.CompanyType(strings.ToUpper(strings.TrimSpace(row.String("company_type")))),
		LegalName:   strings.TrimSpace(row.String("legal_name")),
		TaxID:       strings.TrimSpace(row.String("tax_id")),
		Phone:       strings.TrimSpace(row.String("phone")),
		Email:       strings.TrimSpace(row.String("email")),
		Website:     strings.TrimSpace(row.String("website")),
		IsActive:    isActive,
	}
	if t, ok := row.Values["established_at"].(time.Time); ok {
		d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		comp.EstablishedAt = &d
	}
	if row.Has("parent_company") {
		pid, _, ce := h.resolveParentCompany(ctx, row.String("parent_company"))
		if ce != nil {
			return errors.New(ce.Message)
		}
		comp.ParentID = pid
	}
	if row.Has("location") {
		lid, ce := h.resolveLocation(ctx, row.String("location"))
		if ce != nil {
			return errors.New(ce.Message)
		}
		comp.LocationID = lid
	}

	created, err := h.svc.Create(base.NewBaseService().WithContext(ctx), comp)
	if err != nil {
		return err
	}
	// GORM default:true replaces false on INSERT; persist false explicitly when requested.
	if !isActive && created.IsActive {
		created.IsActive = false
		_, err = h.svc.Update(base.NewBaseService().WithContext(ctx), created.ID.String(), created)
	}
	return err
}

func (h *companyHandler) Update(ctx context.Context, id string, row importer.Row) (bool, error) {
	var existing models.Company
	if err := h.db.WithContext(ctx).First(&existing, "id = ?", id).Error; err != nil {
		return false, err
	}

	updated := existing
	code := strings.TrimSpace(row.String("company_code"))
	if !strings.EqualFold(existing.CompanyCode, code) {
		updated.CompanyCode = code
	}
	updated.CompanyName = strings.TrimSpace(row.String("company_name"))
	updated.CompanyType = models.CompanyType(strings.ToUpper(strings.TrimSpace(row.String("company_type"))))

	changed := updated.CompanyCode != existing.CompanyCode ||
		updated.CompanyName != existing.CompanyName ||
		updated.CompanyType != existing.CompanyType

	if row.Has("legal_name") {
		v := strings.TrimSpace(row.String("legal_name"))
		if v != existing.LegalName {
			updated.LegalName = v
			changed = true
		}
	}
	if row.Has("tax_id") {
		v := strings.TrimSpace(row.String("tax_id"))
		if v != existing.TaxID {
			updated.TaxID = v
			changed = true
		}
	}
	if row.Has("parent_company") {
		pid, _, ce := h.resolveParentCompany(ctx, row.String("parent_company"))
		if ce != nil {
			return false, errors.New(ce.Message)
		}
		if !uuidPtrEqual(existing.ParentID, pid) {
			updated.ParentID = pid
			changed = true
		}
	}
	if row.Has("location") {
		lid, ce := h.resolveLocation(ctx, row.String("location"))
		if ce != nil {
			return false, errors.New(ce.Message)
		}
		if !uuidPtrEqual(existing.LocationID, lid) {
			updated.LocationID = lid
			changed = true
		}
	}
	if row.Has("phone") {
		v := strings.TrimSpace(row.String("phone"))
		if v != existing.Phone {
			updated.Phone = v
			changed = true
		}
	}
	if row.Has("email") {
		v := strings.TrimSpace(row.String("email"))
		if v != existing.Email {
			updated.Email = v
			changed = true
		}
	}
	if row.Has("website") {
		v := strings.TrimSpace(row.String("website"))
		if v != existing.Website {
			updated.Website = v
			changed = true
		}
	}
	if t, ok := row.Values["established_at"].(time.Time); ok {
		d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		if !datePtrEqual(existing.EstablishedAt, &d) {
			updated.EstablishedAt = &d
			changed = true
		}
	}
	if b, ok := row.Bool("is_active"); ok {
		if existing.IsActive != b {
			updated.IsActive = b
			changed = true
		}
	}

	if !changed {
		return false, nil
	}
	_, err := h.svc.Update(base.NewBaseService().WithContext(ctx), id, &updated)
	return true, err
}

func datePtrEqual(a, b *time.Time) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.UTC().Format("2006-01-02") == b.UTC().Format("2006-01-02")
}
