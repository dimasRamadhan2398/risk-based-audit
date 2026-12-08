/**
 * First-run setup checklist (admin dashboard): step definitions and the pure
 * count / done / dependency rules. Fetching lives in useSetupChecklist.
 */

export type SetupStepId
  = | 'company'
    | 'jobRoles'
    | 'departments'
    | 'employees'
    | 'logins'
    | 'vmg'
    | 'charter'
    | 'riskProfile'

export type SetupService = 'auth' | 'master' | 'audit' | 'risk'

interface SetupPagination {
  total?: number
  total_count?: number
}

/** The parts of the list responses the checks read. */
export interface SetupResponse {
  data?: { length?: number, pagination?: SetupPagination } | null
  pagination?: SetupPagination
}

export interface SetupStepDef {
  id: SetupStepId
  service: SetupService
  path: string
  params?: Record<string, number>
  /** Where the record count sits in the response body. */
  countFrom: (body: SetupResponse | null | undefined) => unknown
  min: number
  /** Prerequisites, in the order they are named to the user. */
  requires: SetupStepId[]
  to: string
}

/** Result of one check: the count, or null when it could not be determined. */
export interface SetupCheck {
  count: number | null
}

export type SetupStepStatus = 'checking' | 'done' | 'todo' | 'error'

export interface SetupStepState {
  id: SetupStepId
  to: string
  status: SetupStepStatus
  /** First prerequisite known to be unmet (only on 'todo' steps). */
  waitingFor: SetupStepId | null
}

const ONE = { page: 1, page_size: 1 }

export const SETUP_STEPS: SetupStepDef[] = [
  { id: 'company', service: 'master', path: '/companies', countFrom: b => b?.data?.length, min: 1, requires: [], to: '/master/company' },
  { id: 'jobRoles', service: 'master', path: '/job-roles', countFrom: b => b?.data?.length, min: 1, requires: [], to: '/master/job-role' },
  { id: 'departments', service: 'master', path: '/departments', params: ONE, countFrom: b => b?.data?.pagination?.total, min: 1, requires: ['company'], to: '/master/department' },
  { id: 'employees', service: 'master', path: '/employees', params: ONE, countFrom: b => b?.data?.pagination?.total, min: 1, requires: ['company', 'departments', 'jobRoles'], to: '/master/employee' },
  // At least 2: the admin's own account always exists
  { id: 'logins', service: 'auth', path: '/users', params: ONE, countFrom: b => b?.data?.pagination?.total_count, min: 2, requires: ['employees'], to: '/master/employee' },
  { id: 'vmg', service: 'master', path: '/vision-mission-goals', params: ONE, countFrom: b => b?.data?.pagination?.total, min: 1, requires: ['company'], to: '/strategic-audit-plan' },
  { id: 'charter', service: 'audit', path: '/audit-charters', params: ONE, countFrom: b => b?.data?.pagination?.total_count, min: 1, requires: [], to: '/audit-charter' },
  // risk-service puts pagination at the top level, not under data
  { id: 'riskProfile', service: 'risk', path: '/risks', params: ONE, countFrom: b => b?.pagination?.total, min: 1, requires: [], to: '/risk-profile' }
]

/** An unexpected response shape is "unknown" (null), never zero. */
export const readSetupCount = (step: SetupStepDef, body: unknown): number | null => {
  const count = step.countFrom(body as SetupResponse | null | undefined)
  return typeof count === 'number' && Number.isFinite(count) && count >= 0 ? count : null
}

const statusOf = (step: SetupStepDef, check: SetupCheck | undefined): SetupStepStatus => {
  if (!check) return 'checking'
  if (check.count === null) return 'error'
  return check.count >= step.min ? 'done' : 'todo'
}

export const resolveSetupSteps = (checks: Partial<Record<SetupStepId, SetupCheck>>): SetupStepState[] => {
  const statuses = new Map(SETUP_STEPS.map(step => [step.id, statusOf(step, checks[step.id])]))
  return SETUP_STEPS.map((step) => {
    const status = statuses.get(step.id)!
    return {
      id: step.id,
      to: step.to,
      status,
      // A prerequisite that could not be checked is unknown, so it is not reported as unmet
      waitingFor: status === 'todo' ? step.requires.find(id => statuses.get(id) === 'todo') ?? null : null
    }
  })
}

export const setupHiddenStorageKey = (userId: string) => `auditsphere:setup-checklist-hidden:${userId || 'unknown'}`

export const readSetupHidden = (userId: string): boolean => {
  if (typeof window === 'undefined') return false
  try {
    return window.localStorage.getItem(setupHiddenStorageKey(userId)) === '1'
  } catch {
    return false
  }
}

export const writeSetupHidden = (userId: string, hidden: boolean): void => {
  if (typeof window === 'undefined') return
  try {
    if (hidden) window.localStorage.setItem(setupHiddenStorageKey(userId), '1')
    else window.localStorage.removeItem(setupHiddenStorageKey(userId))
  } catch {
    // Storage blocked or full: the choice just lasts for this visit
  }
}
