// Company API Composable
import type {
  Company,
  CreateCompanyRequest,
  UpdateCompanyRequest,
  ListCompaniesResponse
} from '~/types/master'
import { getMasterServiceBaseUrl } from '~/composables/useApiUrl'
import { useAuthStore } from '~/stores/auth'

export const useCompanyApi = () => {
  const getAuthHeaders = (): Record<string, string> => {
    const headers: Record<string, string> = {}
    try {
      const authStore = useAuthStore()
      if (authStore.token) {
        headers['Authorization'] = `Bearer ${authStore.token}`
      }
    } catch {
      // Store might not be ready yet in SSR
    }
    return headers
  }

  const getBaseUrl = () => {
    return getMasterServiceBaseUrl()
  }

  const normalizeCompany = (c: any): Company => ({
    ...c,
    company_code: c.company_code || c.code || '',
    company_name: c.company_name || c.name || '',
    code: c.code || c.company_code || '',
    name: c.name || c.company_name || ''
  })

  /**
   * Get all companies (with pagination & search)
   * GET /api/v1/companies
   */
  const getCompanies = async (params?: {
    page?: number
    page_size?: number
    search?: string
  }): Promise<ListCompaniesResponse> => {
    // Base URLs are relative (/api/v1) in production, so build the query with
    // ofetch's `query` option instead of `new URL()`, which throws on relative URLs.
    // ofetch drops undefined values, so unset params are simply omitted.
    const response = await $fetch<any>(`${getBaseUrl()}/companies`, {
      method: 'GET',
      cache: 'no-store',
      query: {
        page: params?.page || undefined,
        page_size: params?.page_size || undefined,
        search: params?.search || undefined
      }
    })

    const rawData = response.data
    const serverPagination = (!Array.isArray(rawData) && rawData?.pagination) || response.pagination
    let list: any[] = Array.isArray(rawData) ? rawData : (rawData?.companies || response.companies || [])

    // Fallback when an older backend returns the full unpaginated array:
    // filter and slice client-side so pages 2..N show distinct rows.
    if (!serverPagination && params?.search && params.search.trim()) {
      const q = params.search.toLowerCase().trim()
      list = list.filter((c: any) =>
        (c.company_name || c.name || '').toLowerCase().includes(q) ||
        (c.company_code || c.code || '').toLowerCase().includes(q) ||
        (c.legal_name || '').toLowerCase().includes(q) ||
        (c.tax_id || '').toLowerCase().includes(q)
      )
    }

    const normalized = list.map(normalizeCompany)
    const page = Math.max(1, Number(serverPagination?.page ?? params?.page) || 1)
    const pageSize = Math.max(1, Number(serverPagination?.page_size ?? params?.page_size) || 10)

    if (serverPagination) {
      const total = Number(serverPagination.total ?? normalized.length)
      const totalPages = Number(serverPagination.total_pages ?? (total > 0 ? Math.ceil(total / pageSize) : 0))
      return {
        companies: normalized,
        pagination: {
          page,
          page_size: pageSize,
          total,
          total_pages: totalPages
        }
      }
    }

    const total = normalized.length
    const totalPages = total > 0 ? Math.ceil(total / pageSize) : 0
    const safePage = totalPages > 0 ? Math.min(page, totalPages) : 1
    const start = (safePage - 1) * pageSize

    return {
      companies: normalized.slice(start, start + pageSize),
      pagination: {
        page: safePage,
        page_size: pageSize,
        total,
        total_pages: totalPages
      }
    }
  }

  /**
   * Get single company by ID
   * GET /api/v1/companies/:id
   */
  const getCompanyById = async (id: string): Promise<Company> => {
    const response = await $fetch<any>(`${getBaseUrl()}/companies/${id}`, {
      method: 'GET',
      headers: getAuthHeaders()
    })

    const raw = response.data || response
    return normalizeCompany(raw)
  }

  /**
   * Create new company
   * POST /api/v1/companies
   */
  const createCompany = async (payload: CreateCompanyRequest): Promise<Company> => {
    const response = await $fetch<any>(`${getBaseUrl()}/companies`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: payload
    })

    const raw = response.data || response
    return normalizeCompany(raw)
  }

  /**
   * Update existing company
   * PUT /api/v1/companies/:id
   */
  const updateCompany = async (id: string, payload: UpdateCompanyRequest): Promise<Company> => {
    const response = await $fetch<any>(`${getBaseUrl()}/companies/${id}`, {
      method: 'PUT',
      headers: getAuthHeaders(),
      body: payload
    })

    const raw = response.data || response
    return normalizeCompany(raw)
  }

  /**
   * Delete company
   * DELETE /api/v1/companies/:id
   */
  const deleteCompany = async (id: string): Promise<void> => {
    await $fetch(`${getBaseUrl()}/companies/${id}`, {
      method: 'DELETE',
      headers: getAuthHeaders()
    })
  }

  /**
   * Set the company logo. `logo` is a data URL (PNG or JPEG).
   * PUT /api/v1/companies/:id/logo
   */
  const setCompanyLogo = async (id: string, logo: string): Promise<void> => {
    await $fetch(`${getBaseUrl()}/companies/${id}/logo`, {
      method: 'PUT',
      headers: getAuthHeaders(),
      body: { logo }
    })
  }

  /**
   * Remove the company logo. DELETE /api/v1/companies/:id/logo
   */
  const deleteCompanyLogo = async (id: string): Promise<void> => {
    await $fetch(`${getBaseUrl()}/companies/${id}/logo`, {
      method: 'DELETE',
      headers: getAuthHeaders()
    })
  }

  /**
   * Fetch the stored logo image. Returns null when the company has none.
   * GET /api/v1/companies/:id/logo (sent with the bearer token, so not a plain <img src>)
   */
  const fetchCompanyLogo = async (id: string): Promise<Blob | null> => {
    try {
      return await $fetch<Blob>(`${getBaseUrl()}/companies/${id}/logo`, {
        method: 'GET',
        headers: getAuthHeaders(),
        responseType: 'blob'
      })
    } catch (error: any) {
      if (error?.statusCode === 404 || error?.response?.status === 404) return null
      throw error
    }
  }

  /**
   * Get all companies (no pagination - for dropdowns)
   * GET /api/v1/companies
   */
  const getAllCompanies = async (): Promise<Company[]> => {
    const response = await $fetch<any>(`${getBaseUrl()}/companies`, {
      method: 'GET',
      headers: getAuthHeaders(),
      params: { page: 1, page_size: 1000 }
    })

    const list = Array.isArray(response.data) ? response.data : (response.data?.companies || response.companies || [])
    return Array.isArray(list) ? list.map(normalizeCompany) : []
  }

  return {
    getCompanies,
    getCompanyById,
    setCompanyLogo,
    deleteCompanyLogo,
    fetchCompanyLogo,
    createCompany,
    updateCompany,
    deleteCompany,
    getAllCompanies
  }
}
