/**
 * Linked country -> province -> kabupaten/kota pickers on the branch and
 * employee forms, backed by master-service GET /api/v1/reference/... .
 *
 * Covers the pure rules (utils/referenceRegion.ts), the cached API
 * (composables/useReferenceApi.ts), the picker state
 * (composables/useRegionNameFields.ts), the component and its wiring, and the
 * stores' payloads for legacy values the backend accepts unchanged.
 */
import { describe, it, expect, beforeEach, beforeAll, vi, type Mock } from 'vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { createApp, defineComponent, h, nextTick, reactive, ref, computed, toRef } from 'vue'
import { defineStore, setActivePinia, createPinia } from 'pinia'

import {
  afterCountryChange,
  afterProvinceChange,
  buildCityItems,
  buildCountryItems,
  buildProvinceItems,
  findProvince,
  isIndonesiaCountry,
  normalizeName,
  provinceForCity,
  sameCountry
} from '~/utils/referenceRegion'
import { useReferenceApi, resetReferenceCache } from '~/composables/useReferenceApi'
import { useRegionNameFields } from '~/composables/useRegionNameFields'
import { useLocationStore } from '~/stores/location'
import RegionNameFields from '~/components/master/RegionNameFields.vue'
import type { ReferenceCountry, ReferenceProvince, ReferenceRegency } from '~/types/reference'
import type { Location } from '~/types/master'

type FetchOpts = { method?: string, body?: unknown }
type FetchFn = (url: string, opts?: FetchOpts) => Promise<unknown>
const g = globalThis as unknown as { $fetch: Mock<FetchFn>, [name: string]: unknown }

vi.mock('#app', () => ({
  useRuntimeConfig: () => ({
    public: { masterServiceBaseUrl: 'http://localhost:8080/api/v1' }
  })
}))

const root = (p: string) => resolve(__dirname, '../..', p)
const read = (p: string) => readFileSync(root(p), 'utf-8')

// A subset of backend/master-service/pkg/reference/data, same shapes.
const PROVINCES: ReferenceProvince[] = [
  { code: '31', name: 'Daerah Khusus Ibukota Jakarta', is_active: true, replaced_by: null },
  { code: '32', name: 'Jawa Barat', is_active: true, replaced_by: null },
  { code: '35', name: 'Jawa Timur', is_active: true, replaced_by: null }
]
const regency = (code: string, type: ReferenceRegency['type'], name: string): ReferenceRegency =>
  ({ code, province_code: code.slice(0, 2), type, name, is_active: true, replaced_by: null })
const REGENCIES: ReferenceRegency[] = [
  regency('31.74', 'KOTA', 'Kota Administrasi Jakarta Selatan'),
  regency('32.04', 'KABUPATEN', 'Kabupaten Bandung'),
  regency('32.73', 'KOTA', 'Kota Bandung'),
  regency('35.15', 'KABUPATEN', 'Kabupaten Sidoarjo'),
  regency('35.78', 'KOTA', 'Kota Surabaya')
]
const COUNTRIES: ReferenceCountry[] = [
  { alpha2: 'ID', alpha3: 'IDN', numeric: '360', name_en: 'Indonesia', name_id: 'Indonesia', is_active: true },
  { alpha2: 'JP', alpha3: 'JPN', numeric: '392', name_en: 'Japan', name_id: 'Jepang', is_active: true },
  { alpha2: 'MY', alpha3: 'MYS', numeric: '458', name_en: 'Malaysia', name_id: 'Malaysia', is_active: true }
]

const ok = (data: unknown) => ({ success: true, message: 'ok', data })

/** $fetch routed by URL; `fail` lists reference paths that reject. */
const mockFetch = (fail: string[] = []) => vi.fn<FetchFn>(async (url, opts) => {
  for (const [path, data] of [['/reference/provinces', PROVINCES], ['/reference/regencies', REGENCIES], ['/reference/countries', COUNTRIES]] as const) {
    if (url.endsWith(path)) {
      if (fail.includes(path)) throw Object.assign(new Error('Bad Gateway'), { statusCode: 502 })
      return ok(data)
    }
  }
  if (opts?.method === 'PUT' || opts?.method === 'POST') return ok(opts.body)
  return ok([])
})

const flush = async () => {
  for (let i = 0; i < 5; i++) await Promise.resolve()
  await nextTick()
}

const referenceCalls = (path: string) => g.$fetch.mock.calls.filter(([url]) => url.endsWith(path)).length

beforeEach(() => {
  resetReferenceCache()
  g.$fetch = mockFetch()
  vi.spyOn(console, 'error').mockImplementation(() => {})
})

describe('reference region rules (utils/referenceRegion)', () => {
  it('normalizes like the backend: case-insensitive, whitespace collapsed', () => {
    expect(normalizeName('  Jawa   TIMUR ')).toBe('jawa timur')
    expect(normalizeName(undefined)).toBe('')
  })

  it('treats an empty country, Indonesia and its codes as Indonesia', () => {
    for (const v of ['', null, undefined, 'Indonesia', ' indonesia ', 'ID', 'idn']) {
      expect(isIndonesiaCountry(v, COUNTRIES), String(v)).toBe(true)
    }
    expect(isIndonesiaCountry('Japan', COUNTRIES)).toBe(false)
    expect(isIndonesiaCountry('Jepang', COUNTRIES)).toBe(false)
    // An unknown (typo) country is not Indonesia, as on the backend.
    expect(isIndonesiaCountry('Indonesa', COUNTRIES)).toBe(false)
  })

  it('compares countries by identity, not spelling', () => {
    expect(sameCountry('Indonesia', '', COUNTRIES)).toBe(true)
    expect(sameCountry('Japan', 'Jepang', COUNTRIES)).toBe(true)
    expect(sameCountry('Japan', 'Malaysia', COUNTRIES)).toBe(false)
    expect(sameCountry('Indonesia', 'Malaysia', COUNTRIES)).toBe(false)
  })

  it('resolves provinces by lenient name or code', () => {
    expect(findProvince(PROVINCES, 'jawa  timur')?.code).toBe('35')
    expect(findProvince(PROVINCES, '32')?.name).toBe('Jawa Barat')
    expect(findProvince(PROVINCES, 'DKI Jakarta')).toBeUndefined()
  })

  it('keeps a saved value that is not in the list as an extra item', () => {
    const items = buildProvinceItems(PROVINCES, 'DKI Jakarta', v => `${v} (saved value)`)
    expect(items[0]).toEqual({ label: 'DKI Jakarta (saved value)', value: 'DKI Jakarta' })
    expect(items).toHaveLength(4)
    // A listed value adds nothing.
    expect(buildProvinceItems(PROVINCES, 'Jawa Barat')).toHaveLength(3)
  })

  it('lists the province\'s regencies, or all of them with the province as description', () => {
    expect(buildCityItems(REGENCIES, PROVINCES, '32', '').map(i => i.value)).toEqual(['Kabupaten Bandung', 'Kota Bandung'])
    const all = buildCityItems(REGENCIES, PROVINCES, undefined, 'Surabaya', v => `${v} (saved value)`)
    expect(all).toHaveLength(REGENCIES.length + 1)
    expect(all[0]?.value).toBe('Surabaya')
    expect(all.find(i => i.value === 'Kota Surabaya')?.description).toBe('Jawa Timur')
  })

  it('saves the English country name and labels in the UI language', () => {
    const en = buildCountryItems(COUNTRIES, 'Japan', 'en')
    expect(en.find(i => i.value === 'Japan')).toEqual({ label: 'Japan', value: 'Japan', description: 'Jepang' })
    const id = buildCountryItems(COUNTRIES, 'Japan', 'id')
    expect(id.find(i => i.value === 'Japan')).toEqual({ label: 'Jepang', value: 'Japan', description: 'Japan' })
    // A saved Indonesian name stays selected without the "saved value" mark;
    // a stray value gets it.
    const saved = (v: string) => `${v} (saved value)`
    expect(buildCountryItems(COUNTRIES, 'Jepang', 'en', saved)[0]).toEqual({ label: 'Jepang', value: 'Jepang' })
    expect(buildCountryItems(COUNTRIES, 'Indonesa', 'en', saved)[0]).toEqual({ label: 'Indonesa (saved value)', value: 'Indonesa' })
  })

  it('clears province and city when the country changes to another country', () => {
    const values = { province: 'Jawa Timur', city: 'Kota Surabaya' }
    expect(afterCountryChange('Indonesia', 'Japan', values, COUNTRIES)).toEqual({ province: '', city: '' })
    expect(afterCountryChange('Malaysia', 'Indonesia', { province: 'Selangor', city: 'Shah Alam' }, COUNTRIES)).toEqual({ province: '', city: '' })
    expect(afterCountryChange('', 'Indonesia', values, COUNTRIES)).toEqual(values)
  })

  it('keeps, completes or clears the city when the province changes', () => {
    expect(afterProvinceChange('', 'Jawa Timur', 'Kota Surabaya', PROVINCES, REGENCIES)).toBe('Kota Surabaya')
    expect(afterProvinceChange('Jawa Timur', 'Jawa Barat', 'Kota Surabaya', PROVINCES, REGENCIES)).toBe('')
    // Unambiguous short name: completed as the backend would.
    expect(afterProvinceChange('', 'Jawa Timur', 'Surabaya', PROVINCES, REGENCIES)).toBe('Kota Surabaya')
    // Ambiguous short name ("Bandung" is a kabupaten and a kota): cleared.
    expect(afterProvinceChange('', 'Jawa Barat', 'Bandung', PROVINCES, REGENCIES)).toBe('')
    // Clearing the province keeps the city.
    expect(afterProvinceChange('Jawa Timur', '', 'Kota Surabaya', PROVINCES, REGENCIES)).toBe('Kota Surabaya')
    // No list loaded: nothing can be judged, the city is kept.
    expect(afterProvinceChange('', 'Jawa Timur', 'Surabaya', [], [])).toBe('Surabaya')
  })

  it('fills an empty province from a picked city, never replaces one', () => {
    expect(provinceForCity('', 'Kota Surabaya', PROVINCES, REGENCIES)).toBe('Jawa Timur')
    expect(provinceForCity('DKI Jakarta', 'Kota Surabaya', PROVINCES, REGENCIES)).toBe('DKI Jakarta')
  })
})

describe('useReferenceApi', () => {
  it('fetches each list once and shares it between callers', async () => {
    const a = useReferenceApi()
    const b = useReferenceApi()
    const [p1, p2] = await Promise.all([a.getProvinces(), b.getProvinces()])
    await a.getProvinces()
    expect(p1).toEqual(PROVINCES)
    expect(p2).toBe(p1)
    expect(referenceCalls('/reference/provinces')).toBe(1)
    expect(g.$fetch).toHaveBeenCalledWith(expect.stringMatching(/\/api\/v1\/reference\/provinces$/), { method: 'GET' })
  })

  it('does not cache a failure, so the next call retries', async () => {
    g.$fetch = mockFetch(['/reference/regencies'])
    await expect(useReferenceApi().getRegencies()).rejects.toThrow('Bad Gateway')
    g.$fetch = mockFetch()
    expect(await useReferenceApi().getRegencies()).toEqual(REGENCIES)
  })
})

describe('useRegionNameFields', () => {
  const setup = (values: { country?: string, province?: string, city?: string }, withCountry = true) => {
    const model = {
      country: withCountry ? ref(values.country ?? 'Indonesia') : undefined,
      province: ref(values.province ?? ''),
      city: ref(values.city ?? '')
    }
    return { model, fields: useRegionNameFields(model) }
  }
  /** The country ref of a setup() made with a country. */
  const countryOf = (model: ReturnType<typeof setup>['model']) => {
    if (!model.country) throw new Error('setup() without a country')
    return model.country
  }

  it('clears dependent values on a user\'s country / province change', async () => {
    const { model, fields } = setup({ country: 'Indonesia', province: 'Jawa Timur', city: 'Kota Surabaya' })
    await fields.load()

    fields.selectProvince('Jawa Barat')
    expect(model.province.value).toBe('Jawa Barat')
    expect(model.city.value).toBe('')
    expect(fields.cityItems.value.map(i => i.value)).toEqual(['Kabupaten Bandung', 'Kota Bandung'])

    fields.selectCity('Kota Bandung')
    fields.selectCountry('Japan')
    expect(countryOf(model).value).toBe('Japan')
    expect(model.province.value).toBe('')
    expect(model.city.value).toBe('')
  })

  it('fills the province when a city is picked first', async () => {
    const { model, fields } = setup({})
    await fields.load()
    expect(fields.cityItems.value).toHaveLength(REGENCIES.length)
    fields.selectCity('Kota Surabaya')
    expect(model.province.value).toBe('Jawa Timur')
  })

  it('opening a record with legacy values neither wipes nor changes them', async () => {
    const { model, fields } = setup({ country: 'Indonesia', province: 'DKI Jakarta', city: 'Jakarta Selatan' })
    await fields.load()
    await flush()

    expect(countryOf(model).value).toBe('Indonesia')
    expect(model.province.value).toBe('DKI Jakarta')
    expect(model.city.value).toBe('Jakarta Selatan')
    // Still shown and selected, marked as saved values.
    expect(fields.provinceItems.value[0]).toEqual({ label: 'DKI Jakarta (saved value)', value: 'DKI Jakarta' })
    expect(fields.cityItems.value[0]).toEqual({ label: 'Jakarta Selatan (saved value)', value: 'Jakarta Selatan' })
    expect(fields.provinceIsUnlisted.value).toBe(true)
    expect(fields.cityIsUnlisted.value).toBe(true)
    expect(fields.provinceMode.value).toBe('select')
  })

  it('does not mark saved values while the lists are still loading', () => {
    const { fields } = setup({ province: 'DKI Jakarta', city: 'Surabaya' })
    void fields.load()
    expect(fields.status.provinces.loading).toBe(true)
    expect(fields.provinceItems.value).toEqual([{ label: 'DKI Jakarta', value: 'DKI Jakarta' }])
    expect(fields.provinceIsUnlisted.value).toBe(false)
  })

  it('keeps province and city free text outside Indonesia', async () => {
    const { model, fields } = setup({ country: 'Malaysia', province: 'Selangor', city: 'Shah Alam' })
    await fields.load()
    expect(fields.isIndonesia.value).toBe(false)
    expect(fields.provinceMode.value).toBe('text')
    expect(fields.cityMode.value).toBe('text')
    expect(fields.countryMode.value).toBe('select')
    expect(model.province.value).toBe('Selangor')

    // An unknown (typo) country also leaves them free text, as on the backend.
    countryOf(model).value = 'Indonesa'
    expect(fields.provinceMode.value).toBe('text')
    countryOf(model).value = ''
    expect(fields.provinceMode.value).toBe('select')
  })

  it('always offers the pickers without a country (employee residence)', async () => {
    const { fields } = setup({ province: 'Jawa Timur' }, false)
    await fields.load()
    expect(fields.isIndonesia.value).toBe(true)
    expect(fields.provinceMode.value).toBe('select')
    expect(referenceCalls('/reference/countries')).toBe(0)
  })

  it('falls back to free text when the API fails, and retries', async () => {
    g.$fetch = mockFetch(['/reference/provinces', '/reference/regencies', '/reference/countries'])
    const { model, fields } = setup({ country: 'Indonesia', province: 'Jawa Timur', city: 'Surabaya' })
    await fields.load()

    expect(fields.status.provinces.failed).toBe(true)
    expect(fields.countryMode.value).toBe('text')
    expect(fields.provinceMode.value).toBe('text')
    expect(fields.cityMode.value).toBe('text')
    // Typing still works and nothing was cleared.
    model.city.value = 'Kota Surabaya'
    expect(model.province.value).toBe('Jawa Timur')

    g.$fetch = mockFetch()
    await fields.load()
    expect(fields.provinceMode.value).toBe('select')
    expect(fields.cityMode.value).toBe('select')
    expect(model.city.value).toBe('Kota Surabaya')
  })

  it('treats an empty list as a failure', async () => {
    g.$fetch = vi.fn<FetchFn>(async () => ok([]))
    const { fields } = setup({})
    await fields.load()
    expect(fields.provinceMode.value).toBe('text')
  })
})

describe('RegionNameFields component', () => {
  // Stubs for the Nuxt UI components: enough to see which control renders
  // and with which value.
  const USelectMenu = defineComponent({
    props: ['modelValue', 'items', 'loading', 'placeholder'],
    setup(props) {
      return () => h('div', { 'data-select': 'true' }, [
        h('span', { class: 'value' }, String(props.modelValue ?? '')),
        h('span', { class: 'count' }, String(props.items?.length ?? 0))
      ])
    }
  })
  const UInput = defineComponent({
    props: ['modelValue'],
    emits: ['update:modelValue'],
    setup(props, { emit }) {
      return () => h('input', {
        'data-input': 'true',
        'value': props.modelValue,
        'onInput': (e: Event) => emit('update:modelValue', (e.target as HTMLInputElement).value)
      })
    }
  })
  const UFormField = defineComponent({
    props: ['label'],
    setup(props, { slots }) {
      return () => h('section', { 'data-label': props.label }, slots.default?.())
    }
  })

  const mount = (state: Record<string, string>, withCountry: boolean) => {
    const container = document.createElement('div')
    document.body.appendChild(container)
    const app = createApp({
      render: () => h(RegionNameFields, {
        withCountry,
        'countryLabel': 'Country',
        'provinceLabel': 'Province',
        'cityLabel': 'City',
        ...(withCountry ? { 'country': state.country, 'onUpdate:country': (v: string) => (state.country = v) } : {}),
        'province': state.province,
        'onUpdate:province': (v: string) => (state.province = v),
        'city': state.city,
        'onUpdate:city': (v: string) => (state.city = v)
      })
    })
    app.component('USelectMenu', USelectMenu)
    app.component('UInput', UInput)
    app.component('UFormField', UFormField)
    app.mount(container)
    const field = (label: string) => container.querySelector(`[data-label="${label}"]`)
    const destroy = () => {
      app.unmount()
      container.remove()
    }
    return { container, field, destroy }
  }

  it('renders the pickers for Indonesia, keeping legacy values selected', async () => {
    const state = reactive({ country: 'Indonesia', province: 'DKI Jakarta', city: 'Jakarta Selatan' })
    const { field, container, destroy } = mount(state, true)
    await flush()

    expect(field('Country')?.querySelector('[data-select]')).toBeTruthy()
    expect(field('Province')?.querySelector('.value')?.textContent).toBe('DKI Jakarta')
    expect(field('City')?.querySelector('.value')?.textContent).toBe('Jakarta Selatan')
    expect(container.textContent).toContain('not in the reference list')
    expect(state).toEqual({ country: 'Indonesia', province: 'DKI Jakarta', city: 'Jakarta Selatan' })
    destroy()
  })

  it('renders free-text inputs outside Indonesia', async () => {
    const state = reactive({ country: 'Japan', province: 'Tokyo', city: 'Shibuya' })
    const { field, destroy } = mount(state, true)
    await flush()
    expect(field('Province')?.querySelector('[data-input]')).toBeTruthy()
    expect((field('City')?.querySelector('[data-input]') as HTMLInputElement).value).toBe('Shibuya')
    destroy()
  })

  it('shows the error with a retry and free-text inputs when the API fails', async () => {
    g.$fetch = mockFetch(['/reference/provinces', '/reference/regencies'])
    const state = reactive({ province: 'Jawa Timur', city: 'Surabaya' })
    const { field, container, destroy } = mount(state, false)
    await flush()
    expect(field('Country')).toBeNull()
    expect(field('Province')?.querySelector('[data-input]')).toBeTruthy()
    expect(container.textContent).toContain('could not be loaded')

    g.$fetch = mockFetch()
    ;(field('Province')?.querySelector('button') as HTMLButtonElement).click()
    await flush()
    expect(field('Province')?.querySelector('[data-select]')).toBeTruthy()
    expect(state).toEqual({ province: 'Jawa Timur', city: 'Surabaya' })
    destroy()
  })
})

describe('branch store with the pickers', () => {
  beforeAll(() => {
    g.defineStore = defineStore
    g.ref = ref
    g.computed = computed
  })

  beforeEach(() => {
    setActivePinia(createPinia())
  })

  it('saves unchanged legacy values as they were (the backend accepts them)', async () => {
    const store = useLocationStore()
    store.handleEdit({
      id: 'loc-1',
      name: 'Surabaya Branch',
      address: 'Jl. Ahmad Yani No. 88',
      city: 'Surabaya',
      province: 'Jawa Timur',
      country: 'Indonesia',
      is_active: true
    } as Location)
    const fields = useRegionNameFields({
      country: toRef(store.form, 'country'),
      province: toRef(store.form, 'province'),
      city: toRef(store.form, 'city')
    })
    await fields.load()
    await flush()

    expect(await store.handleSubmit()).toBe(true)
    const put = g.$fetch.mock.calls.find(([, o]) => o?.method === 'PUT')
    expect(put?.[1]?.body).toMatchObject({ city: 'Surabaya', province: 'Jawa Timur', country: 'Indonesia' })
  })

  it('still requires the city', async () => {
    const store = useLocationStore()
    store.openCreateModal()
    store.form.name = 'New Branch'
    store.form.address = 'Jl. Baru 1'
    const fields = useRegionNameFields({
      country: toRef(store.form, 'country'),
      province: toRef(store.form, 'province'),
      city: toRef(store.form, 'city')
    })
    await fields.load()
    fields.selectProvince('Jawa Timur')
    expect(await store.handleSubmit()).toBe(false)
    expect(store.errorMsg).toBeTruthy()

    fields.selectCity('Kota Surabaya')
    expect(await store.handleSubmit()).toBe(true)
    const post = g.$fetch.mock.calls.find(([, o]) => o?.method === 'POST')
    expect(post?.[1]?.body).toMatchObject({ city: 'Kota Surabaya', province: 'Jawa Timur', country: 'Indonesia' })
  })
})

describe('wiring and i18n', () => {
  it('uses the pickers in the branch and employee forms', () => {
    const location = read('components/master/LocationForm.vue')
    expect(location).toContain('v-model:country="store.form.country"')
    expect(location).toContain('v-model:city="store.form.city"')
    expect(location).toContain('with-country')
    const employee = read('components/master/EmployeeForm.vue')
    expect(employee).toContain('v-model:province="store.form.residence_province"')
    expect(employee).toContain('v-model:city="store.form.residence_city"')
    expect(employee).not.toContain('with-country')
  })

  it('defines every masterData.referenceRegion key in both locales', () => {
    const en = JSON.parse(read('locales/en/common.json'))
    const id = JSON.parse(read('locales/id/common.json'))
    expect(Object.keys(id.masterData.referenceRegion).sort()).toEqual(Object.keys(en.masterData.referenceRegion).sort())
    const used = new Set<string>()
    for (const f of ['components/master/RegionNameFields.vue', 'composables/useRegionNameFields.ts']) {
      for (const m of read(f).matchAll(/'masterData\.referenceRegion\.([A-Za-z]+)'/g)) if (m[1]) used.add(m[1])
    }
    expect(used.size).toBeGreaterThan(8)
    for (const k of used) {
      expect(en.masterData.referenceRegion[k], `en ${k}`).toBeTruthy()
      expect(id.masterData.referenceRegion[k], `id ${k}`).toBeTruthy()
    }
    expect(id.masterData.referenceRegion.savedValue).toContain('{value}')
  })
})
