package importer

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"
)

// Confidence tiers for automatic column mapping suggestions.
const (
	TierHigh   = "high"   // >= 0.85
	TierMedium = "medium" // 0.60 .. < 0.85
	TierLow    = "low"    // < 0.60
)

// SourceColumn describes one detected header column and its sampled data.
type SourceColumn struct {
	Index         int      `json:"index"`
	Letter        string   `json:"letter"`
	Name          string   `json:"name"`
	InferredType  string   `json:"inferred_type"`
	SampleValues  []string `json:"sample_values,omitempty"`
	NonEmptyCount int      `json:"non_empty_count"`
}

// CandidateScore is one potential source column match for a schema column.
type CandidateScore struct {
	SourceIndex  int     `json:"source_index"`
	SourceHeader string  `json:"source_header"`
	Confidence   float64 `json:"confidence"`
	Reason       string  `json:"reason"`
}

// ColumnSuggestion proposes which source column maps to one schema Column.
type ColumnSuggestion struct {
	ColumnKey    string           `json:"column_key"`
	ColumnHeader string           `json:"column_header"`
	ColumnType   string           `json:"column_type"`
	Required     bool             `json:"required"`
	Enum         []string         `json:"enum,omitempty"`
	SourceIndex  *int             `json:"source_index,omitempty"`
	SourceHeader string           `json:"source_header,omitempty"`
	Confidence   float64          `json:"confidence"`
	Tier         string           `json:"tier"`
	NeedsReview  bool             `json:"needs_review"`
	Reason       string           `json:"reason,omitempty"`
	Alternatives []CandidateScore `json:"alternatives,omitempty"`
}

// ValueSuggestion proposes a raw-to-canonical conversion for a TypeEnum cell value.
type ValueSuggestion struct {
	ColumnKey      string  `json:"column_key"`
	RawValue       string  `json:"raw_value"`
	SuggestedValue string  `json:"suggested_value"`
	Confidence     float64 `json:"confidence"`
	Count          int     `json:"count"`
}

// MatchedProfile identifies a saved MappingProfile that matched the file.
type MatchedProfile struct {
	ID             uuid.UUID `json:"id"`
	Name           string    `json:"name"`
	MatchRatio     float64   `json:"match_ratio"`
	ExactSignature bool      `json:"exact_signature"`
}

// InspectOptions configures InspectWorkbook.
type InspectOptions struct {
	Sheet              string
	HeaderRow          int // 1-based; 0 = auto-detect
	Profiles           []MappingProfile
	PreferredProfileID *uuid.UUID
}

// InspectResult is the output of InspectWorkbook for UI review & mapping.
type InspectResult struct {
	Sheets             []string                     `json:"sheets"`
	SelectedSheet      string                       `json:"selected_sheet"`
	HeaderRow          int                          `json:"header_row"`
	IsTemplate         bool                         `json:"is_template"`
	Headers            []SourceColumn               `json:"headers"`
	MatchedProfile     *MatchedProfile              `json:"matched_profile,omitempty"`
	Suggestions        []ColumnSuggestion           `json:"suggestions"`
	ValueSuggestions   []ValueSuggestion            `json:"value_suggestions,omitempty"`
	SuggestedValueMaps map[string]map[string]string `json:"suggested_value_maps,omitempty"`
	MissingRequired    []string                     `json:"missing_required,omitempty"`
	SampleRows         [][]string                   `json:"sample_rows,omitempty"`
}

type indexedRow struct {
	num   int // 1-based Excel row number
	cells []string
}

type colProfile struct {
	inferredType string
	samples      []string
	nonEmpty     int
	intRate      float64
	decimalRate  float64
	boolRate     float64
	dateRate     float64
	rawValues    []string
}

var fillerTokens = map[string]bool{
	"of": true, "the": true, "in": true, "on": true, "by": true, "for": true,
	"and": true, "or": true, "di": true, "yang": true, "dan": true,
	"untuk": true, "per": true, "ke": true, "dari": true, "atau": true,
}

var tokenSynonyms = map[string]string{
	"resiko": "risk", "risiko": "risk", "risk": "risk",
	"kode": "code", "kd": "code", "code": "code", "no": "number", "nomor": "number", "num": "number",
	"nama": "name", "nm": "name", "name": "name", "judul": "title", "title": "title",
	"wilayah": "region", "regional": "region", "region": "region", "area": "region",
	"cabang": "branch", "branch": "branch", "kantor": "office", "office": "office",
	"lokasi": "location", "location": "location", "loc": "location", "tempat": "location",
	"departemen": "department", "dept": "department", "divisi": "department", "unit": "department", "bagian": "department", "department": "department",
	"karyawan": "employee", "pegawai": "employee", "staf": "employee", "staff": "employee", "employee": "employee", "emp": "employee",
	"jabatan": "role", "posisi": "role", "role": "role", "jab": "role",
	"deskripsi": "description", "keterangan": "description", "ket": "description", "uraian": "description", "desc": "description", "description": "description",
	"aktif": "active", "status": "status", "active": "active",
	"cakupan": "scope", "lingkup": "scope", "scope": "scope",
	"urutan": "order", "urut": "order", "sort": "sort", "order": "order",
	"kepala": "head", "pimpinan": "head", "ketua": "head", "head": "head",
	"pemilik": "owner", "pic": "owner", "penanggung": "owner", "owner": "owner",
	"kategori": "category", "kat": "category", "category": "category",
	"dampak": "impact", "impact": "impact",
	"kemungkinan": "likelihood", "probabilitas": "likelihood", "peluang": "likelihood", "likelihood": "likelihood",
	"bobot": "weight", "weight": "weight",
	"skor": "score", "nilai": "score", "score": "score",
	"tingkat": "level", "level": "level",
	"tanggal": "date", "tgl": "date", "date": "date",
	"tahun": "year", "thn": "year", "year": "year",
	"jumlah": "quantity", "jml": "quantity", "qty": "quantity", "quantity": "quantity",
	"perusahaan": "company", "pt": "company", "company": "company",
	"kontrol": "control", "pengendalian": "control", "control": "control",
	"temuan": "finding", "finding": "finding",
	"rekomendasi": "recommendation", "recommendation": "recommendation",
	"catatan": "notes", "notes": "notes", "note": "notes",
	"alamat": "address", "address": "address",
	"kota": "city", "city": "city", "kabupaten": "city", "kab": "city", "regency": "city",
	"provinsi": "province", "propinsi": "province", "province": "province",
	"negara": "country", "country": "country",
	"pos": "postal", "postal": "postal", "zip": "postal", "kodepos": "postal",
	"lintang": "latitude", "lat": "latitude", "latitude": "latitude",
	"bujur": "longitude", "lng": "longitude", "lon": "longitude", "long": "longitude", "longitude": "longitude",
	"telepon": "phone", "telp": "phone", "hp": "phone", "phone": "phone",
	"surel": "email", "email": "email",
	"npwp": "tax", "pajak": "tax", "tax": "tax",
	"legal": "legal", "resmi": "legal",
	"tipe": "type", "jenis": "type", "type": "type",
	"induk": "parent", "parent": "parent",
	"berdiri": "established", "established": "established",
	"situs": "website", "web": "website", "website": "website",
	"akses": "access", "access": "access", "hak": "access",
	"bisnis": "business", "business": "business", "bu": "business",
	"nip": "code", "nik": "code",
	"lengkap": "full", "full": "full",
	"atasan": "manager", "manager": "manager", "supervisor": "manager",
	"bergabung": "join", "masuk": "join", "join": "join", "hire": "join",
	"domisili": "residence", "residence": "residence",
	"akun": "account", "account": "account", "login": "login",
	"buat": "create", "create": "create",
	"event": "event", "peristiwa": "event", "kejadian": "event",
	"fiskal": "fiscal", "fiscal": "fiscal",
	"triwulan": "quarter", "kuartal": "quarter", "quarter": "quarter",
	"q1": "q1", "q2": "q2", "q3": "q3", "q4": "q4",
	"tw1": "q1", "tw2": "q2", "tw3": "q3", "tw4": "q4",
	"inheren": "inherent", "inherent": "inherent", "residual": "residual",
	"mitigasi": "mitigation", "mitigation": "mitigation",
	"appetite": "appetite", "selera": "appetite",
	"ambang": "threshold", "threshold": "threshold", "batas": "threshold", "limit": "threshold", "toleransi": "threshold", "tolerance": "threshold",
	"pernyataan": "statement", "statement": "statement",
	"faktor": "factor", "factor": "factor",
	"prioritas": "priority", "priority": "priority",
	"coso": "coso",
	"komponen": "component", "component": "component",
	"prinsip": "principle", "principle": "principle", "principles": "principle",
	"rating": "rating", "peringkat": "rating",
	"desain": "design", "design": "design", "rancangan": "design",
	"operasi": "operating", "operating": "operating", "operasional": "operating", "pelaksanaan": "operating",
	"kelengkapan": "coverage", "coverage": "coverage", "completeness": "coverage",
	"ketepatan": "timeliness", "timeliness": "timeliness", "waktu": "timeliness",
	"otomatisasi": "automation", "automasi": "automation", "automation": "automation", "monitoring": "monitoring", "pemantauan": "monitoring",
	"entitas": "entity", "entity": "entity", "auditable": "entity",
	"universe": "universe", "semesta": "universe",
	"standar": "standard", "standard": "standard", "referensi": "standard",
	"audit": "audit",
	"rencana": "plan", "plan": "plan",
	"mulai": "start", "start": "start", "awal": "start",
	"selesai": "end", "end": "end", "akhir": "end", "tenggat": "end", "due": "end",
	"pengawas": "manager",
}

var enumValueSynonyms = map[string][]string{
	"DOMESTIC":              {"domestik", "dalam negeri", "nasional", "lokal", "local", "dn"},
	"INTERNATIONAL":         {"internasional", "luar negeri", "global", "overseas", "mancanegara", "ln"},
	"HOLDING":               {"induk", "perusahaan induk", "pusat", "kantor pusat"},
	"SUBSIDIARY":            {"anak perusahaan", "anak usaha", "entitas anak"},
	"BRANCH":                {"cabang", "kantor cabang"},
	"STAFF":                 {"staf", "karyawan", "pelaksana", "pegawai"},
	"SUPERVISOR":            {"spv", "penyelia", "koordinator"},
	"MANAGER":               {"manajer", "mgr", "kepala bagian", "kabag"},
	"SENIOR_MANAGER":        {"senior manager", "manajer senior", "sr manager", "sm", "kepala divisi", "kadiv"},
	"GENERAL_MANAGER":       {"general manager", "gm", "manajer umum"},
	"DIRECTOR":              {"direktur", "dir", "direksi"},
	"COMMISSIONER":          {"komisaris", "dewan komisaris"},
	"AUDIT_COMMITTEE":       {"komite audit", "audit committee"},
	"CHIEF_AUDIT_EXECUTIVE": {"cae", "kepala audit internal", "chief audit executive", "kepala spi"},
	"EXTERNAL_AUDITOR":      {"auditor eksternal", "external auditor", "kap"},
	"AUDITOR":               {"internal auditor", "auditor internal", "pemeriksa"},
	"EXECUTIVE":             {"eksekutif", "pimpinan", "manajemen puncak"},
	"AUDITEE":               {"terperiksa", "unit kerja", "klien audit"},
	"VIEWER":                {"pembaca", "read only", "readonly", "pemantau"},
	"DEPARTMENT_HEAD":       {"kepala departemen", "department head", "kadep", "dept head"},
	"HIGH":                  {"tinggi", "kritikal", "kritis", "critical", "berat", "t"},
	"MEDIUM":        {"sedang", "menengah", "moderat", "moderate", "cukup"},
	"MODERATE":      {"sedang", "menengah", "moderat", "medium"},
	"LOW":           {"rendah", "ringan", "kecil"},
	"PREVENTIVE":    {"preventif", "pencegahan", "cegah"},
	"DETECTIVE":     {"detektif", "deteksi"},
	"CORRECTIVE":    {"korektif", "perbaikan", "koreksi"},
	"DRAFT":         {"draf", "konsep", "rancangan"},
	"APPROVED":        {"disetujui", "setuju", "approve", "disahkan"},
	"ACTIVE":          {"aktif"},
	"INACTIVE":        {"nonaktif", "non-aktif", "tidak aktif"},
	"FINANCIAL":       {"keuangan", "finansial", "keu", "fin"},
	"TECHNOLOGY":      {"teknologi", "ti", "it", "digital", "siber", "cyber", "tec"},
	"COMPLIANCE":      {"kepatuhan", "regulasi", "hukum", "legal", "com"},
	"GOVERNANCE":      {"tata kelola", "gcg", "governansi", "gov"},
	"OPERATIONS":      {"operasional", "operasi", "opr", "ops"},
	"HUMAN RESOURCES": {"sdm", "sumber daya manusia", "hr", "hc", "human capital", "kepegawaian", "hum"},
	"STRATEGIC":       {"strategis", "strategi", "str"},
	"SUBMITTED":       {"diajukan", "terkirim", "submit", "diusulkan"},
	"CE":              {"control environment", "lingkungan pengendalian"},
	"RA":              {"risk assessment", "penilaian risiko"},
	"CA":              {"control activities", "aktivitas pengendalian", "kegiatan pengendalian"},
	"IC":              {"information & communication", "information and communication", "informasi dan komunikasi", "informasi & komunikasi"},
	"MA":              {"monitoring activities", "monitoring", "aktivitas pemantauan", "pemantauan"},
}

func tokenizeHeader(s string) []string {
	var raw []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() > 0 {
			raw = append(raw, cur.String())
			cur.Reset()
		}
	}
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()

	seen := map[string]bool{}
	var out []string
	for _, tok := range raw {
		if fillerTokens[tok] {
			continue
		}
		if mapped, ok := tokenSynonyms[tok]; ok {
			tok = mapped
		}
		if !seen[tok] {
			seen[tok] = true
			out = append(out, tok)
		}
	}
	return out
}

func levenshteinSimilarity(a, b string) float64 {
	ra := []rune(a)
	rb := []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 && lb == 0 {
		return 1.0
	}
	if la == 0 || lb == 0 {
		return 0.0
	}
	prev := make([]int, lb+1)
	cur := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		cur[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := cur[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			cur[j] = m
		}
		prev, cur = cur, prev
	}
	maxLen := la
	if lb > maxLen {
		maxLen = lb
	}
	return 1.0 - float64(prev[lb])/float64(maxLen)
}

func scoreHeaderName(srcHeader string, col *Column) (float64, string) {
	normSrc := NormalizeHeader(srcHeader)
	if normSrc == "" {
		return 0, ""
	}
	if normSrc == NormalizeHeader(col.Header) || normSrc == NormalizeHeader(col.Key) {
		return 1.0, "exact"
	}
	for _, al := range col.Aliases {
		if normSrc == NormalizeHeader(al) {
			return 0.95, "alias"
		}
	}

	srcTokens := tokenizeHeader(srcHeader)
	if len(srcTokens) == 0 {
		return 0, ""
	}
	srcSet := make(map[string]bool, len(srcTokens))
	for _, t := range srcTokens {
		srcSet[t] = true
	}

	best := 0.0
	bestReason := ""
	consider := func(s float64, r string) {
		if s > best {
			best = s
			bestReason = r
		}
	}

	candidates := make([]string, 0, 2+len(col.Aliases))
	candidates = append(candidates, col.Header, col.Key)
	candidates = append(candidates, col.Aliases...)

	for _, cand := range candidates {
		candTokens := tokenizeHeader(cand)
		if len(candTokens) > 0 {
			inter := 0
			for _, t := range candTokens {
				if srcSet[t] {
					inter++
				}
			}
			if inter == len(candTokens) && len(srcTokens) == len(candTokens) {
				consider(0.90, "alias")
			} else if inter > 0 {
				union := len(srcTokens) + len(candTokens) - inter
				jaccard := float64(inter) / float64(union)
				score := 0.55 + 0.30*jaccard
				if inter == len(candTokens) {
					score += 0.12 // candidate tokens fully contained (e.g. "Kode Region (Wajib)")
				}
				if score > 0.86 {
					score = 0.86
				}
				consider(score, "fuzzy_header")
			}
		}

		normCand := NormalizeHeader(cand)
		if utf8.RuneCountInString(normSrc) >= 4 && utf8.RuneCountInString(normCand) >= 4 {
			sim := levenshteinSimilarity(normSrc, normCand)
			if sim >= 0.68 {
				consider(sim*0.90, "fuzzy_header")
			}
		}
	}

	return best, bestReason
}

func matchEnumSynonym(col *Column, raw string) (string, float64, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", 0, false
	}
	for _, e := range col.Enum {
		if strings.EqualFold(strings.TrimSpace(e), trimmed) {
			return e, 1.0, true
		}
	}
	low := strings.ToLower(trimmed)
	for _, e := range col.Enum {
		canon := strings.ToUpper(strings.TrimSpace(e))
		if syns, ok := enumValueSynonyms[canon]; ok {
			for _, syn := range syns {
				if low == syn {
					return e, 0.90, true
				}
			}
		}
	}
	bestEnum := ""
	bestSim := 0.0
	for _, e := range col.Enum {
		sim := levenshteinSimilarity(low, strings.ToLower(strings.TrimSpace(e)))
		if sim >= 0.70 && sim > bestSim {
			bestSim = sim
			bestEnum = e
		}
	}
	if bestEnum != "" {
		return bestEnum, roundConfidence(bestSim), true
	}
	return "", 0, false
}

func buildColumnProfile(rows []indexedRow, headerIdx int, colIdx int) colProfile {
	var prof colProfile
	seenSample := map[string]bool{}
	var ints, decimals, bools, dates, sampled int
	const maxSample = 50

	for i := headerIdx + 1; i < len(rows) && sampled < maxSample; i++ {
		if colIdx >= len(rows[i].cells) {
			continue
		}
		v := strings.TrimSpace(strings.ReplaceAll(rows[i].cells[colIdx], "\u00a0", " "))
		if v == "" {
			continue
		}
		prof.nonEmpty++
		prof.rawValues = append(prof.rawValues, v)
		sampled++
		if !seenSample[v] && len(prof.samples) < 5 {
			seenSample[v] = true
			prof.samples = append(prof.samples, v)
		}

		if _, ok := boolValues[strings.ToLower(v)]; ok {
			bools++
		}
		if _, _, derr := parseDate(v); derr == nil {
			dates++
		}
		if f, nerr := parseNumber(v); nerr == nil {
			decimals++
			if f == math.Trunc(f) && math.Abs(f) <= 1e15 {
				ints++
			}
		}
	}

	if sampled == 0 {
		prof.inferredType = "empty"
		return prof
	}
	n := float64(sampled)
	prof.intRate = float64(ints) / n
	prof.decimalRate = float64(decimals) / n
	prof.boolRate = float64(bools) / n
	prof.dateRate = float64(dates) / n

	switch {
	case prof.boolRate >= 0.80:
		prof.inferredType = string(TypeBool)
	case prof.dateRate >= 0.80:
		prof.inferredType = string(TypeDate)
	case prof.intRate >= 0.80:
		prof.inferredType = string(TypeInt)
	case prof.decimalRate >= 0.80:
		prof.inferredType = string(TypeDecimal)
	default:
		prof.inferredType = string(TypeString)
	}
	return prof
}

func scoreContentFit(col *Column, prof colProfile, colOpts map[string]bool) (delta float64, pureScore float64) {
	if prof.nonEmpty == 0 {
		return 0, 0
	}
	switch col.Type {
	case TypeEnum:
		matched := 0
		for _, v := range prof.rawValues {
			if _, _, ok := matchEnumSynonym(col, v); ok {
				matched++
			}
		}
		rate := float64(matched) / float64(len(prof.rawValues))
		if rate >= 0.80 {
			return 0.25, 0.72
		}
		if rate == 0 {
			return -0.12, 0
		}
	case TypeBool:
		if prof.boolRate >= 0.80 {
			return 0.10, 0.62
		}
		if prof.boolRate < 0.20 {
			return -0.20, 0
		}
	case TypeDate:
		if prof.dateRate >= 0.80 {
			return 0.12, 0.65
		}
		if prof.dateRate < 0.20 {
			return -0.25, 0
		}
	case TypeInt:
		if prof.intRate >= 0.80 {
			inRange := 0
			for _, v := range prof.rawValues {
				if f, err := parseNumber(v); err == nil && checkRange(col, f) == nil {
					inRange++
				}
			}
			if float64(inRange)/float64(len(prof.rawValues)) >= 0.80 {
				return 0.10, 0
			}
			return -0.05, 0
		}
		if prof.intRate < 0.20 {
			return -0.25, 0
		}
	case TypeDecimal:
		if prof.decimalRate >= 0.80 {
			return 0.10, 0
		}
		if prof.decimalRate < 0.20 {
			return -0.25, 0
		}
	case TypeString:
		if len(colOpts) > 0 {
			matched := 0
			for _, v := range prof.rawValues {
				if colOpts[strings.ToLower(v)] {
					matched++
				}
			}
			if float64(matched)/float64(len(prof.rawValues)) >= 0.50 {
				return 0.20, 0.68
			}
		}
		if col.MaxLen > 0 {
			totalRunes := 0
			for _, v := range prof.rawValues {
				totalRunes += utf8.RuneCountInString(v)
			}
			if float64(totalRunes)/float64(len(prof.rawValues)) > float64(col.MaxLen)*2 {
				return -0.10, 0
			}
		}
	}
	return 0, 0
}

func detectHeaderRow(s *Schema, rows []indexedRow) int {
	limit := len(rows)
	if limit > 15 {
		limit = 15
	}
	bestIdx := -1
	bestScore := -1e9
	for i := 0; i < limit; i++ {
		cells := rows[i].cells
		if blankRow(cells) {
			continue
		}
		nonEmpty := 0
		shortText := 0
		for _, c := range cells {
			t := strings.TrimSpace(c)
			if t == "" {
				continue
			}
			nonEmpty++
			if utf8.RuneCountInString(t) <= 50 {
				if _, err := parseNumber(t); err != nil {
					shortText++
				}
			}
		}
		matchedCols := 0
		for j := range s.Columns {
			col := &s.Columns[j]
			for _, cell := range cells {
				sc, _ := scoreHeaderName(cell, col)
				if sc >= 0.65 {
					matchedCols++
					break
				}
			}
		}
		shortRatio := float64(shortText) / float64(nonEmpty)
		score := float64(matchedCols)*10.0 + shortRatio*2.0 + math.Min(float64(nonEmpty), float64(len(s.Columns)))*0.3
		if nonEmpty == 1 && len(s.Columns) > 1 {
			score -= 5.0 // likely a merged/single-cell title banner row
		}
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	return bestIdx
}

func matchSavedProfile(s *Schema, fileHeaders []string, opts InspectOptions) (*MappingProfile, *MatchedProfile) {
	if len(opts.Profiles) == 0 || len(fileHeaders) == 0 {
		return nil, nil
	}
	fileSig := ComputeHeaderSignature(fileHeaders)
	fileHeaderSet := map[string]bool{}
	for _, h := range fileHeaders {
		if nh := NormalizeHeader(h); nh != "" {
			fileHeaderSet[nh] = true
		}
	}

	evalProfile := func(p *MappingProfile) (float64, bool) {
		if len(p.Mapping.Columns) == 0 {
			return 0, false
		}
		matched := 0
		for _, cm := range p.Mapping.Columns {
			if nh := NormalizeHeader(cm.SourceHeader); nh != "" && fileHeaderSet[nh] {
				matched++
			}
		}
		ratio := float64(matched) / float64(len(p.Mapping.Columns))
		exactSig := p.HeaderSignature != "" && p.HeaderSignature == fileSig
		return ratio, exactSig
	}

	if opts.PreferredProfileID != nil {
		for i := range opts.Profiles {
			p := &opts.Profiles[i]
			if p.ID == *opts.PreferredProfileID && p.Module == s.Module {
				ratio, exact := evalProfile(p)
				return p, &MatchedProfile{ID: p.ID, Name: p.Name, MatchRatio: roundConfidence(ratio), ExactSignature: exact}
			}
		}
	}

	var best *MappingProfile
	var bestMeta *MatchedProfile
	for i := range opts.Profiles {
		p := &opts.Profiles[i]
		if p.Module != s.Module {
			continue
		}
		ratio, exact := evalProfile(p)
		if !exact && ratio < 0.70 {
			continue
		}
		if best == nil ||
			(exact && !bestMeta.ExactSignature) ||
			(exact == bestMeta.ExactSignature && ratio > bestMeta.MatchRatio) ||
			(exact == bestMeta.ExactSignature && ratio == bestMeta.MatchRatio && p.UpdatedAt.After(best.UpdatedAt)) {
			best = p
			bestMeta = &MatchedProfile{ID: p.ID, Name: p.Name, MatchRatio: roundConfidence(ratio), ExactSignature: exact}
		}
	}
	return best, bestMeta
}

func tierForConfidence(c float64) string {
	switch {
	case c >= 0.85:
		return TierHigh
	case c >= 0.60:
		return TierMedium
	default:
		return TierLow
	}
}

func roundConfidence(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return math.Round(v*100) / 100
}

// InspectWorkbook analyzes an uploaded .xlsx file against schema s, detecting
// the sheet and header row, profiling data types, matching saved profiles, and
// proposing 1:1 column and enum value mappings.
func InspectWorkbook(ctx context.Context, content []byte, s *Schema, lim Limits, opts InspectOptions) (*InspectResult, *FileError) {
	if int64(len(content)) > lim.MaxFileBytes {
		return nil, &FileError{Code: FileTooLarge,
			Message: fmt.Sprintf("File is larger than %d MB", lim.MaxFileBytes>>20)}
	}
	if len(content) < 4 || !bytes.HasPrefix(content, []byte("PK\x03\x04")) {
		return nil, &FileError{Code: FileNotXLSX, Message: "The file is not an .xlsx workbook"}
	}
	f, err := excelize.OpenReader(bytes.NewReader(content), excelize.Options{
		UnzipSizeLimit:    200 << 20,
		UnzipXMLSizeLimit: 64 << 20,
	})
	if err != nil {
		return nil, &FileError{Code: FileUnreadable, Message: "The workbook could not be read (corrupt or password protected)"}
	}
	defer f.Close()

	isTemplate := false
	if props, err := f.GetDocProps(); err == nil && props != nil {
		if m, _, ok := parseMarker(props.Description); ok {
			isTemplate = true
			if m != s.Module {
				return nil, &FileError{Code: FileWrongTemplate,
					Message: fmt.Sprintf("This is the template for %q, not %q", m, s.Module)}
			}
		}
	}

	var visibleSheets []string
	for _, n := range f.GetSheetList() {
		if vis, err := f.GetSheetVisible(n); err == nil && vis {
			visibleSheets = append(visibleSheets, n)
		}
	}
	if len(visibleSheets) == 0 {
		return nil, &FileError{Code: FileNoSheet, Message: "The workbook has no visible sheet"}
	}

	var sheet string
	if strings.TrimSpace(opts.Sheet) != "" {
		sheet = pickNamedSheet(f, opts.Sheet)
		if sheet == "" {
			return nil, &FileError{Code: FileNoSheet,
				Message: fmt.Sprintf("Sheet %q was not found in the workbook", strings.TrimSpace(opts.Sheet))}
		}
	} else {
		sheet = pickSheet(f)
		if sheet == "" {
			return nil, &FileError{Code: FileNoSheet, Message: "The workbook has no visible sheet"}
		}
	}

	rowsIter, err := f.Rows(sheet)
	if err != nil {
		return nil, &FileError{Code: FileUnreadable, Message: "The data sheet could not be read"}
	}
	defer rowsIter.Close()

	const inspectRowCap = 260
	var allRows []indexedRow
	rowNum := 0
	for rowsIter.Next() && len(allRows) < inspectRowCap {
		rowNum++
		cells, err := rowsIter.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, &FileError{Code: FileUnreadable, Message: fmt.Sprintf("Row %d could not be read", rowNum)}
		}
		allRows = append(allRows, indexedRow{num: rowNum, cells: cells})
	}
	if err := rowsIter.Error(); err != nil {
		return nil, &FileError{Code: FileUnreadable, Message: "The data sheet could not be read"}
	}

	headerIdx := -1
	if opts.HeaderRow > 0 {
		for i, r := range allRows {
			if r.num == opts.HeaderRow {
				headerIdx = i
				break
			}
		}
		if headerIdx < 0 || blankRow(allRows[headerIdx].cells) {
			return nil, &FileError{Code: FileNoHeader,
				Message: fmt.Sprintf("Header row %d is empty or missing", opts.HeaderRow)}
		}
	} else {
		headerIdx = detectHeaderRow(s, allRows)
		if headerIdx < 0 {
			return nil, &FileError{Code: FileNoHeader, Message: "No header row found in the first rows of the sheet"}
		}
	}

	headerCells := allRows[headerIdx].cells
	if len(headerCells) > lim.MaxColumns {
		return nil, &FileError{Code: FileTooManyCols,
			Message: fmt.Sprintf("More than %d columns", lim.MaxColumns)}
	}

	var headers []SourceColumn
	var headerNames []string
	profilesByColIdx := map[int]colProfile{}
	for idx, rawName := range headerCells {
		name := strings.TrimSpace(rawName)
		if name == "" {
			continue
		}
		letter, _ := excelize.ColumnNumberToName(idx + 1)
		prof := buildColumnProfile(allRows, headerIdx, idx)
		profilesByColIdx[idx] = prof
		headers = append(headers, SourceColumn{
			Index:         idx,
			Letter:        letter,
			Name:          name,
			InferredType:  prof.inferredType,
			SampleValues:  prof.samples,
			NonEmptyCount: prof.nonEmpty,
		})
		headerNames = append(headerNames, name)
	}
	if len(headers) == 0 {
		return nil, &FileError{Code: FileNoHeader, Message: "Header row has no non-empty column names"}
	}

	// Best-effort lookup of column options for content-based suggestions.
	optsByCol := map[string]map[string]bool{}
	for i := range s.Columns {
		c := &s.Columns[i]
		if c.Options != nil {
			if vals, oerr := c.Options(ctx); oerr == nil && len(vals) > 0 {
				set := make(map[string]bool, len(vals))
				for _, v := range vals {
					if lv := strings.ToLower(strings.TrimSpace(v)); lv != "" {
						set[lv] = true
					}
				}
				optsByCol[c.Key] = set
			}
		}
	}

	// Score every (schema column, source column) pair.
	type pairScore struct {
		colIdx   int
		srcPos   int // position in headers slice
		srcIndex int
		srcName  string
		score    float64
		reason   string
	}
	var allPairs []pairScore
	candidatesByCol := make([][]CandidateScore, len(s.Columns))

	for ci := range s.Columns {
		col := &s.Columns[ci]
		var cands []CandidateScore
		for hi, src := range headers {
			nameScore, reason := scoreHeaderName(src.Name, col)
			delta, pureContent := scoreContentFit(col, profilesByColIdx[src.Index], optsByCol[col.Key])
			score := roundConfidence(nameScore + delta)
			if nameScore < 0.40 && pureContent > score {
				score = roundConfidence(pureContent)
				reason = "content_type"
			}
			if score >= 0.35 {
				cands = append(cands, CandidateScore{
					SourceIndex:  src.Index,
					SourceHeader: src.Name,
					Confidence:   score,
					Reason:       reason,
				})
				allPairs = append(allPairs, pairScore{
					colIdx:   ci,
					srcPos:   hi,
					srcIndex: src.Index,
					srcName:  src.Name,
					score:    score,
					reason:   reason,
				})
			}
		}
		sort.Slice(cands, func(a, b int) bool {
			if cands[a].Confidence != cands[b].Confidence {
				return cands[a].Confidence > cands[b].Confidence
			}
			return cands[a].SourceIndex < cands[b].SourceIndex
		})
		if len(cands) > 3 {
			cands = cands[:3]
		}
		candidatesByCol[ci] = cands
	}

	// Initialize suggestions and apply saved profile matches first.
	suggestions := make([]ColumnSuggestion, len(s.Columns))
	assignedCol := make([]bool, len(s.Columns))
	usedSrcIdx := map[int]bool{}

	for ci := range s.Columns {
		col := &s.Columns[ci]
		suggestions[ci] = ColumnSuggestion{
			ColumnKey:    col.Key,
			ColumnHeader: col.Header,
			ColumnType:   string(col.Type),
			Required:     col.Required,
			Enum:         col.Enum,
			Tier:         TierLow,
			NeedsReview:  true,
			Alternatives: candidatesByCol[ci],
		}
	}

	matchedProf, matchedMeta := matchSavedProfile(s, headerNames, opts)
	if matchedProf != nil {
		normToSrc := map[string]SourceColumn{}
		for _, src := range headers {
			nh := NormalizeHeader(src.Name)
			if _, exists := normToSrc[nh]; !exists {
				normToSrc[nh] = src
			}
		}
		for _, cm := range matchedProf.Mapping.Columns {
			src, ok := normToSrc[NormalizeHeader(cm.SourceHeader)]
			if !ok || usedSrcIdx[src.Index] {
				continue
			}
			for ci := range s.Columns {
				if s.Columns[ci].Key == cm.ColumnKey && !assignedCol[ci] {
					idx := src.Index
					suggestions[ci].SourceIndex = &idx
					suggestions[ci].SourceHeader = src.Name
					suggestions[ci].Confidence = 1.0
					suggestions[ci].Tier = TierHigh
					suggestions[ci].NeedsReview = false
					suggestions[ci].Reason = "saved_profile"
					assignedCol[ci] = true
					usedSrcIdx[src.Index] = true
					break
				}
			}
		}
	}

	// Greedy 1:1 assignment for remaining columns (threshold >= 0.60).
	sort.Slice(allPairs, func(i, j int) bool {
		if allPairs[i].score != allPairs[j].score {
			return allPairs[i].score > allPairs[j].score
		}
		if allPairs[i].colIdx != allPairs[j].colIdx {
			return allPairs[i].colIdx < allPairs[j].colIdx
		}
		return allPairs[i].srcIndex < allPairs[j].srcIndex
	})
	for _, ps := range allPairs {
		if ps.score < 0.60 {
			break
		}
		if assignedCol[ps.colIdx] || usedSrcIdx[ps.srcIndex] {
			continue
		}
		idx := ps.srcIndex
		tier := tierForConfidence(ps.score)
		suggestions[ps.colIdx].SourceIndex = &idx
		suggestions[ps.colIdx].SourceHeader = ps.srcName
		suggestions[ps.colIdx].Confidence = ps.score
		suggestions[ps.colIdx].Tier = tier
		suggestions[ps.colIdx].NeedsReview = tier != TierHigh
		suggestions[ps.colIdx].Reason = ps.reason
		assignedCol[ps.colIdx] = true
		usedSrcIdx[ps.srcIndex] = true
	}

	var missingRequired []string
	for ci := range s.Columns {
		if s.Columns[ci].Required && suggestions[ci].SourceIndex == nil {
			missingRequired = append(missingRequired, s.Columns[ci].Header)
		}
	}

	valSuggestions, suggestedValMaps := suggestValues(s, suggestions, allRows, headerIdx, matchedProf)

	// Capture up to 5 non-blank sample rows aligned to detected headers.
	var sampleRows [][]string
	for i := headerIdx + 1; i < len(allRows) && len(sampleRows) < 5; i++ {
		if blankRow(allRows[i].cells) {
			continue
		}
		rowVals := make([]string, len(headers))
		for hi, h := range headers {
			if h.Index < len(allRows[i].cells) {
				rowVals[hi] = strings.TrimSpace(allRows[i].cells[h.Index])
			}
		}
		sampleRows = append(sampleRows, rowVals)
	}

	return &InspectResult{
		Sheets:             visibleSheets,
		SelectedSheet:      sheet,
		HeaderRow:          allRows[headerIdx].num,
		IsTemplate:         isTemplate,
		Headers:            headers,
		MatchedProfile:     matchedMeta,
		Suggestions:        suggestions,
		ValueSuggestions:   valSuggestions,
		SuggestedValueMaps: suggestedValMaps,
		MissingRequired:    missingRequired,
		SampleRows:         sampleRows,
	}, nil
}

func suggestValues(
	s *Schema,
	suggestions []ColumnSuggestion,
	allRows []indexedRow,
	headerIdx int,
	matchedProf *MappingProfile,
) ([]ValueSuggestion, map[string]map[string]string) {
	var out []ValueSuggestion
	valMaps := map[string]map[string]string{}

	dataEnd := len(allRows)
	if dataEnd > headerIdx+1+200 {
		dataEnd = headerIdx + 1 + 200
	}

	for ci := range s.Columns {
		col := &s.Columns[ci]
		if col.Type != TypeEnum || suggestions[ci].SourceIndex == nil {
			continue
		}
		srcIdx := *suggestions[ci].SourceIndex

		var profMap map[string]string
		if matchedProf != nil {
			if m := matchedProf.Mapping.ValueMaps[col.Key]; len(m) > 0 {
				profMap = make(map[string]string, len(m))
				for k, v := range m {
					profMap[strings.ToLower(strings.TrimSpace(k))] = v
				}
			}
		}

		counts := map[string]int{}
		canonicalDisplay := map[string]string{}
		for r := headerIdx + 1; r < dataEnd; r++ {
			if srcIdx >= len(allRows[r].cells) {
				continue
			}
			raw := strings.TrimSpace(allRows[r].cells[srcIdx])
			if raw == "" {
				continue
			}
			// Skip values that already match col.Enum case-insensitively.
			alreadyValid := false
			for _, e := range col.Enum {
				if strings.EqualFold(strings.TrimSpace(e), raw) {
					alreadyValid = true
					break
				}
			}
			if alreadyValid {
				continue
			}
			low := strings.ToLower(raw)
			counts[low]++
			if _, ok := canonicalDisplay[low]; !ok {
				canonicalDisplay[low] = raw
			}
		}

		for low, cnt := range counts {
			raw := canonicalDisplay[low]
			var suggested string
			var conf float64
			if profMap != nil {
				if target, ok := profMap[low]; ok {
					suggested = target
					conf = 1.0
				}
			}
			if suggested == "" {
				if target, c, ok := matchEnumSynonym(col, raw); ok {
					suggested = target
					conf = c
				}
			}
			out = append(out, ValueSuggestion{
				ColumnKey:      col.Key,
				RawValue:       raw,
				SuggestedValue: suggested,
				Confidence:     conf,
				Count:          cnt,
			})
			if suggested != "" && conf >= 0.80 {
				if valMaps[col.Key] == nil {
					valMaps[col.Key] = map[string]string{}
				}
				valMaps[col.Key][raw] = suggested
			}
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].ColumnKey != out[j].ColumnKey {
			return out[i].ColumnKey < out[j].ColumnKey
		}
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].RawValue < out[j].RawValue
	})
	if len(valMaps) == 0 {
		valMaps = nil
	}
	return out, valMaps
}
