// Read-only reference data served by master-service under /api/v1/reference
// (controllers/reference/reference.go, pkg/reference/types.go).

/** GET /reference/provinces */
export interface ReferenceProvince {
  /** Two-digit Kemendagri code, e.g. "35". */
  code: string
  name: string
  is_active: boolean
  replaced_by: string[] | null
}

/** GET /reference/regencies, GET /reference/provinces/:code/regencies */
export interface ReferenceRegency {
  /** "NN.NN", e.g. "35.78". */
  code: string
  province_code: string
  type: 'KABUPATEN' | 'KOTA'
  /** Full official name, e.g. "Kota Surabaya". */
  name: string
  is_active: boolean
  replaced_by: string[] | null
}

/** GET /reference/countries */
export interface ReferenceCountry {
  alpha2: string
  alpha3: string
  numeric: string
  name_en: string
  name_id: string
  is_active: boolean
}
