package reference

import (
	"fmt"
	"strings"

	apperrors "master-service/pkg/errors"
)

// Field checks for free-text name columns that should hold reference names
// (employees.residence_*, locations.province/city/country).
//
// Matching: a value matches when it equals a reference display name after
// Normalize (case-insensitive, whitespace trimmed and collapsed), or equals the
// code (province "32", regency "32.73", country "ID"/"IDN"). The canonical
// display name is stored, never the typed variant or the code.
//
// Legacy values: on update, a value equal (after trimming) to the value already
// stored on the record is accepted and kept unchanged, even if it is not in the
// list, so records saved before validation existed can still be edited.
// Legacy values are never used for the city-in-province check.
//
// Short city names (docs/region-master-plan.md 3.2): when a province is
// chosen and the city does not match one of its regencies as typed, "Kota " and
// "Kabupaten " are tried in front of it. Exactly one match is accepted and
// stored in its canonical form ("Surabaya" -> "Kota Surabaya"); two matches
// ("Bandung") are rejected as INVALID_OPTION and reported as an Ambiguity so
// the caller can name the candidates. Without a resolvable province no short
// name is resolved.
//
// Failures are added to fields: INVALID_OPTION when the value is not in the
// list, MISMATCH when the city exists but not in the chosen province.

// Ambiguity is a short city name that matches more than one regency of the
// chosen province.
type Ambiguity struct {
	Key        string   // JSON field name
	Value      string   // the value as typed
	Province   string   // canonical province name
	Candidates []string // canonical regency names, sorted
}

// Message is a human-readable error naming the candidates.
func (a *Ambiguity) Message() string {
	return fmt.Sprintf("City %q is ambiguous in %s: it can be %s. Choose one of them.",
		strings.TrimSpace(a.Value), a.Province, strings.Join(a.Candidates, " or "))
}

// NameField is one column to check. Stored is nil on create.
type NameField struct {
	Key    string // JSON field name for the error map
	Value  *string
	Stored *string
}

// legacy reports whether the submitted value is the record's unchanged stored
// value; if so the stored value is written back untouched.
func (f NameField) legacy() bool {
	if f.Stored == nil {
		return false
	}
	if strings.TrimSpace(*f.Value) == strings.TrimSpace(*f.Stored) {
		*f.Value = *f.Stored
		return true
	}
	return false
}

// CheckRegion validates a province/kabupaten-kota pair in place. It returns
// a non-nil Ambiguity when the city was rejected because its short name
// matches several regencies (fields then holds INVALID_OPTION for it).
func (d *Dataset) CheckRegion(province, city NameField, fields map[string]string) *Ambiguity {
	provinceCode, provinceName := "", ""
	if strings.TrimSpace(*province.Value) == "" {
		*province.Value = ""
	} else if province.legacy() {
		// Unchanged legacy text; still use it for the city check if it resolves.
		if p, ok := d.ResolveProvince(*province.Value); ok {
			provinceCode, provinceName = p.Code, p.Name
		}
	} else if p, ok := d.ResolveProvince(*province.Value); ok {
		*province.Value = p.Name
		provinceCode, provinceName = p.Code, p.Name
	} else {
		fields[province.Key] = apperrors.FieldInvalidOption
		return nil // city membership cannot be judged against an invalid province
	}

	if strings.TrimSpace(*city.Value) == "" {
		*city.Value = ""
		return nil
	}
	if city.legacy() {
		return nil
	}
	r, ok, inProvince := d.ResolveRegency(*city.Value, provinceCode)
	if ok && inProvince {
		*city.Value = r.Name
		return nil
	}
	if candidates := d.ShortRegencyCandidates(*city.Value, provinceCode); len(candidates) == 1 {
		*city.Value = candidates[0].Name
		return nil
	} else if len(candidates) > 1 {
		fields[city.Key] = apperrors.FieldInvalidOption
		names := make([]string, len(candidates))
		for i, c := range candidates {
			names[i] = c.Name
		}
		return &Ambiguity{Key: city.Key, Value: *city.Value, Province: provinceName, Candidates: names}
	}
	if !ok {
		fields[city.Key] = apperrors.FieldInvalidOption
	} else {
		fields[city.Key] = apperrors.FieldMismatch
	}
	return nil
}

// CheckCountry validates a country name in place. It reports whether the
// stored value denotes Indonesia, and whether it is a known country at all;
// an empty value is reported as Indonesia (the locations.country default).
func (d *Dataset) CheckCountry(country NameField, fields map[string]string) (isIndonesia, known bool) {
	if strings.TrimSpace(*country.Value) == "" {
		*country.Value = ""
		return true, true
	}
	if country.legacy() {
		c, _, ok := d.ResolveCountry(*country.Value)
		return ok && c.Alpha2 == "ID", ok
	}
	c, name, ok := d.ResolveCountry(*country.Value)
	if !ok {
		fields[country.Key] = apperrors.FieldInvalidOption
		return false, false
	}
	*country.Value = name
	return c.Alpha2 == "ID", true
}
