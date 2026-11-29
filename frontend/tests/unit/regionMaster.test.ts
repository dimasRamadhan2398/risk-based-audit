// @ts-nocheck
/**
 * Region master (docs/region-master-plan.md, Track C): the pure helpers in
 * utils/region.ts and utils/locationForm.ts, useRegionApi, the region store,
 * the region picker / coordinates in the location store, and the page, menu
 * and i18n wiring.
 */
import { describe, it, expect, beforeEach, vi } from 'vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { setActivePinia, createPinia } from 'pinia'

import {
  buildCreateRegionPayload,
  buildUpdateRegionPayload,
  emptyRegionForm,
  normalizeRegionCode,
  parseSortOrder,
  regionScopeLabelKey,
  regionToForm,
  validateRegionForm
} from '~/utils/region'
import {
  buildRegionOptions,
  coordinateToText,
  parseCoordinate,
  regionNameForLocation
} from '~/utils/locationForm'
import { useRegionApi } from '~/composables/useRegionApi'
import { useRegionStore } from '~/stores/region'
import { useLocationStore } from '~/stores/location'
import { useGlobalModalStore } from '~/stores/global-modal'
import { isViewerBlockedPath } from '~/utils/viewerPolicy'

vi.mock('#app', () => ({
  useRuntimeConfig: () => ({
    public: { masterServiceBaseUrl: 'http://localhost:8080/api/v1' }
  })
}))

// Nuxt auto-imports it in the app; the stores call it without an import.
global.useGlobalModalStore = useGlobalModalStore

const root = (p: string) => resolve(__dirname, '../..', p)
const read = (p: string) => readFileSync(root(p), 'utf-8')

const okResponse = (data: any) => ({ success: true, message: 'ok', data })

const region = (over: Record<string, unknown> = {}) => ({
  id: 'reg-1',
  code: 'JATIM',
  name: 'Region Surabaya',
  scope: 'DOMESTIC',
  description: null,
  head_employee_id: 'emp-1',
  head_employee_name: 'Budi',
  sort_order: 10,
  is_active: true,
  branch_count: 2,
  ...over
})

const callsWith = (fetchMock: any, method: string) =>
  fetchMock.mock.calls.filter(([, opts]: any) => (opts?.method || 'GET') === method)

// ---------------------------------------------------------------------------

describe('utils/region', () => {
  it('normalizes codes to trimmed upper case', () => {
    expect(normalizeRegionCode('  jatim ')).toBe('JATIM')
  })

  it('parses sort order as a whole number, empty = 0', () => {
    expect(parseSortOrder('')).toBe(0)
    expect(parseSortOrder(' 15 ')).toBe(15)
    expect(parseSortOrder(-3 as any)).toBe(-3)
    expect(parseSortOrder('1.5')).toBeNull()
    expect(parseSortOrder('abc')).toBeNull()
  })

  it('validates required fields, lengths, scope and sort order', () => {
    const form = emptyRegionForm()
    expect(validateRegionForm(form)).toBe('masterData.region.validation.codeRequired')
    form.code = 'X'.repeat(31)
    expect(validateRegionForm(form)).toBe('masterData.region.validation.codeTooLong')
    form.code = 'jatim'
    expect(validateRegionForm(form)).toBe('masterData.region.validation.nameRequired')
    form.name = 'N'.repeat(101)
    expect(validateRegionForm(form)).toBe('masterData.region.validation.nameTooLong')
    form.name = 'Region Surabaya'
    form.scope = 'GLOBAL' as any
    expect(validateRegionForm(form)).toBe('masterData.region.validation.scopeRequired')
    form.scope = 'INTERNATIONAL'
    form.sort_order = '2.5'
    expect(validateRegionForm(form)).toBe('masterData.region.validation.sortOrderInvalid')
    form.sort_order = '2'
    expect(validateRegionForm(form)).toBeNull()
  })

  it('builds the POST body with normalized values and nulls for empty optionals', () => {
    const form = { ...emptyRegionForm(), code: ' jatim ', name: ' Region Surabaya ', sort_order: '' }
    expect(buildCreateRegionPayload(form)).toEqual({
      code: 'JATIM',
      name: 'Region Surabaya',
      scope: 'DOMESTIC',
      description: null,
      head_employee_id: null,
      sort_order: 0,
      is_active: true
    })
  })

  it('PUT body contains only changed fields', () => {
    const original = region()
    const form = regionToForm(original)
    expect(buildUpdateRegionPayload(form, original)).toEqual({})

    form.name = 'Region Jawa Timur'
    form.sort_order = '20'
    expect(buildUpdateRegionPayload(form, original)).toEqual({ name: 'Region Jawa Timur', sort_order: 20 })
  })

  it('PUT body clears the head with null and treats code case as unchanged', () => {
    const original = region()
    const form = regionToForm(original)
    form.code = 'jatim'
    form.head_employee_id = ''
    expect(buildUpdateRegionPayload(form, original)).toEqual({ head_employee_id: null })
  })

  it('PUT body sends scope, description and is_active changes', () => {
    const original = region({ description: 'Old' })
    const form = regionToForm(original)
    form.scope = 'INTERNATIONAL'
    form.description = '  '
    form.is_active = false
    expect(buildUpdateRegionPayload(form, original)).toEqual({
      scope: 'INTERNATIONAL',
      description: null,
      is_active: false
    })
  })

  it('maps scopes to label keys', () => {
    expect(regionScopeLabelKey('DOMESTIC')).toBe('masterData.region.scope.DOMESTIC')
    expect(regionScopeLabelKey('INTERNATIONAL')).toBe('masterData.region.scope.INTERNATIONAL')
    expect(regionScopeLabelKey('x')).toBe('masterData.region.scope.unknown')
  })
})

describe('utils/locationForm', () => {
  it('parses coordinates: empty = null, invalid or out of range = undefined', () => {
    expect(parseCoordinate('', 'latitude')).toBeNull()
    expect(parseCoordinate(null, 'latitude')).toBeNull()
    expect(parseCoordinate('-7.2575', 'latitude')).toBe(-7.2575)
    expect(parseCoordinate('112,7521', 'longitude')).toBe(112.7521)
    expect(parseCoordinate(106.8 as any, 'longitude')).toBe(106.8)
    expect(parseCoordinate('91', 'latitude')).toBeUndefined()
    expect(parseCoordinate('-181', 'longitude')).toBeUndefined()
    expect(parseCoordinate('abc', 'latitude')).toBeUndefined()
  })

  it('formats stored coordinates for the form', () => {
    expect(coordinateToText(null)).toBe('')
    expect(coordinateToText(undefined)).toBe('')
    expect(coordinateToText(-7.25)).toBe('-7.25')
    expect(coordinateToText(0)).toBe('0')
  })

  it('offers active regions plus the current inactive one', () => {
    const regions = [region(), region({ id: 'reg-2', code: 'OLD', name: 'Old Region', is_active: false })]
    expect(buildRegionOptions(regions).map(o => o.value)).toEqual(['reg-1'])
    expect(buildRegionOptions(regions, 'reg-2', ' (inactive)')).toEqual([
      { label: 'Region Surabaya (JATIM)', value: 'reg-1' },
      { label: 'Old Region (OLD) (inactive)', value: 'reg-2' }
    ])
  })

  it('takes the region name from the row, else from the region list', () => {
    const regions = [region()]
    expect(regionNameForLocation({ id: 'l', name: 'x', is_active: true, region_name: 'Server Name', region_id: 'reg-1' }, regions)).toBe('Server Name')
    expect(regionNameForLocation({ id: 'l', name: 'x', is_active: true, region_id: 'reg-1' }, regions)).toBe('Region Surabaya')
    expect(regionNameForLocation({ id: 'l', name: 'x', is_active: true, region_id: 'gone' }, regions)).toBe('')
    expect(regionNameForLocation({ id: 'l', name: 'x', is_active: true }, regions)).toBe('')
  })
})

// ---------------------------------------------------------------------------

describe('useRegionApi', () => {
  let fetchMock: any

  beforeEach(() => {
    fetchMock = vi.fn(async () => okResponse([region()]))
    global.$fetch = fetchMock
  })

  it('lists regions with only the filters that are set and no hand-rolled auth header', async () => {
    const list = await useRegionApi().getRegions({ scope: 'DOMESTIC', q: '  sur ' })
    expect(list.map(r => r.id)).toEqual(['reg-1'])
    const [url, opts] = fetchMock.mock.calls[0]
    expect(url).toMatch(/\/regions$/)
    expect(opts.method).toBe('GET')
    expect(opts.query).toEqual({ scope: 'DOMESTIC', is_active: undefined, q: 'sur' })
    expect(opts.headers?.Authorization).toBeUndefined()
  })

  it('sends is_active=false as a filter', async () => {
    await useRegionApi().getRegions({ is_active: false })
    expect(fetchMock.mock.calls[0][1].query.is_active).toBe('false')
  })

  it('returns the region detail with a branches array', async () => {
    fetchMock.mockResolvedValueOnce(okResponse(region()))
    const detail = await useRegionApi().getRegion('reg-1')
    expect(fetchMock.mock.calls[0][0]).toMatch(/\/regions\/reg-1$/)
    expect(detail.branches).toEqual([])
  })

  it('uses POST, PUT and DELETE on /regions', async () => {
    const api = useRegionApi()
    await api.createRegion({ code: 'A', name: 'A', scope: 'DOMESTIC' })
    await api.updateRegion('reg-1', { name: 'B' })
    await api.deleteRegion('reg-1')
    expect(fetchMock.mock.calls.map(([u, o]: any) => [o.method, u.replace(/^.*\/api\/v1/, '')])).toEqual([
      ['POST', '/regions'],
      ['PUT', '/regions/reg-1'],
      ['DELETE', '/regions/reg-1']
    ])
    expect(fetchMock.mock.calls[1][1].body).toEqual({ name: 'B' })
  })
})

// ---------------------------------------------------------------------------

describe('Region store', () => {
  let fetchMock: any
  let store: ReturnType<typeof useRegionStore>
  let modal: ReturnType<typeof useGlobalModalStore>

  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    fetchMock = vi.fn(async (url: string, opts: any) => {
      if (/\/regions\/reg-1$/.test(url) && (opts?.method || 'GET') === 'GET') {
        return okResponse({ ...region(), branches: [{ id: 'loc-1', name: 'KC Surabaya Darmo', city: 'Kota Surabaya', is_active: true }] })
      }
      return okResponse([region()])
    })
    global.$fetch = fetchMock
    store = useRegionStore()
    modal = useGlobalModalStore()
  })

  it('loads regions and passes the scope filter and search to the API', async () => {
    await store.setScopeFilter('INTERNATIONAL')
    await store.setSearch(' asia ')
    expect(store.regions.map(r => r.id)).toEqual(['reg-1'])
    const query = fetchMock.mock.calls.at(-1)[1].query
    expect(query).toMatchObject({ scope: 'INTERNATIONAL', q: 'asia' })
    expect(store.hasFilters).toBe(true)

    await store.setScopeFilter('')
    expect(fetchMock.mock.calls.at(-1)[1].query.scope).toBeUndefined()
  })

  it('shows an error and an empty list when the service fails', async () => {
    global.$fetch = vi.fn(async () => {
      throw new Error('503 Service Unavailable')
    })
    await store.fetchRegions()
    expect(store.regions).toEqual([])
    expect(store.errorMsg).toBeTruthy()
  })

  it('validates before submitting and sends nothing when invalid', async () => {
    store.openCreateModal()
    expect(await store.handleSubmit()).toBe(false)
    expect(store.formError).toBeTruthy()
    expect(callsWith(fetchMock, 'POST')).toHaveLength(0)
  })

  it('creates a region with a normalized payload and closes the modal', async () => {
    store.openCreateModal()
    Object.assign(store.form, { code: 'jatim', name: 'Region Surabaya', head_employee_id: 'emp-1', sort_order: '10' })
    expect(await store.handleSubmit()).toBe(true)
    const [[, opts]] = callsWith(fetchMock, 'POST')
    expect(opts.body).toEqual({
      code: 'JATIM', name: 'Region Surabaya', scope: 'DOMESTIC', description: null,
      head_employee_id: 'emp-1', sort_order: 10, is_active: true
    })
    expect(store.showModal).toBe(false)
  })

  it('PUTs only the changed fields on edit', async () => {
    store.handleEdit(region())
    store.form.head_employee_id = ''
    expect(await store.handleSubmit()).toBe(true)
    const [[url, opts]] = callsWith(fetchMock, 'PUT')
    expect(url).toMatch(/\/regions\/reg-1$/)
    expect(opts.body).toEqual({ head_employee_id: null })
  })

  it('sends no PUT when nothing changed', async () => {
    store.handleEdit(region())
    expect(await store.handleSubmit()).toBe(true)
    expect(callsWith(fetchMock, 'PUT')).toHaveLength(0)
    expect(store.showModal).toBe(false)
  })

  it('maps REGION_CODE_TAKEN to a translated message and keeps the modal open', async () => {
    fetchMock.mockImplementation(async (url: string, opts: any) => {
      if (opts?.method === 'POST') {
        throw Object.assign(new Error('409'), { statusCode: 409, data: { success: false, error: { code: 'REGION_CODE_TAKEN', message: 'taken' } } })
      }
      return okResponse([])
    })
    store.openCreateModal()
    Object.assign(store.form, { code: 'JATIM', name: 'Region Surabaya' })
    expect(await store.handleSubmit()).toBe(false)
    const en = JSON.parse(read('locales/en/common.json'))
    const id = JSON.parse(read('locales/id/common.json'))
    expect([en.errors.codes.REGION_CODE_TAKEN, id.errors.codes.REGION_CODE_TAKEN]).toContain(store.formError)
    expect(store.showModal).toBe(true)
  })

  it('cancelled delete sends no request', async () => {
    const done = store.handleDelete(region())
    await vi.waitFor(() => expect(modal.isOpen).toBe(true))
    modal.resolve(false)
    expect(await done).toBe(false)
    expect(callsWith(fetchMock, 'DELETE')).toHaveLength(0)
    expect(store.deleteError).toBe('')
  })

  it('a REGION_IN_USE delete keeps the list and reports deleteError', async () => {
    await store.fetchRegions()
    fetchMock.mockImplementation(async (_url: string, opts: any) => {
      if (opts?.method === 'DELETE') {
        throw Object.assign(new Error('409'), { statusCode: 409, data: { success: false, error: { code: 'REGION_IN_USE', message: 'in use' } } })
      }
      return okResponse([region()])
    })
    const done = store.handleDelete(region())
    await vi.waitFor(() => expect(modal.isOpen).toBe(true))
    modal.resolve(true)
    expect(await done).toBe(false)
    expect(store.deleteError).toBeTruthy()
    expect(store.errorMsg).toBe('')
    expect(store.regions).toHaveLength(1)
  })

  it('confirmed delete calls DELETE and refreshes', async () => {
    const done = store.handleDelete(region())
    await vi.waitFor(() => expect(modal.isOpen).toBe(true))
    modal.resolve(true)
    expect(await done).toBe(true)
    expect(callsWith(fetchMock, 'DELETE')).toHaveLength(1)
  })

  it('opens the detail with head and branches from GET /regions/:id', async () => {
    await store.openDetail(region())
    expect(store.showDetail).toBe(true)
    expect(store.detailLoading).toBe(false)
    expect(store.detail.head_employee_name).toBe('Budi')
    expect(store.detail.branches.map(b => b.name)).toEqual(['KC Surabaya Darmo'])

    store.closeDetail()
    expect(store.detail).toBeNull()
  })

  it('shows a detail error but keeps the row data when the detail call fails', async () => {
    global.$fetch = vi.fn(async () => {
      throw new Error('503 Service Unavailable')
    })
    await store.openDetail(region())
    expect(store.detailError).toBeTruthy()
    expect(store.detail.name).toBe('Region Surabaya')
    expect(store.detail.branches).toEqual([])
  })
})

// ---------------------------------------------------------------------------

describe('Location store: region and coordinates', () => {
  let fetchMock: any
  let store: ReturnType<typeof useLocationStore>

  const loc = (over: Record<string, unknown> = {}) => ({
    id: 'loc-2', name: 'Surabaya Branch', address: 'Jl. Ahmad Yani No. 88', city: 'Kota Surabaya',
    province: 'Jawa Timur', country: 'Indonesia', latitude: -7.2575, longitude: 112.7521,
    is_active: true, region_id: 'reg-1', region_name: 'Region Surabaya', ...over
  })

  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    fetchMock = vi.fn(async (url: string) =>
      String(url).includes('/regions')
        ? okResponse([region(), region({ id: 'reg-2', code: 'OLD', name: 'Old Region', is_active: false })])
        : okResponse([loc()])
    )
    global.$fetch = fetchMock
    store = useLocationStore()
  })

  it('keeps latitude/longitude on edit and does not resend an unchanged region', async () => {
    store.handleEdit(loc())
    expect(store.form.latitude).toBe('-7.2575')
    expect(store.form.region_id).toBe('reg-1')

    store.form.city = 'Kota Surabaya'
    expect(await store.handleSubmit()).toBe(true)
    const [[, opts]] = callsWith(fetchMock, 'PUT')
    expect(opts.body).toMatchObject({ latitude: -7.2575, longitude: 112.7521 })
    expect('region_id' in opts.body).toBe(false)
    expect('company_id' in opts.body).toBe(false)
  })

  it('sends region_id when changed and null when cleared', async () => {
    store.handleEdit(loc())
    store.form.region_id = 'reg-3'
    await store.handleSubmit()
    expect(callsWith(fetchMock, 'PUT').at(-1)[1].body.region_id).toBe('reg-3')

    store.handleEdit(loc())
    store.form.region_id = ''
    await store.handleSubmit()
    expect(callsWith(fetchMock, 'PUT').at(-1)[1].body.region_id).toBeNull()
  })

  it('creates with region and coordinates, without a company_id', async () => {
    store.openCreateModal()
    Object.assign(store.form, {
      name: 'Medan Branch', address: 'Jl. Putri Hijau No. 1', city: 'Kota Medan',
      latitude: '3,5952', longitude: '', region_id: 'reg-1'
    })
    expect(await store.handleSubmit()).toBe(true)
    const [[, opts]] = callsWith(fetchMock, 'POST')
    expect(opts.body).toMatchObject({ latitude: 3.5952, longitude: null, region_id: 'reg-1' })
    expect('company_id' in opts.body).toBe(false)
  })

  it('omits region_id on create when none is chosen', async () => {
    store.openCreateModal()
    Object.assign(store.form, { name: 'A', address: 'B', city: 'C' })
    await store.handleSubmit()
    expect('region_id' in callsWith(fetchMock, 'POST')[0][1].body).toBe(false)
  })

  it('rejects an invalid coordinate before sending', async () => {
    store.openCreateModal()
    Object.assign(store.form, { name: 'A', address: 'B', city: 'C', latitude: '95' })
    expect(await store.handleSubmit()).toBe(false)
    expect(store.errorMsg).toBeTruthy()
    expect(callsWith(fetchMock, 'POST')).toHaveLength(0)
  })

  it('loads region options (active + current), shows names and searches by region', async () => {
    await store.fetchRegionOptions()
    await store.fetchLocations()
    expect(store.regionOptions.map(o => o.value)).toEqual(['reg-1'])

    store.handleEdit(loc({ region_id: 'reg-2', region_name: 'Old Region' }))
    expect(store.regionOptions.map(o => o.value)).toEqual(['reg-1', 'reg-2'])
    store.closeModal()

    expect(store.regionName(loc({ region_name: null }))).toBe('Region Surabaya')
    store.setSearch('region sura')
    expect(store.filteredLocations.map(l => l.id)).toEqual(['loc-2'])
    expect(store.columns.map(c => c.accessorKey)).toContain('region_name')
  })

  it('region load failure does not break the form', async () => {
    global.$fetch = vi.fn(async () => {
      throw new Error('503 Service Unavailable')
    })
    await store.fetchRegionOptions()
    expect(store.regions).toEqual([])
    expect(store.regionsError).toBeTruthy()
    expect(store.regionsLoading).toBe(false)
  })
})

// ---------------------------------------------------------------------------

describe('Region page, menu, VIEWER and i18n wiring', () => {
  it('has a page at /master/region with table, form and detail', () => {
    const page = read('pages/master/region/index.vue')
    for (const c of ['MasterRegionTable', 'MasterRegionForm', 'MasterRegionDetail']) expect(page).toContain(c)
    expect(page).toContain('canWriteMasterData')
  })

  it('lists Region right after Location under Master Data', () => {
    const layout = read('layouts/default.vue')
    const loc = layout.indexOf('to: \'/master/location\'')
    const reg = layout.indexOf('to: \'/master/region\'')
    const emp = layout.indexOf('to: \'/master/employee\'')
    expect(loc).toBeGreaterThan(-1)
    expect(reg).toBeGreaterThan(loc)
    expect(emp).toBeGreaterThan(reg)
    expect(layout).toContain('t(\'navigation.region\')')
  })

  it('blocks /master/region for VIEWER like the other master pages', () => {
    expect(isViewerBlockedPath('/master/region')).toBe(true)
    expect(isViewerBlockedPath('/master/region/')).toBe(true)
  })

  it('gates every write button on canWriteMasterData', () => {
    const table = read('components/master/RegionTable.vue')
    expect(table.match(/v-if="canWriteMasterData"/g)).toHaveLength(5)
    expect(read('components/master/RegionDetail.vue')).toContain('v-if="canWriteMasterData"')
  })

  it('does not hand-roll Authorization headers in useRegionApi', () => {
    expect(read('composables/useRegionApi.ts')).not.toMatch(/Authorization['"]?\s*[\]:]/)
  })

  it('defines masterData.region, navigation.region and the region error codes in both locales', () => {
    const en = JSON.parse(read('locales/en/common.json'))
    const id = JSON.parse(read('locales/id/common.json'))
    const flat = (o: any, p = '', out: string[] = []) => {
      for (const [k, v] of Object.entries(o)) {
        const key = p ? `${p}.${k}` : k
        if (v && typeof v === 'object') flat(v, key, out)
        else out.push(key)
      }
      return out
    }
    expect(flat(id.masterData.region).sort()).toEqual(flat(en.masterData.region).sort())
    expect(en.navigation.region).toBeTruthy()
    expect(id.navigation.region).toBeTruthy()
    for (const code of ['REGION_NOT_FOUND', 'REGION_CODE_TAKEN', 'REGION_SCOPE_INVALID', 'REGION_HEAD_NOT_FOUND', 'REGION_IN_USE', 'LOCATION_REGION_NOT_FOUND']) {
      expect(en.errors.codes[code], `en errors.codes.${code}`).toBeTruthy()
      expect(id.errors.codes[code], `id errors.codes.${code}`).toBeTruthy()
    }
  })

  it('every masterData.region key used in the region files exists in en', () => {
    const en = JSON.parse(read('locales/en/common.json'))
    const get = (path: string) => path.split('.').reduce((o: any, k) => o?.[k], en)
    const files = [
      'components/master/RegionTable.vue', 'components/master/RegionForm.vue', 'components/master/RegionDetail.vue',
      'components/master/LocationForm.vue', 'pages/master/region/index.vue', 'stores/region.ts', 'stores/location.ts', 'utils/region.ts'
    ]
    const keys = new Set<string>()
    for (const f of files) {
      for (const m of read(f).matchAll(/'(masterData\.region\.[A-Za-z.]+[A-Za-z])'/g)) keys.add(m[1])
    }
    expect(keys.size).toBeGreaterThan(20)
    for (const k of keys) expect(get(k), k).toBeTruthy()
  })
})
