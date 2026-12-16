package imports

import (
	"bytes"
	"context"
	"errors"
	"math"
	"strings"
	"testing"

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

type fakeDepartments struct {
	depts []masterclient.Department
	err   error
}

func (f fakeDepartments) ListDepartments(context.Context) ([]masterclient.Department, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.depts, nil
}

var (
	deptFin  = masterclient.Department{ID: uuid.MustParse("aaaa1111-1111-1111-1111-111111111111"), Code: "DEPT-FIN", Name: "Finance", IsActive: true}
	deptIT   = masterclient.Department{ID: uuid.MustParse("bbbb2222-2222-2222-2222-222222222222"), Code: "DEPT-IT", Name: "IT Operations", IsActive: true}
	deptDup1 = masterclient.Department{ID: uuid.MustParse("cccc3333-3333-3333-3333-333333333333"), Code: "DEPT-DUP1", Name: "Shared Division", IsActive: true}
	deptDup2 = masterclient.Department{ID: uuid.MustParse("dddd4444-4444-4444-4444-444444444444"), Code: "DEPT-DUP2", Name: "Shared Division", IsActive: true}
)

func seedTestCosoCatalogue(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, comp := range models.Coso2013Catalogue {
		c := models.CosoComponent{
			ID:        uuid.New(),
			Framework: models.CosoFramework2013,
			Code:      comp.Code,
			SortOrder: comp.SortOrder,
			NameEn:    comp.NameEn,
		}
		if err := db.Create(&c).Error; err != nil {
			t.Fatalf("seed coso component %s: %v", comp.Code, err)
		}
		for _, p := range comp.Principles {
			pr := models.CosoPrinciple{
				ID:            uuid.New(),
				Framework:     models.CosoFramework2013,
				Code:          p.Code,
				Number:        p.Number,
				ComponentCode: comp.Code,
				NameEn:        p.NameEn,
				IsActive:      true,
			}
			if err := db.Create(&pr).Error; err != nil {
				t.Fatalf("seed coso principle %s: %v", p.Code, err)
			}
		}
	}
}

func setupRCMTest(t *testing.T, deptSrc masterclient.DepartmentLister, locSrc masterclient.LocationSource) (*gorm.DB, *importer.Schema) {
	t.Helper()
	db := sqlitetest.Open(t,
		&models.RiskLevel{},
		&models.RiskProfile{},
		&models.RiskRegister{},
		&models.RiskAssessment{},
		&models.RiskControlMatrix{},
		&models.CosoComponent{},
		&models.CosoPrinciple{},
		&models.RcmCosoPrinciple{},
		&importer.Job{},
		&importer.MappingProfile{},
	)
	seedTestCosoCatalogue(t, db)
	riskSvc := services.NewRiskService(repositories.NewRiskRepository(db), locSrc)
	reg := NewRegistry(Deps{DB: db, RiskService: riskSvc, Departments: deptSrc, Locations: locSrc})
	s, ok := reg.Get("risk.rcm")
	if !ok {
		t.Fatal("risk.rcm not registered")
	}
	return db, s
}

func rcmHeaders() []any {
	return []any{
		"Kode Risiko", "Peristiwa Risiko", "Kode Kontrol", "Deskripsi Kontrol",
		"Tipe Kontrol", "Pemilik Kontrol", "Departemen", "Cabang / Lokasi",
		"Tahun Fiskal", "Komponen COSO", "Prinsip COSO",
		"Rating Design Effectiveness", "Rating Operating Effectiveness",
		"Rating Coverage & Completeness", "Rating Timeliness", "Rating Automation & Monitoring",
		"Bobot Design Effectiveness (%)", "Bobot Operating Effectiveness (%)",
		"Bobot Coverage & Completeness (%)", "Bobot Timeliness (%)", "Bobot Automation & Monitoring (%)",
		"Catatan",
	}
}

func TestRCM_TemplateStructureAndDropdowns(t *testing.T) {
	_, s := setupRCMTest(
		t,
		fakeDepartments{depts: []masterclient.Department{deptFin, deptIT}},
		fakeLocations{locs: []masterclient.Location{locHO, locSby, locOld}},
	)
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
	if len(rows[0]) != 22 {
		t.Fatalf("template col count = %d, want 22: %v", len(rows[0]), rows[0])
	}
	for _, h := range rows[0] {
		low := strings.ToLower(h)
		if strings.Contains(low, "total_weighted_score") || strings.Contains(low, "inherent") || strings.Contains(low, "residual") {
			t.Errorf("template should omit computed column %q", h)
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
	for _, want := range []string{"Finance", "IT Operations", "Head Office", "Surabaya Branch", "Preventive", "Detective", "Corrective", "CE", "RA", "CA", "IC", "MA"} {
		if !found[want] {
			t.Errorf("expected %q in SheetLists dropdowns", want)
		}
	}
	if found["Legacy Branch"] {
		t.Errorf("inactive location 'Legacy Branch' must not appear in SheetLists")
	}
}

func TestRCM_UpsertWeightsCosoRiskLinkAndUnchanged(t *testing.T) {
	db, s := setupRCMTest(
		t,
		fakeDepartments{depts: []masterclient.Department{deptFin, deptIT}},
		fakeLocations{locs: []masterclient.Location{locHO, locSby}},
	)
	ctx := context.Background()

	// Seed a live RiskRegister + RiskAssessment (Q1 4x4=16, Q4 2x2=4) for auto-linking.
	riskSvc := services.NewRiskService(repositories.NewRiskRepository(db), fakeLocations{locs: []masterclient.Location{locHO}})
	crpRes, err := riskSvc.Create(ctx, &services.RiskRequest{
		Year:        2026,
		Name:        "Ancaman Cyber Security",
		Category:    "Technology",
		Description: "Data breach risk",
		LocationID:  locHO.ID.String(),
		Branch:      locHO.Name,
		Impact:      4,
		Likelihood:  4,
		Severity:    16,
		Assessments: []services.RiskAssessmentReq{{
			Year:         2026,
			ImpactQ1:     4,
			LikelihoodQ1: 4,
			ImpactQ2:     4,
			LikelihoodQ2: 3,
			ImpactQ3:     3,
			LikelihoodQ3: 2,
			ImpactQ4:     2,
			LikelihoodQ4: 2,
		}},
	})
	if err != nil {
		t.Fatalf("seed risk: %v", err)
	}

	wb := buildCRPWorkbook(t, "", [][]any{
		rcmHeaders(),
		{
			"TEC-003", "Ancaman Cyber Security", "CTL-TEC-01", "Penerapan MFA dan audit log harian",
			"Preventive", "CISO", "IT Operations", "Head Office",
			2026, "CA", "P10, P12",
			5, 4, 4, 5, 4,
			nil, nil, nil, nil, nil,
			"Berjalan baik",
		},
		{
			"FIN-001", "Kesalahan Rekonsiliasi Kas", "CTL-FIN-01", "Rekonsiliasi bank mingguan",
			"Detective", "Finance Manager", "DEPT-FIN", nil,
			2026, nil, nil,
			4, 4, 3, 5, 2,
			0.30, 0.25, 0.20, 0.15, 0.10,
			nil,
		},
	})

	parsed, ferr := importer.ReadWorkbook(wb, s, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}
	rep, err := importer.Run(ctx, s, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("Commit Run: %v", err)
	}
	if rep.Create != 2 || rep.Invalid != 0 {
		t.Fatalf("Commit report = %+v, want create=2 invalid=0", rep)
	}

	var row1, row2 models.RiskControlMatrix
	if err := db.First(&row1, "risk_code = ? AND control_code = ? AND year = ?", "TEC-003", "CTL-TEC-01", 2026).Error; err != nil {
		t.Fatal(err)
	}
	if row1.RiskID == nil || row1.RiskID.String() != crpRes.ID {
		t.Fatalf("row1 RiskID = %v, want %s", row1.RiskID, crpRes.ID)
	}
	if row1.InherentRisk != 16 || row1.ResidualRisk != 4 {
		t.Errorf("row1 inherent/residual = %d/%d, want 16/4", row1.InherentRisk, row1.ResidualRisk)
	}
	if math.Abs(row1.TotalWeightedScore-88.0) > 1e-6 {
		t.Errorf("row1 TotalWeightedScore = %v, want 88.0", row1.TotalWeightedScore)
	}
	if row1.DepartmentID == nil || *row1.DepartmentID != deptIT.ID || row1.LocationID == nil || *row1.LocationID != locHO.ID {
		t.Errorf("row1 dept=%v loc=%v", row1.DepartmentID, row1.LocationID)
	}
	if row1.CosoComponentCode == nil || *row1.CosoComponentCode != "CA" {
		t.Errorf("row1 COSO component = %v, want CA", row1.CosoComponentCode)
	}
	tags1, err := services.LoadRCMPrincipleCodes(db, []uuid.UUID{row1.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !stringSlicesEqual(tags1[row1.ID], []string{"P10", "P12"}) {
		t.Errorf("row1 COSO principles = %v, want [P10 P12]", tags1[row1.ID])
	}

	if err := db.First(&row2, "risk_code = ? AND control_code = ? AND year = ?", "FIN-001", "CTL-FIN-01", 2026).Error; err != nil {
		t.Fatal(err)
	}
	// Fractional weights scaled to 30, 25, 20, 15, 10; ratings 4,4,3,5,2:
	// (4/5*30) + (4/5*25) + (3/5*20) + (5/5*15) + (2/5*10) = 24 + 20 + 12 + 15 + 4 = 75.0
	if row2.Department != "Finance" || row2.DepartmentID == nil || *row2.DepartmentID != deptFin.ID {
		t.Errorf("row2 dept = %q (%v), want Finance (%s)", row2.Department, row2.DepartmentID, deptFin.ID)
	}
	if row2.DesignEffectivenessWeight != 30 || math.Abs(row2.TotalWeightedScore-75.0) > 1e-6 {
		t.Errorf("row2 weights/score = %v/%v, want 30/75.0", row2.DesignEffectivenessWeight, row2.TotalWeightedScore)
	}

	// Re-import with blank optional columns -> Unchanged == 2, preserving COSO, weights, LocationID, and notes.
	wbSame := buildCRPWorkbook(t, "", [][]any{
		rcmHeaders(),
		{
			"tec-003", "Ancaman Cyber Security", "ctl-tec-01", "Penerapan MFA dan audit log harian",
			"Preventive", "CISO", "IT Operations", nil,
			2026, nil, nil,
			5, 4, 4, 5, 4,
			nil, nil, nil, nil, nil,
			nil,
		},
		{
			"FIN-001", "Kesalahan Rekonsiliasi Kas", "CTL-FIN-01", "Rekonsiliasi bank mingguan",
			"Detective", "Finance Manager", "Finance", nil,
			2026, nil, nil,
			4, 4, 3, 5, 2,
			nil, nil, nil, nil, nil,
			nil,
		},
	})
	pSame, _ := importer.ReadWorkbook(wbSame, s, importer.DefaultLimits())
	repSame, err := importer.Run(ctx, s, pSame, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("Re-import Run: %v", err)
	}
	if repSame.Unchanged != 2 || repSame.Update != 0 {
		t.Fatalf("re-import report = %+v, want unchanged=2", repSame)
	}

	// Update ratings + COSO principles on row 1.
	wbUpd := buildCRPWorkbook(t, "", [][]any{
		rcmHeaders(),
		{
			"TEC-003", "Ancaman Cyber Security", "CTL-TEC-01", "Penerapan MFA dan audit log harian",
			"Preventive", "CISO", "IT Operations", nil,
			2026, "CA", "P10, P11, P12",
			5, 5, 5, 5, 4,
			nil, nil, nil, nil, nil,
			nil,
		},
	})
	pUpd, _ := importer.ReadWorkbook(wbUpd, s, importer.DefaultLimits())
	repUpd, err := importer.Run(ctx, s, pUpd, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("Update Run: %v", err)
	}
	if repUpd.Update != 1 || repUpd.Unchanged != 0 {
		t.Fatalf("update report = %+v, want update=1", repUpd)
	}
	tagsUpd, err := services.LoadRCMPrincipleCodes(db, []uuid.UUID{row1.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !stringSlicesEqual(tagsUpd[row1.ID], []string{"P10", "P11", "P12"}) {
		t.Errorf("updated COSO principles = %v, want [P10 P11 P12]", tagsUpd[row1.ID])
	}
}

func TestRCM_ValidationErrorsAndUnavailableMasters(t *testing.T) {
	_, s := setupRCMTest(
		t,
		fakeDepartments{depts: []masterclient.Department{deptFin, deptDup1, deptDup2}},
		fakeLocations{locs: []masterclient.Location{locHO, locOld}},
	)
	wb := buildCRPWorkbook(t, "", [][]any{
		rcmHeaders(),
		// Valid baseline row.
		{"RSK-1", "Risk One", "CTL-1", "Desc", "Preventive", "Owner", "Finance", "Head Office", 2026, "CA", "P10", 4, 4, 4, 4, 4, 20, 20, 20, 20, 20, ""},
		// Weight sum != 100.
		{"RSK-2", "Risk Two", "CTL-2", "Desc", "Preventive", "Owner", "Finance", "Head Office", 2026, nil, nil, 4, 4, 4, 4, 4, 30, 30, 20, 10, 5, ""},
		// Rating out of range.
		{"RSK-3", "Risk Three", "CTL-3", "Desc", "Preventive", "Owner", "Finance", "Head Office", 2026, nil, nil, 6, 4, 4, 4, 4, nil, nil, nil, nil, nil, ""},
		// Invalid control type.
		{"RSK-4", "Risk Four", "CTL-4", "Desc", "Manual", "Owner", "Finance", "Head Office", 2026, nil, nil, 4, 4, 4, 4, 4, nil, nil, nil, nil, nil, ""},
		// Unknown department.
		{"RSK-5", "Risk Five", "CTL-5", "Desc", "Preventive", "Owner", "Divisi Hilang", "Head Office", 2026, nil, nil, 4, 4, 4, 4, 4, nil, nil, nil, nil, nil, ""},
		// Ambiguous active department name.
		{"RSK-6", "Risk Six", "CTL-6", "Desc", "Preventive", "Owner", "Shared Division", "Head Office", 2026, nil, nil, 4, 4, 4, 4, 4, nil, nil, nil, nil, nil, ""},
		// Inactive branch on create.
		{"RSK-7", "Risk Seven", "CTL-7", "Desc", "Preventive", "Owner", "Finance", "Legacy Branch", 2026, nil, nil, 4, 4, 4, 4, 4, nil, nil, nil, nil, nil, ""},
		// Unknown COSO principle.
		{"RSK-8", "Risk Eight", "CTL-8", "Desc", "Preventive", "Owner", "Finance", "Head Office", 2026, "CA", "P99", 4, 4, 4, 4, 4, nil, nil, nil, nil, nil, ""},
		// COSO component mismatch.
		{"RSK-9", "Risk Nine", "CTL-9", "Desc", "Preventive", "Owner", "Finance", "Head Office", 2026, "CE", "P10", 4, 4, 4, 4, 4, nil, nil, nil, nil, nil, ""},
		// Duplicate (risk_code, control_code, year) of row 1.
		{"rsk-1", "Risk One", "ctl-1", "Desc", "Preventive", "Owner", "Finance", "Head Office", 2026, nil, nil, 4, 4, 4, 4, 4, nil, nil, nil, nil, nil, ""},
	})

	parsed, ferr := importer.ReadWorkbook(wb, s, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}
	rep, err := importer.Run(context.Background(), s, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("DryRun: %v", err)
	}
	if rep.Create != 1 || rep.Invalid != 9 {
		t.Fatalf("report = %+v, want create=1 invalid=9", rep)
	}
	codes := map[string]bool{}
	for _, e := range rep.Errors {
		codes[e.Code] = true
	}
	for _, want := range []string{
		codeWeightSumInvalid,
		importer.CodeOutOfRange,
		importer.CodeInvalidEnum,
		codeReferenceNotFound,
		codeAmbiguousReference,
		codeInvalidOption,
		codeCosoComponentMismatch,
		importer.CodeDuplicateInFile,
	} {
		if !codes[want] {
			t.Errorf("expected error code %s in %+v", want, rep.Errors)
		}
	}

	// Master services down -> DEPARTMENT_MASTER_UNAVAILABLE & LOCATION_MASTER_UNAVAILABLE.
	_, sDown := setupRCMTest(
		t,
		fakeDepartments{err: errors.New("dept down")},
		fakeLocations{err: errors.New("loc down")},
	)
	wbDown := buildCRPWorkbook(t, "", [][]any{
		rcmHeaders(),
		{"RSK-1", "Risk One", "CTL-1", "Desc", "Preventive", "Owner", "Finance", "Head Office", 2026, nil, nil, 4, 4, 4, 4, 4, nil, nil, nil, nil, nil, ""},
	})
	pDown, _ := importer.ReadWorkbook(wbDown, sDown, importer.DefaultLimits())
	repDown, _ := importer.Run(context.Background(), sDown, pDown, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	downCodes := map[string]bool{}
	for _, e := range repDown.Errors {
		downCodes[e.Code] = true
	}
	if !downCodes[codeDepartmentMasterUnavailable] || !downCodes[codeLocationMasterUnavailable] {
		t.Fatalf("expected unavailable errors, got %+v", repDown.Errors)
	}
}

func TestRCM_CustomAuditSpreadsheetAutoMapping(t *testing.T) {
	db, s := setupRCMTest(
		t,
		fakeDepartments{depts: []masterclient.Department{deptFin}},
		fakeLocations{locs: []masterclient.Location{locHO}},
	)
	ctx := context.Background()

	custom := buildCRPWorkbook(t, "Matriks Kontrol 2026", [][]any{
		{"RISK CONTROL MATRIX INTERNAL AUDIT 2026"},
		{nil},
		{
			"Tahun", "Kode Kontrol", "Kode Risiko", "Peristiwa Risiko",
			"Aktivitas Kontrol", "Jenis Kontrol", "PIC Kontrol", "Unit Kerja",
			"Komponen COSO 2013", "Prinsip COSO",
			"Rating Desain", "Rating Operasi", "Rating Kelengkapan", "Rating Ketepatan Waktu", "Rating Automasi",
		},
		{
			2026, "CTL-01", "FIN-01", "Salah catat jurnal",
			"Approval manajer keuangan", "Preventif", "Finance Mgr", "Finance",
			"Aktivitas Pengendalian", "P10, P12",
			4, 5, 4, 4, 3,
		},
	})

	insp, ferr := importer.InspectWorkbook(ctx, custom, s, importer.DefaultLimits(), importer.InspectOptions{})
	if ferr != nil {
		t.Fatalf("InspectWorkbook: %v", ferr)
	}
	if insp.SelectedSheet != "Matriks Kontrol 2026" || insp.HeaderRow != 3 || len(insp.MissingRequired) != 0 {
		t.Fatalf("InspectWorkbook = %+v", insp)
	}
	if got := insp.SuggestedValueMaps["control_type"]["Preventif"]; got != "Preventive" {
		t.Errorf("control_type suggestion = %q, want Preventive", got)
	}
	if got := insp.SuggestedValueMaps["coso_component_code"]["Aktivitas Pengendalian"]; got != "CA" {
		t.Errorf("coso_component_code suggestion = %q, want CA", got)
	}

	var colMappings []importer.ColumnMapping
	for _, sg := range insp.Suggestions {
		if sg.SourceIndex != nil {
			idx := *sg.SourceIndex
			colMappings = append(colMappings, importer.ColumnMapping{
				ColumnKey:    sg.ColumnKey,
				SourceHeader: sg.SourceHeader,
				SourceIndex:  &idx,
			})
		}
	}
	spec := &importer.MappingSpec{
		Sheet:     insp.SelectedSheet,
		HeaderRow: insp.HeaderRow,
		Columns:   colMappings,
		ValueMaps: insp.SuggestedValueMaps,
	}
	parsed, ferr := importer.ReadWorkbookWithMapping(custom, s, importer.DefaultLimits(), spec)
	if ferr != nil {
		t.Fatalf("ReadWorkbookWithMapping: %v", ferr)
	}
	rep, err := importer.Run(ctx, s, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Create != 1 || rep.Invalid != 0 {
		t.Fatalf("Run report = %+v, want create=1 invalid=0", rep)
	}

	var saved models.RiskControlMatrix
	if err := db.First(&saved, "risk_code = ? AND control_code = ?", "FIN-01", "CTL-01").Error; err != nil {
		t.Fatal(err)
	}
	if saved.ControlType != "Preventive" || saved.CosoComponentCode == nil || *saved.CosoComponentCode != "CA" || math.Abs(saved.TotalWeightedScore-80.0) > 1e-6 {
		t.Fatalf("unexpected saved RCM: %+v", saved)
	}
}
