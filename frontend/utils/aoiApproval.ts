/**
 * AOI (WorkingPaperCause) approval, evidence files and PIC / Final Approver selection.
 * The backend enforces every rule here; these only decide what the UI offers.
 */
import type { AoiApprovalStatus, AoiEvidence, AoiEvidenceKind } from '~/types/audit'
import type { Employee, JobPositionType, JobRole } from '~/types/master'
import { getAuditServiceBaseUrl } from '~/composables/useApiUrl'
import { fetchProtectedFile, saveBlobAsFile } from '~/utils/authedFile'

export const PIC_POSITION_TYPES: JobPositionType[] = ['SUPERVISOR', 'MANAGER']
export const APPROVER_POSITION_TYPES: JobPositionType[] = ['MANAGER', 'SENIOR_MANAGER', 'GENERAL_MANAGER', 'DIRECTOR']

type WithApproval = { approvalStatus?: string | null } | null | undefined

/** Rows saved before the approval feature have no status: they are drafts. */
export const aoiStatus = (cause: WithApproval): AoiApprovalStatus => {
  const s = String(cause?.approvalStatus || '').trim().toUpperCase()
  return s === 'PENDING_APPROVAL' || s === 'APPROVED' || s === 'REJECTED' ? s : 'DRAFT'
}

export const isAoiApproved = (cause: WithApproval) => aoiStatus(cause) === 'APPROVED'
/** While pending, edit, delete and evidence changes are refused (409). */
export const isAoiLocked = (cause: WithApproval) => aoiStatus(cause) === 'PENDING_APPROVAL'
export const canSubmitAoi = (cause: WithApproval) => ['DRAFT', 'REJECTED'].includes(aoiStatus(cause))

export const aoiStatusColor = (cause: WithApproval) => ({
  DRAFT: 'neutral',
  PENDING_APPROVAL: 'warning',
  APPROVED: 'success',
  REJECTED: 'error'
} as const)[aoiStatus(cause)]

export const aoiStatusLabelKey = (cause: WithApproval) => `aoiApproval.status.${aoiStatus(cause)}`

export const evidencesOfKind = (cause: { evidences?: AoiEvidence[] | null } | null | undefined, kind: AoiEvidenceKind): AoiEvidence[] =>
  (cause?.evidences || []).filter(e => e.kind === kind)

// ---------------------------------------------------------------------------
// PIC / Final Approver
// ---------------------------------------------------------------------------

export interface EmployeeOption {
  label: string
  /** employee_code */
  value: string
}

export const employeeLabel = (e: Pick<Employee, 'full_name' | 'employee_code'>) =>
  e.employee_code ? `${e.full_name} (${e.employee_code})` : e.full_name

/**
 * Employees whose job role has one of the position types. The employee list does not preload
 * `job_role`, so the type is looked up by `job_role_id` in the job role list.
 */
export const employeeOptionsByPosition = (
  employees: Employee[],
  jobRoles: Pick<JobRole, 'id' | 'job_position_type'>[],
  positions: JobPositionType[]
): EmployeeOption[] => {
  const typeByRole = new Map(jobRoles.map(r => [r.id, r.job_position_type]))
  return employees
    .filter((e) => {
      const type = typeByRole.get(e.job_role_id)
        || (e as Employee & { job_role?: { job_position_type?: JobPositionType } }).job_role?.job_position_type
      return !!e.employee_code && !!type && positions.includes(type)
    })
    .map(e => ({ label: employeeLabel(e), value: e.employee_code }))
}

/**
 * The employee code a saved display string refers to, or '' when it matches nobody or more than
 * one person (the user then has to pick again).
 */
export const matchEmployeeCode = (text: string | null | undefined, options: EmployeeOption[]): string => {
  const needle = String(text || '').trim().toLowerCase()
  if (!needle) return ''
  const hits = options.filter((o) => {
    const label = o.label.toLowerCase()
    const code = o.value.toLowerCase()
    return label === needle || code === needle || label === `${needle} (${code})`
  })
  return hits.length === 1 ? hits[0]!.value : ''
}

// ---------------------------------------------------------------------------
// Requests (the api-auth plugin attaches the token)
// ---------------------------------------------------------------------------

export const aoiUrl = (path = '') => `${getAuditServiceBaseUrl()}/working-papers/causes${path}`

export const uploadAoiEvidence = async (causeId: string, file: File, kind: AoiEvidenceKind): Promise<void> => {
  const form = new FormData()
  form.append('file', file)
  form.append('kind', kind)
  // No Content-Type: the browser sets the multipart boundary.
  await $fetch(aoiUrl(`/${causeId}/evidence`), { method: 'POST', body: form })
}

export const deleteAoiEvidence = async (causeId: string, evidenceId: string): Promise<void> => {
  await $fetch(aoiUrl(`/${causeId}/evidence/${evidenceId}`), { method: 'DELETE' })
}

export const downloadAoiEvidence = async (causeId: string, evidence: AoiEvidence): Promise<void> => {
  const blob = await fetchProtectedFile(aoiUrl(`/${causeId}/evidence/${evidence.id}`))
  saveBlobAsFile(blob, evidence.fileName)
}
