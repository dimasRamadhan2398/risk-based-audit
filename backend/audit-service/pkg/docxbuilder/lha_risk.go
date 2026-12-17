package docxbuilder

import (
	"fmt"
	"strconv"
	"strings"

	"audit-service/models"
)

type riskZone struct{ label, fill string }

var (
	zoneLow          = riskZone{"Low", "C8E6C9"}
	zoneLowModerate  = riskZone{"Low to Moderate", "DCEDC8"}
	zoneModerate     = riskZone{"Moderate", "FFE082"}
	zoneModerateHigh = riskZone{"Moderate to High", "FFCC80"}
	zoneHigh         = riskZone{"High", "EF9A9A"}

	riskZones = []riskZone{zoneLow, zoneLowModerate, zoneModerate, zoneModerateHigh, zoneHigh}
)

// riskZoneMatrix and riskScoreMatrix are indexed [likelihood-1][impact-1] and
// mirror getRiskLevel / getRiskScore in frontend/stores/risk-profile.ts, so the
// document shows the same level and score as the Corporate Risk Profile page.
var riskZoneMatrix = [5][5]riskZone{
	{zoneLow, zoneLow, zoneLowModerate, zoneModerate, zoneHigh},
	{zoneLow, zoneLowModerate, zoneLowModerate, zoneModerateHigh, zoneHigh},
	{zoneLow, zoneLowModerate, zoneModerate, zoneModerateHigh, zoneHigh},
	{zoneLow, zoneLowModerate, zoneModerate, zoneModerateHigh, zoneHigh},
	{zoneLowModerate, zoneModerate, zoneModerateHigh, zoneHigh, zoneHigh},
}

var riskScoreMatrix = [5][5]int{
	{1, 5, 10, 15, 20},
	{2, 6, 11, 16, 21},
	{3, 8, 13, 18, 23},
	{4, 9, 14, 19, 24},
	{7, 12, 17, 22, 25},
}

func (s RiskScore) valid() bool {
	return s.Likelihood >= 1 && s.Likelihood <= 5 && s.Impact >= 1 && s.Impact <= 5
}

// zoneFill is the shade of a recorded risk level label, "" when unknown.
func zoneFill(level string) string {
	for _, z := range riskZones {
		if strings.EqualFold(strings.TrimSpace(level), z.label) {
			return z.fill
		}
	}
	return ""
}

// riskSection renders the audited risks of the working paper as a table. Risks
// with a risk profile score add the L, I and score columns and the likelihood x
// impact matrix.
func riskSection(d LHAData) string {
	var risks []models.WorkingPaperRisk
	scored := false
	for _, r := range d.WPRisks {
		if blank(r.Risk, r.Taxonomy, r.RiskLevel, r.ControlDescription) {
			continue
		}
		risks = append(risks, r)
		if s, ok := d.RiskScores[RiskKey(r.Risk)]; ok && s.valid() {
			scored = true
		}
	}
	if len(risks) == 0 {
		return ""
	}

	w := []int{500, 3300, 1400, 1200, 3200}
	titles := []string{"No", "Risiko", "Taksonomi", "Level (Kertas Kerja)", "Kontrol"}
	if scored {
		w = []int{500, 2400, 1200, 1100, 2300, 500, 500, 1100}
		titles = append(titles, "L", "I", "Skor (Level CRP)")
	}
	var sb strings.Builder
	sb.WriteString(tableOpen(w))
	sb.WriteString(headerRow(w, titles))
	var cells [5][5][]string
	var periods []string
	seenPeriod := map[string]bool{}
	for i, r := range risks {
		sb.WriteString(`<w:tr>`)
		sb.WriteString(tableCell(w[0], fmt.Sprintf("R%d", i+1), false, "", ""))
		sb.WriteString(tableCell(w[1], r.Risk, false, "", ""))
		sb.WriteString(tableCell(w[2], r.Taxonomy, false, "", ""))
		sb.WriteString(tableCell(w[3], r.RiskLevel, false, zoneFill(r.RiskLevel), ""))
		sb.WriteString(tableCell(w[4], r.ControlDescription, false, "", ""))
		if scored {
			likelihood, impact, score, fill := "", "", "", ""
			if s, ok := d.RiskScores[RiskKey(r.Risk)]; ok && s.valid() {
				zone := riskZoneMatrix[s.Likelihood-1][s.Impact-1]
				likelihood, impact = strconv.Itoa(s.Likelihood), strconv.Itoa(s.Impact)
				score = fmt.Sprintf("%d\n%s", riskScoreMatrix[s.Likelihood-1][s.Impact-1], zone.label)
				fill = zone.fill
				cells[s.Likelihood-1][s.Impact-1] = append(cells[s.Likelihood-1][s.Impact-1], fmt.Sprintf("R%d", i+1))
				if s.Period != "" && !seenPeriod[s.Period] {
					seenPeriod[s.Period] = true
					periods = append(periods, s.Period)
				}
			}
			sb.WriteString(tableCell(w[5], likelihood, false, "", ""))
			sb.WriteString(tableCell(w[6], impact, false, "", ""))
			sb.WriteString(tableCell(w[7], score, false, fill, ""))
		}
		sb.WriteString(`</w:tr>`)
	}
	sb.WriteString(tableClose)
	if scored {
		sb.WriteString(riskMatrix(cells, periods))
	}
	return sb.String()
}

// riskMatrix draws the 5x5 likelihood x impact grid as a shaded table with its
// legend. cells holds the risk codes per [likelihood-1][impact-1].
func riskMatrix(cells [5][5][]string, periods []string) string {
	var sb strings.Builder
	sb.WriteString(subHeadingPara("Matriks Risiko (Likelihood x Impact)"))
	w := []int{2100, 1500, 1500, 1500, 1500, 1500}
	sb.WriteString(tableOpen(w))
	sb.WriteString(headerRow(w, []string{"Likelihood \\ Impact", "1", "2", "3", "4", "5"}))
	for l := 5; l >= 1; l-- {
		sb.WriteString(`<w:tr>`)
		sb.WriteString(tableCell(w[0], strconv.Itoa(l), true, "D9E2F3", ""))
		for i := 1; i <= 5; i++ {
			// a no-break space keeps an empty cell free of the "-" placeholder
			text := strings.Join(cells[l-1][i-1], ", ")
			if text == "" {
				text = " ​"
			}
			sb.WriteString(tableCell(w[i], text, true, riskZoneMatrix[l-1][i-1].fill, ""))
		}
		sb.WriteString(`</w:tr>`)
	}
	sb.WriteString(tableClose)

	legend := []int{1920, 1920, 1920, 1920, 1920}
	sb.WriteString(tableOpen(legend))
	sb.WriteString(`<w:tr>`)
	for i, z := range riskZones {
		sb.WriteString(tableCell(legend[i], z.label, false, z.fill, ""))
	}
	sb.WriteString(`</w:tr>`)
	sb.WriteString(tableClose)
	if len(periods) > 0 {
		sb.WriteString(textPara("Sumber skor: Corporate Risk Profile periode " + strings.Join(periods, ", ") + "."))
	}
	return sb.String()
}
