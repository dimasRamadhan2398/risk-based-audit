package imports

import (
	"context"
	"errors"
	"math"
	"strings"

	"master-service/models"
	"master-service/pkg/base"
	apperrors "master-service/pkg/errors"
	"master-service/pkg/importer"
	"master-service/pkg/reference"
	locationSvc "master-service/services/location"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func newLocationSchema(db *gorm.DB, svc locationSvc.LocationServiceInterface) *importer.Schema {
	h := &locationHandler{db: db, svc: svc}
	return &importer.Schema{
		Module:     "master.location",
		Title:      "Location",
		Group:      "Master Data",
		Version:    1,
		KeyColumns: []string{"name"},
		Roles:      DefaultImportRoles,
		Notes: []string{
			"Upsert menggunakan Nama Lokasi sebagai kunci alami (tidak peka huruf besar/kecil).",
			"Untuk lokasi di Indonesia (atau jika Negara dikosongkan), Provinsi dan Kota/Kabupaten divalidasi terhadap daftar referensi resmi. Nama singkat seperti 'Surabaya' dengan Provinsi 'Jawa Timur' otomatis menjadi 'Kota Surabaya'; kota ambigu seperti 'Bandung' harus ditulis lengkap ('Kota Bandung' atau 'Kabupaten Bandung').",
			"Region dapat diisi kode region (mis. JATIM) atau nama region yang masih aktif.",
			"Pada pembaruan data yang sudah ada, kolom opsional yang dikosongkan akan mempertahankan nilai sebelumnya.",
		},
		Columns: []importer.Column{
			{
				Key:      "name",
				Header:   "Nama Lokasi",
				Aliases:  []string{"Name", "Location Name", "Branch", "Branch Name", "Nama Cabang", "Cabang", "Lokasi"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   100,
				Help:     "Nama unik lokasi atau kantor cabang (maks. 100 karakter).",
				Example:  "Surabaya Branch",
			},
			{
				Key:      "address",
				Header:   "Alamat",
				Aliases:  []string{"Address", "Street Address", "Alamat Lengkap"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   1000,
				Help:     "Alamat jalan lengkap lokasi.",
				Example:  "Jl. Ahmad Yani No. 88",
			},
			{
				Key:      "city",
				Header:   "Kota / Kabupaten",
				Aliases:  []string{"City", "Kota", "Kabupaten", "Kab/Kota", "Regency"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   100,
				Help:     "Nama resmi Kota/Kabupaten di Indonesia (atau nama kota untuk negara lain).",
				Example:  "Kota Surabaya",
			},
			{
				Key:     "province",
				Header:  "Provinsi",
				Aliases: []string{"Province", "Propinsi", "State"},
				Type:    importer.TypeString,
				MaxLen:  100,
				Help:    "Nama provinsi resmi (diperlukan untuk resolusi nama kota singkat di Indonesia).",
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
				Key:     "postal_code",
				Header:  "Kode Pos",
				Aliases: []string{"Postal Code", "Zip", "Zip Code", "Kodepos"},
				Type:    importer.TypeString,
				MaxLen:  20,
				Help:    "Kode pos lokasi (maks. 20 karakter).",
				Example: "60234",
			},
			{
				Key:     "country",
				Header:  "Negara",
				Aliases: []string{"Country", "Nation"},
				Type:    importer.TypeString,
				MaxLen:  100,
				Help:    "Nama negara atau kode ISO alpha-2/3 (default: Indonesia jika dikosongkan).",
				Example: "Indonesia",
				Options: func(ctx context.Context) ([]string, error) {
					countries := reference.MustDefault().SearchCountries("", false)
					out := make([]string, 0, len(countries))
					for _, c := range countries {
						out = append(out, c.NameEN)
					}
					return out, nil
				},
			},
			{
				Key:     "region",
				Header:  "Region",
				Aliases: []string{"Region Code", "Region Name", "Kode Region", "Nama Region", "Wilayah"},
				Type:    importer.TypeString,
				MaxLen:  100,
				Help:    "Kode atau nama region tempat lokasi bernaung (opsional).",
				Example: "JATIM",
				Options: func(ctx context.Context) ([]string, error) {
					var codes []string
					err := db.WithContext(ctx).
						Table("regions").
						Select("code").
						Where("deleted_at IS NULL AND code IS NOT NULL AND code <> ''").
						Order("code ASC").
						Limit(5000).
						Pluck("code", &codes).Error
					if err != nil {
						return nil, nil
					}
					return codes, nil
				},
			},
			{
				Key:     "latitude",
				Header:  "Latitude",
				Aliases: []string{"Lat", "Lintang", "Garis Lintang"},
				Type:    importer.TypeDecimal,
				Min:     intPtr(-90),
				Max:     intPtr(90),
				Help:    "Koordinat lintang antara -90 s/d 90.",
				Example: "-7.2575",
			},
			{
				Key:     "longitude",
				Header:  "Longitude",
				Aliases: []string{"Lng", "Lon", "Long", "Bujur", "Garis Bujur"},
				Type:    importer.TypeDecimal,
				Min:     intPtr(-180),
				Max:     intPtr(180),
				Help:    "Koordinat bujur antara -180 s/d 180.",
				Example: "112.7521",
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

type locationHandler struct {
	db  *gorm.DB
	svc locationSvc.LocationServiceInterface
}

func (h *locationHandler) Find(ctx context.Context, row importer.Row) (string, bool, error) {
	name := strings.TrimSpace(row.String("name"))
	var existing models.Location
	err := h.db.WithContext(ctx).
		Where("LOWER(name) = LOWER(?)", name).
		Order("created_at ASC, id ASC").
		First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return existing.ID.String(), true, nil
}

func (h *locationHandler) resolveRegion(ctx context.Context, raw string) (*uuid.UUID, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if parsed, err := uuid.Parse(trimmed); err == nil {
		var idStr string
		qerr := h.db.WithContext(ctx).
			Table("regions").
			Select("id").
			Where("deleted_at IS NULL AND id = ?", parsed.String()).
			Limit(1).
			Scan(&idStr).Error
		if qerr != nil {
			return nil, &importer.CellError{
				Column: "region", Header: "Region",
				Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify region reference", Value: raw,
			}
		}
		if idStr == "" {
			return nil, &importer.CellError{
				Column: "region", Header: "Region",
				Code: "REFERENCE_NOT_FOUND", Message: "Region not found", Value: raw,
			}
		}
		return &parsed, nil
	}

	var codeMatches []string
	if err := h.db.WithContext(ctx).
		Table("regions").
		Select("id").
		Where("deleted_at IS NULL AND LOWER(code) = LOWER(?)", trimmed).
		Limit(2).
		Pluck("id", &codeMatches).Error; err != nil {
		return nil, &importer.CellError{
			Column: "region", Header: "Region",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify region reference", Value: raw,
		}
	}
	if len(codeMatches) == 1 {
		id, err := uuid.Parse(codeMatches[0])
		if err == nil {
			return &id, nil
		}
	}

	var nameMatches []string
	if err := h.db.WithContext(ctx).
		Table("regions").
		Select("id").
		Where("deleted_at IS NULL AND LOWER(name) = LOWER(?)", trimmed).
		Limit(2).
		Pluck("id", &nameMatches).Error; err != nil {
		return nil, &importer.CellError{
			Column: "region", Header: "Region",
			Code: "REFERENCE_LOOKUP_FAILED", Message: "Failed to verify region reference", Value: raw,
		}
	}
	if len(nameMatches) > 1 {
		return nil, &importer.CellError{
			Column: "region", Header: "Region",
			Code: "AMBIGUOUS_REFERENCE", Message: "More than one region has this name; use region code instead", Value: raw,
		}
	}
	if len(nameMatches) == 1 {
		id, err := uuid.Parse(nameMatches[0])
		if err == nil {
			return &id, nil
		}
	}

	return nil, &importer.CellError{
		Column: "region", Header: "Region",
		Code: "REFERENCE_NOT_FOUND", Message: "Region not found", Value: raw,
	}
}

func (h *locationHandler) checkReferenceNames(country, province, city *string, existing *models.Location) []importer.CellError {
	ref := reference.MustDefault()
	origCountry, origProvince, origCity := *country, *province, *city

	countryField := reference.NameField{Key: "country", Value: country}
	provinceField := reference.NameField{Key: "province", Value: province}
	cityField := reference.NameField{Key: "city", Value: city}
	if existing != nil {
		countryField.Stored = &existing.Country
		provinceField.Stored = &existing.Province
		cityField.Stored = &existing.City
	}

	fields := map[string]string{}
	var ambiguous *reference.Ambiguity
	if isIndonesia, _ := ref.CheckCountry(countryField, fields); isIndonesia {
		ambiguous = ref.CheckRegion(provinceField, cityField, fields)
	}
	if len(fields) == 0 {
		return nil
	}

	var errs []importer.CellError
	if _, bad := fields["country"]; bad {
		errs = append(errs, importer.CellError{
			Column: "country", Header: "Negara",
			Code: "INVALID_OPTION", Message: "Country was not found in the reference list", Value: origCountry,
		})
	}
	if _, bad := fields["province"]; bad {
		errs = append(errs, importer.CellError{
			Column: "province", Header: "Provinsi",
			Code: "INVALID_OPTION", Message: "Province was not found in the Indonesian reference list", Value: origProvince,
		})
	}
	if code, bad := fields["city"]; bad {
		if ambiguous != nil {
			errs = append(errs, importer.CellError{
				Column: "city", Header: "Kota / Kabupaten",
				Code: "AMBIGUOUS_CITY", Message: ambiguous.Message(), Value: origCity,
			})
		} else if code == apperrors.FieldMismatch {
			errs = append(errs, importer.CellError{
				Column: "city", Header: "Kota / Kabupaten",
				Code: "REFERENCE_MISMATCH", Message: "City does not belong to the chosen province", Value: origCity,
			})
		} else {
			errs = append(errs, importer.CellError{
				Column: "city", Header: "Kota / Kabupaten",
				Code: "INVALID_OPTION", Message: "City/regency was not found in the Indonesian reference list", Value: origCity,
			})
		}
	}
	return errs
}

func (h *locationHandler) Validate(ctx context.Context, row importer.Row, found bool) []importer.CellError {
	var errs []importer.CellError
	name := strings.TrimSpace(row.String("name"))

	var existing *models.Location
	if found {
		var cnt int64
		if err := h.db.WithContext(ctx).Model(&models.Location{}).
			Where("LOWER(name) = LOWER(?)", name).
			Count(&cnt).Error; err == nil && cnt > 1 {
			errs = append(errs, importer.CellError{
				Column: "name", Header: "Nama Lokasi",
				Code: "AMBIGUOUS_REFERENCE", Message: "More than one existing location shares this name", Value: name,
			})
		}
		var rec models.Location
		if err := h.db.WithContext(ctx).
			Where("LOWER(name) = LOWER(?)", name).
			Order("created_at ASC, id ASC").
			First(&rec).Error; err == nil {
			existing = &rec
		}
	}

	cityVal := strings.TrimSpace(row.String("city"))
	countryVal := strings.TrimSpace(row.String("country"))
	provinceVal := strings.TrimSpace(row.String("province"))
	if existing != nil {
		if !row.Has("country") {
			countryVal = existing.Country
		}
		if !row.Has("province") {
			provinceVal = existing.Province
		}
	}
	errs = append(errs, h.checkReferenceNames(&countryVal, &provinceVal, &cityVal, existing)...)

	if row.Has("region") {
		if _, ce := h.resolveRegion(ctx, row.String("region")); ce != nil {
			errs = append(errs, *ce)
		}
	}

	return errs
}

func (h *locationHandler) Create(ctx context.Context, row importer.Row) error {
	isActive := true
	if b, ok := row.Bool("is_active"); ok {
		isActive = b
	}
	country := strings.TrimSpace(row.String("country"))
	if country == "" {
		country = "Indonesia"
	}
	loc := &models.Location{
		ID:             uuid.New(),
		Name:           strings.TrimSpace(row.String("name")),
		Address:        strings.TrimSpace(row.String("address")),
		City:           strings.TrimSpace(row.String("city")),
		Province:       strings.TrimSpace(row.String("province")),
		PostalCode:     strings.TrimSpace(row.String("postal_code")),
		Country:        country,
		IsActive:       isActive,
		OfficeFunction: models.OfficeFunctionOperational,
	}
	if row.Has("region") {
		rid, ce := h.resolveRegion(ctx, row.String("region"))
		if ce != nil {
			return errors.New(ce.Message)
		}
		loc.RegionID = rid
	}
	if lat, ok := row.Float("latitude"); ok {
		v := lat
		loc.Latitude = &v
	}
	if lng, ok := row.Float("longitude"); ok {
		v := lng
		loc.Longitude = &v
	}

	created, err := h.svc.Create(base.NewBaseService().WithContext(ctx), loc)
	if err != nil {
		return err
	}
	// GORM default:true drops false on INSERT without RETURNING in some dialects;
	// persist false explicitly when requested.
	if !isActive {
		created.IsActive = false
		_, err = h.svc.Update(base.NewBaseService().WithContext(ctx), created.ID.String(), created, locationSvc.UpdateFields{})
	}
	return err
}

func (h *locationHandler) Update(ctx context.Context, id string, row importer.Row) (bool, error) {
	var existing models.Location
	if err := h.db.WithContext(ctx).First(&existing, "id = ?", id).Error; err != nil {
		return false, err
	}

	updated := existing
	var sent locationSvc.UpdateFields

	name := strings.TrimSpace(row.String("name"))
	if !strings.EqualFold(existing.Name, name) {
		updated.Name = name
	}
	updated.Address = strings.TrimSpace(row.String("address"))
	updated.City = strings.TrimSpace(row.String("city"))
	if row.Has("province") {
		updated.Province = strings.TrimSpace(row.String("province"))
	}
	if row.Has("postal_code") {
		updated.PostalCode = strings.TrimSpace(row.String("postal_code"))
	}
	if row.Has("country") {
		updated.Country = strings.TrimSpace(row.String("country"))
	}
	if row.Has("region") {
		rid, ce := h.resolveRegion(ctx, row.String("region"))
		if ce != nil {
			return false, errors.New(ce.Message)
		}
		updated.RegionID = rid
		sent.RegionID = true
	}
	if lat, ok := row.Float("latitude"); ok {
		v := lat
		updated.Latitude = &v
		sent.Latitude = true
	}
	if lng, ok := row.Float("longitude"); ok {
		v := lng
		updated.Longitude = &v
		sent.Longitude = true
	}
	if b, ok := row.Bool("is_active"); ok {
		updated.IsActive = b
	}

	// Canonicalize country/province/city before comparing against existing so
	// inputs such as "Surabaya" or "sg" match canonical stored values cleanly.
	if errs := h.checkReferenceNames(&updated.Country, &updated.Province, &updated.City, &existing); len(errs) > 0 {
		return false, errors.New(errs[0].Message)
	}

	changed := updated.Name != existing.Name ||
		updated.Address != existing.Address ||
		updated.City != existing.City ||
		updated.Province != existing.Province ||
		updated.PostalCode != existing.PostalCode ||
		updated.Country != existing.Country ||
		updated.IsActive != existing.IsActive ||
		(sent.RegionID && !uuidPtrEqual(existing.RegionID, updated.RegionID)) ||
		(sent.Latitude && !float64PtrEqual(existing.Latitude, updated.Latitude)) ||
		(sent.Longitude && !float64PtrEqual(existing.Longitude, updated.Longitude))

	if !changed {
		return false, nil
	}
	_, err := h.svc.Update(base.NewBaseService().WithContext(ctx), id, &updated, sent)
	return true, err
}

func float64PtrEqual(a, b *float64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return math.Abs(*a-*b) < 1e-9
}
