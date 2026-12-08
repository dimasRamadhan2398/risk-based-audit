package docxbuilder_test

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"strings"
	"testing"

	"audit-service/models"
	"audit-service/pkg/docxbuilder"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// wideLogoPNG is a 400x100 PNG, so the cover drawing must keep a 4:1 ratio.
func wideLogoPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 400, 100))
	for x := 0; x < 400; x++ {
		img.Set(x, 50, color.RGBA{R: 0, G: 51, B: 102, A: 255})
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func docxParts(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	parts := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		require.NoError(t, err)
		b, err := io.ReadAll(rc)
		require.NoError(t, err)
		_ = rc.Close()
		parts[f.Name] = string(b)
	}
	return parts
}

func TestGenerateAuditReportDocx_CompanyLogoOnCover(t *testing.T) {
	report := &models.AuditResultReport{ID: uuid.New(), ReportNumber: "LHA-003/SKAI/2026", ReportTitle: "Laporan"}
	st := &models.AssignmentLetter{LetterNumber: "ST-003/SKAI/2026"}
	logo := wideLogoPNG(t)

	docxBytes, err := docxbuilder.GenerateAuditReportDocx(docxbuilder.LHAData{
		Report:      report,
		Letter:      st,
		CompanyLogo: &docxbuilder.CompanyLogo{Data: logo, Mime: "image/png"},
	})
	require.NoError(t, err)

	parts := docxParts(t, docxBytes)
	require.Equal(t, string(logo), parts["word/media/company_logo.png"], "logo must be embedded as a media part")
	require.Contains(t, parts["word/_rels/document.xml.rels"], `Id="rId_company_logo"`)
	require.Contains(t, parts["word/_rels/document.xml.rels"], `Target="media/company_logo.png"`)

	doc := parts["word/document.xml"]
	require.Contains(t, doc, `r:embed="rId_company_logo"`)
	// 400x100 in a 4 cm x 3 cm box: 4 cm wide (1440000 EMU), 1 cm high (360000 EMU)
	require.Contains(t, doc, `<wp:extent cx="1440000" cy="360000"/>`)

	// The logo comes before the report title on the cover, centered
	cover := doc[:strings.Index(doc, "LAPORAN HASIL AUDIT")]
	require.Contains(t, cover, `<w:jc w:val="center"/><w:spacing w:before="0" w:after="240"/>`)
}

func TestGenerateAuditReportDocx_NoLogoNoDrawing(t *testing.T) {
	report := &models.AuditResultReport{ID: uuid.New(), ReportNumber: "LHA-004/SKAI/2026"}
	docxBytes, err := docxbuilder.GenerateAuditReportDocx(docxbuilder.LHAData{Report: report})
	require.NoError(t, err)

	parts := docxParts(t, docxBytes)
	require.NotContains(t, parts, "word/media/company_logo.png")
	require.NotContains(t, parts["word/document.xml"], "Company Logo")
}
