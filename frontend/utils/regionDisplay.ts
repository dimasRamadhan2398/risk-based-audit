/**
 * Regions on PKAT rows and RKA rows (docs/region-master-plan.md sections 4 and 6).
 *
 * A PKAT activity row stores `regionIds` (sent) and `regionNames` (a display snapshot written by the
 * server, same order as `regionIds`, never sent as authoritative). The RKA shows, per row, each
 * region's name, head and branches, read live from master-service GET /regions/:id.
 *
 * Plain TS (no Nuxt imports) so it can be unit tested.
 */
import type { Region, RegionDetail } from '~/types/master'

/** Trimmed, non-empty, de-duplicated ids in their original order. */
export const normalizeRegionIds = (ids: unknown): string[] => {
  if (!Array.isArray(ids)) return []
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of ids) {
    if (typeof raw !== 'string' && typeof raw !== 'number') continue
    const id = String(raw).trim()
    if (!id || seen.has(id)) continue
    seen.add(id)
    out.push(id)
  }
  return out
}

/** Server snapshot names as strings (no de-duplication: they are aligned with regionIds by index). */
export const normalizeRegionNames = (names: unknown): string[] =>
  Array.isArray(names) ? names.map(n => (n === null || n === undefined ? '' : String(n).trim())) : []

/**
 * Display name per region id: the server snapshot (same index) first, then a live lookup (e.g. the
 * loaded region list), then the id itself, so a row never shows an empty chip.
 */
export const regionDisplayNames = (
  ids: string[] | null | undefined,
  names: string[] | null | undefined,
  lookup?: ReadonlyMap<string, string>
): string[] => {
  const raw = Array.isArray(ids) ? ids : []
  const snap = Array.isArray(names) ? names : []
  return raw.map((id, i) => snap[i]?.trim() || lookup?.get(id) || id)
}

/** Distinct region names over several rows (first occurrence order). */
export const distinctRegionNames = (
  rows: ReadonlyArray<{ regionIds?: string[] | null, regionNames?: string[] | null }> | null | undefined,
  lookup?: ReadonlyMap<string, string>
): string[] => {
  const seen = new Set<string>()
  const out: string[] = []
  for (const row of rows || []) {
    const ids = normalizeRegionIds(row?.regionIds)
    // Older rows may carry names without ids; show them too
    const labels = ids.length ? regionDisplayNames(ids, row?.regionNames, lookup) : normalizeRegionNames(row?.regionNames).filter(Boolean)
    for (const label of labels) {
      if (seen.has(label)) continue
      seen.add(label)
      out.push(label)
    }
  }
  return out
}

export interface RegionSelectItem {
  value: string
  label: string
  /** DOMESTIC / INTERNATIONAL, when known. */
  scope?: string
  /** Selected on the row but no longer in the active list (inactive or deleted). Saving keeps it only if the server still accepts it. */
  unavailable?: boolean
}

/**
 * Items of a row's region multi-select: the active regions, plus any region the row already has
 * that is not in the list, so a saved selection is never dropped silently.
 */
export const buildRegionSelectItems = (
  regions: ReadonlyArray<Pick<Region, 'id' | 'name' | 'code' | 'scope' | 'is_active'>> | null | undefined,
  selectedIds: string[] | null | undefined,
  selectedNames?: string[] | null
): RegionSelectItem[] => {
  const items: RegionSelectItem[] = (regions || [])
    .filter(r => r && r.id && r.is_active !== false)
    .map(r => ({ value: r.id, label: r.code ? `${r.name} (${r.code})` : r.name, scope: r.scope }))
  const known = new Set(items.map(i => i.value))
  const ids = Array.isArray(selectedIds) ? selectedIds : []
  const names = Array.isArray(selectedNames) ? selectedNames : []
  ids.forEach((id, i) => {
    if (!id || known.has(id)) return
    known.add(id)
    items.push({ value: id, label: names[i]?.trim() || id, unavailable: true })
  })
  return items
}

// ---------------------------------------------------------------------------
// Region detail cache (RKA region panel)
// ---------------------------------------------------------------------------

export type RegionDetailStatus = 'loading' | 'loaded' | 'error'

export interface RegionDetailState {
  status: RegionDetailStatus
  region: RegionDetail | null
  /** The raw error of the last failed load (status 'error'). */
  error: unknown
}

/**
 * Loads GET /regions/:id once per id and keeps the result in `state` (pass a reactive object to
 * render from it). Concurrent loads of one id share a request. A failed id stays failed until
 * `load(id, { force: true })` (the retry button), so a re-render never loops on a broken region.
 */
export const createRegionDetailCache = (
  fetcher: (id: string) => Promise<RegionDetail>,
  state: Record<string, RegionDetailState> = {}
) => {
  const inflight = new Map<string, Promise<void>>()

  const load = (id: string, opts: { force?: boolean } = {}): Promise<void> => {
    const key = String(id || '').trim()
    if (!key) return Promise.resolve()
    const pending = inflight.get(key)
    if (pending) return pending
    if (state[key] && !opts.force) return Promise.resolve()

    state[key] = { status: 'loading', region: state[key]?.region ?? null, error: null }
    const p = fetcher(key)
      .then((region) => {
        state[key] = { status: 'loaded', region, error: null }
      })
      .catch((error: unknown) => {
        state[key] = { status: 'error', region: null, error }
      })
      .finally(() => {
        inflight.delete(key)
      })
    inflight.set(key, p)
    return p
  }

  const loadMany = (ids: unknown, opts: { force?: boolean } = {}) =>
    Promise.all(normalizeRegionIds(ids).map(id => load(id, opts))).then(() => undefined)

  const clear = () => {
    for (const key of Object.keys(state)) Reflect.deleteProperty(state, key)
    inflight.clear()
  }

  return { state, load, loadMany, clear }
}

/** Branches shown before "show all" in the RKA region panel. */
export const REGION_BRANCH_PREVIEW = 5
/** The panel starts collapsed when a row has more regions than this. */
export const REGION_PANEL_EXPANDED_MAX = 2

/** Whether the panel of a row with this many regions starts collapsed (long branch lists are cut per region). */
export const isRegionPanelLong = (regionCount: number) => regionCount > REGION_PANEL_EXPANDED_MAX

/** "Kota Surabaya, Jawa Timur" / "Singapore": city, province and country without blanks or repeats. */
export const branchLocationLabel = (b: { city?: string | null, province?: string | null, country?: string | null }) => {
  const parts = [b.city, b.province, b.country].map(p => (p || '').trim()).filter(Boolean)
  // Domestic branches: the country adds nothing next to a province
  if (parts.length === 3 && /^indonesia$/i.test(parts[2]!)) parts.pop()
  return [...new Set(parts)].join(', ')
}
