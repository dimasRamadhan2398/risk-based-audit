package importer

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

func buildCustomSheetXLSX(t *testing.T, sheet string, rows [][]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	if sheet != "" && sheet != "Sheet1" {
		_ = f.SetSheetName("Sheet1", sheet)
	} else {
		sheet = "Sheet1"
	}
	for r, vals := range rows {
		for c, v := range vals {
			if v == nil {
				continue
			}
			cell, _ := excelize.CoordinatesToCellName(c+1, r+1)
			if err := f.SetCellValue(sheet, cell, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestMapper_HeaderScoringAndFuzzy(t *testing.T) {
	colCode := &Column{Key: "code", Header: "Kode Region", Aliases: []string{"Code", "Region Code", "Kode"}, Type: TypeString}
	colRisk := &Column{Key: "risk_level", Header: "Level Risiko", Aliases: []string{"Risk Level"}, Type: TypeString}
	colHead := &Column{Key: "head_employee", Header: "Kepala Region", Aliases: []string{"Head Employee", "Head"}, Type: TypeString}

	if s, r := scoreHeaderName("Kode Region *", colCode); s != 1.0 || r != "exact" {
		t.Errorf("exact match = %v, %q", s, r)
	}
	if s, r := scoreHeaderName("Region Code", colCode); s != 0.95 || r != "alias" {
		t.Errorf("alias match = %v, %q", s, r)
	}
	if s, r := scoreHeaderName("Kode Wilayah", colCode); s < 0.85 || r != "alias" {
		t.Errorf("bilingual synonym 'Kode Wilayah' = %v, %q", s, r)
	}
	if s, r := scoreHeaderName("Tingkat Resiko", colRisk); s < 0.85 || r != "alias" {
		t.Errorf("bilingual synonym 'Tingkat Resiko' = %v, %q", s, r)
	}
	if s, r := scoreHeaderName("Kode Regoin", colCode); s < 0.65 || r != "fuzzy_header" {
		t.Errorf("typo 'Kode Regoin' = %v, %q", s, r)
	}
	if s, _ := scoreHeaderName("Kepala", colHead); s < 0.85 {
		t.Errorf("'Kepala' -> Head = %v", s)
	}
}

func TestInspectWorkbook_BannerDetectionContentTypeAndValueSuggestions(t *testing.T) {
	s := testSchema(newFakeHandler())
	// Replace "Kind" with an ambiguous cryptic header "Col3" whose cell values
	// are ALPHA/BETA, plus a custom sheet, title banner, blank row, and typos.
	content := buildCustomSheetXLSX(t, "Laporan Tim", [][]any{
		{"LAPORAN DATA TEST 2026"},
		{nil},
		{"Departemen", "Col3", "Aktif", "Tanggal Mulai", "Nama Barang", "Kode Barang", "Jml"},
		{"Finance", "ALPHA", "Ya", "2026-01-15", "Barang A", "T-01", 10},
		{"IT", "BETA", "Tidak", "2026-02-20", "Barang B", "T-02", 20},
		{"Finance", "ALPHA", "Ya", "2026-03-10", "Barang C", "T-03", 30},
	})

	res, ferr := InspectWorkbook(context.Background(), content, s, DefaultLimits(), InspectOptions{})
	if ferr != nil {
		t.Fatalf("InspectWorkbook: %v", ferr)
	}
	if res.SelectedSheet != "Laporan Tim" || res.HeaderRow != 3 || res.IsTemplate {
		t.Fatalf("sheet/header = %q row %d template=%v", res.SelectedSheet, res.HeaderRow, res.IsTemplate)
	}
	if len(res.MissingRequired) != 0 {
		t.Errorf("missing required = %v", res.MissingRequired)
	}
	byKey := map[string]ColumnSuggestion{}
	usedIdx := map[int]string{}
	for _, sg := range res.Suggestions {
		byKey[sg.ColumnKey] = sg
		if sg.SourceIndex != nil {
			if prev, dup := usedIdx[*sg.SourceIndex]; dup {
				t.Errorf("1:1 violation: source index %d mapped to both %s and %s", *sg.SourceIndex, prev, sg.ColumnKey)
			}
			usedIdx[*sg.SourceIndex] = sg.ColumnKey
		}
	}

	if byKey["code"].SourceHeader != "Kode Barang" || byKey["code"].Confidence < 0.60 {
		t.Errorf("code suggestion = %+v", byKey["code"])
	}
	if byKey["name"].SourceHeader != "Nama Barang" || byKey["name"].Confidence < 0.60 {
		t.Errorf("name suggestion = %+v", byKey["name"])
	}
	if byKey["kind"].SourceHeader != "Col3" || byKey["kind"].Reason != "content_type" || byKey["kind"].Tier != TierMedium || !byKey["kind"].NeedsReview {
		t.Errorf("kind content_type suggestion = %+v", byKey["kind"])
	}
	if byKey["since"].SourceHeader != "Tanggal Mulai" || byKey["since"].Confidence < 0.60 {
		t.Errorf("since suggestion = %+v", byKey["since"])
	}
	if byKey["dept"].SourceHeader != "Departemen" || byKey["dept"].Confidence < 0.85 {
		t.Errorf("dept suggestion = %+v", byKey["dept"])
	}
	if len(res.SampleRows) != 3 {
		t.Errorf("sample rows = %d, want 3", len(res.SampleRows))
	}
}

func TestInspectWorkbook_EnumValueSuggestionsAndSavedProfileOrderIndependent(t *testing.T) {
	s := &Schema{
		Module: "master.region", Title: "Region", Group: "Master Data", Version: 1,
		KeyColumns: []string{"code"}, Roles: []string{"ADMIN"}, Handler: newFakeHandler(),
		Columns: []Column{
			{Key: "code", Header: "Kode Region", Type: TypeString, Required: true, MaxLen: 30},
			{Key: "name", Header: "Nama Region", Type: TypeString, Required: true, MaxLen: 100},
			{Key: "scope", Header: "Cakupan", Type: TypeEnum, Required: true, Enum: []string{"DOMESTIC", "INTERNATIONAL"}},
		},
	}

	file1 := buildCustomSheetXLSX(t, "Wilayah", [][]any{
		{"Cakupan Kolom", "Nama Wilayah", "Kode Regoin"},
		{"Domestik", "Surabaya", "JATIM"},
		{"Luar Negeri", "Singapura", "SG"},
		{"DOMESTIK", "Bandung", "JABAR"},
	})
	res1, ferr := InspectWorkbook(context.Background(), file1, s, DefaultLimits(), InspectOptions{})
	if ferr != nil {
		t.Fatalf("InspectWorkbook file1: %v", ferr)
	}
	if res1.SuggestedValueMaps["scope"]["Domestik"] != "DOMESTIC" ||
		res1.SuggestedValueMaps["scope"]["Luar Negeri"] != "INTERNATIONAL" {
		t.Fatalf("suggested value maps = %+v", res1.SuggestedValueMaps)
	}

	// Build a saved profile from file1 and verify order-independent matching on file2.
	prof := MappingProfile{
		ID:              uuid.New(),
		Module:          "master.region",
		Name:            "Format Regional",
		HeaderSignature: ComputeHeaderSignature([]string{"Cakupan Kolom", "Nama Wilayah", "Kode Regoin"}),
		UpdatedAt:       time.Now(),
		Mapping: MappingSpec{
			Sheet:     "Wilayah",
			HeaderRow: 1,
			Columns: []ColumnMapping{
				{ColumnKey: "scope", SourceHeader: "Cakupan Kolom"},
				{ColumnKey: "name", SourceHeader: "Nama Wilayah"},
				{ColumnKey: "code", SourceHeader: "Kode Regoin"},
			},
			ValueMaps: res1.SuggestedValueMaps,
		},
	}

	// Reordered columns in file2 (including uppercase "DOMESTIK" matching case-insensitive ValueMaps).
	file2 := buildCustomSheetXLSX(t, "Wilayah", [][]any{
		{"Kode Regoin", "Cakupan Kolom", "Nama Wilayah"},
		{"BALI", "Domestik", "Denpasar"},
		{"NTB", "DOMESTIK", "Mataram"},
	})
	res2, ferr := InspectWorkbook(context.Background(), file2, s, DefaultLimits(), InspectOptions{
		Profiles: []MappingProfile{prof},
	})
	if ferr != nil {
		t.Fatalf("InspectWorkbook file2: %v", ferr)
	}
	if res2.MatchedProfile == nil || res2.MatchedProfile.ID != prof.ID || !res2.MatchedProfile.ExactSignature {
		t.Fatalf("expected exact saved profile match, got %+v", res2.MatchedProfile)
	}
	for _, sg := range res2.Suggestions {
		if sg.Reason != "saved_profile" || sg.Confidence != 1.0 || sg.NeedsReview {
			t.Errorf("expected saved_profile confidence 1.0 for %s, got %+v", sg.ColumnKey, sg)
		}
	}

	// ReadWorkbookWithMapping applies reordered headers and ValueMaps, then Run validates via coerce.
	parsed, ferr := ReadWorkbookWithMapping(file2, s, DefaultLimits(), &prof.Mapping)
	if ferr != nil {
		t.Fatalf("ReadWorkbookWithMapping: %v", ferr)
	}
	rep, err := Run(context.Background(), s, parsed, DefaultLimits(), RunOptions{})
	if err != nil || rep.Create != 2 {
		t.Fatalf("Run mapped file2: err=%v rep=%+v", err, rep)
	}

	// Verify an unmapped invalid value still fails coerce validation.
	badFile := buildCustomSheetXLSX(t, "Wilayah", [][]any{
		{"Kode Regoin", "Cakupan Kolom", "Nama Wilayah"},
		{"MARS", "Planet Lain", "Mars"},
	})
	badParsed, ferr := ReadWorkbookWithMapping(badFile, s, DefaultLimits(), &prof.Mapping)
	if ferr != nil {
		t.Fatalf("ReadWorkbookWithMapping bad: %v", ferr)
	}
	badRep, _ := Run(context.Background(), s, badParsed, DefaultLimits(), RunOptions{DryRun: true})
	if badRep.Invalid != 1 || badRep.Errors[0].Code != CodeInvalidEnum {
		t.Fatalf("expected INVALID_ENUM for unmapped value, got %+v", badRep)
	}
}

func TestValidateMappingSpec(t *testing.T) {
	s := testSchema(newFakeHandler())
	i0, i1, i2 := 0, 1, 2
	valid := &MappingSpec{
		Columns: []ColumnMapping{
			{ColumnKey: "code", SourceHeader: "Kode", SourceIndex: &i0},
			{ColumnKey: "name", SourceHeader: "Nama", SourceIndex: &i1},
			{ColumnKey: "kind", SourceHeader: "Jenis", SourceIndex: &i2},
		},
	}
	if err := ValidateMappingSpec(s, valid, true); err != nil {
		t.Fatalf("valid spec rejected: %v", err)
	}

	// Missing required column "kind".
	missingReq := &MappingSpec{Columns: valid.Columns[:2]}
	if err := ValidateMappingSpec(s, missingReq, false); err == nil {
		t.Error("expected missing required error")
	}

	// Profile requires non-empty SourceHeader.
	noHdr := &MappingSpec{
		Columns: []ColumnMapping{
			{ColumnKey: "code", SourceIndex: &i0},
			{ColumnKey: "name", SourceIndex: &i1},
			{ColumnKey: "kind", SourceIndex: &i2},
		},
	}
	if err := ValidateMappingSpec(s, noHdr, false); err != nil {
		t.Errorf("index-only spec should work for one-off preview: %v", err)
	}
	if err := ValidateMappingSpec(s, noHdr, true); err == nil {
		t.Error("saved profile must require source_header")
	}

	// Duplicate source_index.
	dupIdx := &MappingSpec{
		Columns: []ColumnMapping{
			{ColumnKey: "code", SourceHeader: "A", SourceIndex: &i0},
			{ColumnKey: "name", SourceHeader: "B", SourceIndex: &i0},
			{ColumnKey: "kind", SourceHeader: "C", SourceIndex: &i2},
		},
	}
	if err := ValidateMappingSpec(s, dupIdx, false); err == nil {
		t.Error("duplicate source_index must fail")
	}
}

func TestMatchEnumSynonym_RiskCategories(t *testing.T) {
	col := &Column{
		Key:  "category",
		Type: TypeEnum,
		Enum: []string{"Financial", "Technology", "Compliance", "Governance", "Operations", "Human Resources", "Strategic"},
	}
	for raw, want := range map[string]string{
		"Keuangan": "Financial",
		"SDM":      "Human Resources",
		"TI":       "Technology",
	} {
		got, _, ok := matchEnumSynonym(col, raw)
		if !ok || got != want {
			t.Errorf("matchEnumSynonym(%q) = (%q, %v), want (%q, true)", raw, got, ok, want)
		}
	}
}

func TestMapper_RiskAppetiteSynonyms(t *testing.T) {
	threshCol := &Column{
		Key:     "threshold_limit",
		Header:  "Batas Ambang (Threshold)",
		Aliases: []string{"Threshold Limit", "Threshold", "Batas Ambang", "Batas Toleransi", "Limit", "Risk Tolerance"},
		Type:    TypeDecimal,
	}
	for _, hdr := range []string{"Risk Tolerance", "Batas Toleransi"} {
		if s, _ := scoreHeaderName(hdr, threshCol); s < 0.85 {
			t.Errorf("scoreHeaderName(%q) = %v, want >= 0.85", hdr, s)
		}
	}

	statusCol := &Column{
		Key:  "status",
		Type: TypeEnum,
		Enum: []string{"DRAFT", "SUBMITTED", "APPROVED"},
	}
	for raw, want := range map[string]string{
		"Draf":      "DRAFT",
		"Diajukan":  "SUBMITTED",
		"Diusulkan": "SUBMITTED",
		"Disetujui": "APPROVED",
		"Disahkan":  "APPROVED",
	} {
		got, _, ok := matchEnumSynonym(statusCol, raw)
		if !ok || got != want {
			t.Errorf("matchEnumSynonym(%q) = (%q, %v), want (%q, true)", raw, got, ok, want)
		}
	}
}

func TestMapper_RCMAndCosoSynonyms(t *testing.T) {
	ctlTypeCol := &Column{
		Key:  "control_type",
		Type: TypeEnum,
		Enum: []string{"Preventive", "Detective", "Corrective"},
	}
	for raw, want := range map[string]string{
		"Preventif": "Preventive",
		"Detektif":  "Detective",
		"Korektif":  "Corrective",
	} {
		got, _, ok := matchEnumSynonym(ctlTypeCol, raw)
		if !ok || got != want {
			t.Errorf("matchEnumSynonym(%q) = (%q, %v), want (%q, true)", raw, got, ok, want)
		}
	}

	cosoCol := &Column{
		Key:     "coso_component_code",
		Header:  "Komponen COSO",
		Aliases: []string{"COSO Component", "COSO Component Code", "Kode Komponen COSO", "Komponen COSO 2013", "COSO"},
		Type:    TypeEnum,
		Enum:    []string{"CE", "RA", "CA", "IC", "MA"},
	}
	for raw, want := range map[string]string{
		"Control Activities":       "CA",
		"Lingkungan Pengendalian":  "CE",
		"Informasi dan Komunikasi": "IC",
	} {
		got, _, ok := matchEnumSynonym(cosoCol, raw)
		if !ok || got != want {
			t.Errorf("matchEnumSynonym(%q) = (%q, %v), want (%q, true)", raw, got, ok, want)
		}
	}

	if s, _ := scoreHeaderName("Komponen COSO 2013", cosoCol); s < 0.85 {
		t.Errorf("scoreHeaderName('Komponen COSO 2013') = %v, want >= 0.85", s)
	}
	desCol := &Column{
		Key:     "design_rating",
		Header:  "Rating Design Effectiveness",
		Aliases: []string{"Design Rating", "Design Effectiveness Rating", "Rating Desain"},
		Type:    TypeInt,
	}
	if s, _ := scoreHeaderName("Rating Desain", desCol); s < 0.85 {
		t.Errorf("scoreHeaderName('Rating Desain') = %v, want >= 0.85", s)
	}
	timeCol := &Column{
		Key:     "timeliness_weight",
		Header:  "Bobot Timeliness (%)",
		Aliases: []string{"Timeliness Weight", "Bobot Ketepatan Waktu"},
		Type:    TypeDecimal,
	}
	if s, _ := scoreHeaderName("Bobot Ketepatan Waktu", timeCol); s < 0.85 {
		t.Errorf("scoreHeaderName('Bobot Ketepatan Waktu') = %v, want >= 0.85", s)
	}
}

func TestMapper_AuditUniverseTokens(t *testing.T) {
	nameCol := &Column{
		Key:     "name",
		Header:  "Nama Entitas Audit",
		Aliases: []string{"Entity Name", "Audit Entity", "Auditable Entity", "Audit Universe", "Name", "Nama Entitas"},
		Type:    TypeString,
	}
	for _, hdr := range []string{"Auditable Entity", "Nama Entitas"} {
		if s, _ := scoreHeaderName(hdr, nameCol); s < 0.85 {
			t.Errorf("scoreHeaderName(%q) -> name = %v, want >= 0.85", hdr, s)
		}
	}

	parentCol := &Column{
		Key:     "parent",
		Header:  "Entitas Induk",
		Aliases: []string{"Parent", "Parent Entity", "Parent Universe", "Induk", "Induk Entitas"},
		Type:    TypeString,
	}
	for _, hdr := range []string{"Parent Entity", "Induk Entitas"} {
		if s, _ := scoreHeaderName(hdr, parentCol); s < 0.85 {
			t.Errorf("scoreHeaderName(%q) -> parent = %v, want >= 0.85", hdr, s)
		}
	}

	stdCol := &Column{
		Key:     "standard_universe",
		Header:  "Referensi Standard Universe",
		Aliases: []string{"Standard Universe", "Standard Audit Universe", "Standard Entity", "Standar Universe", "Referensi Standar"},
		Type:    TypeString,
	}
	for _, hdr := range []string{"Standard Universe", "Referensi Standar"} {
		if s, _ := scoreHeaderName(hdr, stdCol); s < 0.85 {
			t.Errorf("scoreHeaderName(%q) -> standard_universe = %v, want >= 0.85", hdr, s)
		}
	}
}
