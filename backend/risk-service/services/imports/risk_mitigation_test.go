package imports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"risk-service/models"
	"risk-service/pkg/importer"
	"risk-service/pkg/masterclient"
	"risk-service/pkg/sqlitetest"
	"risk-service/repositories"
	"risk-service/services"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

type fakeEmployees struct {
	emps []masterclient.Employee
	err  error
}

func (f fakeEmployees) ListEmployees(context.Context) ([]masterclient.Employee, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.emps, nil
}

var (
	empBudi     = masterclient.Employee{ID: uuid.MustParse("e1111111-1111-1111-1111-111111111111"), Code: "EMP-001", FullName: "Budi Hartanto", Email: "budi@example.com", IsActive: true}
	empCarolina = masterclient.Employee{ID: uuid.MustParse("e2222222-2222-2222-2222-222222222222"), Code: "EMP-002", FullName: "Carolina Wijaya", Email: "carolina@example.com", IsActive: true}
	empDup1     = masterclient.Employee{ID: uuid.MustParse("e3333333-3333-3333-3333-333333333333"), Code: "EMP-003", FullName: "Agus Pratama", Email: "agus1@example.com", IsActive: true}
	empDup2     = masterclient.Employee{ID: uuid.MustParse("e4444444-4444-4444-4444-444444444444"), Code: "EMP-004", FullName: "Agus Pratama", Email: "agus2@example.com", IsActive: true}
)

func setupRiskMitigationTest(
	t *testing.T,
	deptSrc masterclient.DepartmentLister,
	empSrc masterclient.EmployeeLister,
) (*gorm.DB, *importer.Schema) {
	t.Helper()
	db := sqlitetest.Open(t,
		&models.RiskLevel{},
		&models.RiskProfile{},
		&models.RiskRegister{},
		&models.RiskAssessment{},
		&models.RiskMitigation{},
		&importer.Job{},
		&importer.MappingProfile{},
	)
	mitSvc := services.NewMitigationService(repositories.NewMitigationRepository(db))
	reg := NewRegistry(Deps{
		DB:                db,
		MitigationService: mitSvc,
		Departments:       deptSrc,
		Employees:         empSrc,
	})
	s, ok := reg.Get("risk.mitigation")
	if !ok {
		t.Fatal("risk.mitigation not registered")
	}
	return db, s
}

func seedMitigationRisk(t *testing.T, db *gorm.DB, riskEvent string, loc masterclient.Location) models.RiskRegister {
	t.Helper()
	now := time.Now()
	locID := loc.ID
	prof := models.RiskProfile{
		ID:           uuid.New(),
		DepartmentID: deptFin.ID,
		OwnerID:      empBudi.ID,
		Category:     "Technology",
		LocationID:   &locID,
		LocationName: loc.Name,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := db.Create(&prof).Error; err != nil {
		t.Fatalf("seed RiskProfile: %v", err)
	}
	reg := models.RiskRegister{
		ID:        uuid.New(),
		ProfileID: prof.ID,
		RiskEvent: riskEvent,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Create(&reg).Error; err != nil {
		t.Fatalf("seed RiskRegister: %v", err)
	}
	return reg
}

func mitHeaders() []any {
	return []any{
		"Nama / Peristiwa Risiko",
		"Rencana Mitigasi",
		"Supervisor",
		"PIC",
		"Unit Penanggung Jawab",
		"Tanggal Mulai",
		"Tanggal Selesai",
		"Catatan",
	}
}

func TestRiskMitigation_TemplateDropdownsAndHeaders(t *testing.T) {
	depts := fakeDepartments{depts: []masterclient.Department{deptFin, deptIT}}
	emps := fakeEmployees{emps: []masterclient.Employee{empBudi, empCarolina}}
	db, s := setupRiskMitigationTest(t, depts, emps)

	seedMitigationRisk(t, db, "Kegagalan sistem pembayaran inti", locHO)

	b, err := importer.BuildTemplate(context.Background(), s, importer.DefaultLimits())
	if err != nil {
		t.Fatalf("BuildTemplate: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	defer f.Close()

	rows, err := f.GetRows(importer.SheetData)
	if err != nil || len(rows) == 0 {
		t.Fatalf("Data sheet err=%v len=%d", err, len(rows))
	}
	if len(rows[0]) != 8 {
		t.Fatalf("header count = %d, want 8: %v", len(rows[0]), rows[0])
	}
	for _, h := range rows[0] {
		if strings.Contains(strings.ToLower(h), "cabang") || strings.Contains(strings.ToLower(h), "lokasi") {
			t.Errorf("unexpected branch/location header %q in template", h)
		}
	}

	listRows, err := f.GetRows(importer.SheetLists)
	if err != nil {
		t.Fatalf("SheetLists err=%v", err)
	}
	found := map[string]bool{}
	for _, r := range listRows {
		for _, cell := range r {
			found[cell] = true
		}
	}
	for _, want := range []string{
		"Kegagalan sistem pembayaran inti",
		"Budi Hartanto (EMP-001)",
		"Finance (DEPT-FIN)",
	} {
		if !found[want] {
			t.Errorf("expected %q in SheetLists dropdown options", want)
		}
	}
}

func TestRiskMitigation_CreateWeeklyMonthlyIdempotentAndPreserveMonitoring(t *testing.T) {
	depts := fakeDepartments{depts: []masterclient.Department{deptFin, deptIT}}
	emps := fakeEmployees{emps: []masterclient.Employee{empBudi, empCarolina}}
	db, s := setupRiskMitigationTest(t, depts, emps)
	ctx := context.Background()

	reg := seedMitigationRisk(t, db, "Gangguan Jaringan Cabang", locHO)

	// 1. Create two mitigation plans: one weekly (<60d), one monthly (>=60d).
	// Also test resolving employees by employee_code & full_name and dept by code.
	wb := buildCRPWorkbook(t, "", [][]any{
		mitHeaders(),
		{"Gangguan Jaringan Cabang", "Aktivasi backup ISP harian", "EMP-001", "Carolina Wijaya", "DEPT-IT", "2026-01-01", "2026-01-21", "Tahap 1"},
		{"Gangguan Jaringan Cabang", "Upgrade firewall inti cabang", "Budi Hartanto (EMP-001)", "EMP-002", "Finance", "2026-01-01", "2026-04-30", "Tahap 2"},
	})
	p1, ferr := importer.ReadWorkbook(wb, s, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}
	rep1, err := importer.Run(ctx, s, p1, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep1.Create != 2 {
		t.Fatalf("Run commit 1: err=%v rep=%+v", err, rep1)
	}

	var weeklyMit, monthlyMit models.RiskMitigation
	db.First(&weeklyMit, "risk_id = ? AND mitigation_plan = ?", reg.ID, "Aktivasi backup ISP harian")
	db.First(&monthlyMit, "risk_id = ? AND mitigation_plan = ?", reg.ID, "Upgrade firewall inti cabang")
	if weeklyMit.Supervisor != "Budi Hartanto (EMP-001)" || weeklyMit.PIC != "Carolina Wijaya (EMP-002)" || weeklyMit.UnitInCharge != "IT Operations (DEPT-IT)" {
		t.Fatalf("normalized weeklyMit fields unexpected: %+v", weeklyMit)
	}
	if monthlyMit.UnitInCharge != "Finance (DEPT-FIN)" {
		t.Fatalf("monthlyMit unit = %q, want Finance (DEPT-FIN)", monthlyMit.UnitInCharge)
	}

	var wChecks, mChecks []models.MonitoringCheck
	_ = json.Unmarshal([]byte(weeklyMit.MonitoringData), &wChecks)
	_ = json.Unmarshal([]byte(monthlyMit.MonitoringData), &mChecks)
	if len(wChecks) == 0 || !strings.HasPrefix(wChecks[0].ID, "W") {
		t.Fatalf("expected weekly checks W1.., got %+v", wChecks)
	}
	if len(mChecks) < 4 || !strings.HasPrefix(mChecks[0].ID, "M") {
		t.Fatalf("expected monthly checks M1.., got %+v", mChecks)
	}

	// Simulate user checking off week 1 monitoring progress in DB.
	wChecks[0].Checked = true
	wChecks[0].Notes = "Done on schedule"
	rawChecked, _ := json.Marshal(wChecks)
	db.Model(&weeklyMit).Update("monitoring_data", string(rawChecked))

	// 2. Idempotent re-import -> Unchanged: 2 and monitoring checkmark preserved.
	p2, _ := importer.ReadWorkbook(wb, s, importer.DefaultLimits())
	rep2, err := importer.Run(ctx, s, p2, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep2.Unchanged != 2 {
		t.Fatalf("re-import: err=%v rep=%+v", err, rep2)
	}

	// 3. Update notes only on row 1 (dates unchanged) & extend dates on row 2.
	wbUpd := buildCRPWorkbook(t, "", [][]any{
		mitHeaders(),
		{"Gangguan Jaringan Cabang", "Aktivasi backup ISP harian", "EMP-001", "EMP-002", "DEPT-IT", "2026-01-01", "2026-01-21", "Catatan diperbarui"},
		{"Gangguan Jaringan Cabang", "Upgrade firewall inti cabang", "EMP-001", "EMP-002", "DEPT-FIN", "2026-02-01", "2026-07-31", "Tahap 2"},
	})
	p3, _ := importer.ReadWorkbook(wbUpd, s, importer.DefaultLimits())
	rep3, err := importer.Run(ctx, s, p3, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep3.Update != 2 {
		t.Fatalf("update run: err=%v rep=%+v", err, rep3)
	}

	db.First(&weeklyMit, "id = ?", weeklyMit.ID)
	var wChecksAfter []models.MonitoringCheck
	_ = json.Unmarshal([]byte(weeklyMit.MonitoringData), &wChecksAfter)
	if !wChecksAfter[0].Checked || wChecksAfter[0].Notes != "Done on schedule" {
		t.Fatalf("monitoring progress was lost on non-date update: %+v", wChecksAfter)
	}
	if weeklyMit.Notes != "Catatan diperbarui" {
		t.Fatalf("notes not updated: %q", weeklyMit.Notes)
	}

	db.First(&monthlyMit, "id = ?", monthlyMit.ID)
	var mChecksAfter []models.MonitoringCheck
	_ = json.Unmarshal([]byte(monthlyMit.MonitoringData), &mChecksAfter)
	if len(mChecksAfter) != 6 {
		t.Fatalf("expected regenerated 6 monthly checks (Feb..Jul), got %d", len(mChecksAfter))
	}
}

func TestRiskMitigation_AmbiguousRiskAndValidationErrors(t *testing.T) {
	depts := fakeDepartments{depts: []masterclient.Department{deptFin, deptIT}}
	emps := fakeEmployees{emps: []masterclient.Employee{empBudi, empCarolina, empDup1, empDup2}}
	db, s := setupRiskMitigationTest(t, depts, emps)
	ctx := context.Background()

	seedMitigationRisk(t, db, "Risiko Kepatuhan Cabang", locHO)
	regSby := seedMitigationRisk(t, db, "Risiko Kepatuhan Cabang", locSby)
	regUnique := seedMitigationRisk(t, db, "Risiko Operasional Unik", locHO)

	// Invalid scenarios + cross-spelling duplicate.
	wbBad := buildCRPWorkbook(t, "", [][]any{
		mitHeaders(),
		{"Risiko Kepatuhan Cabang", "Ambiguous by name", "EMP-001", "EMP-002", "DEPT-FIN", "2026-01-01", "2026-03-01", nil},
		{"Risiko Tidak Ada", "Unknown risk", "EMP-001", "EMP-002", "DEPT-FIN", "2026-01-01", "2026-03-01", nil},
		{regSby.ID.String(), "Unknown supervisor & unit", "Siapa Saja", "EMP-002", "Divisi X", "2026-01-01", "2026-03-01", nil},
		{regSby.ID.String(), "Ambiguous emp name", "Agus Pratama", "EMP-002", "DEPT-FIN", "2026-01-01", "2026-03-01", nil},
		{regSby.ID.String(), "Bad date range", "EMP-001", "EMP-002", "DEPT-FIN", "2026-05-01", "2026-04-01", nil},
		{"Risiko Operasional Unik", "Audit Cabang", "EMP-001", "EMP-002", "DEPT-FIN", "2026-01-01", "2026-03-01", nil},
		{regUnique.ID.String(), "Audit Cabang", "EMP-001", "EMP-002", "DEPT-FIN", "2026-01-01", "2026-03-01", nil},
	})
	pBad, ferr := importer.ReadWorkbook(wbBad, s, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook bad: %v", ferr)
	}
	repBad, err := importer.Run(ctx, s, pBad, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("dry-run bad: %v", err)
	}
	if repBad.Create != 1 || repBad.Invalid != 6 {
		t.Fatalf("expected 1 valid and 6 invalid, got %+v (errors=%+v)", repBad, repBad.Errors)
	}
	errCodes := map[string]bool{}
	for _, e := range repBad.Errors {
		errCodes[e.Code] = true
	}
	for _, wantCode := range []string{
		codeAmbiguousReference,
		codeReferenceNotFound,
		codeInvalidDateRange,
		importer.CodeDuplicateInFile,
	} {
		if !errCodes[wantCode] {
			t.Errorf("missing expected error code %q in %+v", wantCode, repBad.Errors)
		}
	}

	// Outage fail-closed check (employees & departments unavailable).
	dbDown, sDown := setupRiskMitigationTest(t,
		fakeDepartments{err: errors.New("dept down")},
		fakeEmployees{err: errors.New("emp down")},
	)
	seedMitigationRisk(t, dbDown, "Risiko Kepatuhan Cabang", locHO)
	wbDown := buildCRPWorkbook(t, "", [][]any{
		mitHeaders(),
		{"Risiko Kepatuhan Cabang", "Plan down test", "EMP-001", "EMP-002", "DEPT-FIN", "2026-01-01", "2026-03-01", nil},
	})
	pDown, _ := importer.ReadWorkbook(wbDown, sDown, importer.DefaultLimits())
	repDown, _ := importer.Run(ctx, sDown, pDown, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	downCodes := map[string]bool{}
	for _, e := range repDown.Errors {
		downCodes[e.Code] = true
	}
	for _, want := range []string{codeEmployeeMasterUnavailable, codeDepartmentMasterUnavailable} {
		if !downCodes[want] {
			t.Errorf("missing outage code %q in %+v", want, repDown.Errors)
		}
	}
}

func TestRiskMitigation_CustomSpreadsheetAutoMapping(t *testing.T) {
	_, s := setupRiskMitigationTest(t, fakeDepartments{}, fakeEmployees{})

	wb := buildCRPWorkbook(t, "Rencana Mitigasi", [][]any{
		{"Peristiwa Risiko", "Rencana Aksi", "Atasan", "Pelaksana", "Divisi", "Mulai", "Target Selesai", "Keterangan"},
		{"Risiko Sistem", "Audit log", "EMP-001", "EMP-002", "DEPT-FIN", "2026-01-01", "2026-03-01", "Catatan"},
	})
	insp, ferr := importer.InspectWorkbook(context.Background(), wb, s, importer.DefaultLimits(), importer.InspectOptions{})
	if ferr != nil {
		t.Fatalf("InspectWorkbook: %v", ferr)
	}
	if len(insp.MissingRequired) != 0 {
		t.Fatalf("missing required columns: %+v", insp.MissingRequired)
	}
	got := map[string]string{}
	for _, sg := range insp.Suggestions {
		got[sg.ColumnKey] = sg.SourceHeader
	}
	for key, want := range map[string]string{
		"risk_event":      "Peristiwa Risiko",
		"mitigation_plan": "Rencana Aksi",
		"supervisor":      "Atasan",
		"pic":             "Pelaksana",
		"unit_in_charge":  "Divisi",
		"start_date":      "Mulai",
		"end_date":        "Target Selesai",
		"notes":           "Keterangan",
	} {
		if got[key] != want {
			t.Errorf("suggestion[%s] = %q, want %q", key, got[key], want)
		}
	}
}
