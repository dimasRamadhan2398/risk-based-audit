package imports

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"risk-service/models"
	"risk-service/pkg/importer"
	"risk-service/pkg/masterclient"
	"risk-service/repositories"
	"risk-service/services"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	codeEmployeeMasterUnavailable = "EMPLOYEE_MASTER_UNAVAILABLE"
	codeInvalidDateRange          = "INVALID_DATE_RANGE"
)

func newRiskMitigationSchema(
	db *gorm.DB,
	svc services.IMitigationService,
	departments masterclient.DepartmentLister,
	employees masterclient.EmployeeLister,
) *importer.Schema {
	if svc == nil && db != nil {
		svc = services.NewMitigationService(repositories.NewMitigationRepository(db))
	}
	h := &riskMitigationHandler{
		db:          db,
		svc:         svc,
		departments: departments,
		employees:   employees,
	}
	return &importer.Schema{
		Module:     "risk.mitigation",
		Title:      "Risk Mitigation",
		Group:      "Risk Profile & Audit Universe",
		Version:    1,
		KeyColumns: []string{"risk_event", "mitigation_plan"},
		Roles:      DefaultImportRoles,
		Notes: []string{
			"Kunci alami upsert adalah kombinasi Nama / Peristiwa Risiko (atau UUID Risiko bila terdapat nama yang sama) dan Rencana Mitigasi.",
			"Nama Supervisor dan PIC dicocokkan terhadap Master Employee aktif (bisa diisi Nama Lengkap, Kode Karyawan seperti EMP-001, Email, atau format \"Nama (Kode)\"); Unit Penanggung Jawab dicocokkan terhadap Master Department aktif.",
			"Jadwal monitoring (mingguan jika durasi < 60 hari, bulanan jika >= 60 hari) dibuat otomatis dari Tanggal Mulai dan Tanggal Selesai. Saat pembaruan tanpa mengubah tanggal, progres monitoring yang sudah dicentang tetap dipertahankan.",
		},
		Columns: []importer.Column{
			{
				Key:      "risk_event",
				Header:   "Nama / Peristiwa Risiko",
				Aliases:  []string{"Risk Event", "Nama Risiko", "Peristiwa Risiko", "Risk Name", "Risk", "Risk ID", "ID Risiko"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   2000,
				Help:     "Nama peristiwa risiko (atau UUID jika beberapa entri memiliki nama yang sama) dari Corporate Risk Profile.",
				Example:  "Kegagalan sistem pembayaran inti",
				Options: func(ctx context.Context) ([]string, error) {
					if db == nil {
						return nil, nil
					}
					var regs []models.RiskRegister
					if err := db.WithContext(ctx).
						Model(&models.RiskRegister{}).
						Joins("JOIN risk_profile p ON p.id = risk_register.profile_id AND p.deleted_at IS NULL").
						Order("risk_register.risk_event ASC").
						Find(&regs).Error; err != nil {
						return nil, err
					}
					seen := make(map[string]bool, len(regs))
					out := make([]string, 0, len(regs))
					for _, r := range regs {
						n := strings.TrimSpace(r.RiskEvent)
						if n == "" || seen[n] {
							continue
						}
						seen[n] = true
						out = append(out, n)
					}
					sort.Strings(out)
					return out, nil
				},
			},
			{
				Key:      "mitigation_plan",
				Header:   "Rencana Mitigasi",
				Aliases:  []string{"Mitigation Plan", "Action Plan", "Rencana Aksi", "Mitigasi", "Mitigation", "Plan", "Rencana Penanganan", "Tindak Lanjut"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   4000,
				Help:     "Deskripsi rencana mitigasi atau tindak lanjut pengendalian risiko.",
				Example:  "Implementasi failover router otomatis di seluruh cabang utama",
			},
			{
				Key:      "supervisor",
				Header:   "Supervisor",
				Aliases:  []string{"Atasan", "Pengawas", "Reviewer", "Supervisor Name", "Nama Supervisor", "Manager"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   200,
				Help:     "Nama lengkap, Kode Karyawan, atau format \"Nama (Kode)\" karyawan aktif dari Master Employee.",
				Example:  "Budi Hartanto (EMP-001)",
				Options: func(ctx context.Context) ([]string, error) {
					return activeEmployeeOptions(ctx, employees)
				},
			},
			{
				Key:      "pic",
				Header:   "PIC",
				Aliases:  []string{"Person In Charge", "Penanggung Jawab", "Owner", "PIC Name", "Nama PIC", "Pelaksana"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   200,
				Help:     "Nama lengkap, Kode Karyawan, atau format \"Nama (Kode)\" penanggung jawab aktif dari Master Employee.",
				Example:  "Carolina Wijaya (EMP-002)",
				Options: func(ctx context.Context) ([]string, error) {
					return activeEmployeeOptions(ctx, employees)
				},
			},
			{
				Key:      "unit_in_charge",
				Header:   "Unit Penanggung Jawab",
				Aliases:  []string{"Unit In Charge", "Division In Charge", "Divisi Penanggung Jawab", "Departemen", "Department", "Unit Kerja", "Divisi", "Dept", "Unit"},
				Type:     importer.TypeString,
				Required: true,
				MaxLen:   200,
				Help:     "Nama atau kode departemen aktif dari Master Department.",
				Example:  "Finance (DEPT-FIN)",
				Options: func(ctx context.Context) ([]string, error) {
					return activeDepartmentDisplayOptions(ctx, departments)
				},
			},
			{
				Key:      "start_date",
				Header:   "Tanggal Mulai",
				Aliases:  []string{"Start Date", "Mulai", "Tgl Mulai", "Tanggal Awal", "Start", "Period Start"},
				Type:     importer.TypeDate,
				Required: true,
				Help:     "Tanggal mulai pelaksanaan rencana mitigasi (yyyy-mm-dd atau sel tanggal Excel).",
				Example:  "2026-01-15",
			},
			{
				Key:      "end_date",
				Header:   "Tanggal Selesai",
				Aliases:  []string{"End Date", "Selesai", "Tgl Selesai", "Tanggal Akhir", "Target Date", "Due Date", "Batas Waktu", "Target Selesai", "End"},
				Type:     importer.TypeDate,
				Required: true,
				Help:     "Tanggal target selesai (>= Tanggal Mulai).",
				Example:  "2026-06-30",
			},
			{
				Key:     "notes",
				Header:  "Catatan",
				Aliases: []string{"Notes", "Note", "Keterangan", "Remarks", "Deskripsi Tambahan"},
				Type:    importer.TypeString,
				MaxLen:  2000,
				Help:    "Opsional: catatan tambahan pelaksanaan mitigasi (kosong saat pembaruan mempertahankan catatan sebelumnya).",
				Example: "Prioritas Q1–Q2 2026",
			},
		},
		Handler: h,
	}
}

type riskMitigationHandler struct {
	db          *gorm.DB
	svc         services.IMitigationService
	departments masterclient.DepartmentLister
	employees   masterclient.EmployeeLister
}

func formatEmployeeDisplay(emp masterclient.Employee) string {
	name := strings.TrimSpace(emp.FullName)
	code := strings.TrimSpace(emp.Code)
	if code != "" && name != "" {
		return fmt.Sprintf("%s (%s)", name, code)
	}
	if name != "" {
		return name
	}
	return code
}

func formatDepartmentDisplay(dept masterclient.Department) string {
	name := strings.TrimSpace(dept.Name)
	code := strings.TrimSpace(dept.Code)
	if code != "" && name != "" {
		return fmt.Sprintf("%s (%s)", name, code)
	}
	if name != "" {
		return name
	}
	return code
}

func activeEmployeeOptions(ctx context.Context, employees masterclient.EmployeeLister) ([]string, error) {
	if employees == nil {
		return nil, nil
	}
	list, err := employees.ListEmployees(ctx)
	if err != nil {
		return nil, nil
	}
	seen := make(map[string]bool, len(list))
	out := make([]string, 0, len(list))
	for _, e := range list {
		if !e.IsActive {
			continue
		}
		disp := formatEmployeeDisplay(e)
		if disp == "" || seen[disp] {
			continue
		}
		seen[disp] = true
		out = append(out, disp)
	}
	sort.Strings(out)
	return out, nil
}

func activeDepartmentDisplayOptions(ctx context.Context, departments masterclient.DepartmentLister) ([]string, error) {
	if departments == nil {
		return nil, nil
	}
	depts, err := departments.ListDepartments(ctx)
	if err != nil {
		return nil, nil
	}
	seen := make(map[string]bool, len(depts))
	out := make([]string, 0, len(depts))
	for _, d := range depts {
		if !d.IsActive {
			continue
		}
		disp := formatDepartmentDisplay(d)
		if disp == "" || seen[disp] {
			continue
		}
		seen[disp] = true
		out = append(out, disp)
	}
	sort.Strings(out)
	return out, nil
}

func (h *riskMitigationHandler) resolveRiskRegister(ctx context.Context, rawRisk string) (*models.RiskRegister, *importer.CellError) {
	trimmedRisk := strings.TrimSpace(rawRisk)
	if trimmedRisk == "" {
		return nil, &importer.CellError{
			Column:  "risk_event",
			Header:  "Nama / Peristiwa Risiko",
			Code:    importer.CodeRequired,
			Message: "A value is required",
			Value:   rawRisk,
		}
	}

	if parsedID, err := uuid.Parse(trimmedRisk); err == nil && parsedID != uuid.Nil {
		var reg models.RiskRegister
		qErr := h.db.WithContext(ctx).
			Model(&models.RiskRegister{}).
			Joins("JOIN risk_profile p ON p.id = risk_register.profile_id AND p.deleted_at IS NULL").
			Preload("Profile").
			First(&reg, "risk_register.id = ?", parsedID).Error
		if errors.Is(qErr, gorm.ErrRecordNotFound) {
			return nil, &importer.CellError{
				Column:  "risk_event",
				Header:  "Nama / Peristiwa Risiko",
				Code:    codeReferenceNotFound,
				Message: "Referenced risk was not found in Corporate Risk Profile",
				Value:   rawRisk,
			}
		}
		if qErr != nil {
			return nil, &importer.CellError{
				Column:  "risk_event",
				Header:  "Nama / Peristiwa Risiko",
				Code:    importer.CodeRowFailed,
				Message: qErr.Error(),
				Value:   rawRisk,
			}
		}
		return &reg, nil
	}

	var candidates []models.RiskRegister
	if err := h.db.WithContext(ctx).
		Model(&models.RiskRegister{}).
		Joins("JOIN risk_profile p ON p.id = risk_register.profile_id AND p.deleted_at IS NULL").
		Where("LOWER(TRIM(risk_register.risk_event)) = LOWER(?)", trimmedRisk).
		Order("risk_register.created_at ASC").
		Preload("Profile").
		Find(&candidates).Error; err != nil {
		return nil, &importer.CellError{
			Column:  "risk_event",
			Header:  "Nama / Peristiwa Risiko",
			Code:    importer.CodeRowFailed,
			Message: err.Error(),
			Value:   rawRisk,
		}
	}
	if len(candidates) == 0 {
		return nil, &importer.CellError{
			Column:  "risk_event",
			Header:  "Nama / Peristiwa Risiko",
			Code:    codeReferenceNotFound,
			Message: "Referenced risk was not found in Corporate Risk Profile",
			Value:   rawRisk,
		}
	}

	if len(candidates) > 1 {
		return nil, &importer.CellError{
			Column:  "risk_event",
			Header:  "Nama / Peristiwa Risiko",
			Code:    codeAmbiguousReference,
			Message: "Multiple risks share this name in Corporate Risk Profile; use the Risk UUID instead",
			Value:   rawRisk,
		}
	}

	return &candidates[0], nil
}

func (h *riskMitigationHandler) resolveMasterEmployee(ctx context.Context, raw, column, header, legacyAllowed string) (string, *importer.CellError) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", &importer.CellError{
			Column:  column,
			Header:  header,
			Code:    importer.CodeRequired,
			Message: "A value is required",
			Value:   raw,
		}
	}
	if h.employees == nil {
		return trimmed, nil
	}
	emps, err := h.employees.ListEmployees(ctx)
	if err != nil {
		return "", &importer.CellError{
			Column:  column,
			Header:  header,
			Code:    codeEmployeeMasterUnavailable,
			Message: "Employee master data is unavailable",
			Value:   raw,
		}
	}

	activeOnly := make([]masterclient.Employee, 0, len(emps))
	for _, e := range emps {
		if e.IsActive {
			activeOnly = append(activeOnly, e)
		}
	}

	if id, err := uuid.Parse(trimmed); err == nil && id != uuid.Nil {
		for _, e := range activeOnly {
			if e.ID == id {
				return formatEmployeeDisplay(e), nil
			}
		}
	} else {
		// Exact unique match by employee_code, email, or formatted "Full Name (CODE)".
		for _, e := range activeOnly {
			if (e.Code != "" && strings.EqualFold(strings.TrimSpace(e.Code), trimmed)) ||
				(e.Email != "" && strings.EqualFold(strings.TrimSpace(e.Email), trimmed)) ||
				strings.EqualFold(formatEmployeeDisplay(e), trimmed) {
				return formatEmployeeDisplay(e), nil
			}
		}
		// Match by full_name; guard ambiguity when two active employees share the same name.
		var byName []masterclient.Employee
		for _, e := range activeOnly {
			if strings.EqualFold(strings.TrimSpace(e.FullName), trimmed) {
				byName = append(byName, e)
			}
		}
		if len(byName) == 1 {
			return formatEmployeeDisplay(byName[0]), nil
		}
		if len(byName) > 1 {
			return "", &importer.CellError{
				Column:  column,
				Header:  header,
				Code:    codeAmbiguousReference,
				Message: fmt.Sprintf("Multiple active employees share the name %q; use employee code", trimmed),
				Value:   raw,
			}
		}
	}

	if legacyAllowed != "" && strings.EqualFold(strings.TrimSpace(legacyAllowed), trimmed) {
		return strings.TrimSpace(legacyAllowed), nil
	}

	return "", &importer.CellError{
		Column:  column,
		Header:  header,
		Code:    codeReferenceNotFound,
		Message: "Active employee was not found in Master Employee",
		Value:   raw,
	}
}

func (h *riskMitigationHandler) resolveMasterUnitInCharge(ctx context.Context, raw, legacyAllowed string) (string, *importer.CellError) {
	const column = "unit_in_charge"
	const header = "Unit Penanggung Jawab"

	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", &importer.CellError{
			Column:  column,
			Header:  header,
			Code:    importer.CodeRequired,
			Message: "A value is required",
			Value:   raw,
		}
	}
	if h.departments == nil {
		return trimmed, nil
	}
	depts, err := h.departments.ListDepartments(ctx)
	if err != nil {
		return "", &importer.CellError{
			Column:  column,
			Header:  header,
			Code:    codeDepartmentMasterUnavailable,
			Message: "Department master data is unavailable",
			Value:   raw,
		}
	}

	activeOnly := make([]masterclient.Department, 0, len(depts))
	for _, d := range depts {
		if d.IsActive {
			activeOnly = append(activeOnly, d)
		}
	}

	if id, err := uuid.Parse(trimmed); err == nil && id != uuid.Nil {
		for _, d := range activeOnly {
			if d.ID == id {
				return formatDepartmentDisplay(d), nil
			}
		}
	} else {
		var codeMatches []masterclient.Department
		for _, d := range activeOnly {
			if (d.Code != "" && strings.EqualFold(strings.TrimSpace(d.Code), trimmed)) ||
				strings.EqualFold(formatDepartmentDisplay(d), trimmed) {
				codeMatches = append(codeMatches, d)
			}
		}
		if len(codeMatches) == 1 {
			return formatDepartmentDisplay(codeMatches[0]), nil
		}
		if len(codeMatches) > 1 {
			return "", &importer.CellError{
				Column:  column,
				Header:  header,
				Code:    codeAmbiguousReference,
				Message: fmt.Sprintf("Multiple active departments match %q", trimmed),
				Value:   raw,
			}
		}

		var nameMatches []masterclient.Department
		for _, d := range activeOnly {
			if strings.EqualFold(strings.TrimSpace(d.Name), trimmed) {
				nameMatches = append(nameMatches, d)
			}
		}
		if len(nameMatches) == 1 {
			return formatDepartmentDisplay(nameMatches[0]), nil
		}
		if len(nameMatches) > 1 {
			return "", &importer.CellError{
				Column:  column,
				Header:  header,
				Code:    codeAmbiguousReference,
				Message: fmt.Sprintf("Multiple active departments share the name %q; use department code", trimmed),
				Value:   raw,
			}
		}
	}

	if legacyAllowed != "" && strings.EqualFold(strings.TrimSpace(legacyAllowed), trimmed) {
		return strings.TrimSpace(legacyAllowed), nil
	}

	return "", &importer.CellError{
		Column:  column,
		Header:  header,
		Code:    codeReferenceNotFound,
		Message: "Active department was not found in Master Department",
		Value:   raw,
	}
}

func rowDateValue(row importer.Row, key string) (time.Time, bool) {
	t, ok := row.Values[key].(time.Time)
	if !ok {
		return time.Time{}, false
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), true
}

func sameCalendarDate(a, b time.Time) bool {
	if a.IsZero() && b.IsZero() {
		return true
	}
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}

func (h *riskMitigationHandler) Find(ctx context.Context, row importer.Row) (string, bool, error) {
	plan := strings.TrimSpace(row.String("mitigation_plan"))
	if plan == "" {
		return "", false, nil
	}
	reg, ce := h.resolveRiskRegister(ctx, row.String("risk_event"))
	if ce != nil || reg == nil {
		return "", false, nil
	}
	var existing models.RiskMitigation
	err := h.db.WithContext(ctx).
		Where("risk_id = ? AND LOWER(TRIM(mitigation_plan)) = LOWER(?)", reg.ID, plan).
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

func (h *riskMitigationHandler) Validate(ctx context.Context, row importer.Row, found bool) []importer.CellError {
	var errs []importer.CellError

	var existing *models.RiskMitigation
	if found {
		if id, ok, err := h.Find(ctx, row); err == nil && ok {
			var cur models.RiskMitigation
			if err := h.db.WithContext(ctx).First(&cur, "id = ?", id).Error; err == nil {
				existing = &cur
			}
		}
	}

	reg, riskErr := h.resolveRiskRegister(ctx, row.String("risk_event"))
	if riskErr != nil {
		errs = append(errs, *riskErr)
	}

	// Cross-spelling duplicate check (e.g., Risk Event name on row 2 vs Risk UUID on row 3).
	if reg != nil {
		wantPlan := strings.ToLower(strings.TrimSpace(row.String("mitigation_plan")))
		for _, br := range importer.BatchRows(ctx) {
			if br.Num >= row.Num {
				continue
			}
			otherPlan := strings.ToLower(strings.TrimSpace(br.String("mitigation_plan")))
			if otherPlan == "" || otherPlan != wantPlan {
				continue
			}
			if otherReg, otherErr := h.resolveRiskRegister(ctx, br.String("risk_event")); otherErr == nil && otherReg != nil && otherReg.ID == reg.ID {
				errs = append(errs, importer.CellError{
					Column:  "mitigation_plan",
					Header:  "Rencana Mitigasi",
					Code:    importer.CodeDuplicateInFile,
					Message: fmt.Sprintf("Duplicate mitigation plan for the same risk on row %d", br.Num),
					Value:   row.String("mitigation_plan"),
				})
				break
			}
		}
	}

	legacySup, legacyPIC, legacyUnit := "", "", ""
	if existing != nil {
		legacySup = existing.Supervisor
		legacyPIC = existing.PIC
		legacyUnit = existing.UnitInCharge
	}

	if _, ce := h.resolveMasterEmployee(ctx, row.String("supervisor"), "supervisor", "Supervisor", legacySup); ce != nil {
		errs = append(errs, *ce)
	}
	if _, ce := h.resolveMasterEmployee(ctx, row.String("pic"), "pic", "PIC", legacyPIC); ce != nil {
		errs = append(errs, *ce)
	}
	if _, ce := h.resolveMasterUnitInCharge(ctx, row.String("unit_in_charge"), legacyUnit); ce != nil {
		errs = append(errs, *ce)
	}

	startDate, okStart := rowDateValue(row, "start_date")
	endDate, okEnd := rowDateValue(row, "end_date")
	if okStart && okEnd && endDate.Before(startDate) {
		errs = append(errs, importer.CellError{
			Column:  "end_date",
			Header:  "Tanggal Selesai",
			Code:    codeInvalidDateRange,
			Message: "End date must be on or after the start date",
			Value:   endDate.Format("2006-01-02"),
		})
	}

	return errs
}

func (h *riskMitigationHandler) Create(ctx context.Context, row importer.Row) error {
	reg, ce := h.resolveRiskRegister(ctx, row.String("risk_event"))
	if ce != nil {
		return errors.New(ce.Message)
	}
	sup, ce := h.resolveMasterEmployee(ctx, row.String("supervisor"), "supervisor", "Supervisor", "")
	if ce != nil {
		return errors.New(ce.Message)
	}
	pic, ce := h.resolveMasterEmployee(ctx, row.String("pic"), "pic", "PIC", "")
	if ce != nil {
		return errors.New(ce.Message)
	}
	unit, ce := h.resolveMasterUnitInCharge(ctx, row.String("unit_in_charge"), "")
	if ce != nil {
		return errors.New(ce.Message)
	}
	startDate, okStart := rowDateValue(row, "start_date")
	endDate, okEnd := rowDateValue(row, "end_date")
	if !okStart || !okEnd {
		return errors.New("start_date and end_date are required")
	}

	m := &models.RiskMitigation{
		ID:             uuid.New(),
		RiskID:         reg.ID,
		RiskEvent:      reg.RiskEvent,
		MitigationPlan: strings.TrimSpace(row.String("mitigation_plan")),
		Supervisor:     sup,
		PIC:            pic,
		UnitInCharge:   unit,
		StartDate:      startDate,
		EndDate:        endDate,
		Notes:          strings.TrimSpace(row.String("notes")),
	}
	_, err := h.svc.Create(m)
	return err
}

func (h *riskMitigationHandler) Update(ctx context.Context, id string, row importer.Row) (bool, error) {
	mitID, err := uuid.Parse(id)
	if err != nil {
		return false, err
	}
	var existing models.RiskMitigation
	if err := h.db.WithContext(ctx).First(&existing, "id = ?", mitID).Error; err != nil {
		return false, err
	}

	reg, ce := h.resolveRiskRegister(ctx, row.String("risk_event"))
	if ce != nil {
		return false, errors.New(ce.Message)
	}
	sup, ce := h.resolveMasterEmployee(ctx, row.String("supervisor"), "supervisor", "Supervisor", existing.Supervisor)
	if ce != nil {
		return false, errors.New(ce.Message)
	}
	pic, ce := h.resolveMasterEmployee(ctx, row.String("pic"), "pic", "PIC", existing.PIC)
	if ce != nil {
		return false, errors.New(ce.Message)
	}
	unit, ce := h.resolveMasterUnitInCharge(ctx, row.String("unit_in_charge"), existing.UnitInCharge)
	if ce != nil {
		return false, errors.New(ce.Message)
	}
	startDate, okStart := rowDateValue(row, "start_date")
	endDate, okEnd := rowDateValue(row, "end_date")
	if !okStart || !okEnd {
		return false, errors.New("start_date and end_date are required")
	}

	plan := strings.TrimSpace(row.String("mitigation_plan"))
	notes := existing.Notes
	if row.Has("notes") {
		notes = strings.TrimSpace(row.String("notes"))
	}

	datesUnchanged := sameCalendarDate(existing.StartDate, startDate) && sameCalendarDate(existing.EndDate, endDate)
	if existing.RiskEvent == reg.RiskEvent &&
		existing.MitigationPlan == plan &&
		existing.Supervisor == sup &&
		existing.PIC == pic &&
		existing.UnitInCharge == unit &&
		existing.Notes == notes &&
		datesUnchanged {
		return false, nil
	}

	req := &models.RiskMitigation{
		RiskID:         reg.ID,
		RiskEvent:      reg.RiskEvent,
		MitigationPlan: plan,
		Supervisor:     sup,
		PIC:            pic,
		UnitInCharge:   unit,
		StartDate:      startDate,
		EndDate:        endDate,
		Notes:          notes,
	}
	if datesUnchanged {
		// Preserve exact existing timestamps & MonitoringData progress when calendar dates did not change.
		req.StartDate = existing.StartDate
		req.EndDate = existing.EndDate
	}

	_, err = h.svc.Update(existing.ID, req)
	if err != nil {
		return false, err
	}
	return true, nil
}
