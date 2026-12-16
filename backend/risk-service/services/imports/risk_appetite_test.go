package imports

import (
	"bytes"
	"context"
	"math"
	"testing"

	"risk-service/models"
	"risk-service/pkg/importer"
	"risk-service/pkg/sqlitetest"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

func setupRiskAppetiteTest(t *testing.T) (*gorm.DB, *importer.Schema) {
	t.Helper()
	db := sqlitetest.Open(t,
		&models.RiskAppetite{},
		&importer.Job{},
		&importer.MappingProfile{},
	)
	reg := NewRegistry(Deps{DB: db})
	s, ok := reg.Get("risk.risk_appetite")
	if !ok {
		t.Fatal("risk.risk_appetite not registered")
	}
	return db, s
}

func raHeaders() []any {
	return []any{"Pernyataan Selera Risiko", "Batas Ambang (Threshold)", "Status"}
}

func TestRiskAppetite_TemplateStructure(t *testing.T) {
	_, s := setupRiskAppetiteTest(t)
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
		t.Fatalf("Data sheet rows err=%v len=%d", err, len(rows))
	}
	wantHeaders := []string{"Pernyataan Selera Risiko *", "Batas Ambang (Threshold) *", "Status"}
	if len(rows[0]) != len(wantHeaders) {
		t.Fatalf("header count = %d, want %d: %v", len(rows[0]), len(wantHeaders), rows[0])
	}
	for i, w := range wantHeaders {
		if rows[0][i] != w {
			t.Errorf("header[%d] = %q, want %q", i, rows[0][i], w)
		}
	}

	listRows, err := f.GetRows(importer.SheetLists)
	if err != nil {
		t.Fatalf("SheetLists rows err=%v", err)
	}
	found := map[string]bool{}
	for _, r := range listRows {
		for _, cell := range r {
			found[cell] = true
		}
	}
	for _, st := range []string{"DRAFT", "SUBMITTED", "APPROVED"} {
		if !found[st] {
			t.Errorf("expected enum %q in SheetLists", st)
		}
	}
}

func TestRiskAppetite_UpsertCreateUpdateUnchangedAndDefaults(t *testing.T) {
	db, s := setupRiskAppetiteTest(t)
	ctx := context.Background()

	wb := buildCRPWorkbook(t, "", [][]any{
		raHeaders(),
		{"Risiko rendah dapat diterima tanpa mitigasi", 10, nil},
		{"Risiko sedang wajib memiliki rencana mitigasi", 15.556, "APPROVED"},
		{"Toleransi nol terhadap kecurangan internal", 0, "SUBMITTED"},
	})
	parsed, ferr := importer.ReadWorkbook(wb, s, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}

	dryRep, err := importer.Run(ctx, s, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("DryRun: %v", err)
	}
	if dryRep.Create != 3 || dryRep.Invalid != 0 {
		t.Fatalf("DryRun report = %+v, want create=3 invalid=0", dryRep)
	}

	commitRep, err := importer.Run(ctx, s, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if commitRep.Create != 3 || commitRep.Invalid != 0 {
		t.Fatalf("Commit report = %+v, want create=3 invalid=0", commitRep)
	}

	var rows []models.RiskAppetite
	if err := db.Order("threshold_limit ASC").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("DB rows = %d, want 3", len(rows))
	}
	if rows[0].ThresholdLimit != 0 || rows[0].Status != models.RiskAppetiteStatusSubmitted {
		t.Errorf("row[0] = %+v, want threshold=0 status=SUBMITTED", rows[0])
	}
	if rows[1].ThresholdLimit != 10 || rows[1].Status != models.RiskAppetiteStatusDraft {
		t.Errorf("row[1] = %+v, want threshold=10 status=DRAFT", rows[1])
	}
	if math.Abs(rows[2].ThresholdLimit-15.56) > 1e-9 || rows[2].Status != models.RiskAppetiteStatusApproved {
		t.Errorf("row[2] = %+v, want threshold=15.56 status=APPROVED", rows[2])
	}

	// Re-import identical values (with blank status on the APPROVED row) -> Unchanged == 3, APPROVED preserved.
	wbSame := buildCRPWorkbook(t, "", [][]any{
		raHeaders(),
		{"Risiko rendah dapat diterima tanpa mitigasi", 10, nil},
		{"Risiko sedang wajib memiliki rencana mitigasi", 15.556, nil},
		{"Toleransi nol terhadap kecurangan internal", 0, "SUBMITTED"},
	})
	pSame, _ := importer.ReadWorkbook(wbSame, s, importer.DefaultLimits())
	repSame, err := importer.Run(ctx, s, pSame, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("Re-import commit: %v", err)
	}
	if repSame.Unchanged != 3 || repSame.Update != 0 {
		t.Fatalf("re-import report = %+v, want unchanged=3", repSame)
	}

	// Case-insensitive natural key update with new threshold 12.5 and blank status preserves APPROVED.
	wbUpdThresh := buildCRPWorkbook(t, "", [][]any{
		raHeaders(),
		{"RISIKO SEDANG WAJIB MEMILIKI RENCANA MITIGASI", 12.5, nil},
	})
	pUpdT, _ := importer.ReadWorkbook(wbUpdThresh, s, importer.DefaultLimits())
	repUpdT, err := importer.Run(ctx, s, pUpdT, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("Update threshold: %v", err)
	}
	if repUpdT.Update != 1 || repUpdT.Unchanged != 0 {
		t.Fatalf("update threshold report = %+v, want update=1", repUpdT)
	}
	var updated models.RiskAppetite
	if err := db.First(&updated, "id = ?", rows[2].ID).Error; err != nil {
		t.Fatal(err)
	}
	if updated.ThresholdLimit != 12.5 || updated.Status != models.RiskAppetiteStatusApproved {
		t.Fatalf("after blank-status update: threshold=%v status=%s, want 12.5 APPROVED", updated.ThresholdLimit, updated.Status)
	}

	// Explicit status change DRAFT -> SUBMITTED.
	wbUpdStatus := buildCRPWorkbook(t, "", [][]any{
		raHeaders(),
		{"Risiko rendah dapat diterima tanpa mitigasi", 10, "SUBMITTED"},
	})
	pUpdS, _ := importer.ReadWorkbook(wbUpdStatus, s, importer.DefaultLimits())
	repUpdS, err := importer.Run(ctx, s, pUpdS, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("Update status: %v", err)
	}
	if repUpdS.Update != 1 {
		t.Fatalf("update status report = %+v, want update=1", repUpdS)
	}
	var statusRow models.RiskAppetite
	if err := db.First(&statusRow, "id = ?", rows[1].ID).Error; err != nil {
		t.Fatal(err)
	}
	if statusRow.Status != models.RiskAppetiteStatusSubmitted {
		t.Fatalf("status = %s, want SUBMITTED", statusRow.Status)
	}
}

func TestRiskAppetite_ValidationErrorsAndDuplicateInFile(t *testing.T) {
	_, s := setupRiskAppetiteTest(t)
	wb := buildCRPWorkbook(t, "", [][]any{
		raHeaders(),
		{"Ambang Negatif", -1, "DRAFT"},
		{"Ambang Non Numerik", "sepuluh", "DRAFT"},
		{"Status Tidak Valid", 10, "REJECTED"},
		{"", 5, "DRAFT"},
		{"=1+1", 5, "DRAFT"},
		{"Pernyataan Unik", 10, "DRAFT"},
		{"pernyataan unik", 12, "APPROVED"},
	})
	parsed, ferr := importer.ReadWorkbook(wb, s, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}
	rep, err := importer.Run(context.Background(), s, parsed, importer.DefaultLimits(), importer.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("DryRun: %v", err)
	}
	if rep.Create != 1 || rep.Invalid != 6 {
		t.Fatalf("report = %+v, want create=1 invalid=6", rep)
	}
	codes := map[string]bool{}
	for _, e := range rep.Errors {
		codes[e.Code] = true
	}
	for _, want := range []string{
		importer.CodeOutOfRange,
		importer.CodeInvalidNumber,
		importer.CodeInvalidEnum,
		importer.CodeRequired,
		importer.CodeFormulaLike,
		importer.CodeDuplicateInFile,
	} {
		if !codes[want] {
			t.Errorf("expected error code %s in %+v", want, rep.Errors)
		}
	}
}

func TestRiskAppetite_SoftDeletedStatementRecreatesCleanly(t *testing.T) {
	db, s := setupRiskAppetiteTest(t)
	ctx := context.Background()

	old := models.RiskAppetite{
		ID:             uuid.New(),
		Statement:      "Kebijakan lama yang sudah dihapus",
		ThresholdLimit: 5,
		Status:         models.RiskAppetiteStatusDraft,
	}
	if err := db.Create(&old).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&old).Error; err != nil {
		t.Fatal(err)
	}

	wb := buildCRPWorkbook(t, "", [][]any{
		raHeaders(),
		{"Kebijakan lama yang sudah dihapus", 8.5, "APPROVED"},
	})
	parsed, ferr := importer.ReadWorkbook(wb, s, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}
	rep, err := importer.Run(ctx, s, parsed, importer.DefaultLimits(), importer.RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Create != 1 {
		t.Fatalf("report = %+v, want create=1", rep)
	}
	var activeCount int64
	db.Model(&models.RiskAppetite{}).Count(&activeCount)
	if activeCount != 1 {
		t.Fatalf("active count = %d, want 1", activeCount)
	}
}

func TestRiskAppetite_CustomAuditSpreadsheetAutoMapping(t *testing.T) {
	db, s := setupRiskAppetiteTest(t)
	ctx := context.Background()

	custom := buildCRPWorkbook(t, "Daftar RAS 2026", [][]any{
		{"RISK APPETITE STATEMENT PERUSAHAAN"},
		{nil},
		{"Status Persetujuan", "Batas Toleransi", "Risk Appetite Statement"},
		{"Draf", "0", "Zero tolerance untuk pelanggaran kepatuhan"},
		{"Diusulkan", "12,5", "Toleransi risiko operasional moderat"},
		{"Disahkan", "25.75", "Batas atas eksposur proyek strategis"},
	})

	insp, ferr := importer.InspectWorkbook(ctx, custom, s, importer.DefaultLimits(), importer.InspectOptions{})
	if ferr != nil {
		t.Fatalf("InspectWorkbook: %v", ferr)
	}
	if insp.SelectedSheet != "Daftar RAS 2026" || insp.HeaderRow != 3 || len(insp.MissingRequired) != 0 {
		t.Fatalf("InspectWorkbook = %+v", insp)
	}

	var colMappings []importer.ColumnMapping
	byKey := map[string]importer.ColumnSuggestion{}
	for _, sg := range insp.Suggestions {
		byKey[sg.ColumnKey] = sg
		if sg.SourceIndex != nil {
			idx := *sg.SourceIndex
			colMappings = append(colMappings, importer.ColumnMapping{
				ColumnKey:    sg.ColumnKey,
				SourceHeader: sg.SourceHeader,
				SourceIndex:  &idx,
			})
		}
	}
	for _, key := range []string{"statement", "threshold_limit", "status"} {
		if byKey[key].SourceIndex == nil {
			t.Fatalf("expected column %q to auto-map, got %+v", key, byKey[key])
		}
	}
	for raw, want := range map[string]string{
		"Draf":      "DRAFT",
		"Diusulkan": "SUBMITTED",
		"Disahkan":  "APPROVED",
	} {
		if got := insp.SuggestedValueMaps["status"][raw]; got != want {
			t.Errorf("SuggestedValueMaps[status][%q] = %q, want %q", raw, got, want)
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
	if rep.Create != 3 || rep.Invalid != 0 {
		t.Fatalf("Run report = %+v, want create=3 invalid=0", rep)
	}

	var saved []models.RiskAppetite
	if err := db.Order("threshold_limit ASC").Find(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if len(saved) != 3 {
		t.Fatalf("saved count = %d, want 3", len(saved))
	}
	if saved[0].ThresholdLimit != 0 || saved[0].Status != models.RiskAppetiteStatusDraft ||
		saved[1].ThresholdLimit != 12.5 || saved[1].Status != models.RiskAppetiteStatusSubmitted ||
		saved[2].ThresholdLimit != 25.75 || saved[2].Status != models.RiskAppetiteStatusApproved {
		t.Fatalf("unexpected saved rows: %+v", saved)
	}
}
