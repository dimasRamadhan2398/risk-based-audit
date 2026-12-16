package imports

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"risk-service/models"
	"risk-service/pkg/importer"
	"risk-service/pkg/masterclient"
	"risk-service/services"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	codeDepartmentMasterUnavailable = "DEPARTMENT_MASTER_UNAVAILABLE"
	codeAmbiguousReference          = "AMBIGUOUS_REFERENCE"
	codeInvalidOption               = "INVALID_OPTION"
	codeWeightSumInvalid            = "WEIGHT_SUM_INVALID"
	codeCosoComponentMismatch       = "COSO_COMPONENT_MISMATCH"
)

var rcmControlTypes = []string{"Preventive", "Detective", "Corrective"}
var rcmCosoComponents = []string{"CE", "RA", "CA", "IC", "MA"}

func newRCMSchema(db *gorm.DB, departments masterclient.DepartmentLister, locations masterclient.LocationSource) *importer.Schema {
	h := &rcmHandler{
		db:          db,
		departments: departments,
		locations:   locations,
	}
	return &importer.Schema{
		Module:     "risk.rcm",
		Title:      "Risk & Control Matrix (RCM)",
		Group:      "Risk Profile & Audit Universe",
		Version:    1,
		KeyColumns: []string{"risk_code", "control_code", "year"},
		Roles:      DefaultImportRoles,
		Notes: []string{
			"Kunci alami upsert adalah kombinasi Kode Risiko, Kode Kontrol, dan Tahun Fiskal.",
			"Total Skor Tertimbang (total_weighted_score) dihitung otomatis dari 5 rating (1–5) dan bobotnya (default masing-masing 20% bila semua kolom bobot kosong; jika diisi, total 5 bobot harus tepat 100%).",
			"Departemen wajib sesuai Master Department (kode atau nama); Cabang / Lokasi opsional dari Master Location (kosong = mengikuti cabang risiko terkait jika cocok dengan Corporate Risk Profile).",
			"Komponen COSO (CE/RA/CA/IC/MA) dan Prinsip COSO (P01–P17, pisahkan dengan koma) bersifat opsional. Jika Komponen COSO diisi, minimal satu Prinsip COSO dari komponen tersebut harus dicantumkan.",
		},
		Columns: []importer.Column{
			{
				Key:      "risk_code",
				Header:   "Kode Risiko",
				Aliases:  []string{"Risk Code", "ID Risiko", "Risk ID", "No Risiko"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   50,
				Help:     "Kode identifikasi risiko (maks. 50 karakter).",
				Example:  "FIN-001",
			},
			{
				Key:      "risk_event",
				Header:   "Peristiwa Risiko",
				Aliases:  []string{"Risk Event", "Nama Risiko", "Risk Name", "Risiko", "Event Risiko", "Deskripsi Risiko"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   2000,
				Help:     "Nama atau peristiwa risiko yang dikendalikan.",
				Example:  "Target pendapatan dan laba tidak tercapai",
			},
			{
				Key:      "control_code",
				Header:   "Kode Kontrol",
				Aliases:  []string{"Control Code", "ID Kontrol", "Control ID", "No Kontrol", "Kode Pengendalian"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   50,
				Help:     "Kode unik kontrol (maks. 50 karakter).",
				Example:  "CTL-FIN-01",
			},
			{
				Key:      "control_description",
				Header:   "Deskripsi Kontrol",
				Aliases:  []string{"Control Description", "Uraian Kontrol", "Aktivitas Kontrol", "Control Activity", "Pengendalian", "Deskripsi Pengendalian"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   2000,
				Help:     "Penjelasan detail aktivitas pengendalian internal.",
				Example:  "Review bulanan pencapaian KPI sales dan monitoring piutang usaha.",
			},
			{
				Key:      "control_type",
				Header:   "Tipe Kontrol",
				Aliases:  []string{"Control Type", "Jenis Kontrol", "Tipe Pengendalian", "Jenis Pengendalian"},
				Type:     importer.TypeEnum,
				Required: true,
				Enum:     rcmControlTypes,
				Help:     "Pilih salah satu: Preventive, Detective, atau Corrective.",
				Example:  "Preventive",
			},
			{
				Key:      "control_owner",
				Header:   "Pemilik Kontrol",
				Aliases:  []string{"Control Owner", "Owner", "PIC Kontrol", "PIC", "Penanggung Jawab", "Penanggung Jawab Kontrol"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   100,
				Help:     "Pemilik atau penanggung jawab pelaksanaan kontrol (maks. 100 karakter).",
				Example:  "Finance Manager",
			},
			{
				Key:      "department",
				Header:   "Departemen",
				Aliases:  []string{"Department", "Unit Kerja", "Divisi", "Dept", "Department Name", "Nama Departemen", "Kode Departemen"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   100,
				Help:     "Nama atau kode departemen dari Master Department.",
				Example:  "Finance",
				Options: func(ctx context.Context) ([]string, error) {
					return activeDepartmentOptions(ctx, departments)
				},
			},
			{
				Key:     "branch",
				Header:  "Cabang / Lokasi",
				Aliases: []string{"Branch", "Location", "Lokasi", "Cabang", "Kantor", "Location Name", "Unit Lokasi"},
				Type:    importer.TypeString,
				MaxLen:  100,
				Help:    "Opsional: nama lokasi/cabang aktif dari Master Location (kosong = ikuti cabang risiko terkait).",
				Example: "Head Office",
				Options: func(ctx context.Context) ([]string, error) {
					if locations == nil {
						return nil, nil
					}
					locs, err := locations.ListLocations(ctx)
					if err != nil {
						return nil, nil
					}
					seen := make(map[string]bool, len(locs))
					var out []string
					for _, l := range locs {
						if !l.IsActive {
							continue
						}
						name := strings.TrimSpace(l.Name)
						if name == "" || seen[name] {
							continue
						}
						seen[name] = true
						out = append(out, name)
					}
					sort.Strings(out)
					return out, nil
				},
			},
			{
				Key:      "year",
				Header:   "Tahun Fiskal",
				Aliases:  []string{"Year", "Fiscal Year", "Tahun", "FY", "Periode Tahun"},
				Type:     importer.TypeInt,
				Required: true,
				Min:      numPtr(2000),
				Max:      numPtr(2100),
				Help:     "Tahun fiskal penilaian kontrol (2000–2100).",
				Example:  "2026",
			},
			{
				Key:     "coso_component_code",
				Header:  "Komponen COSO",
				Aliases: []string{"COSO Component", "COSO Component Code", "Kode Komponen COSO", "Komponen COSO 2013", "COSO"},
				Type:    importer.TypeEnum,
				Enum:    rcmCosoComponents,
				Help:    "Opsional: CE, RA, CA, IC, atau MA (wajib cocok dengan minimal satu Prinsip COSO yang dipilih).",
				Example: "CA",
			},
			{
				Key:     "coso_principle_codes",
				Header:  "Prinsip COSO",
				Aliases: []string{"COSO Principles", "COSO Principle Codes", "Kode Prinsip COSO", "Prinsip COSO 2013", "Principles"},
				Type:    importer.TypeString,
				MaxLen:  200,
				Help:    "Opsional: kode prinsip COSO 2013 (P01–P17), pisahkan dengan koma (mis. P10, P12).",
				Example: "P10, P12",
			},
			{
				Key:      "design_rating",
				Header:   "Rating Design Effectiveness",
				Aliases:  []string{"Design Rating", "Design Effectiveness Rating", "Rating Desain", "Nilai Desain", "Peringkat Desain"},
				Type:     importer.TypeInt,
				Required: true,
				Min:      numPtr(1),
				Max:      numPtr(5),
				Help:     "Rating efektivitas desain kontrol (1–5).",
				Example:  "4",
			},
			{
				Key:      "operating_rating",
				Header:   "Rating Operating Effectiveness",
				Aliases:  []string{"Operating Rating", "Operating Effectiveness Rating", "Rating Operasi", "Rating Operasional", "Nilai Operasi"},
				Type:     importer.TypeInt,
				Required: true,
				Min:      numPtr(1),
				Max:      numPtr(5),
				Help:     "Rating efektivitas operasi kontrol (1–5).",
				Example:  "4",
			},
			{
				Key:      "coverage_rating",
				Header:   "Rating Coverage & Completeness",
				Aliases:  []string{"Coverage Rating", "Coverage Completeness Rating", "Rating Kelengkapan", "Rating Coverage", "Nilai Kelengkapan"},
				Type:     importer.TypeInt,
				Required: true,
				Min:      numPtr(1),
				Max:      numPtr(5),
				Help:     "Rating cakupan dan kelengkapan kontrol (1–5).",
				Example:  "3",
			},
			{
				Key:      "timeliness_rating",
				Header:   "Rating Timeliness",
				Aliases:  []string{"Timeliness Rating", "Rating Ketepatan Waktu", "Nilai Ketepatan Waktu", "Rating Waktu"},
				Type:     importer.TypeInt,
				Required: true,
				Min:      numPtr(1),
				Max:      numPtr(5),
				Help:     "Rating ketepatan waktu pelaksanaan kontrol (1–5).",
				Example:  "4",
			},
			{
				Key:      "automation_rating",
				Header:   "Rating Automation & Monitoring",
				Aliases:  []string{"Automation Rating", "Automation Monitoring Rating", "Rating Otomatisasi", "Rating Automasi", "Rating Pemantauan"},
				Type:     importer.TypeInt,
				Required: true,
				Min:      numPtr(1),
				Max:      numPtr(5),
				Help:     "Rating otomatisasi dan pemantauan kontrol (1–5).",
				Example:  "3",
			},
			{
				Key:     "design_weight",
				Header:  "Bobot Design Effectiveness (%)",
				Aliases: []string{"Design Weight", "Design Effectiveness Weight", "Bobot Desain"},
				Type:    importer.TypeDecimal,
				Min:     numPtr(0.0001),
				Max:     numPtr(100),
				Help:    "Opsional (%): default 20 bila semua bobot kosong; jika diisi, total 5 bobot harus 100%.",
				Example: "20",
			},
			{
				Key:     "operating_weight",
				Header:  "Bobot Operating Effectiveness (%)",
				Aliases: []string{"Operating Weight", "Operating Effectiveness Weight", "Bobot Operasi", "Bobot Operasional"},
				Type:    importer.TypeDecimal,
				Min:     numPtr(0.0001),
				Max:     numPtr(100),
				Help:    "Opsional (%): default 20 bila semua bobot kosong; jika diisi, total 5 bobot harus 100%.",
				Example: "20",
			},
			{
				Key:     "coverage_weight",
				Header:  "Bobot Coverage & Completeness (%)",
				Aliases: []string{"Coverage Weight", "Coverage Completeness Weight", "Bobot Kelengkapan", "Bobot Coverage"},
				Type:    importer.TypeDecimal,
				Min:     numPtr(0.0001),
				Max:     numPtr(100),
				Help:    "Opsional (%): default 20 bila semua bobot kosong; jika diisi, total 5 bobot harus 100%.",
				Example: "20",
			},
			{
				Key:     "timeliness_weight",
				Header:  "Bobot Timeliness (%)",
				Aliases: []string{"Timeliness Weight", "Bobot Ketepatan Waktu", "Bobot Waktu"},
				Type:    importer.TypeDecimal,
				Min:     numPtr(0.0001),
				Max:     numPtr(100),
				Help:    "Opsional (%): default 20 bila semua bobot kosong; jika diisi, total 5 bobot harus 100%.",
				Example: "20",
			},
			{
				Key:     "automation_weight",
				Header:  "Bobot Automation & Monitoring (%)",
				Aliases: []string{"Automation Weight", "Automation Monitoring Weight", "Bobot Otomatisasi", "Bobot Automasi", "Bobot Pemantauan"},
				Type:    importer.TypeDecimal,
				Min:     numPtr(0.0001),
				Max:     numPtr(100),
				Help:    "Opsional (%): default 20 bila semua bobot kosong; jika diisi, total 5 bobot harus 100%.",
				Example: "20",
			},
			{
				Key:     "notes",
				Header:  "Catatan",
				Aliases: []string{"Notes", "Note", "Keterangan", "Remarks", "Catatan Evaluasi"},
				Type:    importer.TypeString,
				MaxLen:  2000,
				Help:    "Catatan evaluasi tambahan (opsional, maks. 2000 karakter).",
				Example: "Kontrol berjalan rutin, perlu peningkatan otomatisasi log.",
			},
		},
		Handler: h,
	}
}

type rcmHandler struct {
	db          *gorm.DB
	departments masterclient.DepartmentLister
	locations   masterclient.LocationSource
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

func roundTwoDecimals(v float64) float64 {
	return math.Round(v*100) / 100
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (h *rcmHandler) Find(ctx context.Context, row importer.Row) (string, bool, error) {
	rc := strings.TrimSpace(row.String("risk_code"))
	cc := strings.TrimSpace(row.String("control_code"))
	yr, ok := row.Int("year")
	if rc == "" || cc == "" || !ok {
		return "", false, nil
	}
	var existing models.RiskControlMatrix
	err := h.db.WithContext(ctx).
		Where("LOWER(TRIM(risk_code)) = LOWER(?) AND LOWER(TRIM(control_code)) = LOWER(?) AND year = ?", rc, cc, int(yr)).
		Order("created_at ASC").
		First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return existing.ID.String(), true, nil
}

func activeDepartmentOptions(ctx context.Context, departments masterclient.DepartmentLister) ([]string, error) {
	if departments == nil {
		return nil, nil
	}
	depts, err := departments.ListDepartments(ctx)
	if err != nil {
		return nil, nil
	}
	seen := make(map[string]bool, len(depts))
	var out []string
	for _, d := range depts {
		if !d.IsActive {
			continue
		}
		name := strings.TrimSpace(d.Name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

func resolveMasterDepartment(ctx context.Context, departments masterclient.DepartmentLister, raw string, required bool) (*masterclient.Department, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		if !required {
			return nil, nil
		}
		return nil, &importer.CellError{
			Column:  "department",
			Header:  "Departemen",
			Code:    importer.CodeRequired,
			Message: "A value is required",
			Value:   raw,
		}
	}
	if departments == nil {
		return nil, &importer.CellError{
			Column:  "department",
			Header:  "Departemen",
			Code:    codeDepartmentMasterUnavailable,
			Message: "Department master data is unavailable",
			Value:   raw,
		}
	}
	depts, err := departments.ListDepartments(ctx)
	if err != nil {
		return nil, &importer.CellError{
			Column:  "department",
			Header:  "Departemen",
			Code:    codeDepartmentMasterUnavailable,
			Message: "Department master data is unavailable",
			Value:   raw,
		}
	}

	pickUnique := func(candidates []masterclient.Department) (*masterclient.Department, *importer.CellError) {
		var active, inactive []masterclient.Department
		for _, d := range candidates {
			if d.IsActive {
				active = append(active, d)
			} else {
				inactive = append(inactive, d)
			}
		}
		if len(active) == 1 {
			d := active[0]
			return &d, nil
		}
		if len(active) > 1 {
			return nil, &importer.CellError{
				Column:  "department",
				Header:  "Departemen",
				Code:    codeAmbiguousReference,
				Message: "Department matches multiple active records in Master Department",
				Value:   raw,
			}
		}
		if len(inactive) == 1 {
			d := inactive[0]
			return &d, nil
		}
		if len(inactive) > 1 {
			return nil, &importer.CellError{
				Column:  "department",
				Header:  "Departemen",
				Code:    codeAmbiguousReference,
				Message: "Department matches multiple records in Master Department",
				Value:   raw,
			}
		}
		return nil, nil
	}

	if id, err := uuid.Parse(trimmed); err == nil && id != uuid.Nil {
		for i := range depts {
			if depts[i].ID == id {
				d := depts[i]
				return &d, nil
			}
		}
		return nil, &importer.CellError{
			Column:  "department",
			Header:  "Departemen",
			Code:    codeReferenceNotFound,
			Message: "Department not found in Master Department",
			Value:   raw,
		}
	}

	var codeMatches []masterclient.Department
	for _, d := range depts {
		if strings.TrimSpace(d.Code) != "" && strings.EqualFold(strings.TrimSpace(d.Code), trimmed) {
			codeMatches = append(codeMatches, d)
		}
	}
	if len(codeMatches) > 0 {
		if d, ce := pickUnique(codeMatches); d != nil || ce != nil {
			return d, ce
		}
	}

	wantName := services.NormalizeDepartmentName(trimmed)
	var nameMatches []masterclient.Department
	for _, d := range depts {
		if services.NormalizeDepartmentName(d.Name) == wantName {
			nameMatches = append(nameMatches, d)
		}
	}
	if len(nameMatches) > 0 {
		if d, ce := pickUnique(nameMatches); d != nil || ce != nil {
			return d, ce
		}
	}

	return nil, &importer.CellError{
		Column:  "department",
		Header:  "Departemen",
		Code:    codeReferenceNotFound,
		Message: "Department not found in Master Department",
		Value:   raw,
	}
}

func (h *rcmHandler) resolveDepartment(ctx context.Context, raw string) (*masterclient.Department, *importer.CellError) {
	return resolveMasterDepartment(ctx, h.departments, raw, true)
}

func (h *rcmHandler) resolveBranch(ctx context.Context, raw string, existingLocID *uuid.UUID) (*masterclient.Location, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	if h.locations == nil {
		return nil, &importer.CellError{
			Column:  "branch",
			Header:  "Cabang / Lokasi",
			Code:    codeLocationMasterUnavailable,
			Message: "Location master data is unavailable",
			Value:   raw,
		}
	}
	locs, err := h.locations.ListLocations(ctx)
	if err != nil {
		return nil, &importer.CellError{
			Column:  "branch",
			Header:  "Cabang / Lokasi",
			Code:    codeLocationMasterUnavailable,
			Message: "Location master data is unavailable",
			Value:   raw,
		}
	}

	isAllowed := func(loc masterclient.Location) bool {
		if loc.IsActive {
			return true
		}
		return existingLocID != nil && *existingLocID == loc.ID
	}

	if parsed, err := uuid.Parse(trimmed); err == nil && parsed != uuid.Nil {
		for i := range locs {
			if locs[i].ID == parsed && isAllowed(locs[i]) {
				loc := locs[i]
				return &loc, nil
			}
		}
		return nil, &importer.CellError{
			Column:  "branch",
			Header:  "Cabang / Lokasi",
			Code:    codeReferenceNotFound,
			Message: "Branch/location not found or inactive in Master Location",
			Value:   raw,
		}
	}

	want := normalizeBranchName(trimmed)
	var matched *masterclient.Location
	for i := range locs {
		if normalizeBranchName(locs[i].Name) == want {
			if locs[i].IsActive {
				loc := locs[i]
				matched = &loc
				break
			}
			if matched == nil && isAllowed(locs[i]) {
				loc := locs[i]
				matched = &loc
			}
		}
	}
	if matched != nil {
		return matched, nil
	}

	return nil, &importer.CellError{
		Column:  "branch",
		Header:  "Cabang / Lokasi",
		Code:    codeReferenceNotFound,
		Message: "Branch/location not found or inactive in Master Location",
		Value:   raw,
	}
}

var rcmWeightKeys = [5]string{
	"design_weight",
	"operating_weight",
	"coverage_weight",
	"timeliness_weight",
	"automation_weight",
}

func resolveWeights(row importer.Row, existing *models.RiskControlMatrix) ([5]float64, *importer.CellError) {
	existingOrDefault := func() [5]float64 {
		if existing == nil {
			return [5]float64{20, 20, 20, 20, 20}
		}
		w := [5]float64{
			existing.DesignEffectivenessWeight,
			existing.OperatingEffectivenessWeight,
			existing.CoverageCompletenessWeight,
			existing.TimelinessWeight,
			existing.AutomationMonitoringWeight,
		}
		for i := range w {
			if w[i] <= 0 {
				w[i] = 20
			}
		}
		return w
	}

	suppliedCount := 0
	for _, k := range rcmWeightKeys {
		if row.Has(k) {
			suppliedCount++
		}
	}
	if suppliedCount == 0 {
		return existingOrDefault(), nil
	}

	var w [5]float64
	if existing != nil {
		w = existingOrDefault()
	}
	for i, k := range rcmWeightKeys {
		if v, ok := row.Float(k); ok {
			w[i] = v
		}
	}

	if suppliedCount == 5 {
		rawSum := w[0] + w[1] + w[2] + w[3] + w[4]
		allFractional := true
		for i := range w {
			if w[i] <= 0 || w[i] > 1.0 {
				allFractional = false
				break
			}
		}
		if allFractional && math.Abs(rawSum-1.0) <= 0.001 {
			for i := range w {
				w[i] *= 100.0
			}
		}
	}

	var sum float64
	for i := range w {
		w[i] = roundTwoDecimals(w[i])
		sum += w[i]
		if w[i] <= 0 {
			return w, &importer.CellError{
				Column:  "design_weight",
				Header:  "Bobot Design Effectiveness (%)",
				Code:    codeWeightSumInvalid,
				Message: "All 5 control weights must be > 0 and sum to 100%",
			}
		}
	}
	if math.Abs(sum-100.0) > 0.01 {
		return w, &importer.CellError{
			Column:  "design_weight",
			Header:  "Bobot Design Effectiveness (%)",
			Code:    codeWeightSumInvalid,
			Message: fmt.Sprintf("Total of 5 control weights is %.2f%%, must equal 100%%", sum),
		}
	}
	return w, nil
}

type cosoResolveResult struct {
	componentCode *string
	principleIDs  []uuid.UUID
	codes         []string
	tagsChanged   bool
}

func normalizeCosoPrincipleToken(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	if len(s) == 2 && s[0] == 'P' && s[1] >= '1' && s[1] <= '9' {
		return "P0" + s[1:]
	}
	return s
}

func (h *rcmHandler) resolveCoso(ctx context.Context, row importer.Row, existing *models.RiskControlMatrix, existingCodes []string) (cosoResolveResult, []importer.CellError, error) {
	hasComp := row.Has("coso_component_code")
	hasPrin := row.Has("coso_principle_codes")

	var res cosoResolveResult
	if existing != nil {
		res.componentCode = existing.CosoComponentCode
		res.codes = append([]string(nil), existingCodes...)
	} else {
		res.codes = []string{}
	}

	if !hasComp && !hasPrin {
		return res, nil, nil
	}

	var comps []models.CosoComponent
	if err := h.db.WithContext(ctx).Where("framework = ?", models.CosoFramework2013).Find(&comps).Error; err != nil {
		return res, nil, err
	}
	var prins []models.CosoPrinciple
	if err := h.db.WithContext(ctx).Where("framework = ?", models.CosoFramework2013).Find(&prins).Error; err != nil {
		return res, nil, err
	}
	compSet := make(map[string]bool, len(comps))
	for _, c := range comps {
		compSet[strings.ToUpper(strings.TrimSpace(c.Code))] = true
	}
	prinMap := make(map[string]models.CosoPrinciple, len(prins))
	for _, p := range prins {
		prinMap[strings.ToUpper(strings.TrimSpace(p.Code))] = p
	}

	var errs []importer.CellError

	if hasPrin {
		res.tagsChanged = true
		had := make(map[string]bool, len(existingCodes))
		for _, c := range existingCodes {
			had[strings.ToUpper(strings.TrimSpace(c))] = true
		}

		rawStr := strings.ReplaceAll(row.String("coso_principle_codes"), ";", ",")
		parts := strings.Split(rawStr, ",")
		seen := map[string]bool{}
		var unknown []string
		var valid []models.CosoPrinciple
		for _, p := range parts {
			code := normalizeCosoPrincipleToken(p)
			if code == "" || seen[code] {
				continue
			}
			seen[code] = true
			pr, ok := prinMap[code]
			if !ok || (!pr.IsActive && !had[code]) {
				unknown = append(unknown, code)
				continue
			}
			valid = append(valid, pr)
		}
		if len(unknown) > 0 {
			sort.Strings(unknown)
			errs = append(errs, importer.CellError{
				Column:  "coso_principle_codes",
				Header:  "Prinsip COSO",
				Code:    codeInvalidOption,
				Message: "Unknown or inactive COSO principle(s): " + strings.Join(unknown, ", "),
				Value:   row.String("coso_principle_codes"),
			})
		} else {
			sort.SliceStable(valid, func(i, j int) bool {
				if valid[i].Number != valid[j].Number {
					return valid[i].Number < valid[j].Number
				}
				return valid[i].Code < valid[j].Code
			})
			res.codes = make([]string, 0, len(valid))
			res.principleIDs = make([]uuid.UUID, 0, len(valid))
			for _, v := range valid {
				res.codes = append(res.codes, v.Code)
				res.principleIDs = append(res.principleIDs, v.ID)
			}
		}
	}

	if hasComp {
		comp := strings.ToUpper(strings.TrimSpace(row.String("coso_component_code")))
		if comp != "" {
			if !compSet[comp] {
				errs = append(errs, importer.CellError{
					Column:  "coso_component_code",
					Header:  "Komponen COSO",
					Code:    importer.CodeInvalidEnum,
					Message: fmt.Sprintf("Unknown COSO component %q", comp),
					Value:   row.String("coso_component_code"),
				})
			} else {
				res.componentCode = &comp
			}
		}
	}

	if res.componentCode != nil && len(errs) == 0 {
		matched := false
		for _, code := range res.codes {
			if p, ok := prinMap[code]; ok && p.ComponentCode == *res.componentCode {
				matched = true
				break
			}
		}
		if !matched {
			errs = append(errs, importer.CellError{
				Column:  "coso_component_code",
				Header:  "Komponen COSO",
				Code:    codeCosoComponentMismatch,
				Message: fmt.Sprintf("Primary COSO component %s must match at least one tagged COSO principle", *res.componentCode),
				Value:   *res.componentCode,
			})
		}
	}

	return res, errs, nil
}

func (h *rcmHandler) resolveLinkedRisk(ctx context.Context, riskEvent string, loc *masterclient.Location, year int) (*uuid.UUID, int, int) {
	const defaultInherent = 20
	const defaultResidual = 8

	ev := strings.TrimSpace(riskEvent)
	if ev == "" {
		return nil, defaultInherent, defaultResidual
	}

	var candidates []models.RiskRegister
	err := h.db.WithContext(ctx).
		Model(&models.RiskRegister{}).
		Joins("JOIN risk_profile p ON p.id = risk_register.profile_id AND p.deleted_at IS NULL").
		Where("LOWER(TRIM(risk_register.risk_event)) = LOWER(?)", ev).
		Order("risk_register.created_at ASC").
		Preload("Profile").
		Preload("Assessments").
		Find(&candidates).Error
	if err != nil || len(candidates) == 0 {
		return nil, defaultInherent, defaultResidual
	}

	var matched []models.RiskRegister
	if loc != nil {
		for _, c := range candidates {
			if profileMatchesLocation(c.Profile, loc) {
				matched = append(matched, c)
			}
		}
	} else {
		matched = candidates
	}

	if len(matched) != 1 {
		return nil, defaultInherent, defaultResidual
	}

	reg := matched[0]
	inh, res := defaultInherent, defaultResidual
	if reg.InherentScore > 0 {
		inh = reg.InherentScore
	}
	if reg.ResidualScore > 0 {
		res = reg.ResidualScore
	}
	for _, a := range reg.Assessments {
		if a.Year == year {
			if q1 := a.ImpactQ1 * a.LikelihoodQ1; q1 > 0 {
				inh = q1
			}
			if q4 := a.ImpactQ4 * a.LikelihoodQ4; q4 > 0 {
				res = q4
			}
			break
		}
	}

	id := reg.ID
	return &id, inh, res
}

func (h *rcmHandler) loadExisting(ctx context.Context, row importer.Row) (*models.RiskControlMatrix, []string, error) {
	id, found, err := h.Find(ctx, row)
	if err != nil || !found {
		return nil, nil, err
	}
	var existing models.RiskControlMatrix
	if err := h.db.WithContext(ctx).First(&existing, "id = ?", id).Error; err != nil {
		return nil, nil, err
	}
	tags, err := services.LoadRCMPrincipleCodes(h.db.WithContext(ctx), []uuid.UUID{existing.ID})
	if err != nil {
		return nil, nil, err
	}
	codes := tags[existing.ID]
	sort.Strings(codes)
	return &existing, codes, nil
}

func (h *rcmHandler) Validate(ctx context.Context, row importer.Row, exists bool) []importer.CellError {
	var errs []importer.CellError

	for _, req := range []struct {
		key, header string
	}{
		{"risk_code", "Kode Risiko"},
		{"risk_event", "Peristiwa Risiko"},
		{"control_code", "Kode Kontrol"},
		{"control_description", "Deskripsi Kontrol"},
		{"control_owner", "Pemilik Kontrol"},
		{"department", "Departemen"},
	} {
		if strings.TrimSpace(row.String(req.key)) == "" {
			errs = append(errs, importer.CellError{
				Column:  req.key,
				Header:  req.header,
				Code:    importer.CodeRequired,
				Message: "A value is required",
				Value:   row.String(req.key),
			})
		}
	}

	var existing *models.RiskControlMatrix
	var existingCodes []string
	if exists {
		var err error
		existing, existingCodes, err = h.loadExisting(ctx, row)
		if err != nil {
			errs = append(errs, importer.CellError{
				Code:    importer.CodeRowFailed,
				Message: err.Error(),
			})
			return errs
		}
	}

	if strings.TrimSpace(row.String("department")) != "" {
		if _, ce := h.resolveDepartment(ctx, row.String("department")); ce != nil {
			errs = append(errs, *ce)
		}
	}

	if row.Has("branch") {
		var existingLocID *uuid.UUID
		if existing != nil {
			existingLocID = existing.LocationID
		}
		if _, ce := h.resolveBranch(ctx, row.String("branch"), existingLocID); ce != nil {
			errs = append(errs, *ce)
		}
	}

	if _, ce := resolveWeights(row, existing); ce != nil {
		errs = append(errs, *ce)
	}

	if _, cosoErrs, err := h.resolveCoso(ctx, row, existing, existingCodes); err != nil {
		errs = append(errs, importer.CellError{
			Column:  "coso_component_code",
			Header:  "Komponen COSO",
			Code:    importer.CodeRowFailed,
			Message: err.Error(),
		})
	} else if len(cosoErrs) > 0 {
		errs = append(errs, cosoErrs...)
	}

	return errs
}

func writeRCMTags(tx *gorm.DB, rcmID uuid.UUID, principleIDs []uuid.UUID, replace bool) error {
	if replace {
		if err := tx.Where("rcm_id = ?", rcmID).Delete(&models.RcmCosoPrinciple{}).Error; err != nil {
			return err
		}
	}
	if len(principleIDs) == 0 {
		return nil
	}
	now := time.Now()
	rows := make([]models.RcmCosoPrinciple, 0, len(principleIDs))
	for _, pid := range principleIDs {
		rows = append(rows, models.RcmCosoPrinciple{
			RcmID:       rcmID,
			PrincipleID: pid,
			CreatedAt:   now,
		})
	}
	return tx.Omit(clause.Associations).Create(&rows).Error
}

func (h *rcmHandler) Create(ctx context.Context, row importer.Row) error {
	dept, ce := h.resolveDepartment(ctx, row.String("department"))
	if ce != nil {
		return errors.New(ce.Message)
	}

	var loc *masterclient.Location
	if row.Has("branch") {
		resolved, ce := h.resolveBranch(ctx, row.String("branch"), nil)
		if ce != nil {
			return errors.New(ce.Message)
		}
		loc = resolved
	}

	weights, ce := resolveWeights(row, nil)
	if ce != nil {
		return errors.New(ce.Message)
	}

	cosoRes, cosoErrs, err := h.resolveCoso(ctx, row, nil, nil)
	if err != nil {
		return err
	}
	if len(cosoErrs) > 0 {
		return errors.New(cosoErrs[0].Message)
	}

	yr64, _ := row.Int("year")
	year := int(yr64)
	desR, _ := row.Int("design_rating")
	opR, _ := row.Int("operating_rating")
	covR, _ := row.Int("coverage_rating")
	timeR, _ := row.Int("timeliness_rating")
	autoR, _ := row.Int("automation_rating")

	riskEvent := strings.TrimSpace(row.String("risk_event"))
	riskID, inherent, residual := h.resolveLinkedRisk(ctx, riskEvent, loc, year)

	deptID := dept.ID
	item := models.RiskControlMatrix{
		ID:                           uuid.New(),
		RiskID:                       riskID,
		RiskCode:                     truncateRunes(strings.TrimSpace(row.String("risk_code")), 50),
		RiskEvent:                    riskEvent,
		ControlCode:                  truncateRunes(strings.TrimSpace(row.String("control_code")), 50),
		ControlDescription:           strings.TrimSpace(row.String("control_description")),
		ControlType:                  row.String("control_type"),
		ControlOwner:                 truncateRunes(strings.TrimSpace(row.String("control_owner")), 100),
		Department:                   truncateRunes(strings.TrimSpace(dept.Name), 100),
		DepartmentID:                 &deptID,
		Year:                         year,
		CosoComponentCode:            cosoRes.componentCode,
		DesignEffectivenessWeight:    weights[0],
		DesignEffectivenessRating:    int(desR),
		OperatingEffectivenessWeight: weights[1],
		OperatingEffectivenessRating: int(opR),
		CoverageCompletenessWeight:   weights[2],
		CoverageCompletenessRating:   int(covR),
		TimelinessWeight:             weights[3],
		TimelinessRating:             int(timeR),
		AutomationMonitoringWeight:   weights[4],
		AutomationMonitoringRating:   int(autoR),
		InherentRisk:                 inherent,
		ResidualRisk:                 residual,
		Notes:                        strings.TrimSpace(row.String("notes")),
	}
	if loc != nil {
		locID := loc.ID
		item.LocationID = &locID
	}
	item.CalculateWeightedScore()

	return h.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit(clause.Associations).Create(&item).Error; err != nil {
			return err
		}
		return writeRCMTags(tx, item.ID, cosoRes.principleIDs, false)
	})
}

func (h *rcmHandler) Update(ctx context.Context, id string, row importer.Row) (bool, error) {
	rcmID, err := uuid.Parse(id)
	if err != nil {
		return false, err
	}
	var existing models.RiskControlMatrix
	if err := h.db.WithContext(ctx).First(&existing, "id = ?", rcmID).Error; err != nil {
		return false, err
	}
	tags, err := services.LoadRCMPrincipleCodes(h.db.WithContext(ctx), []uuid.UUID{existing.ID})
	if err != nil {
		return false, err
	}
	existingCodes := append([]string(nil), tags[existing.ID]...)
	sort.Strings(existingCodes)

	dept, ce := h.resolveDepartment(ctx, row.String("department"))
	if ce != nil {
		return false, errors.New(ce.Message)
	}

	var loc *masterclient.Location
	locIDPtr := existing.LocationID
	if row.Has("branch") {
		resolved, ce := h.resolveBranch(ctx, row.String("branch"), existing.LocationID)
		if ce != nil {
			return false, errors.New(ce.Message)
		}
		loc = resolved
		if loc != nil {
			lid := loc.ID
			locIDPtr = &lid
		} else {
			locIDPtr = nil
		}
	} else if existing.LocationID != nil && h.locations != nil {
		if locs, lerr := h.locations.ListLocations(ctx); lerr == nil {
			for i := range locs {
				if locs[i].ID == *existing.LocationID {
					l := locs[i]
					loc = &l
					break
				}
			}
		}
	}

	weights, ce := resolveWeights(row, &existing)
	if ce != nil {
		return false, errors.New(ce.Message)
	}

	cosoRes, cosoErrs, err := h.resolveCoso(ctx, row, &existing, existingCodes)
	if err != nil {
		return false, err
	}
	if len(cosoErrs) > 0 {
		return false, errors.New(cosoErrs[0].Message)
	}

	riskCode := truncateRunes(strings.TrimSpace(row.String("risk_code")), 50)
	if strings.EqualFold(strings.TrimSpace(existing.RiskCode), riskCode) {
		riskCode = strings.TrimSpace(existing.RiskCode)
	}
	controlCode := truncateRunes(strings.TrimSpace(row.String("control_code")), 50)
	if strings.EqualFold(strings.TrimSpace(existing.ControlCode), controlCode) {
		controlCode = strings.TrimSpace(existing.ControlCode)
	}

	riskEvent := strings.TrimSpace(row.String("risk_event"))
	controlDesc := strings.TrimSpace(row.String("control_description"))
	controlType := row.String("control_type")
	controlOwner := truncateRunes(strings.TrimSpace(row.String("control_owner")), 100)
	deptName := truncateRunes(strings.TrimSpace(dept.Name), 100)
	yr64, _ := row.Int("year")
	year := int(yr64)

	desR, _ := row.Int("design_rating")
	opR, _ := row.Int("operating_rating")
	covR, _ := row.Int("coverage_rating")
	timeR, _ := row.Int("timeliness_rating")
	autoR, _ := row.Int("automation_rating")

	notes := existing.Notes
	if row.Has("notes") {
		notes = strings.TrimSpace(row.String("notes"))
	}

	riskID := existing.RiskID
	inherent := existing.InherentRisk
	residual := existing.ResidualRisk
	if !strings.EqualFold(strings.TrimSpace(existing.RiskEvent), riskEvent) || existing.RiskID == nil {
		linkedID, inh, res := h.resolveLinkedRisk(ctx, riskEvent, loc, year)
		if linkedID != nil {
			riskID = linkedID
			inherent = inh
			residual = res
		} else if !strings.EqualFold(strings.TrimSpace(existing.RiskEvent), riskEvent) {
			riskID = nil
			inherent = inh
			residual = res
		}
	}

	sortedNewCodes := append([]string(nil), cosoRes.codes...)
	sort.Strings(sortedNewCodes)

	cand := existing
	deptID := dept.ID
	cand.RiskID = riskID
	cand.RiskCode = riskCode
	cand.RiskEvent = riskEvent
	cand.ControlCode = controlCode
	cand.ControlDescription = controlDesc
	cand.ControlType = controlType
	cand.ControlOwner = controlOwner
	cand.Department = deptName
	cand.DepartmentID = &deptID
	cand.LocationID = locIDPtr
	cand.Year = year
	cand.CosoComponentCode = cosoRes.componentCode
	cand.DesignEffectivenessWeight = weights[0]
	cand.DesignEffectivenessRating = int(desR)
	cand.OperatingEffectivenessWeight = weights[1]
	cand.OperatingEffectivenessRating = int(opR)
	cand.CoverageCompletenessWeight = weights[2]
	cand.CoverageCompletenessRating = int(covR)
	cand.TimelinessWeight = weights[3]
	cand.TimelinessRating = int(timeR)
	cand.AutomationMonitoringWeight = weights[4]
	cand.AutomationMonitoringRating = int(autoR)
	cand.InherentRisk = inherent
	cand.ResidualRisk = residual
	cand.Notes = notes
	cand.CalculateWeightedScore()

	uuidPtrEq := func(a, b *uuid.UUID) bool {
		if a == nil && b == nil {
			return true
		}
		if a == nil || b == nil {
			return false
		}
		return *a == *b
	}
	strPtrEq := func(a, b *string) bool {
		if a == nil && b == nil {
			return true
		}
		if a == nil || b == nil {
			return false
		}
		return *a == *b
	}

	unchanged := uuidPtrEq(existing.RiskID, cand.RiskID) &&
		existing.RiskCode == cand.RiskCode &&
		existing.RiskEvent == cand.RiskEvent &&
		existing.ControlCode == cand.ControlCode &&
		existing.ControlDescription == cand.ControlDescription &&
		existing.ControlType == cand.ControlType &&
		existing.ControlOwner == cand.ControlOwner &&
		existing.Department == cand.Department &&
		uuidPtrEq(existing.DepartmentID, cand.DepartmentID) &&
		uuidPtrEq(existing.LocationID, cand.LocationID) &&
		existing.Year == cand.Year &&
		strPtrEq(existing.CosoComponentCode, cand.CosoComponentCode) &&
		stringSlicesEqual(existingCodes, sortedNewCodes) &&
		roundTwoDecimals(existing.DesignEffectivenessWeight) == roundTwoDecimals(cand.DesignEffectivenessWeight) &&
		existing.DesignEffectivenessRating == cand.DesignEffectivenessRating &&
		roundTwoDecimals(existing.OperatingEffectivenessWeight) == roundTwoDecimals(cand.OperatingEffectivenessWeight) &&
		existing.OperatingEffectivenessRating == cand.OperatingEffectivenessRating &&
		roundTwoDecimals(existing.CoverageCompletenessWeight) == roundTwoDecimals(cand.CoverageCompletenessWeight) &&
		existing.CoverageCompletenessRating == cand.CoverageCompletenessRating &&
		roundTwoDecimals(existing.TimelinessWeight) == roundTwoDecimals(cand.TimelinessWeight) &&
		existing.TimelinessRating == cand.TimelinessRating &&
		roundTwoDecimals(existing.AutomationMonitoringWeight) == roundTwoDecimals(cand.AutomationMonitoringWeight) &&
		existing.AutomationMonitoringRating == cand.AutomationMonitoringRating &&
		roundTwoDecimals(existing.TotalWeightedScore) == roundTwoDecimals(cand.TotalWeightedScore) &&
		existing.InherentRisk == cand.InherentRisk &&
		existing.ResidualRisk == cand.ResidualRisk &&
		existing.Notes == cand.Notes
	if unchanged {
		return false, nil
	}

	if err := h.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit(clause.Associations).Save(&cand).Error; err != nil {
			return err
		}
		if !cosoRes.tagsChanged {
			return nil
		}
		return writeRCMTags(tx, cand.ID, cosoRes.principleIDs, true)
	}); err != nil {
		return false, err
	}
	return true, nil
}
