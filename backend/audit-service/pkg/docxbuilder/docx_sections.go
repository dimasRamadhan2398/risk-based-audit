package docxbuilder

import (
	"fmt"
	"strings"

	"audit-service/models"
)

func headingPara(text string) string {
	return fmt.Sprintf(`<w:p><w:pPr><w:keepNext/><w:spacing w:before="200" w:after="80"/></w:pPr><w:r><w:rPr><w:b/><w:sz w:val="24"/><w:color w:val="003366"/></w:rPr><w:t xml:space="preserve">%s</w:t></w:r></w:p>`, xmlEsc(text))
}

// textPara renders one paragraph per non-blank line, and nothing for blank text.
func textPara(text string) string {
	var sb strings.Builder
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		sb.WriteString(fmt.Sprintf(`<w:p><w:r><w:t xml:space="preserve">%s</w:t></w:r></w:p>`, xmlEsc(strings.TrimSpace(line))))
	}
	return sb.String()
}

// numberedList renders the non-blank items, and nothing when there are none.
func numberedList(items []string) string {
	var sb strings.Builder
	n := 0
	for _, it := range items {
		if strings.TrimSpace(it) == "" {
			continue
		}
		n++
		sb.WriteString(fmt.Sprintf(`<w:p><w:pPr><w:ind w:left="360" w:hanging="360"/></w:pPr><w:r><w:t xml:space="preserve">%d. %s</w:t></w:r></w:p>`, n, xmlEsc(strings.TrimSpace(it))))
	}
	return sb.String()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// section is a numbered part of the document. body gets the section's number
// (for sub-numbering) and returns "" when there is nothing to show.
type section struct {
	title string
	body  func(number string) string
}

func fixed(body string) func(string) string {
	return func(string) string { return body }
}

// renderSections leaves out sections without content and numbers the rest
// consecutively, prefixed with parent ("" for top level, "9" gives 9.1, 9.2).
func renderSections(parent string, heading func(string) string, sections []section) string {
	var sb strings.Builder
	n := 0
	for _, s := range sections {
		number := fmt.Sprintf("%d", n+1)
		label := number + ". "
		if parent != "" {
			number = parent + "." + number
			label = number + " "
		}
		body := s.body(number)
		if body == "" {
			continue
		}
		n++
		sb.WriteString(heading(label + s.title))
		sb.WriteString(body)
	}
	return sb.String()
}

// buildLHABody renders everything between the cover and the closing: the agreed
// template (Surat Tugas, Obyek Audit, Risiko, Ruang Lingkup, Periode, Tanggal,
// Hasil/Temuan) followed by PKAT, fieldwork, test samples, action plans, ATR
// and uploaded working papers. Parts without data are left out.
func buildLHABody(d LHAData) string {
	return renderSections("", headingPara, []section{
		{"Surat Tugas", fixed(letterSection(d))},
		{"Obyek Audit", fixed(textPara(auditObject(d)))},
		{"Risiko yang diaudit", fixed(riskSection(d))},
		{"Ruang Lingkup Audit", fixed(numberedList(scopeItems(d)))},
		{"Periode Audit", fixed(textPara(auditPeriodText(d)))},
		{"Tanggal Audit", fixed(textPara(auditDates(d)))},
		{"HASIL (TEMUAN) AUDIT PERIODE INI", fixed(findingsSection(d))},
		{"Program Kerja Audit Tahunan (PKAT)", fixed(pkatSection(d.PKAT))},
		{"Pekerjaan Lapangan (Fieldwork)", func(n string) string { return fieldworkSection(n, d) }},
		{"Pengujian Sampel (Test Sample)", func(n string) string { return testSampleSection(n, d.WPSamples) }},
		{"Rencana Tindak (Action Plan) Kertas Kerja", fixed(actionPlanSection(d.WPCauses, d.WPPlans))},
		{"Tindak Lanjut Hasil Audit (Action Taken Report)", fixed(atrSection(d))},
		{"Kertas Kerja Terunggah", fixed(importedPaperSection(d.ImportedWPs))},
	})
}

func letterSection(d LHAData) string {
	letterNo, letterDate := "", ""
	if d.Report != nil {
		letterNo = d.Report.AssignmentLetterID
	}
	if d.Letter != nil {
		letterNo = firstNonEmpty(d.Letter.LetterNumber, letterNo)
		if d.Letter.LetterDate != nil {
			letterDate = d.Letter.LetterDate.Format("02 January 2006")
		}
	}
	out := ""
	if strings.TrimSpace(letterNo) != "" {
		out += textPara("Nomor : " + letterNo)
	}
	if letterDate != "" {
		out += textPara("Tanggal : " + letterDate)
	}
	return out
}

func auditObject(d LHAData) string {
	obj := ""
	if d.Report != nil {
		obj = d.Report.AuditObject
	}
	if d.Letter != nil {
		obj = firstNonEmpty(obj, d.Letter.AuditTitle, d.Letter.WorkingUnit)
	}
	return obj
}

func scopeItems(d LHAData) []string {
	var scope []string
	if d.WPHeader != nil {
		for _, a := range d.WPHeader.Activities {
			if strings.TrimSpace(a.Name) != "" {
				scope = append(scope, a.Name)
			}
		}
	}
	if len(scope) == 0 && d.Letter != nil {
		scope = d.Letter.ScopeList
	}
	return scope
}

func auditPeriodText(d LHAData) string {
	period := ""
	if d.Report != nil {
		period = d.Report.AuditPeriod
	}
	if d.WPHeader != nil {
		period = firstNonEmpty(period, d.WPHeader.Period)
	}
	if d.Letter != nil {
		period = firstNonEmpty(period, d.Letter.ExecutionPeriod)
	}
	return period
}

func auditDates(d LHAData) string {
	if d.Letter == nil {
		return ""
	}
	s, f := strings.TrimSpace(d.Letter.StartPeriod), strings.TrimSpace(d.Letter.FinishPeriod)
	if s != "" && f != "" {
		return s + " s.d. " + f
	}
	return firstNonEmpty(s, f)
}

func findingsSection(d LHAData) string {
	var sb strings.Builder
	var findings []models.AuditReportFinding
	if d.Report != nil {
		findings = PresentFindings(d.Report.Findings)
	}
	if derived := PresentFindings(d.DerivedFindings); len(findings) == 0 && len(derived) > 0 {
		findings = derived
		sb.WriteString(textPara("Temuan berikut diambil dari kertas kerja dan pengujian lapangan; belum disimpan sebagai temuan pada LHA."))
	}
	if len(findings) == 0 {
		return ""
	}
	for idx, f := range findings {
		sb.WriteString(fmt.Sprintf(`<w:p><w:pPr><w:keepNext/><w:spacing w:before="160"/></w:pPr><w:r><w:rPr><w:b/></w:rPr><w:t xml:space="preserve">%d. %s</w:t></w:r></w:p>`, idx+1, xmlEsc(firstNonEmpty(f.Title, "Temuan"))))
		sb.WriteString(findingTables(fillFromCause(f, d.WPCauses)))
	}
	return sb.String()
}

// PresentFindings drops findings that carry no content. An id, source,
// category or risk level alone is not a finding.
func PresentFindings(findings []models.AuditReportFinding) []models.AuditReportFinding {
	var out []models.AuditReportFinding
	for _, f := range findings {
		values := []string{f.Title, f.Action, f.Criteria, f.RiskEvent, f.Cause, f.Impact, f.MitigationPlanOption, f.AuditeeResponse}
		values = append(values, f.Recommendations...)
		for _, r := range f.RootCause {
			values = append(values, r.W1, r.W2, r.W3)
		}
		for _, p := range f.ActionPlans {
			values = append(values, p.Action, p.TargetDate, p.PIC, p.FinalApprover, p.Evidence)
		}
		if !blank(values...) {
			out = append(out, f)
		}
	}
	return out
}

// fillFromCause completes a finding saved before these fields existed from the
// working paper cause whose condition equals its title. Saved values win.
func fillFromCause(f models.AuditReportFinding, causes []models.WorkingPaperCause) models.AuditReportFinding {
	if strings.TrimSpace(f.Title) == "" {
		return f
	}
	for _, c := range causes {
		if !strings.EqualFold(strings.TrimSpace(c.Condition), strings.TrimSpace(f.Title)) {
			continue
		}
		if len(f.RootCause) == 0 {
			f.RootCause = c.RootCause
		}
		f.Criteria = firstNonEmpty(f.Criteria, c.Criteria)
		f.RiskEvent = firstNonEmpty(f.RiskEvent, c.RiskEvent)
		f.Cause = firstNonEmpty(f.Cause, c.Cause)
		f.Impact = firstNonEmpty(f.Impact, c.Impact)
		f.RiskLevel = firstNonEmpty(f.RiskLevel, c.RiskLevel)
		f.MitigationPlanOption = firstNonEmpty(f.MitigationPlanOption, c.MitigationPlanOption)
		f.AuditeeResponse = firstNonEmpty(f.AuditeeResponse, c.AuditeeResponse)
		if len(f.Recommendations) == 0 {
			f.Recommendations = recommendationTexts(c)
		}
		break
	}
	return f
}

func recommendationTexts(c models.WorkingPaperCause) []string {
	var out []string
	for _, r := range c.Recommendations {
		if t := strings.TrimSpace(r.Recommendation); t != "" {
			out = append(out, t)
		}
	}
	return out
}
