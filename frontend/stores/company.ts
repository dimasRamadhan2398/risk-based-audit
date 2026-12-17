// Company Store - Pinia State Management
import type { TableColumn } from '@nuxt/ui'
import type {
  Company,
  CompanyFormState,
  CreateCompanyRequest,
  UpdateCompanyRequest,
  PaginationMeta,
  CompanyType
} from '~/types/master'
import { getUserErrorMessage } from '~/utils/error'
import { companyLogoFileError } from '~/utils/provisioning'
import { useI18n } from '~/composables/useI18n'
import { useAppToast } from '~/composables/useAppToast'

export const useCompanyStore = defineStore('company', () => {
  // ============= State =============
  const companies = ref<Company[]>([])
  const loading = ref(false)
  const errorMsg = ref('')
  const { t } = useI18n()

  // Modal State
  const showModal = ref(false)
  const isEditing = ref(false)
  const editingId = ref<string | null>(null)

  // Pagination State
  const pagination = ref<PaginationMeta>({
    page: 1,
    page_size: 10,
    total: 0,
    total_pages: 0
  })
  const search = ref('')

  // Company logo (optional). Saved after the company itself, see applyLogoChange.
  const logoDataUrl = ref<string | null>(null)       // new logo picked in the form
  const logoRemoved = ref(false)                     // delete the stored logo on save
  const hasStoredLogo = ref(false)                   // the company has a logo in master-service
  const logoPreviewUrl = ref<string | null>(null)    // object URL of the stored logo
  const logoError = ref<'type' | 'size' | null>(null)
  const logoDisplayUrl = computed(() => logoDataUrl.value || logoPreviewUrl.value)

  // Form State
  const form = reactive<CompanyFormState>({
    company_code: '',
    company_name: '',
    legal_name: '',
    tax_id: '',
    company_type: 'SUBSIDIARY' as CompanyType,
    parent_id: '',
    location_id: '',
    phone: '',
    email: '',
    website: '',
    is_active: true,
    established_at: ''
  })

  // Table Columns
  const columns = computed<TableColumn<Company>[]>(() => [
    { accessorKey: 'company_code', header: t('masterData.company.columns.code') },
    { accessorKey: 'company_name', header: t('masterData.company.columns.name') },
    { accessorKey: 'legal_name', header: t('masterData.company.columns.legalName') },
    { accessorKey: 'company_type', header: t('masterData.company.columns.type') },
    { accessorKey: 'tax_id', header: t('masterData.company.columns.taxId') },
    { accessorKey: 'is_active', header: t('masterData.company.columns.status') },
    { accessorKey: 'actions', header: t('common.columns.actions') }
  ])

  // ============= Getters =============
  const totalPages = computed(() => pagination.value.total_pages)
  const hasNextPage = computed(() => pagination.value.page < pagination.value.total_pages)
  const hasPrevPage = computed(() => pagination.value.page > 1)

  // ============= Actions =============

  /**
   * Fetch companies with pagination
   */
  const fetchCompanies = async () => {
    loading.value = true
    errorMsg.value = ''

    try {
      const api = useCompanyApi()
      const response = await api.getCompanies({
        page: pagination.value.page,
        page_size: pagination.value.page_size,
        search: search.value || undefined
      })

      const rows = response.companies || []
      const nextPagination = response.pagination || pagination.value
      if (rows.length === 0 && nextPagination.total > 0 && nextPagination.total_pages > 0 && pagination.value.page > nextPagination.total_pages) {
        pagination.value.page = nextPagination.total_pages
        await fetchCompanies()
        return
      }
      companies.value = rows
      pagination.value = nextPagination
    } catch (error: any) {
      console.error('Failed to fetch companies:', error)
      errorMsg.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.errors.fetchCompanies' })
      companies.value = []
    } finally {
      loading.value = false
    }
  }

  /**
   * Get single company by ID
   */
  const getCompanyById = async (id: string): Promise<Company | null> => {
    loading.value = true
    errorMsg.value = ''

    try {
      const api = useCompanyApi()
      return await api.getCompanyById(id)
    } catch (error: any) {
      console.error('Failed to fetch company:', error)
      errorMsg.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.errors.fetchCompany' })
      return null
    } finally {
      loading.value = false
    }
  }

  /**
   * Create new company
   */
  const createCompany = async (): Promise<boolean> => {
    loading.value = true
    errorMsg.value = ''

    try {
      const api = useCompanyApi()
      const payload: CreateCompanyRequest = {
        company_code: form.company_code,
        company_name: form.company_name,
        legal_name: form.legal_name || undefined,
        tax_id: form.tax_id || undefined,
        company_type: form.company_type,
        parent_id: (form.parent_id && form.parent_id !== '__none__') ? form.parent_id : undefined,
        location_id: form.location_id || undefined,
        phone: form.phone || undefined,
        email: form.email || undefined,
        website: form.website || undefined,
        is_active: form.is_active,
        established_at: form.established_at || undefined
      }

      const created = await api.createCompany(payload)
      await applyLogoChange(created.id)
      await fetchCompanies()
      try {
        useMasterOptionsStore().fetchAll(true)
      } catch {
        // ignore if store not initialized
      }
      return true
    } catch (error: any) {
      console.error('Failed to create company:', error)
      errorMsg.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.errors.createCompany' })
      return false
    } finally {
      loading.value = false
    }
  }

  /**
   * Update existing company
   */
  const updateCompany = async (id: string): Promise<boolean> => {
    loading.value = true
    errorMsg.value = ''

    try {
      const api = useCompanyApi()
      const payload: UpdateCompanyRequest = {
        company_code: form.company_code || undefined,
        company_name: form.company_name || undefined,
        legal_name: form.legal_name || undefined,
        tax_id: form.tax_id || undefined,
        company_type: form.company_type || undefined,
        parent_id: (form.parent_id && form.parent_id !== '__none__') ? form.parent_id : '',
        location_id: form.location_id || undefined,
        phone: form.phone || undefined,
        email: form.email || undefined,
        website: form.website || undefined,
        is_active: form.is_active,
        established_at: form.established_at || undefined
      }

      await api.updateCompany(id, payload)
      await applyLogoChange(id)
      await fetchCompanies()
      try {
        useMasterOptionsStore().fetchAll(true)
      } catch {
        // ignore if store not initialized
      }
      return true
    } catch (error: any) {
      console.error('Failed to update company:', error)
      errorMsg.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.errors.updateCompany' })
      return false
    } finally {
      loading.value = false
    }
  }

  /**
   * Delete company
   */
  const deleteCompany = async (id: string): Promise<boolean> => {
    loading.value = true
    errorMsg.value = ''

    try {
      const api = useCompanyApi()
      await api.deleteCompany(id)
      await fetchCompanies()
      try {
        useMasterOptionsStore().fetchAll(true)
      } catch {
        // ignore if store not initialized
      }
      return true
    } catch (error: any) {
      console.error('Failed to delete company:', error)
      errorMsg.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.errors.deleteCompany' })
      return false
    } finally {
      loading.value = false
    }
  }

  // ============= UI Actions =============

  /**
   * Open modal for creating new company
   */
  const openCreateModal = () => {
    isEditing.value = false
    editingId.value = null
    resetForm()
    resetLogo()
    showModal.value = true
  }

  /**
   * Open modal for editing existing company
   */
  const handleEdit = (company: Company) => {
    isEditing.value = true
    editingId.value = company.id

    // Fill form with existing data
    form.company_code = company.company_code
    form.company_name = company.company_name
    form.legal_name = company.legal_name || ''
    form.tax_id = company.tax_id || ''
    form.company_type = company.company_type
    form.parent_id = company.parent_id || ''
    form.location_id = company.location_id || ''
    form.phone = company.phone || ''
    form.email = company.email || ''
    form.website = company.website || ''
    form.is_active = company.is_active
    form.established_at = company.established_at || ''

    resetLogo()
    hasStoredLogo.value = !!company.has_logo
    if (hasStoredLogo.value) void loadLogoPreview(company.id)

    showModal.value = true
  }

  /**
   * Close modal and reset form
   */
  const closeModal = () => {
    showModal.value = false
    isEditing.value = false
    editingId.value = null
    errorMsg.value = ''
    resetForm()
    resetLogo()
  }

  // ============= Logo =============

  const readFileAsDataUrl = (file: File) => new Promise<string>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result))
    reader.onerror = () => reject(reader.error)
    reader.readAsDataURL(file)
  })

  const revokeLogoPreview = () => {
    if (logoPreviewUrl.value) URL.revokeObjectURL(logoPreviewUrl.value)
    logoPreviewUrl.value = null
  }

  const resetLogo = () => {
    logoDataUrl.value = null
    logoRemoved.value = false
    hasStoredLogo.value = false
    logoError.value = null
    revokeLogoPreview()
  }

  const loadLogoPreview = async (id: string) => {
    try {
      const blob = await useCompanyApi().fetchCompanyLogo(id)
      if (blob) logoPreviewUrl.value = URL.createObjectURL(blob)
    } catch {
      // Preview only: the stored logo stays as it is
    }
  }

  /** Use a file the user picked. A wrong type or size sets logoError and keeps the current logo. */
  const pickLogo = async (file: File) => {
    logoError.value = companyLogoFileError(file)
    if (logoError.value) return
    logoDataUrl.value = await readFileAsDataUrl(file)
    logoRemoved.value = false
  }

  /** Remove the logo: the stored one is deleted on save; a picked one is dropped. */
  const removeLogo = () => {
    logoDataUrl.value = null
    logoError.value = null
    logoRemoved.value = hasStoredLogo.value
    hasStoredLogo.value = false
    revokeLogoPreview()
  }

  /** Runs after the company is saved (it needs the company id). */
  const applyLogoChange = async (companyId: string) => {
    const api = useCompanyApi()
    if (logoDataUrl.value) {
      await api.setCompanyLogo(companyId, logoDataUrl.value)
    } else if (logoRemoved.value) {
      await api.deleteCompanyLogo(companyId)
    }
    logoDataUrl.value = null
    logoRemoved.value = false
  }

  /**
   * Reset form to default values
   */
  const resetForm = () => {
    form.company_code = ''
    form.company_name = ''
    form.legal_name = ''
    form.tax_id = ''
    form.company_type = 'SUBSIDIARY'
    form.parent_id = ''
    form.location_id = ''
    form.phone = ''
    form.email = ''
    form.website = ''
    form.is_active = true
    form.established_at = ''
  }

  /**
   * Handle form submit
   */
  const handleSubmit = async () => {
    // Validation
    if (!form.company_code.trim()) {
      errorMsg.value = t('masterData.validation.companyCodeRequired')
      return
    }
    if (!form.company_name.trim()) {
      errorMsg.value = t('masterData.validation.companyNameRequired')
      return
    }
    if (!form.company_type) {
      errorMsg.value = t('masterData.validation.companyTypeRequired')
      return
    }

    try {
      if (isEditing.value && editingId.value) {
        const success = await updateCompany(editingId.value)
        if (success) {
          useAppToast().success(t('masterData.company.messages.updated'))
          closeModal()
        }
      } else {
        const success = await createCompany()
        if (success) {
          useAppToast().success(t('masterData.company.messages.created'))
          closeModal()
        }
      }
    } catch {
      // Error already handled in create/update
    }
  }

  /**
   * Handle delete with confirmation
   */
  const handleDelete = async (company: Company) => {
    if (!await useGlobalModalStore().confirmDelete({ description: t('masterData.company.messages.deleteConfirm', { name: company.company_name }) })) {
      return
    }

    const success = await deleteCompany(company.id)
    if (success) {
      useAppToast().success(t('masterData.company.messages.deleted'))
    }
  }

  /**
   * Pagination controls
   */
  const setPage = (page: number) => {
    pagination.value.page = page
    fetchCompanies()
  }

  const setPageSize = (size: number) => {
    pagination.value.page_size = size
    pagination.value.page = 1
    fetchCompanies()
  }

  const setSearch = (value: string) => {
    search.value = value
    pagination.value.page = 1
    fetchCompanies()
  }

  const nextPage = () => {
    if (hasNextPage.value) {
      setPage(pagination.value.page + 1)
    }
  }

  const prevPage = () => {
    if (hasPrevPage.value) {
      setPage(pagination.value.page - 1)
    }
  }

  // ============= Return =============
  return {
    // State
    companies,
    loading,
    errorMsg,
    showModal,
    isEditing,
    editingId,
    pagination,
    search,
    form,
    columns,
    logoDisplayUrl,
    logoError,
    hasStoredLogo,

    // Logo actions
    pickLogo,
    removeLogo,

    // Getters
    totalPages,
    hasNextPage,
    hasPrevPage,

    // Actions
    fetchCompanies,
    getCompanyById,
    createCompany,
    updateCompany,
    deleteCompany,
    openCreateModal,
    handleEdit,
    handleDelete,
    closeModal,
    handleSubmit,
    resetForm,
    setPage,
    setPageSize,
    setSearch,
    nextPage,
    prevPage
  }
})
