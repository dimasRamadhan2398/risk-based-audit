/**
 * PKAT rows carry regionIds (sent, always as an array) and regionNames (server snapshot, never sent);
 * the RKA rows expose both from the PKAT row (docs/region-master-plan.md section 4). The 422
 * PKAT_REGION_NOT_FOUND and 503 PKAT_REGION_MASTER_UNAVAILABLE are shown through errors.codes, in
 * the toast and next to the rows, with the row number when the server sends it.
 */
import { describe, it, expect, beforeEach, vi, type Mock } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import en from '~/locales/en/common.json'
import id from '~/locales/id/common.json'
import { useAnnualPlanStore } from '~/stores/annual-audit'
import type { AuditActivities } from '~/types/audit'
import { buildAnnualActivityPayload } from '~/utils/annualPlanPayload'
import { normalizeActivityPlanRow, normalizeAnnualActivityOption, rowFromDetail, rowFromOption } from '~/utils/activityPlanForm'

vi.mock('~/components/shared/ToastNotification.vue', () => ({
  useToastNotification: () => ({
    showSuccess: vi.fn(),
    showError: vi.fn(),
    showWarning: vi.fn(),
    showInfo: vi.fn()
  })
}))

type FetchOpts = { method?: string, query?: Record<string, unknown>, body?: { activities: Record<string, unknown>[] } }
type FetchMock = Mock<(url: string, opts?: FetchOpts) => Promise<unknown>>

const serverRow: AuditActivities = {
  id: 'row-1',
  name: 'Audit Cabang',
  category: 'Assurance',
  departmentId: 'dept-ops',
  auditUniverseId: 'au-1',
  auditorCount: 2,
  totalMandays: 12,
  supervisorName: 'Budi',
  regionIds: ['r-jkt', 'r-sby'],
  regionNames: ['Region Jakarta', 'Region Surabaya']
}

const serverPlan = {
  id: 'plan-1',
  code: 'PKAT-2026-001',
  title: 'PKAT 2026',
  status: 'Draft',
  year: '2026',
  selectedMonths: [0],
  isActive: true,
  activities: [serverRow]
}

const regionsResponse = {
  success: true,
  data: [
    { id: 'r-jkt', code: 'JKT', name: 'Region Jakarta', scope: 'DOMESTIC', is_active: true, sort_order: 1 },
    { id: 'r-mks', code: 'MKS', name: 'Region Makassar', scope: 'DOMESTIC', is_active: true, sort_order: 2 }
  ]
}

const paged = (items: unknown[]) => ({ success: true, data: { items, pagination: { total_pages: 1 } } })

const apiError = (statusCode: number, code: string, details?: Record<string, unknown>) => Object.assign(new Error(String(statusCode)), {
  statusCode,
  data: { success: false, error: { code, message: 'technical', details: details ? JSON.stringify(details) : undefined } }
})

describe('activity row payload: regions', () => {
  it('sends regionIds de-duplicated and never regionNames', () => {
    const payload = buildAnnualActivityPayload({ ...serverRow, regionIds: ['r1', 'r1', ' r2 ', ''] }, 0)
    expect(payload.regionIds).toEqual(['r1', 'r2'])
    expect(payload).not.toHaveProperty('regionNames')
  })

  it('always sends the key as an array: [] clears, a row without the list sends []', () => {
    expect(buildAnnualActivityPayload({ ...serverRow, regionIds: [] }, 0).regionIds).toEqual([])
    const { regionIds: _ids, regionNames: _names, ...legacy } = serverRow
    expect(buildAnnualActivityPayload(legacy, 0).regionIds).toEqual([])
  })
})

describe('annual plan store: regions', () => {
  let store: ReturnType<typeof useAnnualPlanStore>
  let fetchMock: FetchMock

  const respond = (put?: () => unknown) => async (url: string, opts?: FetchOpts) => {
    if (opts?.method === 'PUT' && put) return put()
    if (opts?.method === 'PUT' || opts?.method === 'POST') return { success: true, data: {} }
    if (url.includes('/regions')) return regionsResponse
    return paged([serverPlan])
  }

  beforeEach(() => {
    fetchMock = vi.fn(respond())
    ;(globalThis as unknown as { $fetch: unknown }).$fetch = fetchMock
    setActivePinia(createPinia())
    store = useAnnualPlanStore()
  })

  const putBodyRow = () => {
    const putCall = fetchMock.mock.calls.find(([, opts]) => opts?.method === 'PUT')
    return putCall?.[1]?.body?.activities[0]
  }

  it('reads regionIds and the regionNames snapshot from the server', async () => {
    await store.fetchPlans()
    const row = store.plans[0]!.activities[0]!
    expect(row.regionIds).toEqual(['r-jkt', 'r-sby'])
    expect(store.activityRegionNames(row)).toEqual(['Region Jakarta', 'Region Surabaya'])
    expect(store.planRegionNames(store.plans[0])).toEqual(['Region Jakarta', 'Region Surabaya'])
  })

  it('loads active regions only and shows a saved region missing from the list by its stored name', async () => {
    await store.fetchRegionOptions()
    const regionsCall = fetchMock.mock.calls.find(([url]) => url.includes('/regions'))
    expect(regionsCall?.[1]?.query).toMatchObject({ is_active: 'true' })

    await store.fetchPlans()
    const items = store.regionItemsFor(store.plans[0]!.activities[0])
    expect(items.map(i => i.value)).toEqual(['r-jkt', 'r-mks', 'r-sby'])
    expect(items.find(i => i.value === 'r-sby')).toMatchObject({ label: 'Region Surabaya', unavailable: true })
  })

  it('shows a load error instead of an empty list when GET /regions fails', async () => {
    fetchMock.mockImplementation(async (url: string) => {
      if (url.includes('/regions')) throw Object.assign(new Error('down'), { statusCode: 503 })
      return paged([serverPlan])
    })
    await store.fetchRegionOptions()
    expect(store.regions).toEqual([])
    expect(store.regionsError).toBeTruthy()
    expect(store.regionsLoaded).toBe(false)
  })

  it('a PUT sends the picked ids and no names; an untouched row resends its stored ids', async () => {
    await store.fetchRegionOptions()
    await store.fetchPlans()
    store.handleEdit(store.plans[0])
    await store.handleSubmit()
    expect(putBodyRow()?.regionIds).toEqual(['r-jkt', 'r-sby'])

    fetchMock.mockClear()
    store.handleEdit(store.plans[0])
    const row = store.form.activities[0]!
    store.setActivityRegions(row, ['r-mks', 'r-jkt', 'r-mks'])
    expect(row.regionIds).toEqual(['r-mks', 'r-jkt'])
    expect(row.regionNames).toEqual(['Region Makassar', 'Region Jakarta'])

    await store.handleSubmit()
    expect(putBodyRow()?.regionIds).toEqual(['r-mks', 'r-jkt'])
    expect(putBodyRow()).not.toHaveProperty('regionNames')
  })

  it('shows 422 PKAT_REGION_NOT_FOUND from errors.codes next to the rows, with the row number', async () => {
    fetchMock.mockImplementation(respond(() => {
      throw apiError(422, 'PKAT_REGION_NOT_FOUND', { field: 'regionIds', row: 1, regionId: 'r-x' })
    }))
    await store.fetchPlans()
    store.handleEdit(store.plans[0])
    await store.handleSubmit()
    const expected = `Row 1: ${en.errors.codes.PKAT_REGION_NOT_FOUND}`
    expect(store.validationErrors.activityDetail).toBe(expected)
    expect(store.errorMsg).toBe(expected)
    expect(id.errors.codes.PKAT_REGION_NOT_FOUND).toBeTruthy()
  })

  it('shows 503 PKAT_REGION_MASTER_UNAVAILABLE from errors.codes', async () => {
    fetchMock.mockImplementation(respond(() => {
      throw apiError(503, 'PKAT_REGION_MASTER_UNAVAILABLE')
    }))
    await store.fetchPlans()
    store.handleEdit(store.plans[0])
    await store.handleSubmit()
    expect(store.validationErrors.activityDetail).toBe(en.errors.codes.PKAT_REGION_MASTER_UNAVAILABLE)
    expect(id.errors.codes.PKAT_REGION_MASTER_UNAVAILABLE).toBeTruthy()
  })
})

describe('RKA rows expose the PKAT row regions', () => {
  it('normalises regionIds and regionNames on rows and options, and keeps them in form rows', () => {
    const raw = { id: 'a1', annualActivityId: 'aa-1', regionIds: ['r1', 'r1', 'r2'], regionNames: ['Jakarta', 'Bandung'] }
    const row = normalizeActivityPlanRow(raw, 0)
    expect(row.regionIds).toEqual(['r1', 'r2'])
    expect(row.regionNames).toEqual(['Jakarta', 'Bandung'])
    expect(rowFromDetail(row).pkat).toMatchObject({ regionIds: ['r1', 'r2'], regionNames: ['Jakarta', 'Bandung'] })

    const option = normalizeAnnualActivityOption({ annualActivityId: 'aa-2', regionIds: ['r3'], regionNames: ['Medan'] })
    expect(rowFromOption(option).pkat).toMatchObject({ regionIds: ['r3'], regionNames: ['Medan'] })
  })

  it('treats a row without regions (snapshot row, older server) as having none', () => {
    const row = normalizeActivityPlanRow({ id: 'a1', regionIds: null }, 0)
    expect(row.regionIds).toEqual([])
    expect(row.regionNames).toEqual([])
  })
})
