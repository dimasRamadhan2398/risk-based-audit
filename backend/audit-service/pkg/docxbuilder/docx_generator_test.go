package docxbuilder_test

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"audit-service/models"
	"audit-service/pkg/docxbuilder"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateAuditReportDocx_WithUpdatedSampleDataAndWorkingPaper(t *testing.T) {
	now := time.Now()
	report := &models.AuditResultReport{
		ID:                 uuid.New(),
		ReportNumber:       "LHA-020/SKAI/2026",
		ReportTitle:        "Laporan Hasil Audit Operasional & Pengendalian",
		AssignmentLetterID: "ST-001/SKAI/2026",
		AuditPeriod:        "2026-03-01 s/d 2026-03-31",
		ReportDate:         &now,
		CompanyName:        "PT Test Company",
		PreparedBy:         "Zeta Ramadhani",
		ReviewedBy:         "Budi Santoso",
	}

	st := &models.AssignmentLetter{
		LetterNumber:    "ST-001/SKAI/2026",
		AuditTitle:      "Audit Pengendalian Kas & Operasional",
		WorkingUnit:     "Finance & Operations",
		ExecutionPeriod: "2026-03-01 to 2026-03-31",
		Leader:          "Zeta Ramadhani",
		AuditTeam:       "SKAI",
		MembersList: []models.LetterMember{
			{Name: "Zeta Ramadhani", Role: "Chairperson"},
			{Name: "Budi Santoso", Role: "Supervisor"},
		},
	}

	// 1. Audit Fieldwork: Sample Data with attached file
	fieldworkSamples := []models.FieldworkSample{
		{
			DocumentName:   "Bukti Pengeluaran Kas",
			DocumentNumber: "BPK-2026-001",
			Date:           "2026-03-10",
			Description:    "Uji petik sampel pengeluaran kas di atas 50 juta",
			FileName:       "bukti_pengeluaran_kas_001.pdf",
		},
	}

	// 2. Working Paper: Header with BusinessProcess, AuditPurpose, Activities, and TeamMembers
	wpHeader := &models.WorkingPaperHeader{
		AssignmentLetterID: "ST-001/SKAI/2026",
		AuditPurpose:       "Menilai kepatuhan prosedur pembayaran kas dan otorisasi manajemen.",
		BusinessProcess:    "Procurement-to-Pay",
		Period:             "2026-03-01 s/d 2026-03-31",
		Location:           "Kantor Pusat Jakarta",
		Activities: []models.ActivityItem{
			{ID: 1, Name: "Verifikasi dokumen voucher pembayaran kas"},
			{ID: 2, Name: "Konfirmasi otorisasi pejabat berwenang"},
		},
		TeamMembers: []models.TeamMember{
			{ID: 1, Name: "Zeta Ramadhani", Role: "Chairperson"},
			{ID: 2, Name: "Budi Santoso", Role: "Supervisor"},
			{ID: 3, Name: "Rina Wulandari", Role: "Member"},
		},
	}

	// 3. Working Paper: Test Sample with Step1, Step2, Step3, L1, L2, L3 and FieldworkDocument
	pop := "150 Transaksi"
	sampleSize := 10
	l1Pass := true
	l2Fail := false
	l3Pass := "Pass"

	wpSamples := []models.WorkingPaperSample{
		{
			WorkingPaperID: "ST-001/SKAI/2026",
			Population:     &pop,
			SampleSize:     &sampleSize,
			Conclusion:     "Terdapat 1 deviasi pada otorisasi level 2.",
			Samples: []models.SampleDoc{
				{
					ID:                1,
					FieldworkDocument: "Bukti Pengeluaran Kas (BPK-2026-001)",
					Document:          "Voucher Pembayaran V-101",
					Step1:             "Pengecekan Tanda Tangan Manager",
					L1:                l1Pass,
					Step2:             "Kesesuaian Lampiran Faktur Pajak",
					L2:                l2Fail,
					Step3:             "Validasi Pembukuan GL",
					L3:                l3Pass,
				},
			},
		},
	}

	docxBytes, err := docxbuilder.GenerateAuditReportDocx(docxbuilder.LHAData{
		Report:           report,
		Letter:           st,
		FieldworkSamples: fieldworkSamples,
		WPHeader:         wpHeader,
		WPSamples:        wpSamples,
	})

	require.NoError(t, err)
	require.NotEmpty(t, docxBytes)

	// Unzip docx bytes and inspect word/document.xml
	zipReader, err := zip.NewReader(bytes.NewReader(docxBytes), int64(len(docxBytes)))
	require.NoError(t, err)

	var docXmlContent string
	for _, file := range zipReader.File {
		if file.Name == "word/document.xml" {
			rc, err := file.Open()
			require.NoError(t, err)
			content, err := io.ReadAll(rc)
			require.NoError(t, err)
			_ = rc.Close()
			docXmlContent = string(content)
			break
		}
	}

	require.NotEmpty(t, docXmlContent, "word/document.xml should be present in docx")

	// Scope comes from the working paper activities; fieldwork and test samples
	// follow as tables.
	assert.True(t, strings.Contains(docXmlContent, "1. Surat Tugas"))
	assert.True(t, strings.Contains(docXmlContent, "ST-001/SKAI/2026"))
	assert.True(t, strings.Contains(docXmlContent, "1. Verifikasi dokumen voucher pembayaran kas"))
	assert.True(t, strings.Contains(docXmlContent, "2. Konfirmasi otorisasi pejabat berwenang"))
	assert.True(t, strings.Contains(docXmlContent, "2026-03-01 s/d 2026-03-31"))
	for _, want := range []string{"BPK-2026-001", "bukti_pengeluaran_kas_001.pdf", "150 Transaksi", "Voucher Pembayaran V-101", "Tidak Efektif"} {
		assert.Contains(t, docXmlContent, want)
	}
}

func TestGenerateAuditReportDocx_SignaturesBlockAndImages(t *testing.T) {
	now := time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC)
	// 1x1 transparent PNG base64
	tinyPngBase64 := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

	report := &models.AuditResultReport{
		ID:                 uuid.New(),
		ReportNumber:       "LHA-001/SKAI/2026",
		ReportTitle:        "Laporan Hasil Audit Operasional Keuangan",
		AssignmentLetterID: "ST-001/SKAI/2026",
		CompanyName:        "PT AIFL Indonesia",
		SignaturePlace:     "Jakarta",
		SignatureDate:      &now,
		Signatures: []models.ReportSignature{
			{
				Name:      "Budi Santoso",
				Role:      "Ketua Tim Audit",
				Signature: tinyPngBase64,
			},
			{
				Name:      "Zeta Ramadhani",
				Role:      "Auditor Pelaksana",
				Signature: "",
			},
		},
	}

	st := &models.AssignmentLetter{
		LetterNumber: "ST-001/SKAI/2026",
		CompanyName:  "PT AIFL Indonesia",
	}

	docxBytes, err := docxbuilder.GenerateAuditReportDocx(docxbuilder.LHAData{Report: report, Letter: st})
	require.NoError(t, err)
	require.NotEmpty(t, docxBytes)

	zipReader, err := zip.NewReader(bytes.NewReader(docxBytes), int64(len(docxBytes)))
	require.NoError(t, err)

	var docXmlContent string
	var relsContent string
	var hasMediaFile bool

	for _, file := range zipReader.File {
		if file.Name == "word/document.xml" {
			rc, err := file.Open()
			require.NoError(t, err)
			content, err := io.ReadAll(rc)
			require.NoError(t, err)
			_ = rc.Close()
			docXmlContent = string(content)
		} else if file.Name == "word/_rels/document.xml.rels" {
			rc, err := file.Open()
			require.NoError(t, err)
			content, err := io.ReadAll(rc)
			require.NoError(t, err)
			_ = rc.Close()
			relsContent = string(content)
		} else if strings.HasPrefix(file.Name, "word/media/sig_") {
			hasMediaFile = true
		}
	}

	// Verify image file and relationship
	assert.True(t, hasMediaFile, "signature image should be embedded in word/media/")
	assert.True(t, strings.Contains(relsContent, "rId_sig_2"), "relationship for signature image should exist")

	// Verify document content for signatures block
	assert.True(t, strings.Contains(docXmlContent, "Jakarta, 15 April 2026"), "signature date and place should be rendered")
	assert.True(t, strings.Contains(docXmlContent, "AUDIT INTERNAL PT AIFL INDONESIA"), "company name should be rendered")
	assert.True(t, strings.Contains(docXmlContent, "LEMBAR PENGESAHAN TIM AUDIT"), "signature sheet title should be present")
	assert.True(t, strings.Contains(docXmlContent, "Ketua Tim Audit"), "team leader role should be present")
	assert.True(t, strings.Contains(docXmlContent, "Budi Santoso"), "team leader name should be present")
	assert.True(t, strings.Contains(docXmlContent, "Auditor Pelaksana"), "member role should be present")
	assert.True(t, strings.Contains(docXmlContent, "Zeta Ramadhani"), "member name should be present")
	assert.True(t, strings.Contains(docXmlContent, "rId_sig_2"), "drawing reference should be in document.xml")
}
