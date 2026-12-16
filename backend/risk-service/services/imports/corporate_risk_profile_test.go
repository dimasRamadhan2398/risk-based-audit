package imports

import (
	"bytes"
	"context"
	"errors"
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

type fakeLocations struct {
	locs []masterclient.Location
	err  error
}

func (f fakeLocations) ListLocations(context.Context) ([]masterclient.Location, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.locs, nil
}

var (
	locHO  = masterclient.Location{ID: uuid.MustParse("11111111-1111-1111-1111-111111111111"), Name: "Head Office", IsActive: true}
	locSby = masterclient.Location{ID: uuid.MustParse("22222222-2222-2222-2222-222222222222"), Name: "Surabaya Branch", IsActive: true}
	locOld = masterclient.Location{ID: uuid.MustParse("33333333-3333-3333-3333-333333333333"), Name: "Legacy Branch", IsActive: false}
)

func setupCRPTest(t *testing.T, locSrc masterclient.LocationSource) (*gorm.DB, *importer.Schema) {
	t.Helper()
	db := sqlitetest.Open(t,
		&models.RiskLevel{},
		&models.RiskProfile{},
		&models.RiskRegister{},
		&models.RiskAssessment{},
		&importer.Job{},
		&importer.MappingProfile{},
	)
	riskSvc := services.NewRiskService(repositories.NewRiskRepository(db), locSrc)
	reg := NewRegistry(Deps{DB: db, RiskService: riskSvc, Locations: locSrc})
	s, ok := reg.Get("risk.corporate_risk_profile")
	if !ok {
		t.Fatal("risk.corporate_risk_profile not registered")
	}
	return db, s
}

func buildCRPWorkbook(t *testing.T, sheet string, rows [][]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	if sheet == "" {
		sheet = importer.SheetData
	}
	if sheet != "Sheet1" {
		_ = f.SetSheetName("Sheet1", sheet)
	}
	for rIdx, row := range rows {
		for cIdx, val := range row {
			if val == nil {
				continue
			}
			cell, _ := excelize.CoordinatesToCellName(cIdx+1, rIdx+1)
			_ = f.SetCellValue(sheet, cell, val)
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatalf("write xlsx: %v", err)
	}
	return buf.Bytes()
}

func crpHeaders() []any {
	return []any{
		"Nama Risiko", "Kategori Risiko", "Cabang / Lokasi", "Tahun Fiskal",
		"Dampak Q1", "Kemungkinan Q1", "Dampak Q2", "Kemungkinan Q2",
		"Dampak Q3", "Kemungkinan Q3", "Dampak Q4", "Kemungkinan Q4",
		"Deskripsi",
	}
}

func TestCRP_TemplateIncludesActiveLocationsAndNoComputedCols(t *testing.T) {
	_, s := setupCRPTest(t, fakeLocations{locs: []masterclient.Location{locHO, locSby, locOld}})
	b, err := importer.BuildTemplate(context.Background(), s, importer.DefaultLimits())
	if err != nil {
		t.Fatalf("BuildTemplate: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	defer f.Close()

	dataCols, err := f.GetRows(importer.SheetData)
	if err != nil || len(dataCols) == 0 {
		t.Fatalf("Data sheet rows err=%v len=%d", err, len(dataCols))
	}
	if len(dataCols[0]) != 13 {
		t.Fatalf("template column count = %d, want 13: %v", len(dataCols[0]), dataCols[0])
	}
	for _, h := range dataCols[0] {
		low := strings.ToLower(h)
		if strings.Contains(low, "skor") || strings.Contains(low, "level") {
			t.Errorf("template should not include computed column %q", h)
		}
	}

	// SheetLists should include active locations Head Office & Surabaya Branch, not Legacy Branch.
	listsRows, _ := f.GetRows(importer.SheetLists)
	var listVals []string
	for _, r := range listsRows {
		for _, c := range r {
			if c != "" {
				listVals = append(listVals, c)
			}
		}
	}
	joined := strings.Join(listVals, "|")
	if !strings.Contains(joined, "Head Office") || !strings.Contains(joined, "Surabaya Branch") {
		t.Errorf("expected active locations in Daftar sheet, got %v", listVals)
	}
	if strings.Contains(joined, "Legacy Branch") {
		t.Errorf("inactive location should not be listed in Daftar sheet: %v", listVals)
	}
}

func TestCRP_CreateUpsertAndMultiYear(t *testing.T) {
	locSrc := fakeLocations{locs: []masterclient.Location{locHO, locSby}}
	db, s := setupCRPTest(t, locSrc)

	wb := buildCRPWorkbook(t, "", [][]any{
		crpHeaders(),
		// Row 2: Full Q1..Q4, branch by name
		{"Kegagalan Pembayaran", "Technology", "Head Office", 2026, 5, 4, 4, 3, 3, 3, 2, 2, "Gangguan jaringan core"},
		// Row 3: Q1 only -> Q2..Q4 default to Q1, branch by UUID
		{"Fraud Internal", "Financial", locSby.ID.String(), 2026, 4, 4, nil, nil, nil, nil, nil, nil, ""},
		// Row 4: Unassigned branch (blank)
		{"Risiko Kepatuhan Umum", "Compliance", nil, 2026, 3, 2, nil, nil, nil, nil, nil, nil, "Kepatuhan regulasi"},
		// Row 5: Multi-year row for same (name, branch) in 2025 -> should attach to Row 2's RiskRegister!
		{"Kegagalan Pembayaran", "Technology", "Head Office", 2025, 3, 2, 3, 2, 3, 2, 3, 2, "Data historis 2025"},
	})

	parsed, ferr := importer.ReadWorkbook(wb, s, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}
	rep, err := importer.Run(context.Background(), s, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("Run commit: err=%v rep=%+v", err, rep)
	}
	if rep.Create != 4 || rep.Invalid != 0 {
		t.Fatalf("commit report = %+v, want create=4 invalid=0", rep)
	}

	var regCount int64
	db.Model(&models.RiskRegister{}).Count(&regCount)
	if regCount != 3 {
		t.Fatalf("RiskRegister count = %d, want 3 (2025+2026 share one register)", regCount)
	}
	var astCount int64
	db.Model(&models.RiskAssessment{}).Count(&astCount)
	if astCount != 4 {
		t.Fatalf("RiskAssessment count = %d, want 4", astCount)
	}

	// Verify Q1->Q4 default fill and computed RiskLevelQ* on Fraud Internal.
	var fraudReg models.RiskRegister
	if err := db.Preload("Profile").Preload("Assessments").First(&fraudReg, "risk_event = ?", "Fraud Internal").Error; err != nil {
		t.Fatalf("load Fraud Internal: %v", err)
	}
	if fraudReg.Profile.LocationID == nil || *fraudReg.Profile.LocationID != locSby.ID || fraudReg.Profile.LocationName != "Surabaya Branch" {
		t.Fatalf("unexpected location on Fraud Internal: %+v", fraudReg.Profile)
	}
	if len(fraudReg.Assessments) != 1 || fraudReg.Assessments[0].ImpactQ4 != 4 || fraudReg.Assessments[0].RiskLevelQ1 != services.RiskLevelCodeModerateHigh {
		t.Fatalf("unexpected Fraud Internal assessment: %+v", fraudReg.Assessments)
	}

	// Re-import exact same file -> all 4 rows unchanged.
	rep2, err := importer.Run(context.Background(), s, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep2.Unchanged != 4 || rep2.Create != 0 || rep2.Update != 0 {
		t.Fatalf("idempotent re-import: err=%v rep=%+v", err, rep2)
	}

	// Update ONLY Q2 on 2026 & update 2025 without overwriting 2026 or blanking description/Q4.
	updWB := buildCRPWorkbook(t, "", [][]any{
		{"Nama Risiko", "Kategori Risiko", "Cabang / Lokasi", "Tahun Fiskal", "Dampak Q1", "Kemungkinan Q1", "Dampak Q2", "Deskripsi"},
		{"kegagalan pembayaran", "Technology", "head office", 2026, 5, 4, 5, nil},
		{"Kegagalan Pembayaran", "Technology", "Head Office", 2025, 2, 2, 2, "Revisi 2025"},
	})
	updParsed, ferr := importer.ReadWorkbook(updWB, s, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook update: %v", ferr)
	}
	rep3, err := importer.Run(context.Background(), s, updParsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil || rep3.Update != 2 || rep3.Create != 0 {
		t.Fatalf("update report: err=%v rep=%+v", err, rep3)
	}

	var payReg models.RiskRegister
	if err := db.Preload("Profile").Preload("Assessments").First(&payReg, "LOWER(risk_event) = ?", "kegagalan pembayaran").Error; err != nil {
		t.Fatalf("load Kegagalan Pembayaran: %v", err)
	}
	// Latest (2026) Register RiskEvent & Profile Description must stay intact (not overwritten by 2025 row!).
	if payReg.RiskEvent != "Kegagalan Pembayaran" || payReg.Profile.Description != "Gangguan jaringan core" {
		t.Fatalf("latest register/profile unexpectedly modified: %+v / %+v", payReg.RiskEvent, payReg.Profile.Description)
	}
	for _, a := range payReg.Assessments {
		switch a.Year {
		case 2026:
			if a.ImpactQ2 != 5 || a.ImpactQ4 != 2 || a.Description != "Gangguan jaringan core" {
				t.Fatalf("2026 assessment unexpected: %+v", a)
			}
		case 2025:
			if a.ImpactQ1 != 2 || a.Description != "Revisi 2025" {
				t.Fatalf("2025 assessment unexpected: %+v", a)
			}
		}
	}
}

func TestCRP_ValidationAndUnavailableMaster(t *testing.T) {
	_, s := setupCRPTest(t, fakeLocations{locs: []masterclient.Location{locHO}})
	wb := buildCRPWorkbook(t, "", [][]any{
		crpHeaders(),
		{"Unknown Branch Risk", "Financial", "Cabang Fiktif", 2026, 3, 3, nil, nil, nil, nil, nil, nil, ""},
		{"Out Of Range", "Financial", "Head Office", 2026, 6, 3, nil, nil, nil, nil, nil, nil, ""},
		{"Bad Category", "NonExistent", "Head Office", 2026, 3, 3, nil, nil, nil, nil, nil, nil, ""},
		{"Dup Risk", "Strategic", "Head Office", 2026, 3, 3, nil, nil, nil, nil, nil, nil, ""},
		{"Dup Risk", "Strategic", "Head Office", 2026, 4, 4, nil, nil, nil, nil, nil, nil, ""},
	})
	parsed, ferr := importer.ReadWorkbook(wb, s, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}
	rep, err := importer.Run(context.Background(), s, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("DryRun: %v", err)
	}
	if rep.Create != 1 || rep.Invalid != 4 {
		t.Fatalf("report = %+v, want create=1 invalid=4", rep)
	}
	codes := map[string]bool{}
	for _, e := range rep.Errors {
		codes[e.Code] = true
	}
	for _, want := range []string{codeReferenceNotFound, importer.CodeOutOfRange, importer.CodeInvalidEnum, importer.CodeDuplicateInFile} {
		if !codes[want] {
			t.Errorf("expected error code %s in %+v", want, rep.Errors)
		}
	}

	// Master-service down should surface LOCATION_MASTER_UNAVAILABLE when branch is filled.
	_, sDown := setupCRPTest(t, fakeLocations{err: errors.New("connection refused")})
	wbDown := buildCRPWorkbook(t, "", [][]any{
		crpHeaders(),
		{"Some Risk", "Financial", "Head Office", 2026, 3, 3, nil, nil, nil, nil, nil, nil, ""},
	})
	pDown, _ := importer.ReadWorkbook(wbDown, sDown, importer.DefaultLimits())
	repDown, _ := importer.Run(context.Background(), sDown, pDown, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if repDown.Invalid != 1 || len(repDown.Errors) == 0 || repDown.Errors[0].Code != codeLocationMasterUnavailable {
		t.Fatalf("expected LOCATION_MASTER_UNAVAILABLE, got %+v", repDown)
	}
}

func TestCRP_CustomAuditWorkbookAutoMapping(t *testing.T) {
	_, s := setupCRPTest(t, fakeLocations{locs: []masterclient.Location{locHO}})
	custom := buildCRPWorkbook(t, "Daftar Risiko", [][]any{
		{"REGISTER RISIKO AUDIT 2026"},
		{nil},
		{"Peristiwa Risiko", "Kategori", "Cabang", "Tahun", "Dampak", "Kemungkinan", "Keterangan"},
		{"Risiko Likuiditas", "Keuangan", "Head Office", 2026, 4, 3, "Cadangan kas menipis"},
	})
	insp, ferr := importer.InspectWorkbook(context.Background(), custom, s, importer.DefaultLimits(), importer.InspectOptions{})
	if ferr != nil {
		t.Fatalf("InspectWorkbook: %v", ferr)
	}
	if insp.HeaderRow != 3 || len(insp.MissingRequired) != 0 {
		t.Fatalf("InspectWorkbook = %+v", insp)
	}
	if insp.SuggestedValueMaps["category"]["Keuangan"] != "Financial" {
		t.Fatalf("expected category value suggestion Keuangan -> Financial, got %+v", insp.SuggestedValueMaps)
	}
}
