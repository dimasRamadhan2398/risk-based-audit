// Reference Data API Composable (master-service controllers/reference)
//
// Read-only lists of Indonesian provinces, kabupaten/kota and countries. They
// only change with a deploy, so each list is fetched once per page load and
// shared by every form; a failed request is not cached, so the next call
// retries. The bearer token is attached by plugins/api-auth.client.ts; do not
// add Authorization headers here.
import type { ReferenceCountry, ReferenceProvince, ReferenceRegency } from '~/types/reference'
import { getMasterServiceBaseUrl } from '~/composables/useApiUrl'

/** Unwraps the `{ success, data }` envelope (tolerates a bare body). */
const unwrapList = <T>(response: unknown): T[] => {
  const data = response && typeof response === 'object' && 'data' in response
    ? (response as { data: unknown }).data
    : response
  return Array.isArray(data) ? (data as T[]) : []
}

const cache = new Map<string, Promise<unknown[]>>()

const cached = <T>(path: string): Promise<T[]> => {
  let pending = cache.get(path)
  if (!pending) {
    pending = $fetch<unknown>(`${getMasterServiceBaseUrl()}/reference/${path}`, { method: 'GET' })
      .then(response => unwrapList<T>(response))
    pending.catch(() => cache.delete(path))
    cache.set(path, pending)
  }
  return pending as Promise<T[]>
}

/** Forget the cached lists (tests). */
export const resetReferenceCache = () => cache.clear()

export const useReferenceApi = () => {
  /** Active provinces in code order. GET /reference/provinces */
  const getProvinces = () => cached<ReferenceProvince>('provinces')

  /**
   * All active kabupaten/kota (514) with their province_code, so a province's
   * list is filtered client-side without another request.
   * GET /reference/regencies
   */
  const getRegencies = () => cached<ReferenceRegency>('regencies')

  /** Active countries (249). GET /reference/countries */
  const getCountries = () => cached<ReferenceCountry>('countries')

  return {
    getProvinces,
    getRegencies,
    getCountries
  }
}
