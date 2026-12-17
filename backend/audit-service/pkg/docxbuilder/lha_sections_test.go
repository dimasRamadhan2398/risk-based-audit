package docxbuilder_test

import (
	"encoding/xml"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"audit-service/models"
	"audit-service/pkg/docxbuilder"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func render(t *testing.T, d docxbuilder.LHAData) string {
	t.Helper()
	b, err := docxbuilder.GenerateAuditReportDocx(d)
	require.NoError(t, err)
	return docXML(t, b)
}

var (
	textRe    = regexp.MustCompile(`<w:t[^>]*>([^<]*)</w:t>`)
	headingRe = regexp.MustCompile(`<w:color w:val="003366"/></w:rPr><w:t xml:space="preserve">(\d+\. [^<]*)</w:t>`)
	subRe     = regexp.MustCompile(`<w:t xml:space="preserve">(\d+\.\d+ [^<]*)</w:t>`)
)

func matches(re *regexp.Regexp, doc string) []string {
	var out []string
	for _, m := range re.FindAllStringSubmatch(doc, -1) {
		out = append(out, m[1])
	}
	return out
}

// requireValidTables checks the XML is well formed, every table has a grid,
// every row covers exactly the grid columns and every cell holds a paragraph.
func requireValidTables(t *testing.T, doc string) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(doc))
	type table struct{ cols, width, span int }
	var stack []*table
	paragraphs := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		attr := func(el xml.StartElement) int {
			for _, a := range el.Attr {
				if a.Name.Local == "w" || a.Name.Local == "val" {
					n, _ := strconv.Atoi(a.Value)
					return n
				}
			}
			return 0
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "tbl":
				stack = append(stack, &table{})
			case "gridCol":
				stack[len(stack)-1].cols++
				stack[len(stack)-1].width += attr(el)
			case "tr":
				stack[len(stack)-1].span = 0
			case "tc":
				stack[len(stack)-1].span++
				paragraphs = 0
			case "gridSpan":
				stack[len(stack)-1].span += attr(el) - 1
			case "p":
				paragraphs++
			}
		case xml.EndElement:
			switch el.Name.Local {
			case "tc":
				require.Positive(t, paragraphs, "table cell without a paragraph")
			case "tr":
				cur := stack[len(stack)-1]
				require.Equal(t, cur.cols, cur.span, "row does not match the table grid")
			case "tbl":
				require.Equal(t, 9600, stack[len(stack)-1].width, "grid width")
				stack = stack[:len(stack)-1]
			}
		}
	}
}

func TestLHA_NoDataShowsNoSections(t *testing.T) {
	doc := render(t, docxbuilder.LHAData{
		Report:        &models.AuditResultReport{ReportNumber: "LHA-009/SKAI/2026"},
		Letter:        &models.AssignmentLetter{},
		WPHeader:      &models.WorkingPaperHeader{},
		ATRRestricted: true,
		// rows saved without any content are not data either
		Interviews: []models.FieldworkInterview{{}},
		WPRisks:    []models.WorkingPaperRisk{{}},
		WPSamples:  []models.WorkingPaperSample{{Samples: []models.SampleDoc{{}}}},
		WPPlans:    []models.WorkingPaperPlan{{}},
	})

	assert.Empty(t, matches(headingRe, doc))
	assert.Empty(t, matches(subRe, doc))
	for _, unwanted := range []string{"Tidak ada data", "Tidak ada temuan", "Belum ada", "tidak dapat", "PKAT", "Fieldwork", "Matriks", "Action Taken", "Root Cause"} {
		assert.NotContains(t, doc, unwanted)
	}
	// only the signature table remains
	assert.Equal(t, 1, strings.Count(doc, "<w:tbl>"))
	for _, kept := range []string{"LAPORAN HASIL AUDIT", "PENUTUP", "LEMBAR PENGESAHAN TIM AUDIT"} {
		assert.Contains(t, doc, kept)
	}
	requireValidTables(t, doc)
}

func TestLHA_PartialDataNumbersConsecutively(t *testing.T) {
	sampleSize := 5
	doc := render(t, docxbuilder.LHAData{
		Report:        &models.AuditResultReport{AuditPeriod: "Januari - Maret 2026"},
		Letter:        &models.AssignmentLetter{},
		Observations:  []models.FieldworkObservation{{Activity: "Observasi kas"}},
		FieldworkDocs: []models.FieldworkDocument{{DocumentName: "Rekening koran"}},
		WPSamples:     []models.WorkingPaperSample{{}, {SampleSize: &sampleSize}},
		ImportedWPs:   []models.ImportedWorkingPaper{{Title: "KKA unggahan", FileName: "kka.xlsx"}},
	})

	assert.Equal(t, []string{
		"1. Periode Audit",
		"2. Pekerjaan Lapangan (Fieldwork)",
		"3. Pengujian Sampel (Test Sample)",
		"4. Kertas Kerja Terunggah",
	}, matches(headingRe, doc))
	assert.Equal(t, []string{
		"2.1 Observasi Lapangan",
		"2.2 Pengumpulan Dokumen",
		"3.1 Pengujian Sampel",
	}, matches(subRe, doc))
	requireValidTables(t, doc)
}

func fullData() docxbuilder.LHAData {
	date := time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC)
	due := time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC)
	population, size := "120 transaksi", 12
	return docxbuilder.LHAData{
		Report: &models.AuditResultReport{
			ReportNumber: "LHA-001/SKAI/2026",
			Findings: []models.AuditReportFinding{{
				Title: "Otorisasi tidak lengkap", Category: "Significant", Criteria: "SOP Kas",
				Cause: "Beban kerja", Impact: "Risiko fraud", RiskLevel: "3",
				Recommendations: []string{"Wajibkan dua otorisasi"}, AuditeeResponse: "Setuju",
				RootCause:   []models.RootCauseItem{{Method: "People", W1: "Kurang staf"}},
				ActionPlans: []models.FindingActionPlan{{Action: "Tambah approver", PIC: "Sari"}},
			}},
		},
		Letter:           &models.AssignmentLetter{LetterNumber: "ST-001/SKAI/2026", LetterDate: &date, AuditTitle: "Audit Kas", StartPeriod: "2026-02-10", FinishPeriod: "2026-02-28", ExecutionPeriod: "2026", ScopeList: []string{"Kas kecil"}},
		WPRisks:          []models.WorkingPaperRisk{{Risk: "Penyalahgunaan kas", Taxonomy: "Operational", RiskLevel: "High", ControlDescription: "Dual control"}, {Risk: "Tanpa skor", RiskLevel: "Low"}},
		RiskScores:       map[string]docxbuilder.RiskScore{docxbuilder.RiskKey("penyalahgunaan  KAS"): {Likelihood: 4, Impact: 5, Period: "2026 Q1"}},
		PKAT:             []docxbuilder.PKATLink{{Plan: models.AuditAnnual{Code: "PKAT-2026-001", Year: 2026}, Row: &models.AnnualAuditActivity{Name: "Audit Kas Cabang"}}},
		Interviews:       []models.FieldworkInterview{{Interviewee: "Dewi", IntervieweePosition: "Kasir", Topic: "Prosedur <kas> & bank"}},
		Observations:     []models.FieldworkObservation{{Activity: "Cash opname"}},
		FieldworkDocs:    []models.FieldworkDocument{{DocumentName: "Buku kas"}},
		FieldworkSamples: []models.FieldworkSample{{DocumentName: "Voucher", DocumentNumber: "V-001"}},
		WPSamples:        []models.WorkingPaperSample{{Population: &population, SampleSize: &size, Samples: []models.SampleDoc{{Document: "V-001", Step1: "Cek tanda tangan", L1: true}, {Document: "V-002", L1: "N/A"}}}},
		WPCauses:         []models.WorkingPaperCause{{Condition: "Otorisasi tidak lengkap", ActionPlan: "Revisi SOP", PIC: "Sari"}},
		WPPlans:          []models.WorkingPaperPlan{{Recommendation: "Pelatihan kasir", ActionDescription: "Jadwalkan pelatihan"}},
		ATRs: []models.ActionTakenReport{{
			FindingTitle: "Otorisasi tidak lengkap", Status: models.ATRStatusInProgress, Progress: 40, DueDate: &due,
			PICName: "Sari", PlannedActions: []models.FindingActionPlan{{Action: "Tambah approver"}},
			IsOverdue: true, OverdueDays: 3,
		}},
	}
}

func TestLHA_AllSections(t *testing.T) {
	doc := render(t, fullData())

	assert.Equal(t, []string{
		"1. Surat Tugas", "2. Obyek Audit", "3. Risiko yang diaudit", "4. Ruang Lingkup Audit",
		"5. Periode Audit", "6. Tanggal Audit", "7. HASIL (TEMUAN) AUDIT PERIODE INI",
		"8. Program Kerja Audit Tahunan (PKAT)", "9. Pekerjaan Lapangan (Fieldwork)",
		"10. Pengujian Sampel (Test Sample)", "11. Rencana Tindak (Action Plan) Kertas Kerja",
		"12. Tindak Lanjut Hasil Audit (Action Taken Report)",
	}, matches(headingRe, doc))

	text := strings.Join(matches(textRe, doc), "|")
	for _, want := range []string{
		"SOP Kas", "Beban kerja", "Risiko fraud", "Wajibkan dua otorisasi", "Setuju",
		"Matriks Risiko (Likelihood x Impact)", "|24|High|", "|R1|", "2026 Q1",
		"PKAT-2026-001", "Audit Kas Cabang", "Prosedur &lt;kas&gt; &amp; bank", "Cash opname", "Buku kas",
		"120 transaksi", "Efektif", "Revisi SOP", "Jadwalkan pelatihan",
		"Dalam Proses", "Terlambat 3 hari", "40%",
	} {
		assert.Contains(t, text, want)
	}
	requireValidTables(t, doc)
}

func TestLHA_RiskWithoutScoreHasNoMatrix(t *testing.T) {
	d := fullData()
	d.RiskScores = nil
	doc := render(t, d)
	assert.Contains(t, doc, "Penyalahgunaan kas")
	assert.NotContains(t, doc, "Matriks Risiko")
	assert.NotContains(t, doc, "Skor (Level CRP)")
	requireValidTables(t, doc)
}

func TestLHA_DerivedFindingsOnlyWhenReportHasNone(t *testing.T) {
	derived := []models.AuditReportFinding{{Title: "Temuan dari kertas kerja"}}

	d := fullData()
	d.DerivedFindings = derived
	assert.NotContains(t, render(t, d), "Temuan dari kertas kerja")

	d.Report.Findings = nil
	doc := render(t, d)
	assert.Contains(t, doc, "1. Temuan dari kertas kerja")
	assert.Contains(t, doc, "belum disimpan sebagai temuan pada LHA")
	requireValidTables(t, doc)
}

// A row taller than a page must be able to break, or its text is lost in print.
func TestLHA_LongCellRowsCanSplit(t *testing.T) {
	long := strings.Repeat("kalimat panjang untuk satu sel. ", 800) + "UJUNGSEL"
	d := fullData()
	d.Interviews[0].Topic = long
	d.Report.Findings[0].Title = long
	doc := render(t, d)
	assert.Contains(t, doc, "UJUNGSEL")
	for _, unwanted := range []string{"cantSplit", `w:hRule="exact"`} {
		assert.NotContains(t, doc, unwanted)
	}
}

func TestLHA_BlankFindingsAreAbsent(t *testing.T) {
	blankFindings := []models.AuditReportFinding{{}, {ID: "7b0b2f0e-1111-4222-8333-944455556666"}, {Category: "Significant"}}

	doc := render(t, docxbuilder.LHAData{Report: &models.AuditResultReport{Findings: blankFindings}})
	assert.Empty(t, matches(headingRe, doc))
	assert.NotContains(t, doc, ">1. </w:t>")

	doc = render(t, docxbuilder.LHAData{
		Report:          &models.AuditResultReport{Findings: blankFindings},
		DerivedFindings: []models.AuditReportFinding{{Title: "Temuan dari kertas kerja"}},
	})
	assert.Contains(t, doc, "1. Temuan dari kertas kerja")
	assert.NotContains(t, doc, "2. </w:t>")
}

// An older plan row repeating an AOI's action keeps its other values.
func TestLHA_DuplicateLegacyPlanIsMerged(t *testing.T) {
	doc := render(t, docxbuilder.LHAData{
		Report: &models.AuditResultReport{},
		WPCauses: []models.WorkingPaperCause{{
			Condition: "Kondisi A", ActionPlan: "Revisi SOP", PIC: "Sari",
		}},
		WPPlans: []models.WorkingPaperPlan{{
			ActionDescription: " revisi  sop ", Recommendation: "Rekomendasi lama",
			Response: "Tanggapan lama", PIC: "Budi", PeriodAction: "Q3 2026",
		}},
	})
	for _, want := range []string{"Rekomendasi lama", "Tanggapan lama", ">Sari<", ">Budi<", "Q3 2026"} {
		assert.Contains(t, doc, want)
	}
	assert.Equal(t, 1, strings.Count(strings.ToLower(doc), "sop"), "one merged row")
	requireValidTables(t, doc)

	// two AOIs with the same action: not attributable, so it keeps its own row
	doc = render(t, docxbuilder.LHAData{
		Report:   &models.AuditResultReport{},
		WPCauses: []models.WorkingPaperCause{{Condition: "A", ActionPlan: "Revisi SOP"}, {Condition: "B", ActionPlan: "Revisi SOP"}},
		WPPlans:  []models.WorkingPaperPlan{{ActionDescription: "Revisi SOP", Recommendation: "Rekomendasi lama"}},
	})
	assert.Contains(t, doc, "Rekomendasi lama")
	assert.Equal(t, 3, strings.Count(doc, "Revisi SOP"))
}

func TestLHA_ExternalRootCauseIsEksternal(t *testing.T) {
	doc := render(t, docxbuilder.LHAData{Report: &models.AuditResultReport{Findings: []models.AuditReportFinding{{
		Title: "T", RootCause: []models.RootCauseItem{{Method: "External", W1: "Regulasi berubah"}},
	}}}})
	assert.Equal(t, 1, strings.Count(doc, ">Eksternal<"))
	assert.NotContains(t, doc, ">External<")
	assert.Contains(t, doc, "Regulasi berubah")
}
