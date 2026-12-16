export type ImportServiceKey = 'master' | 'risk'

export type ImportColumnType = 'string' | 'int' | 'decimal' | 'bool' | 'date' | 'enum'

export interface ImportColumnInfo {
  key: string
  header: string
  type: ImportColumnType
  required: boolean
  max_len?: number
  enum?: string[]
  help?: string
  example?: string
}

export interface ImportModuleLimits {
  max_file_bytes: number
  max_rows: number
}

export interface ImportModuleInfo {
  module: string
  title: string
  group: string
  version: number
  key_columns: string[]
  columns: ImportColumnInfo[]
  limits: ImportModuleLimits
  service: ImportServiceKey
}

export interface ColumnMapping {
  column_key: string
  source_header?: string
  source_index?: number | null
}

export interface MappingSpec {
  sheet?: string
  header_row?: number
  columns: ColumnMapping[]
  value_maps?: Record<string, Record<string, string>>
}

export interface MappingProfile {
  id: string
  module: string
  name: string
  description?: string
  header_signature: string
  mapping: MappingSpec
  created_by: string
  updated_by?: string
  created_at: string
  updated_at: string
}

export interface ProfileRequest {
  name: string
  description?: string
  mapping: MappingSpec
  source_headers?: string[]
}

export interface SourceColumn {
  index: number
  letter: string
  name: string
  inferred_type: string
  sample_values?: string[]
  non_empty_count: number
}

export interface CandidateScore {
  source_index: number
  source_header: string
  confidence: number
  reason: string
}

export type ConfidenceTier = 'high' | 'medium' | 'low'

export interface ColumnSuggestion {
  column_key: string
  column_header: string
  column_type: ImportColumnType | string
  required: boolean
  enum?: string[]
  source_index?: number | null
  source_header?: string
  confidence: number
  tier: ConfidenceTier
  needs_review: boolean
  reason?: string
  alternatives?: CandidateScore[]
}

export interface ValueSuggestion {
  column_key: string
  raw_value: string
  suggested_value: string
  confidence: number
  count: number
}

export interface MatchedProfile {
  id: string
  name: string
  match_ratio: number
  exact_signature: boolean
}

export interface InspectResult {
  sheets: string[]
  selected_sheet: string
  header_row: number
  is_template: boolean
  headers: SourceColumn[]
  matched_profile?: MatchedProfile | null
  suggestions: ColumnSuggestion[]
  value_suggestions?: ValueSuggestion[]
  suggested_value_maps?: Record<string, Record<string, string>>
  missing_required?: string[]
  sample_rows?: string[][]
}

export interface ImportCellError {
  row: number
  column?: string
  header?: string
  code: string
  message: string
  value?: string
}

export type ImportRowAction = 'create' | 'update' | 'unchanged' | 'invalid' | 'failed' | 'skipped'

export interface ImportRowResult {
  row: number
  key: string
  action: ImportRowAction
}

export interface ImportReport {
  dry_run: boolean
  total: number
  create: number
  update: number
  unchanged: number
  invalid: number
  failed: number
  skipped: number
  stopped: boolean
  errors: ImportCellError[]
  errors_truncated: boolean
  rows: ImportRowResult[]
  ignored_columns?: string[]
}

export type ImportJobStatus = 'previewed' | 'committing' | 'completed' | 'partial' | 'failed'

export interface ImportJob {
  id: string
  module: string
  file_name: string
  file_sha256: string
  file_size: number
  status: ImportJobStatus
  created_by: string
  committed_by?: string
  skip_invalid: boolean
  total: number
  created: number
  updated: number
  unchanged: number
  invalid: number
  failed: number
  skipped: number
  report?: ImportReport | null
  mapping?: MappingSpec | null
  created_at: string
  updated_at: string
  finished_at?: string | null
  service?: ImportServiceKey
}

export interface PreviewResponse {
  job_id: string
  module: string
  file_name: string
  status: ImportJobStatus
  expires_at: string
  report: ImportReport
  mapping?: MappingSpec
}

export interface ProvisionedAccountItem {
  row: number
  employee_code: string
  full_name: string
  email: string
  status: 'created' | 'linked' | 'exists' | string
  username: string
  temporary_password?: string
  seat_downgraded?: boolean
  requested_roles?: string[]
  assigned_roles?: string[]
}

export interface CommitResponse {
  job_id: string
  module: string
  status: ImportJobStatus
  report: ImportReport
  extras?: {
    provisioned_accounts?: ProvisionedAccountItem[]
    [key: string]: unknown
  }
}
