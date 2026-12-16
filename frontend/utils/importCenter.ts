import type {
  ColumnMapping,
  ConfidenceTier,
  ImportColumnInfo,
  ImportJobStatus,
  ImportModuleInfo,
  InspectResult,
  MappingSpec,
  ProvisionedAccountItem,
} from '~/types/import'

export const DEFAULT_MAX_IMPORT_BYTES = 10 * 1024 * 1024

export type FileValidationResult =
  | { ok: true }
  | { ok: false; code: 'NOT_XLSX' | 'EMPTY' | 'TOO_LARGE' }

export function validateImportFile(
  file: { name: string; size: number },
  maxBytes = DEFAULT_MAX_IMPORT_BYTES,
): FileValidationResult {
  const name = (file.name || '').trim().toLowerCase()
  if (!name.endsWith('.xlsx')) {
    return { ok: false, code: 'NOT_XLSX' }
  }
  if (!file.size || file.size <= 0) {
    return { ok: false, code: 'EMPTY' }
  }
  if (file.size > maxBytes) {
    return { ok: false, code: 'TOO_LARGE' }
  }
  return { ok: true }
}

export function formatFileSize(bytes: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  if (bytes < 1024) return `${bytes} B`
  const kb = bytes / 1024
  if (kb < 1024) return `${kb.toFixed(1)} KB`
  const mb = kb / 1024
  return `${mb.toFixed(1)} MB`
}

export function groupImportModules(
  modules: ImportModuleInfo[],
): Array<{ group: string; modules: ImportModuleInfo[] }> {
  const map = new Map<string, ImportModuleInfo[]>()
  for (const mod of modules) {
    const g = mod.group || 'General'
    const list = map.get(g)
    if (list) list.push(mod)
    else map.set(g, [mod])
  }
  return Array.from(map.entries()).map(([group, list]) => ({
    group,
    modules: list,
  }))
}

export function buildInitialColumnMap(inspect: InspectResult): Record<string, number | null> {
  const map: Record<string, number | null> = {}
  for (const sg of inspect.suggestions ?? []) {
    map[sg.column_key] = typeof sg.source_index === 'number' ? sg.source_index : null
  }
  return map
}

export function buildInitialValueMaps(
  inspect: InspectResult,
): Record<string, Record<string, string>> {
  const out: Record<string, Record<string, string>> = {}
  if (inspect.suggested_value_maps) {
    for (const [colKey, vm] of Object.entries(inspect.suggested_value_maps)) {
      out[colKey] = { ...vm }
    }
  }
  if (inspect.value_suggestions) {
    for (const vs of inspect.value_suggestions) {
      if (!out[vs.column_key]) {
        out[vs.column_key] = {}
      }
      if (!(vs.raw_value in out[vs.column_key]!) && vs.suggested_value) {
        out[vs.column_key]![vs.raw_value] = vs.suggested_value
      }
    }
  }
  return out
}

export function buildMappingSpecFromInspect(
  inspect: InspectResult,
  columnMap: Record<string, number | null>,
  valueMaps: Record<string, Record<string, string>>,
): MappingSpec {
  const headerByIdx = new Map<number, string>()
  for (const h of inspect.headers ?? []) {
    headerByIdx.set(h.index, h.name)
  }

  const mappedKeys = new Set<string>()
  const columns: ColumnMapping[] = []
  for (const [colKey, srcIdx] of Object.entries(columnMap)) {
    if (srcIdx === null || srcIdx === undefined) continue
    const srcHeader = headerByIdx.get(srcIdx)
    if (!srcHeader) continue
    mappedKeys.add(colKey)
    columns.push({
      column_key: colKey,
      source_header: srcHeader,
      source_index: srcIdx,
    })
  }

  const cleanedValueMaps: Record<string, Record<string, string>> = {}
  for (const [colKey, vm] of Object.entries(valueMaps)) {
    if (!mappedKeys.has(colKey)) continue
    const entries: Record<string, string> = {}
    for (const [raw, target] of Object.entries(vm)) {
      const k = raw.trim()
      const v = target.trim()
      if (k && v) {
        entries[k] = v
      }
    }
    if (Object.keys(entries).length > 0) {
      cleanedValueMaps[colKey] = entries
    }
  }

  const spec: MappingSpec = {
    sheet: inspect.selected_sheet,
    header_row: inspect.header_row,
    columns,
  }
  if (Object.keys(cleanedValueMaps).length > 0) {
    spec.value_maps = cleanedValueMaps
  }
  return spec
}

export function getMissingRequiredColumns(
  mod: ImportModuleInfo,
  columnMap: Record<string, number | null>,
): ImportColumnInfo[] {
  return mod.columns.filter(
    col => col.required && (columnMap[col.key] === null || columnMap[col.key] === undefined),
  )
}

export function confidenceBadgeMeta(
  tier: ConfidenceTier,
  _reason?: string,
): { color: 'success' | 'warning' | 'neutral'; labelKey: string } {
  switch (tier) {
    case 'high':
      return { color: 'success', labelKey: 'importCenter.mapping.confidenceHigh' }
    case 'medium':
      return { color: 'warning', labelKey: 'importCenter.mapping.confidenceMedium' }
    default:
      return { color: 'neutral', labelKey: 'importCenter.mapping.confidenceLow' }
  }
}

export function mappingReasonKey(reason?: string): string {
  switch (reason) {
    case 'saved_profile':
      return 'importCenter.mapping.reasons.saved_profile'
    case 'exact':
      return 'importCenter.mapping.reasons.exact'
    case 'alias':
      return 'importCenter.mapping.reasons.alias'
    case 'fuzzy_header':
      return 'importCenter.mapping.reasons.fuzzy_header'
    case 'content_type':
      return 'importCenter.mapping.reasons.content_type'
    default:
      return ''
  }
}

export function jobStatusBadgeColor(
  status: ImportJobStatus,
): 'success' | 'warning' | 'error' | 'info' | 'neutral' {
  switch (status) {
    case 'completed':
      return 'success'
    case 'partial':
      return 'warning'
    case 'failed':
      return 'error'
    case 'previewed':
    case 'committing':
      return 'info'
    default:
      return 'neutral'
  }
}

const KNOWN_IMPORT_ERROR_CODES = new Set([
  'REQUIRED',
  'TOO_LONG',
  'INVALID_NUMBER',
  'OUT_OF_RANGE',
  'INVALID_DATE',
  'INVALID_BOOL',
  'INVALID_ENUM',
  'INVALID_CHARACTERS',
  'FORMULA_LIKE',
  'EXCEL_ERROR',
  'DUPLICATE_IN_FILE',
  'ROW_FAILED',
  'REFERENCE_NOT_FOUND',
  'AMBIGUOUS_REFERENCE',
  'SELF_REFERENCE',
  'PARENT_ORDER',
  'CIRCULAR_REFERENCE',
  'ALREADY_EXISTS',
  'DUPLICATE_VALUE',
  'INVALID_FORMAT',
  'INVALID_OPTION',
  'REFERENCE_MISMATCH',
  'AMBIGUOUS_CITY',
  'LEVEL_HIERARCHY',
  'DEPTH_EXCEEDED',
  'ADMIN_REQUIRED',
  'INACTIVE_LOGIN_ACCOUNT',
  'LOGIN_EMAIL_TOO_LONG',
  'LOGIN_ACCOUNT_NOT_CONFIGURED',
  'LOCATION_MASTER_UNAVAILABLE',
  'DEPARTMENT_MASTER_UNAVAILABLE',
  'WEIGHT_SUM_INVALID',
  'COSO_COMPONENT_MISMATCH',
  'UNIVERSE_DEPTH_EXCEEDED',
  'FACTOR_WEIGHT_SUM_INVALID',
  'EMPLOYEE_MASTER_UNAVAILABLE',
  'INVALID_DATE_RANGE',
  'WRONG_TEMPLATE',
  'FILE_NOT_XLSX',
  'FILE_TOO_LARGE',
  'NO_DATA_ROWS',
  'MISSING_COLUMNS',
  'DUPLICATE_COLUMN',
  'HAS_ERRORS',
  'PREVIEW_EXPIRED',
  'SCANNER_UNAVAILABLE',
  'FILE_REJECTED',
  'PROFILE_NAME_TAKEN',
  'NOT_XLSX',
  'EMPTY',
  'TOO_LARGE',
])

export function mapImportErrorCode(code?: string): string {
  if (!code) return ''
  const upper = code.trim().toUpperCase()
  return KNOWN_IMPORT_ERROR_CODES.has(upper) ? `importCenter.errorCodes.${upper}` : ''
}

function escapeCsvCell(raw: string): string {
  let s = raw ?? ''
  if (s.length > 0 && /^[=+\-@\t\r]/.test(s)) {
    s = `'${s}`
  }
  if (/[",\n\r]/.test(s)) {
    return `"${s.replace(/"/g, '""')}"`
  }
  return s
}

export function buildProvisionedAccountsCsv(items: ProvisionedAccountItem[]): string {
  const header = ['Row', 'Employee Code', 'Full Name', 'Email', 'Username', 'Status', 'Temporary Password', 'Seat Downgraded', 'Assigned Roles']
  const lines = [header.map(escapeCsvCell).join(',')]
  for (const item of items) {
    lines.push([
      String(item.row ?? ''),
      item.employee_code || '',
      item.full_name || '',
      item.email || '',
      item.username || '',
      item.status || '',
      item.temporary_password || '',
      item.seat_downgraded ? 'Yes' : 'No',
      (item.assigned_roles ?? []).join(';'),
    ].map(escapeCsvCell).join(','))
  }
  return lines.join('\r\n')
}
