package docxbuilder

import (
	"fmt"
	"strconv"
	"strings"

	"audit-service/models"
)

const tableClose = `</w:tbl><w:p><w:pPr><w:spacing w:after="80"/></w:pPr></w:p>`

func subHeadingPara(text string) string {
	return fmt.Sprintf(`<w:p><w:pPr><w:keepNext/><w:spacing w:before="120" w:after="80"/></w:pPr><w:r><w:rPr><w:b/></w:rPr><w:t xml:space="preserve">%s</w:t></w:r></w:p>`, xmlEsc(text))
}

// blank reports whether none of the values carries data ("-" is what an unset
// test result renders as).
func blank(values ...string) bool {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" && t != "-" {
			return false
		}
	}
	return true
}

// gridTable renders a header row plus numbered rows; the "No" column is added
// here. Rows without data are dropped, and with none left it renders nothing.
func gridTable(widths []int, titles []string, rows [][]string) string {
	var body strings.Builder
	n := 0
	for _, row := range rows {
		if blank(row...) {
			continue
		}
		n++
		// no cantSplit: a row taller than the page must be able to break
		body.WriteString(`<w:tr>`)
		body.WriteString(tableCell(widths[0], strconv.Itoa(n), false, "", ""))
		for j, v := range row {
			body.WriteString(tableCell(widths[j+1], v, false, "", ""))
		}
		body.WriteString(`</w:tr>`)
	}
	if n == 0 {
		return ""
	}
	return tableOpen(widths) + headerRow(widths, append([]string{"No"}, titles...)) + body.String() + tableClose
}

// fieldTable renders label | value rows, or nothing when every value is blank.
func fieldTable(rows [][2]string) string {
	w := []int{2400, 7200}
	var sb strings.Builder
	empty := true
	sb.WriteString(tableOpen(w))
	for _, r := range rows {
		empty = empty && blank(r[1])
		sb.WriteString(`<w:tr>`)
		sb.WriteString(tableCell(w[0], r[0], true, "D9E2F3", ""))
		sb.WriteString(tableCell(w[1], r[1], false, "", ""))
		sb.WriteString(`</w:tr>`)
	}
	if empty {
		return ""
	}
	sb.WriteString(tableClose)
	return sb.String()
}

func withPosition(name, position string) string {
	if strings.TrimSpace(position) == "" {
		return name
	}
	return strings.TrimSpace(name + "\n(" + strings.TrimSpace(position) + ")")
}

func positive(n int) string {
	if n <= 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func pkatSection(links []PKATLink) string {
	var sb strings.Builder
	for _, l := range links {
		p, a := l.Plan, l.Activity
		row := l.Row
		if row == nil {
			row = &models.AnnualAuditActivity{
				Name: a.Title, Category: a.AuditType, AuditorCount: a.TeamSize, TotalMandays: a.TotalMandays,
			}
		}
		year := positive(p.Year)
		if p.Version != "" {
			year = strings.TrimSpace(year + " / " + p.Version)
		}
		sb.WriteString(fieldTable([][2]string{
			{"Kode PKAT", p.Code},
			{"Judul PKAT", p.Title},
			{"Tahun / Versi", year},
			{"Status PKAT", p.Status},
			{"No. Kegiatan", row.ItemNumber},
			{"Objek Audit", row.Name},
			{"Kategori", row.Category},
			{"Departemen", row.Department},
			{"Tingkat Risiko", row.RiskLevel},
			{"Jadwal", row.TimelineText},
			{"Jumlah Tim", positive(row.AuditorCount)},
			{"Total Mandays", positive(row.TotalMandays)},
			{"Pengendali Teknis", firstNonEmpty(row.SupervisorName, p.SupervisorName)},
			{"Kode Penugasan", a.ProjectCode},
			{"Jenis Audit", a.AuditKind},
			{"Ketua Tim", a.TeamLeaderName},
			{"Tujuan Audit", firstNonEmpty(a.AuditPurpose, row.AuditObjective)},
			{"Fokus Audit", firstNonEmpty(a.AuditFocus, row.AuditFocus)},
		}))
	}
	return sb.String()
}

func fieldworkSection(number string, d LHAData) string {
	var interviews, observations, documents, samples [][]string
	for _, v := range d.Interviews {
		interviews = append(interviews, []string{withPosition(v.Interviewee, v.IntervieweePosition), withPosition(v.Interviewer, v.InterviewerPosition), v.Date, v.Topic, v.FileName})
	}
	for _, v := range d.Observations {
		observations = append(observations, []string{v.Activity, v.Location, v.Date, v.Observer, v.FileName})
	}
	for _, v := range d.FieldworkDocs {
		documents = append(documents, []string{v.DocumentName, v.Description, v.RequiredDate, v.FileName})
	}
	for _, v := range d.FieldworkSamples {
		samples = append(samples, []string{v.DocumentName, v.DocumentNumber, v.Date, v.Description, v.FileName})
	}
	return renderSections(number, subHeadingPara, []section{
		{"Wawancara (Interview)", fixed(gridTable([]int{500, 2000, 1900, 1200, 2400, 1600}, []string{"Narasumber", "Pewawancara", "Tanggal", "Topik", "Berkas"}, interviews))},
		{"Observasi Lapangan", fixed(gridTable([]int{500, 3300, 1700, 1200, 1400, 1500}, []string{"Aktivitas", "Lokasi", "Tanggal", "Observer", "Berkas"}, observations))},
		{"Pengumpulan Dokumen", fixed(gridTable([]int{500, 2400, 3500, 1300, 1900}, []string{"Nama Dokumen", "Deskripsi", "Tanggal Diperlukan", "Berkas"}, documents))},
		{"Data Sampel", fixed(gridTable([]int{500, 2000, 1500, 1200, 2700, 1700}, []string{"Nama Dokumen", "No. Dokumen", "Tanggal", "Keterangan", "Berkas"}, samples))},
	})
}

// sampleStatus is "Tidak Efektif" when any step failed, "Efektif" when at
// least one passed and none failed, and "-" when nothing was tested.
func sampleStatus(s models.SampleDoc) string {
	if !isSampleDocEffective(s) {
		return "Tidak Efektif"
	}
	for _, v := range []any{s.L1, s.L2, s.L3} {
		if formatTestResult(v) == "Pass" {
			return "Efektif"
		}
	}
	return "-"
}

func testStep(step string, result any) string {
	res := formatTestResult(result)
	if strings.TrimSpace(step) == "" {
		return res
	}
	return step + "\nHasil: " + res
}

func testSampleSection(number string, sets []models.WorkingPaperSample) string {
	var parts []section
	for _, set := range sets {
		population, size := "", ""
		if set.Population != nil {
			population = *set.Population
		}
		if set.SampleSize != nil {
			size = positive(*set.SampleSize)
		}
		var rows [][]string
		for _, s := range set.Samples {
			rows = append(rows, []string{s.Document, s.FieldworkDocument, testStep(s.Step1, s.L1), testStep(s.Step2, s.L2), testStep(s.Step3, s.L3), sampleStatus(s)})
		}
		body := fieldTable([][2]string{{"Populasi", population}, {"Jumlah Sampel", size}, {"Kesimpulan", set.Conclusion}}) +
			gridTable([]int{500, 1800, 1600, 1500, 1500, 1500, 1200}, []string{"Dokumen", "Ref. Fieldwork", "L1", "L2", "L3", "Status"}, rows)
		parts = append(parts, section{"Pengujian Sampel", fixed(body)})
	}
	return renderSections(number, subHeadingPara, parts)
}

// mergeCell keeps both values of a cell, without repeating the same one.
func mergeCell(have, extra string) string {
	switch {
	case blank(extra):
		return have
	case blank(have):
		return extra
	}
	for _, line := range strings.Split(have, "\n") {
		if RiskKey(line) == RiskKey(extra) {
			return have
		}
	}
	return have + "\n" + extra
}

// actionPlanSection lists the working paper's plans: the ones recorded on each
// AOI (current form), then the separate plan rows (older form). An older row
// with the same action as exactly one AOI is merged into that AOI's row.
func actionPlanSection(causes []models.WorkingPaperCause, plans []models.WorkingPaperPlan) string {
	var rows [][]string
	byAction := map[string][]int{}
	for _, c := range causes {
		rec := strings.Join(recommendationTexts(c), "\n")
		if blank(rec, c.AuditeeResponse, c.ActionPlan, c.PIC, c.TargetDate) {
			continue
		}
		if a := RiskKey(c.ActionPlan); a != "" {
			byAction[a] = append(byAction[a], len(rows))
		}
		rows = append(rows, []string{c.Condition, rec, c.AuditeeResponse, c.ActionPlan, c.PIC, c.TargetDate})
	}
	for _, p := range plans {
		if same := byAction[RiskKey(p.ActionDescription)]; len(same) == 1 {
			row := rows[same[0]]
			row[1] = mergeCell(row[1], p.Recommendation)
			row[2] = mergeCell(row[2], p.Response)
			row[4] = mergeCell(row[4], p.PIC)
			row[5] = mergeCell(row[5], p.PeriodAction)
			continue
		}
		rows = append(rows, []string{"", p.Recommendation, p.Response, p.ActionDescription, p.PIC, p.PeriodAction})
	}
	return gridTable([]int{500, 1700, 1800, 1500, 1900, 1100, 1100}, []string{"Temuan / Kondisi", "Rekomendasi", "Tanggapan Auditi", "Rencana Aksi", "PIC", "Target"}, rows)
}

func atrStatusLabel(status string) string {
	s, ok := models.NormalizeATRStatus(status)
	if !ok {
		return status
	}
	switch s {
	case models.ATRStatusPlanned:
		return "Direncanakan"
	case models.ATRStatusInProgress:
		return "Dalam Proses"
	case models.ATRStatusPendingReview:
		return "Menunggu Reviu"
	case models.ATRStatusCompleted:
		return "Selesai"
	}
	return "Dibatalkan"
}

func atrSection(d LHAData) string {
	var rows [][]string
	for _, a := range d.ATRs {
		// the PIC's own plan, else the plans agreed in the LHA
		action := strings.TrimSpace(a.ActionPlan)
		if action == "" {
			var planned []string
			for _, p := range a.PlannedActions {
				if t := strings.TrimSpace(p.Action); t != "" {
					planned = append(planned, t)
				}
			}
			action = firstNonEmpty(strings.Join(planned, "\n"), a.Recommendation, "-")
		}
		if len(a.Evidence) > 0 {
			action += fmt.Sprintf("\nBukti: %d berkas", len(a.Evidence))
		}
		if note := strings.TrimSpace(a.ReviewNote); note != "" {
			action += "\nCatatan reviu: " + note
		}
		due := ""
		if a.DueDate != nil {
			due = a.DueDate.Format("02-01-2006")
		}
		status := atrStatusLabel(a.Status)
		if a.IsOverdue {
			status += fmt.Sprintf("\nTerlambat %d hari", a.OverdueDays)
		}
		rows = append(rows, []string{a.FindingTitle, action, a.PICName, a.FinalApprover, due, fmt.Sprintf("%d%%", a.Progress), status})
	}
	out := gridTable([]int{500, 1700, 2000, 1100, 1100, 1100, 900, 1200},
		[]string{"Temuan", "Rencana Aksi / Tindakan", "PIC", "Final Approver", "Target", "Progres", "Status"}, rows)
	if out != "" && d.ATRRestricted {
		out += textPara("Hanya menampilkan tindak lanjut yang menjadi tanggung jawab Anda.")
	}
	return out
}

func importedPaperSection(papers []models.ImportedWorkingPaper) string {
	var rows [][]string
	for _, p := range papers {
		uploaded := ""
		if !p.CreatedAt.IsZero() {
			uploaded = p.CreatedAt.Format("02 January 2006")
		}
		rows = append(rows, []string{p.Title, p.Description, p.FileName, uploaded})
	}
	return gridTable([]int{500, 2400, 3000, 2300, 1400}, []string{"Judul Dokumen", "Deskripsi", "Nama Berkas", "Tanggal Unggah"}, rows)
}
