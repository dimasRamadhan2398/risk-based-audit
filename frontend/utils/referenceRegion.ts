// Country / province / kabupaten-kota pickers backed by the master-service
// reference data (GET /api/v1/reference/...). Pure functions so the rules can
// be tested without a component.
//
// The saved values stay the canonical NAMES the backend stores, never codes.
// The backend (master-service pkg/reference/validate.go) matches names
// case-insensitively with collapsed whitespace, and accepts a record's
// unchanged stored value even when it is not in the list ("legacy" values such
// as "Surabaya" or "DKI Jakarta"). These helpers mirror those rules.
import type { ReferenceCountry, ReferenceProvince, ReferenceRegency } from '~/types/reference'

export interface ReferenceOption {
  label: string
  value: string
  description?: string
}

/** Comparison key, as the backend's reference.Normalize. */
export const normalizeName = (value: string | null | undefined): string =>
  String(value ?? '').trim().split(/\s+/).filter(Boolean).join(' ').toLowerCase()

const INDONESIA_KEYS = new Set(['indonesia', 'id', 'idn'])

/** Country matching a name (English or Indonesian) or alpha-2/alpha-3 code. */
export const findCountry = (
  countries: ReferenceCountry[],
  value: string | null | undefined
): ReferenceCountry | undefined => {
  const key = normalizeName(value)
  if (!key) return undefined
  return countries.find(c =>
    normalizeName(c.name_en) === key
    || normalizeName(c.name_id) === key
    || c.alpha2.toLowerCase() === key
    || c.alpha3.toLowerCase() === key
  )
}

/**
 * Whether province/city are checked against the Indonesian lists: an empty
 * country counts as Indonesia (the locations.country default), as on the
 * backend. Without the country list only the obvious spellings are known.
 */
export const isIndonesiaCountry = (
  country: string | null | undefined,
  countries: ReferenceCountry[] = []
): boolean => {
  const key = normalizeName(country)
  if (!key || INDONESIA_KEYS.has(key)) return true
  return findCountry(countries, country)?.alpha2 === 'ID'
}

/** Whether two country values denote the same country (for dependent clearing). */
export const sameCountry = (
  a: string | null | undefined,
  b: string | null | undefined,
  countries: ReferenceCountry[] = []
): boolean => {
  if (normalizeName(a) === normalizeName(b)) return true
  if (isIndonesiaCountry(a, countries) && isIndonesiaCountry(b, countries)) return true
  const ca = findCountry(countries, a)
  const cb = findCountry(countries, b)
  return !!ca && !!cb && ca.alpha2 === cb.alpha2
}

/** Province matching a name (lenient on case/whitespace) or a two-digit code. */
export const findProvince = (
  provinces: ReferenceProvince[],
  value: string | null | undefined
): ReferenceProvince | undefined => {
  const key = normalizeName(value)
  if (!key) return undefined
  return provinces.find(p => normalizeName(p.name) === key)
    || provinces.find(p => p.code === key)
}

/** Kabupaten/kota of a province (all provinces when provinceCode is empty). */
export const regenciesOf = (
  regencies: ReferenceRegency[],
  provinceCode?: string | null
): ReferenceRegency[] =>
  provinceCode ? regencies.filter(r => r.province_code === provinceCode) : regencies

/** The regency of provinceCode named value (lenient on case/whitespace). */
const findRegencyIn = (
  regencies: ReferenceRegency[],
  provinceCode: string,
  value: string
): ReferenceRegency | undefined => {
  const key = normalizeName(value)
  return regenciesOf(regencies, provinceCode).find(r => normalizeName(r.name) === key || r.code === key)
}

/**
 * Short city names ("Surabaya" -> "Kota Surabaya") that match exactly one
 * regency of the province, as the backend's ShortRegencyCandidates.
 */
const shortRegencyCandidates = (
  regencies: ReferenceRegency[],
  provinceCode: string,
  value: string
): ReferenceRegency[] => {
  const key = normalizeName(value)
  if (!key) return []
  const names = new Set([`kabupaten ${key}`, `kota ${key}`])
  return regenciesOf(regencies, provinceCode).filter(r => names.has(normalizeName(r.name)))
}

/**
 * Adds the current value when no item has exactly that value, so a saved value
 * that is not in the list (or differs in spelling) stays visible and selected.
 * format builds its label, e.g. "Surabaya (saved value)".
 */
export const withCurrentValue = (
  items: ReferenceOption[],
  current: string | null | undefined,
  format: (value: string) => string = v => v
): ReferenceOption[] => {
  const value = String(current ?? '')
  if (!value.trim() || items.some(i => i.value === value)) return items
  return [{ label: format(value), value }, ...items]
}

/** Province picker items: every province by name, plus the current value. */
export const buildProvinceItems = (
  provinces: ReferenceProvince[],
  current: string | null | undefined,
  format?: (value: string) => string
): ReferenceOption[] =>
  withCurrentValue(provinces.map(p => ({ label: p.name, value: p.name })), current, format)

/**
 * City picker items: the regencies of the chosen province, or all of them
 * (with the province as description) when no province resolves.
 */
export const buildCityItems = (
  regencies: ReferenceRegency[],
  provinces: ReferenceProvince[],
  provinceCode: string | null | undefined,
  current: string | null | undefined,
  format?: (value: string) => string
): ReferenceOption[] => {
  const provinceName = new Map(provinces.map(p => [p.code, p.name]))
  const items = regenciesOf(regencies, provinceCode).map(r => provinceCode
    ? { label: r.name, value: r.name }
    : { label: r.name, value: r.name, description: provinceName.get(r.province_code) || '' })
  return withCurrentValue(items, current, format)
}

/**
 * Country picker items: the value saved is the English name (what the backend
 * stores for a code); the label follows the UI language.
 */
export const buildCountryItems = (
  countries: ReferenceCountry[],
  current: string | null | undefined,
  locale: string,
  format?: (value: string) => string
): ReferenceOption[] => {
  const inIndonesian = locale === 'id'
  const items: ReferenceOption[] = countries
    .map((c) => {
      const label = inIndonesian ? c.name_id : c.name_en
      const other = inIndonesian ? c.name_en : c.name_id
      // The other language as description, so both names are searchable.
      return other !== label ? { label, value: c.name_en, description: other } : { label, value: c.name_en }
    })
    .sort((a, b) => a.label.localeCompare(b.label, inIndonesian ? 'id' : 'en'))
  // A saved Indonesian name ("Jepang") is a listed country, not a stray value.
  const listed = countries.some(c => c.name_id === current)
  return withCurrentValue(items, current, listed ? undefined : format)
}

export interface RegionValues {
  province: string
  city: string
}

/**
 * New province/city after the user picks another country: values that belonged
 * to the previous country no longer apply and are cleared.
 */
export const afterCountryChange = (
  previousCountry: string | null | undefined,
  nextCountry: string | null | undefined,
  values: RegionValues,
  countries: ReferenceCountry[] = []
): RegionValues =>
  sameCountry(previousCountry, nextCountry, countries) ? { ...values } : { province: '', city: '' }

/**
 * New city after the user picks another province: kept when it belongs to the
 * new province, upgraded to the canonical name when it is an unambiguous short
 * name there ("Surabaya" -> "Kota Surabaya"), otherwise cleared. Clearing the
 * province keeps the city (a city without a province is valid). Unresolvable
 * provinces (no list) keep the city too: nothing can be judged.
 */
export const afterProvinceChange = (
  previousProvince: string | null | undefined,
  nextProvince: string | null | undefined,
  city: string | null | undefined,
  provinces: ReferenceProvince[],
  regencies: ReferenceRegency[]
): string => {
  const current = String(city ?? '')
  if (!current.trim() || !normalizeName(nextProvince)) return current
  if (normalizeName(previousProvince) === normalizeName(nextProvince)) return current
  const province = findProvince(provinces, nextProvince)
  if (!province || regencies.length === 0) return current
  if (findRegencyIn(regencies, province.code, current)) return current
  const short = shortRegencyCandidates(regencies, province.code, current)
  return short.length === 1 ? short[0]!.name : ''
}

/**
 * Province to fill in when the user picks a city: only when no province is set,
 * so a saved province is never replaced behind the user's back.
 */
export const provinceForCity = (
  currentProvince: string | null | undefined,
  city: string | null | undefined,
  provinces: ReferenceProvince[],
  regencies: ReferenceRegency[]
): string => {
  const province = String(currentProvince ?? '')
  if (province.trim() || !normalizeName(city)) return province
  const key = normalizeName(city)
  const regency = regencies.find(r => normalizeName(r.name) === key)
  if (!regency) return province
  return provinces.find(p => p.code === regency.province_code)?.name || province
}
