/**
 * First-run setup checklist: which endpoint each step counts, where the count sits in the
 * response, thresholds, dependencies, failed checks, the remembered "hide" choice, and the
 * Vision/Mission/Goals "add a company first" guard.
 */
import { describe, it, expect, beforeEach, vi, type Mock } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useSetupChecklist } from '~/composables/useSetupChecklist'
import { useVisionMissionGoalsStore } from '~/stores/vision-mission-goals'
import {
  SETUP_STEPS,
  readSetupCount,
  readSetupHidden,
  resolveSetupSteps,
  writeSetupHidden,
  type SetupStepId
} from '~/utils/setupChecklist'
import en from '~/locales/en/common.json'
import id from '~/locales/id/common.json'

type FetchOpts = { method?: string, params?: Record<string, number> }
type FetchFn = (url: string, opts?: FetchOpts) => Promise<unknown>
const g = globalThis as unknown as { $fetch: Mock<FetchFn>, getMasterServiceBaseUrl: () => string }

const ids = SETUP_STEPS.map(s => s.id)
const step = (stepId: SetupStepId) => SETUP_STEPS.find(s => s.id === stepId)!
const checks = (counts: Partial<Record<SetupStepId, number | null>>) =>
  Object.fromEntries(Object.entries(counts).map(([k, count]) => [k, { count }]))
const allCounts = (n: number) => Object.fromEntries(ids.map(i => [i, n])) as Record<SetupStepId, number>
const resolved = (counts: Partial<Record<SetupStepId, number | null>>, stepId: SetupStepId) =>
  resolveSetupSteps(checks(counts)).find(s => s.id === stepId)!

/** Response bodies in the shape each service returns, with `n` records. */
const backend = (n: number) => async (url: string): Promise<unknown> => {
  const path = url.replace('/api/v1', '')
  if (path === '/companies' || path === '/job-roles') return { data: Array.from({ length: n }, () => ({})) }
  if (path === '/users' || path === '/audit-charters') return { data: { pagination: { total_count: n } } }
  if (path === '/risks') return { data: [], pagination: { total: n } }
  return { data: { pagination: { total: n } } }
}

describe('setup checklist rules', () => {
  it('lists the 8 steps in order, with copy in both locales', () => {
    expect(ids).toEqual(['company', 'jobRoles', 'departments', 'employees', 'logins', 'vmg', 'charter', 'riskProfile'])
    for (const locale of [en, id]) {
      for (const stepId of ids) expect(locale.setupChecklist.steps[stepId].title).toBeTruthy()
    }
  })

  it('reads each count from its own place in the response', () => {
    expect(readSetupCount(step('company'), { data: [{}, {}] })).toBe(2)
    expect(readSetupCount(step('departments'), { data: { pagination: { total: 4 } } })).toBe(4)
    expect(readSetupCount(step('logins'), { data: { pagination: { total_count: 3 } } })).toBe(3)
    expect(readSetupCount(step('riskProfile'), { pagination: { total: 7 } })).toBe(7)
  })

  it('treats an unexpected shape as unknown, not zero', () => {
    expect(readSetupCount(step('company'), { data: null })).toBeNull()
    expect(readSetupCount(step('riskProfile'), { data: { pagination: { total: 7 } } })).toBeNull()
    expect(readSetupCount(step('charter'), { data: { pagination: { total: 7 } } })).toBeNull()
    expect(readSetupCount(step('employees'), '<html></html>')).toBeNull()
  })

  it('needs one record per step, and two logins', () => {
    expect(resolved({ company: 1 }, 'company').status).toBe('done')
    expect(resolved({ company: 0 }, 'company').status).toBe('todo')
    expect(resolved({ logins: 1 }, 'logins').status).toBe('todo')
    expect(resolved({ logins: 2 }, 'logins').status).toBe('done')
  })

  it('names the first unmet prerequisite', () => {
    const empty = allCounts(0)
    expect(resolved(empty, 'departments').waitingFor).toBe('company')
    expect(resolved(empty, 'employees').waitingFor).toBe('company')
    expect(resolved({ ...empty, company: 1 }, 'employees').waitingFor).toBe('departments')
    expect(resolved({ ...empty, company: 1, departments: 1 }, 'employees').waitingFor).toBe('jobRoles')
    expect(resolved(empty, 'logins').waitingFor).toBe('employees')
    expect(resolved(empty, 'vmg').waitingFor).toBe('company')
    for (const free of ['company', 'jobRoles', 'charter', 'riskProfile'] as const) {
      expect(resolved(empty, free).waitingFor).toBeNull()
    }
  })

  it('never waits on a done step or on a prerequisite that could not be checked', () => {
    expect(resolved({ company: 0, departments: 3 }, 'departments').waitingFor).toBeNull()
    expect(resolved({ company: null, departments: 0 }, 'departments').waitingFor).toBeNull()
    expect(resolved({ company: null }, 'company').status).toBe('error')
  })

  it('remembers hide per user', () => {
    // Node's own localStorage global can shadow happy-dom's and be undefined, so stub it
    const items = new Map<string, string>()
    vi.stubGlobal('localStorage', {
      getItem: (key: string) => items.get(key) ?? null,
      setItem: (key: string, value: string) => items.set(key, value),
      removeItem: (key: string) => items.delete(key)
    })
    writeSetupHidden('u1', true)
    expect(readSetupHidden('u1')).toBe(true)
    expect(readSetupHidden('u2')).toBe(false)
    writeSetupHidden('u1', false)
    expect(readSetupHidden('u1')).toBe(false)
    vi.unstubAllGlobals()
  })
})

describe('useSetupChecklist', () => {
  beforeEach(() => {
    g.$fetch = vi.fn(backend(0))
  })

  it('sends only the specified GET requests, with no extra filters', async () => {
    await useSetupChecklist().load()
    const page = { page: 1, page_size: 1 }
    expect(g.$fetch.mock.calls.map(([url, o]) => [url, o?.method, o?.params])).toEqual([
      ['/api/v1/companies', 'GET', undefined],
      ['/api/v1/job-roles', 'GET', undefined],
      ['/api/v1/departments', 'GET', page],
      ['/api/v1/employees', 'GET', page],
      ['/api/v1/users', 'GET', page],
      ['/api/v1/vision-mission-goals', 'GET', page],
      ['/api/v1/audit-charters', 'GET', page],
      ['/api/v1/risks', 'GET', page]
    ])
  })

  it('stays invisible while loading and for a fully set-up tenant', async () => {
    g.$fetch = vi.fn(backend(2))
    const list = useSetupChecklist()
    expect(list.visible.value).toBe(false)
    const loading = list.load()
    expect(list.visible.value).toBe(false)
    await loading
    expect(list.doneCount.value).toBe(8)
    expect(list.visible.value).toBe(false)
  })

  it('shows progress for a new tenant', async () => {
    const list = useSetupChecklist()
    await list.load()
    expect(list.visible.value).toBe(true)
    expect(list.doneCount.value).toBe(0)
  })

  it('marks a failed check as error and recovers on retry', async () => {
    g.$fetch = vi.fn(async (url: string) => {
      if (url.endsWith('/risks')) throw new Error('503')
      return backend(2)(url)
    })
    const list = useSetupChecklist()
    await list.load()
    expect(list.steps.value.find(s => s.id === 'riskProfile')!.status).toBe('error')
    expect(list.visible.value).toBe(true)
    expect(list.doneCount.value).toBe(7)

    g.$fetch = vi.fn(backend(2))
    await list.retry('riskProfile')
    expect(g.$fetch).toHaveBeenCalledTimes(1)
    expect(list.visible.value).toBe(false)
  })
})

describe('vision, mission and goals without a company', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    g.getMasterServiceBaseUrl = () => '/api/v1'
  })

  const fill = (store: ReturnType<typeof useVisionMissionGoalsStore>) => {
    store.form.visis = ['v']
    store.form.misis = ['m']
    store.form.goals = [{ goal_code: 'G-001', goal_name: 'g' }]
  }

  it('flags an empty company list and does not post', async () => {
    g.$fetch = vi.fn(async () => ({ data: [] }))
    const store = useVisionMissionGoalsStore()
    expect(store.hasNoCompany).toBe(false)
    const loading = store.fetchCompaniesAndVmg()
    expect(store.hasNoCompany).toBe(false)
    await loading
    expect(store.hasNoCompany).toBe(true)
    fill(store)
    expect(await store.saveVmg()).toBe(false)
    expect(g.$fetch).toHaveBeenCalledTimes(1)
  })

  it('does not flag a failed company request', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    g.$fetch = vi.fn(async () => {
      throw new Error('500')
    })
    const store = useVisionMissionGoalsStore()
    await store.fetchCompaniesAndVmg()
    expect(store.hasNoCompany).toBe(false)
  })

  it('does not flag when a company exists', async () => {
    g.$fetch = vi.fn(async (url: string) => (url.endsWith('/companies') ? { data: [{ id: 'c1' }] } : { data: [] }))
    const store = useVisionMissionGoalsStore()
    await store.fetchCompaniesAndVmg()
    expect(store.hasNoCompany).toBe(false)
    expect(store.selectedCompanyId).toBe('c1')
  })
})
