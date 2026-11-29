/**
 * Regions on PKAT and RKA rows (docs/region-master-plan.md sections 4 and 6): id normalisation,
 * display names from the server snapshot, picker items that keep a saved selection, and the per-id
 * GET /regions/:id cache behind the RKA region panel.
 */
import { describe, it, expect, vi } from 'vitest'
import type { RegionDetail } from '~/types/master'
import {
  REGION_PANEL_EXPANDED_MAX,
  branchLocationLabel,
  buildRegionSelectItems,
  createRegionDetailCache,
  distinctRegionNames,
  isRegionPanelLong,
  normalizeRegionIds,
  normalizeRegionNames,
  regionDisplayNames,
  type RegionDetailState
} from '~/utils/regionDisplay'

const detail = (id: string, over: Partial<RegionDetail> = {}): RegionDetail => ({
  id,
  code: id.toUpperCase(),
  name: `Region ${id}`,
  scope: 'DOMESTIC',
  sort_order: 0,
  is_active: true,
  head_employee_name: 'Siti',
  branches: [],
  ...over
})

describe('normalizeRegionIds / normalizeRegionNames', () => {
  it('trims, drops blanks and non-strings, and de-duplicates in order', () => {
    expect(normalizeRegionIds([' a ', 'b', '', 'a', null, 'c', 'b', 7])).toEqual(['a', 'b', 'c', '7'])
    expect(normalizeRegionIds(undefined)).toEqual([])
    expect(normalizeRegionIds('a')).toEqual([])
  })

  it('keeps snapshot names aligned by index (no de-duplication)', () => {
    expect(normalizeRegionNames(['Jakarta', null, ' Bandung '])).toEqual(['Jakarta', '', 'Bandung'])
    expect(normalizeRegionNames(null)).toEqual([])
  })
})

describe('regionDisplayNames / distinctRegionNames', () => {
  it('prefers the server snapshot, then the loaded list, then the id', () => {
    const lookup = new Map([['r2', 'Live Bandung']])
    expect(regionDisplayNames(['r1', 'r2', 'r3'], ['Jakarta', ''], lookup)).toEqual(['Jakarta', 'Live Bandung', 'r3'])
    expect(regionDisplayNames(undefined, ['x'])).toEqual([])
  })

  it('rolls the regions of several rows up into distinct names', () => {
    const rows = [
      { regionIds: ['r1', 'r2'], regionNames: ['Jakarta', 'Bandung'] },
      { regionIds: ['r2'], regionNames: ['Bandung'] },
      { regionIds: [], regionNames: [] },
      // A row with names but no ids (older data) still shows its names
      { regionNames: ['Asia Timur'] }
    ]
    expect(distinctRegionNames(rows)).toEqual(['Jakarta', 'Bandung', 'Asia Timur'])
    expect(distinctRegionNames(null)).toEqual([])
  })
})

describe('buildRegionSelectItems', () => {
  const regions = [
    { id: 'r1', code: 'JKT', name: 'Jakarta', scope: 'DOMESTIC' as const, is_active: true },
    { id: 'r2', code: 'ASTIM', name: 'Asia Timur', scope: 'INTERNATIONAL' as const, is_active: true },
    { id: 'r3', code: 'OLD', name: 'Old', scope: 'DOMESTIC' as const, is_active: false }
  ]

  it('lists active regions only', () => {
    expect(buildRegionSelectItems(regions, [])).toEqual([
      { value: 'r1', label: 'Jakarta (JKT)', scope: 'DOMESTIC' },
      { value: 'r2', label: 'Asia Timur (ASTIM)', scope: 'INTERNATIONAL' }
    ])
  })

  it('keeps a saved region that is no longer active, labelled from the snapshot', () => {
    const items = buildRegionSelectItems(regions, ['r1', 'r3', 'gone'], ['Jakarta', 'Old Region', ''])
    expect(items.map(i => i.value)).toEqual(['r1', 'r2', 'r3', 'gone'])
    expect(items[2]).toEqual({ value: 'r3', label: 'Old Region', unavailable: true })
    expect(items[3]).toEqual({ value: 'gone', label: 'gone', unavailable: true })
  })

  it('works before the list has loaded', () => {
    expect(buildRegionSelectItems(undefined, ['r1'], ['Jakarta'])).toEqual([{ value: 'r1', label: 'Jakarta', unavailable: true }])
  })
})

describe('createRegionDetailCache', () => {
  it('loads each id once and shares a request between concurrent callers', async () => {
    const fetcher = vi.fn(async (id: string) => detail(id))
    const cache = createRegionDetailCache(fetcher)
    await Promise.all([cache.load('r1'), cache.load('r1'), cache.loadMany(['r1', 'r2', 'r2'])])
    expect(fetcher).toHaveBeenCalledTimes(2)
    expect(cache.state.r1).toMatchObject({ status: 'loaded', error: null })
    expect(cache.state.r2?.region?.name).toBe('Region r2')
    await cache.loadMany(['r1', 'r2'])
    expect(fetcher).toHaveBeenCalledTimes(2)
  })

  it('shows loading while the request runs', async () => {
    let resolve!: (d: RegionDetail) => void
    const cache = createRegionDetailCache(() => new Promise<RegionDetail>((r) => {
      resolve = r
    }))
    const p = cache.load('r1')
    expect(cache.state.r1?.status).toBe('loading')
    resolve(detail('r1'))
    await p
    expect(cache.state.r1?.status).toBe('loaded')
  })

  it('keeps a failed id failed until a forced retry', async () => {
    const fetcher = vi.fn()
      .mockRejectedValueOnce(Object.assign(new Error('nf'), { statusCode: 404 }))
      .mockResolvedValueOnce(detail('r1'))
    const state: Record<string, RegionDetailState> = {}
    const cache = createRegionDetailCache(fetcher, state)
    await cache.load('r1')
    expect(state.r1).toMatchObject({ status: 'error', region: null })
    expect((state.r1?.error as { statusCode: number }).statusCode).toBe(404)
    // A re-render does not loop on a broken region
    await cache.load('r1')
    expect(fetcher).toHaveBeenCalledTimes(1)
    await cache.load('r1', { force: true })
    expect(fetcher).toHaveBeenCalledTimes(2)
    expect(state.r1?.status).toBe('loaded')
  })

  it('ignores blank ids and clears its state', async () => {
    const fetcher = vi.fn(async (id: string) => detail(id))
    const cache = createRegionDetailCache(fetcher)
    await cache.load('  ')
    await cache.loadMany([''])
    expect(fetcher).not.toHaveBeenCalled()
    await cache.load('r1')
    cache.clear()
    expect(cache.state).toEqual({})
  })
})

describe('panel helpers', () => {
  it('starts collapsed only for long region lists', () => {
    expect(isRegionPanelLong(0)).toBe(false)
    expect(isRegionPanelLong(REGION_PANEL_EXPANDED_MAX)).toBe(false)
    expect(isRegionPanelLong(REGION_PANEL_EXPANDED_MAX + 1)).toBe(true)
  })

  it('formats a branch location without blanks, repeats or a redundant Indonesia', () => {
    expect(branchLocationLabel({ city: 'Kota Surabaya', province: 'Jawa Timur', country: 'Indonesia' })).toBe('Kota Surabaya, Jawa Timur')
    expect(branchLocationLabel({ city: 'Singapore', province: '', country: 'Singapore' })).toBe('Singapore')
    expect(branchLocationLabel({ city: null, province: null, country: null })).toBe('')
  })
})
