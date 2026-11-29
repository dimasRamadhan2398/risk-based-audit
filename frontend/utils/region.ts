// Region master helpers (docs/region-master-plan.md). Pure functions so the
// store logic stays testable without Pinia or $fetch.
import { REGION_SCOPES } from '~/types/master'
import type { Region, RegionScope, CreateRegionRequest, UpdateRegionRequest } from '~/types/master'

/** Column limits from the regions table (plan 1.1). */
export const REGION_CODE_MAX = 30
export const REGION_NAME_MAX = 100

export interface RegionFormState {
  code: string
  name: string
  scope: RegionScope
  description: string
  /** '' = no head */
  head_employee_id: string
  /** Kept as text so an empty input stays empty; parsed on submit. */
  sort_order: string
  is_active: boolean
}

export const emptyRegionForm = (): RegionFormState => ({
  code: '',
  name: '',
  scope: 'DOMESTIC',
  description: '',
  head_employee_id: '',
  sort_order: '0',
  is_active: true
})

export const regionToForm = (region: Region): RegionFormState => ({
  code: region.code || '',
  name: region.name || '',
  scope: isRegionScope(region.scope) ? region.scope : 'DOMESTIC',
  description: region.description || '',
  head_employee_id: region.head_employee_id || '',
  sort_order: String(region.sort_order ?? 0),
  is_active: region.is_active !== false
})

export const isRegionScope = (value: unknown): value is RegionScope =>
  typeof value === 'string' && (REGION_SCOPES as readonly string[]).includes(value)

/** The backend stores codes upper-case and trimmed; mirror that so the diff is stable. */
export const normalizeRegionCode = (code: string): string => (code || '').trim().toUpperCase()

/** Integer sort order, or null when the text is not a whole number. Empty = 0. */
export const parseSortOrder = (text: string): number | null => {
  const trimmed = String(text ?? '').trim()
  if (!trimmed) return 0
  if (!/^-?\d+$/.test(trimmed)) return null
  return Number.parseInt(trimmed, 10)
}

/** i18n key of the first validation problem, or null when the form is valid. */
export const validateRegionForm = (form: RegionFormState): string | null => {
  const code = normalizeRegionCode(form.code)
  if (!code) return 'masterData.region.validation.codeRequired'
  if (code.length > REGION_CODE_MAX) return 'masterData.region.validation.codeTooLong'
  const name = form.name.trim()
  if (!name) return 'masterData.region.validation.nameRequired'
  if (name.length > REGION_NAME_MAX) return 'masterData.region.validation.nameTooLong'
  if (!isRegionScope(form.scope)) return 'masterData.region.validation.scopeRequired'
  if (parseSortOrder(form.sort_order) === null) return 'masterData.region.validation.sortOrderInvalid'
  return null
}

/** POST body. Call only after validateRegionForm returned null. */
export const buildCreateRegionPayload = (form: RegionFormState): CreateRegionRequest => {
  const description = form.description.trim()
  return {
    code: normalizeRegionCode(form.code),
    name: form.name.trim(),
    scope: form.scope,
    description: description || null,
    head_employee_id: form.head_employee_id || null,
    sort_order: parseSortOrder(form.sort_order) ?? 0,
    is_active: form.is_active
  }
}

/**
 * PUT body with only the fields that differ from the stored region (the
 * backend update is partial). head_employee_id / description: null clears.
 */
export const buildUpdateRegionPayload = (form: RegionFormState, original: Region): UpdateRegionRequest => {
  const next = buildCreateRegionPayload(form)
  const payload: UpdateRegionRequest = {}

  if (next.code !== normalizeRegionCode(original.code || '')) payload.code = next.code
  if (next.name !== (original.name || '').trim()) payload.name = next.name
  if (next.scope !== original.scope) payload.scope = next.scope
  if ((next.description ?? null) !== ((original.description || '').trim() || null)) payload.description = next.description
  if ((next.head_employee_id ?? null) !== (original.head_employee_id || null)) payload.head_employee_id = next.head_employee_id
  if (next.sort_order !== (original.sort_order ?? 0)) payload.sort_order = next.sort_order
  if (next.is_active !== (original.is_active !== false)) payload.is_active = next.is_active

  return payload
}

/** i18n key for a scope label. */
export const regionScopeLabelKey = (scope: string | null | undefined): string =>
  isRegionScope(scope) ? `masterData.region.scope.${scope}` : 'masterData.region.scope.unknown'
