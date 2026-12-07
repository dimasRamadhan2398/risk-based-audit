// Client-side paging for lists derived from the full data set (pure helper).

export interface ClientPage<T> {
  items: T[]
  page: number
  pageSize: number
  total: number
  totalPages: number
}

// The page is clamped into 1..totalPages, so a list that shrank never shows an empty page.
export const paginateList = <T>(list: ReadonlyArray<T>, page: number, pageSize: number): ClientPage<T> => {
  const total = list.length
  const totalPages = Math.ceil(total / pageSize)
  const current = Math.min(Math.max(1, Math.floor(page) || 1), Math.max(1, totalPages))
  const start = (current - 1) * pageSize
  return { items: list.slice(start, start + pageSize), page: current, pageSize, total, totalPages }
}

export interface FetchAllCrudPagesOptions {
  params?: Record<string, string | number | boolean | undefined>
  pageSize?: number
  maxPages?: number
  cache?: RequestCache
  headers?: Record<string, string>
}

export const extractCrudPageItems = <T = any>(response: any): T[] => {
  if (response?.data && Array.isArray(response.data.items)) return response.data.items
  if (Array.isArray(response?.items)) return response.items
  if (Array.isArray(response?.data)) return response.data
  if (Array.isArray(response)) return response
  return []
}

export const extractCrudTotalPages = (response: any, fallbackPageSize = 100): number => {
  const pag = response?.data?.pagination || response?.pagination
  if (!pag || typeof pag !== 'object') return 1
  const totalPages = Number(pag.total_pages)
  if (Number.isFinite(totalPages) && totalPages > 0) return totalPages
  const total = Number(pag.total ?? pag.total_count ?? 0)
  const size = Number(pag.page_size) || fallbackPageSize
  if (total > 0 && size > 0) return Math.ceil(total / size)
  return 1
}

/**
 * Loads every page of a paginated CRUD collection (page_size up to 100) for stores that
 * filter and paginate client-side. Makes a single request when all rows fit on page 1.
 */
export const fetchAllCrudPages = async <T = any>(
  url: string,
  options: FetchAllCrudPagesOptions = {}
): Promise<T[]> => {
  const pageSize = Math.min(100, Math.max(1, options.pageSize ?? 100))
  const maxPages = Math.max(1, options.maxPages ?? 50)
  const baseParams = options.params ?? {}

  const buildFetchOptions = (page: number) => {
    const opts: Record<string, any> = {
      method: 'GET',
      params: { ...baseParams, page, page_size: pageSize }
    }
    if (options.cache) opts.cache = options.cache
    if (options.headers) opts.headers = options.headers
    return opts
  }

  const first = await $fetch<any>(url, buildFetchOptions(1))
  const firstItems = extractCrudPageItems<T>(first)
  const totalPages = Math.min(extractCrudTotalPages(first, pageSize), maxPages)
  if (totalPages <= 1) return firstItems

  const rest = await Promise.all(
    Array.from({ length: totalPages - 1 }, (_, i) =>
      $fetch<any>(url, buildFetchOptions(i + 2)).then(res => extractCrudPageItems<T>(res))
    )
  )
  return [...firstItems, ...rest.flat()]
}
