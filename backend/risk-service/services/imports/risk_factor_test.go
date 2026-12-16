package imports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"risk-service/models"
	"risk-service/pkg/importer"
	"risk-service/pkg/sqlitetest"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
	"gorm.io/gorm"
)

func setupRiskFactorTest(t *testing.T) (*gorm.DB, *importer.Schema) {
	t.Helper()
	db := sqlitetest.Open(t,
		&models.StandardRiskFactor{},
		&models.CorporateRiskFactor{},
		&importer.Job{},
		&importer.MappingProfile{},
	)
	reg := NewRegistry(Deps{DB: db})
	s, ok := reg.Get("risk.risk_factor")
	if !ok {
		t.Fatal("risk.risk_factor not registered")
	}
	return db, s
}

func rfHeaders() []any {
	return []any{
		"Nama Faktor Risiko",
		"Deskripsi",
		"Panduan Skor 5 (High)",
		"Panduan Skor 4 (Medium to High)",
		"Panduan Skor 3 (Medium)",
		"Panduan Skor 2 (Low to Medium)",
		"Panduan Skor 1 (Low)",
	}
}

func runRiskFactorWB(t *testing.T, ctx context.Context, s *importer.Schema, wb []byte, opts importer.RunOptions) (*importer.Report, error) {
	t.Helper()
	parsed, ferr := importer.ReadWorkbook(wb, s, importer.DefaultLimits())
	if ferr != nil {
		t.Fatalf("ReadWorkbook: %v", ferr)
	}
	return importer.Run(ctx, s, parsed, importer.DefaultLimits(), opts)
}

func TestRiskFactor_TemplateHeaders(t *testing.T) {
	_, s := setupRiskFactorTest(t)

	if s.Title != "Standard Risk Factors" {
		t.Errorf("Title = %q, want %q", s.Title, "Standard Risk Factors")
	}
	if s.Version != 2 {
		t.Errorf("Version = %d, want 2", s.Version)
	}
	if len(s.KeyColumns) != 1 || s.KeyColumns[0] != "name" {
		t.Errorf("KeyColumns = %v, want [name]", s.KeyColumns)
	}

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
	wantHeaders := []string{
		"Nama Faktor Risiko *",
		"Deskripsi",
		"Panduan Skor 5 (High) *",
		"Panduan Skor 4 (Medium to High) *",
		"Panduan Skor 3 (Medium) *",
		"Panduan Skor 2 (Low to Medium) *",
		"Panduan Skor 1 (Low) *",
	}
	if len(rows[0]) != len(wantHeaders) {
		t.Fatalf("header count = %d, want %d: %v", len(rows[0]), len(wantHeaders), rows[0])
	}
	for i, w := range wantHeaders {
		if rows[0][i] != w {
			t.Errorf("header[%d] = %q, want %q", i, rows[0][i], w)
		}
		if rows[0][i] == "Faktor Risiko Standar *" || rows[0][i] == "Bobot (%) *" {
			t.Errorf("unexpected legacy header %q", rows[0][i])
		}
	}
}

func TestRiskFactor_CreateAndIdempotentReimport(t *testing.T) {
	db, s := setupRiskFactorTest(t)
	ctx := context.Background()

	wb := buildCRPWorkbook(t, "", [][]any{
		rfHeaders(),
		{"Cyber Resilience", "Ketahanan terhadap insiden siber", "Kritis 5", "Tinggi 4", "Sedang 3", "Rendah 2", "Minimal 1"},
		{"Data Privacy", "", "Kebocoran masif", "Dampak besar", "Insiden terbatas", "Minor internal", "Tidak ada dampak"},
	})

	repPrev, err := runRiskFactorWB(t, ctx, s, wb, importer.RunOptions{DryRun: true})
	if err != nil {
		t.Fatalf("DryRun: %v (errs=%+v)", err, repPrev.Errors)
	}
	if repPrev.Create != 2 || repPrev.Invalid != 0 {
		t.Fatalf("preview = %+v, want Create=2 Invalid=0", repPrev)
	}

	repCommit, err := runRiskFactorWB(t, ctx, s, wb, importer.RunOptions{})
	if err != nil {
		t.Fatalf("Commit: %v (errs=%+v)", err, repCommit.Errors)
	}
	if repCommit.Create != 2 {
		t.Fatalf("commit = %+v, want Create=2", repCommit)
	}

	var corpCount int64
	db.Model(&models.CorporateRiskFactor{}).Count(&corpCount)
	if corpCount != 0 {
		t.Fatalf("CorporateRiskFactor count = %d, want 0 (untouched)", corpCount)
	}

	var cyber models.StandardRiskFactor
	if err := db.Where("name = ?", "Cyber Resilience").First(&cyber).Error; err != nil {
		t.Fatalf("load Cyber Resilience: %v", err)
	}
	if cyber.Description != "Ketahanan terhadap insiden siber" {
		t.Errorf("Description = %q", cyber.Description)
	}
	var parsed []scoreGuideline
	if err := json.Unmarshal([]byte(cyber.ScoreGuidelines), &parsed); err != nil {
		t.Fatalf("unmarshal ScoreGuidelines: %v", err)
	}
	wantScores := []int{5, 4, 3, 2, 1}
	wantDescs := []string{"Kritis 5", "Tinggi 4", "Sedang 3", "Rendah 2", "Minimal 1"}
	if len(parsed) != 5 {
		t.Fatalf("ScoreGuidelines len = %d, want 5: %s", len(parsed), cyber.ScoreGuidelines)
	}
	for i := range wantScores {
		if parsed[i].Score != wantScores[i] || parsed[i].Desc != wantDescs[i] {
			t.Errorf("guideline[%d] = %+v, want score=%d desc=%q", i, parsed[i], wantScores[i], wantDescs[i])
		}
	}

	// Reformat JSON with whitespace and reverse array order in DB; re-import with different casing must be Unchanged.
	reordered := `[{"score":1,"desc":" Minimal 1 "},{"score":2,"desc":"Rendah 2"},{"score":3,"desc":"Sedang 3"},{"score":4,"desc":"Tinggi 4"},{"score":5,"desc":"Kritis 5"}]`
	if err := db.Model(&cyber).Update("score_guidelines", reordered).Error; err != nil {
		t.Fatalf("update ScoreGuidelines: %v", err)
	}

	wbRe := buildCRPWorkbook(t, "", [][]any{
		rfHeaders(),
		{"  cyber resilience ", "Ketahanan terhadap insiden siber", "Kritis 5", "Tinggi 4", "Sedang 3", "Rendah 2", "Minimal 1"},
		{"Data Privacy", "", "Kebocoran masif", "Dampak besar", "Insiden terbatas", "Minor internal", "Tidak ada dampak"},
	})
	repRe, err := runRiskFactorWB(t, ctx, s, wbRe, importer.RunOptions{})
	if err != nil {
		t.Fatalf("Reimport: %v", err)
	}
	if repRe.Unchanged != 2 || repRe.Create != 0 || repRe.Update != 0 {
		t.Fatalf("reimport = %+v, want Unchanged=2", repRe)
	}
}

func TestRiskFactor_UpdateAndPreserveBlankDescription(t *testing.T) {
	db, s := setupRiskFactorTest(t)
	ctx := context.Background()

	now := time.Now()
	origGuidelines := `[{"score":5,"desc":"Lama 5"},{"score":4,"desc":"Lama 4"},{"score":3,"desc":"Lama 3"},{"score":2,"desc":"Lama 2"},{"score":1,"desc":"Lama 1"}]`
	existing := models.StandardRiskFactor{
		ID:              uuid.New(),
		Name:            "Third Party Risk",
		Description:     "Deskripsi awal yang harus dipertahankan",
		ScoreGuidelines: origGuidelines,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := db.Create(&existing).Error; err != nil {
		t.Fatalf("seed StandardRiskFactor: %v", err)
	}

	// Update score_5 with case-insensitive match and blank description -> preserves original Description and Name casing.
	wbBlankDesc := buildCRPWorkbook(t, "", [][]any{
		rfHeaders(),
		{"  third party risk ", "", "Baru 5", "Lama 4", "Lama 3", "Lama 2", "Lama 1"},
	})
	rep1, err := runRiskFactorWB(t, ctx, s, wbBlankDesc, importer.RunOptions{})
	if err != nil {
		t.Fatalf("Update blank desc: %v", err)
	}
	if rep1.Update != 1 || rep1.Create != 0 {
		t.Fatalf("rep1 = %+v, want Update=1", rep1)
	}
	var after1 models.StandardRiskFactor
	db.First(&after1, "id = ?", existing.ID)
	if after1.Name != "Third Party Risk" {
		t.Errorf("Name = %q, want preserved casing 'Third Party Risk'", after1.Name)
	}
	if after1.Description != "Deskripsi awal yang harus dipertahankan" {
		t.Errorf("Description = %q, want preserved original description", after1.Description)
	}

	// Non-blank description updates Description.
	wbNewDesc := buildCRPWorkbook(t, "", [][]any{
		rfHeaders(),
		{"Third Party Risk", "Deskripsi baru diperbarui", "Baru 5", "Lama 4", "Lama 3", "Lama 2", "Lama 1"},
	})
	rep2, err := runRiskFactorWB(t, ctx, s, wbNewDesc, importer.RunOptions{})
	if err != nil {
		t.Fatalf("Update non-blank desc: %v", err)
	}
	if rep2.Update != 1 {
		t.Fatalf("rep2 = %+v, want Update=1", rep2)
	}
	var after2 models.StandardRiskFactor
	db.First(&after2, "id = ?", existing.ID)
	if after2.Description != "Deskripsi baru diperbarui" {
		t.Errorf("Description = %q, want updated description", after2.Description)
	}
}

func TestRiskFactor_DuplicateAndRequiredValidation(t *testing.T) {
	_, s := setupRiskFactorTest(t)
	ctx := context.Background()

	// Duplicate in file (case-insensitive) -> DUPLICATE_IN_FILE.
	wbDup := buildCRPWorkbook(t, "", [][]any{
		rfHeaders(),
		{"Vendor Risk", "Desc A", "S5", "S4", "S3", "S2", "S1"},
		{"vendor risk", "Desc B", "S5", "S4", "S3", "S2", "S1"},
	})
	repDup, err := runRiskFactorWB(t, ctx, s, wbDup, importer.RunOptions{DryRun: true})
	if err != nil && !errors.Is(err, importer.ErrHasErrors) {
		t.Fatalf("Run dup: %v", err)
	}
	if repDup.Invalid != 1 || len(repDup.Errors) != 1 || repDup.Errors[0].Code != importer.CodeDuplicateInFile {
		t.Fatalf("dup errors = %+v, want 1 DUPLICATE_IN_FILE", repDup.Errors)
	}

	// Missing name and missing each of score_5..score_1 -> CodeRequired; blank description is allowed.
	wbReq := buildCRPWorkbook(t, "", [][]any{
		rfHeaders(),
		{"", "Desc", "S5", "S4", "S3", "S2", "S1"},
		{"Missing S5", "", "", "S4", "S3", "S2", "S1"},
		{"Missing S4", "", "S5", "", "S3", "S2", "S1"},
		{"Missing S3", "", "S5", "S4", "", "S2", "S1"},
		{"Missing S2", "", "S5", "S4", "S3", "", "S1"},
		{"Missing S1", "", "S5", "S4", "S3", "S2", ""},
		{"Valid Optional Desc", "", "S5", "S4", "S3", "S2", "S1"},
	})
	repReq, err := runRiskFactorWB(t, ctx, s, wbReq, importer.RunOptions{DryRun: true})
	if err != nil && !errors.Is(err, importer.ErrHasErrors) {
		t.Fatalf("Run req: %v", err)
	}
	if repReq.Invalid != 6 || repReq.Create != 1 {
		t.Fatalf("repReq = %+v, want Invalid=6 Create=1", repReq)
	}
	for _, ce := range repReq.Errors {
		if ce.Code != importer.CodeRequired {
			t.Errorf("error row %d code = %q, want REQUIRED", ce.Row, ce.Code)
		}
	}
}

func TestRiskFactor_InspectCustomHeaders(t *testing.T) {
	_, s := setupRiskFactorTest(t)

	wb := buildCRPWorkbook(t, "", [][]any{
		{"Factor Name", "Description", "Score 5", "Score 4", "Score 3", "Score 2", "Score 1"},
		{"Liquidity Risk", "Kemampuan memenuhi kewajiban jangka pendek", "Kritis", "Tinggi", "Sedang", "Rendah", "Minimal"},
	})
	insp, ferr := importer.InspectWorkbook(context.Background(), wb, s, importer.DefaultLimits(), importer.InspectOptions{})
	if ferr != nil {
		t.Fatalf("InspectWorkbook: %v", ferr)
	}
	if len(insp.MissingRequired) != 0 {
		t.Fatalf("MissingRequired = %v, want empty", insp.MissingRequired)
	}
	gotMap := make(map[string]string, len(insp.Suggestions))
	for _, sug := range insp.Suggestions {
		if sug.SourceIndex == nil {
			t.Fatalf("suggestion for %q has nil SourceIndex", sug.ColumnKey)
		}
		gotMap[sug.ColumnKey] = sug.SourceHeader
	}
	wantMap := map[string]string{
		"name":        "Factor Name",
		"description": "Description",
		"score_5":     "Score 5",
		"score_4":     "Score 4",
		"score_3":     "Score 3",
		"score_2":     "Score 2",
		"score_1":     "Score 1",
	}
	for k, wantH := range wantMap {
		if gotMap[k] != wantH {
			t.Errorf("mapped[%q] = %q, want %q", k, gotMap[k], wantH)
		}
	}
}
