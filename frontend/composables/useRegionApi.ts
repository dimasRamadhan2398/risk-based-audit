// Region API Composable (docs/region-master-plan.md section 2)
//
// The bearer token is attached by plugins/api-auth.client.ts; do not add
// Authorization headers here.
import type {
  Region,
  RegionDetail,
  CreateRegionRequest,
  UpdateRegionRequest,
  RegionListQuery
} from '~/types/master'
import { getMasterServiceBaseUrl } from '~/composables/useApiUrl'

/** Unwraps the `{ success, data }` envelope (tolerates a bare body). */
const unwrap = <T>(response: unknown): T => (response && typeof response === 'object' && 'data' in response
  ? (response as { data: unknown }).data
  : response) as T

export const useRegionApi = () => {
  const getBaseUrl = () => getMasterServiceBaseUrl()

  /**
   * List regions, sorted by sort_order then name.
   * GET /api/v1/regions?scope=&is_active=&q=
   * Throws on failure so the page can show an error instead of "no regions".
   */
  const getRegions = async (query?: RegionListQuery): Promise<Region[]> => {
    const response = await $fetch<unknown>(`${getBaseUrl()}/regions`, {
      method: 'GET',
      // ofetch drops undefined values, so unset filters are omitted.
      query: {
        scope: query?.scope || undefined,
        is_active: query?.is_active === undefined ? undefined : String(query.is_active),
        q: query?.q?.trim() || undefined
      }
    })
    const data = unwrap<Region[] | { regions?: Region[] } | null>(response)
    const list = Array.isArray(data) ? data : data?.regions
    return Array.isArray(list) ? list : []
  }

  /**
   * Region plus its branches.
   * GET /api/v1/regions/:id
   */
  const getRegion = async (id: string): Promise<RegionDetail> => {
    const response = await $fetch<unknown>(`${getBaseUrl()}/regions/${encodeURIComponent(id)}`, {
      method: 'GET'
    })
    const region = unwrap<RegionDetail>(response)
    return { ...region, branches: Array.isArray(region?.branches) ? region.branches : [] }
  }

  /**
   * POST /api/v1/regions
   */
  const createRegion = async (body: CreateRegionRequest): Promise<Region> => {
    const response = await $fetch<unknown>(`${getBaseUrl()}/regions`, {
      method: 'POST',
      body
    })
    return unwrap<Region>(response)
  }

  /**
   * Partial update: send only the fields that changed.
   * PUT /api/v1/regions/:id
   */
  const updateRegion = async (id: string, body: UpdateRegionRequest): Promise<Region> => {
    const response = await $fetch<unknown>(`${getBaseUrl()}/regions/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body
    })
    return unwrap<Region>(response)
  }

  /**
   * DELETE /api/v1/regions/:id (409 REGION_IN_USE while branches reference it)
   */
  const deleteRegion = async (id: string): Promise<void> => {
    await $fetch(`${getBaseUrl()}/regions/${encodeURIComponent(id)}`, {
      method: 'DELETE'
    })
  }

  return {
    getRegions,
    getRegion,
    createRegion,
    updateRegion,
    deleteRegion
  }
}
