// Department Store - Pinia State Management
import type { TableColumn } from '@nuxt/ui'
import type {
  Department,
  DepartmentFormState,
  CreateDepartmentRequest,
  UpdateDepartmentRequest,
  PaginationMeta
} from '~/types/master'
import { getUserErrorMessage } from '~/utils/error'
import { useI18n } from '~/composables/useI18n'
import { useAppToast } from '~/composables/useAppToast'

export const useDepartmentStore = defineStore('department', () => {
  // ============= State =============
  const departments = ref<Department[]>([])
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

  // Form State
  const form = reactive<DepartmentFormState>({
    department_code: '',
    department_name: '',
    department_description: '',
    pic_id: '',
    level: 1,
    company_id: '',
    business_unit_id: '',
    is_active: true
  })

  // Table Columns
  const columns = computed<TableColumn<Department>[]>(() => [
    { accessorKey: 'department_code', header: t('masterData.department.columns.code') },
    { accessorKey: 'department_name', header: t('masterData.department.columns.name') },
    { accessorKey: 'company_id', header: t('masterData.department.columns.company') },
    { accessorKey: 'department_description', header: t('masterData.department.columns.description') },
    { accessorKey: 'level', header: t('masterData.department.columns.level') },
    { accessorKey: 'is_active', header: t('masterData.department.columns.status') },
    { accessorKey: 'actions', header: t('common.columns.actions') }
  ])

  // ============= Getters =============
  const totalPages = computed(() => pagination.value.total_pages)
  const hasNextPage = computed(() => pagination.value.page < pagination.value.total_pages)
  const hasPrevPage = computed(() => pagination.value.page > 1)

  // ============= Actions =============

  /**
   * Fetch departments with pagination
   */
  const fetchDepartments = async () => {
    loading.value = true
    errorMsg.value = ''

    try {
      const api = useDepartmentApi()
      const response = await api.getDepartments({
        page: pagination.value.page,
        page_size: pagination.value.page_size,
        search: search.value || undefined
      })

      const rows = response.departments || []
      const nextPagination = response.pagination || pagination.value
      if (rows.length === 0 && nextPagination.total > 0 && nextPagination.total_pages > 0 && pagination.value.page > nextPagination.total_pages) {
        pagination.value.page = nextPagination.total_pages
        await fetchDepartments()
        return
      }
      departments.value = rows
      pagination.value = nextPagination
    } catch (error: any) {
      console.error('Failed to fetch departments:', error)
      errorMsg.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.errors.fetchDepartments' })
      departments.value = []
    } finally {
      loading.value = false
    }
  }

  /**
   * Get single department by ID
   */
  const getDepartmentById = async (id: string): Promise<Department | null> => {
    loading.value = true
    errorMsg.value = ''

    try {
      const api = useDepartmentApi()
      return await api.getDepartmentById(id)
    } catch (error: any) {
      console.error('Failed to fetch department:', error)
      errorMsg.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.errors.fetchDepartment' })
      return null
    } finally {
      loading.value = false
    }
  }

  /**
   * Create new department
   */
  const createDepartment = async (): Promise<boolean> => {
    loading.value = true
    errorMsg.value = ''

    try {
      const api = useDepartmentApi()
      const payload: CreateDepartmentRequest = {
        department_code: form.department_code,
        department_name: form.department_name,
        department_description: form.department_description || '',
        pic_id: (form.pic_id && form.pic_id !== '__none__') ? form.pic_id : undefined,
        level: form.level,
        company_id: form.company_id,
        business_unit_id: (form.business_unit_id && form.business_unit_id !== '__none__') ? form.business_unit_id : undefined,
        is_active: form.is_active
      }

      await api.createDepartment(payload)
      await fetchDepartments()
      return true
    } catch (error: any) {
      console.error('Failed to create department:', error)
      errorMsg.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.errors.createDepartment' })
      return false
    } finally {
      loading.value = false
    }
  }

  /**
   * Update existing department
   */
  const updateDepartment = async (id: string): Promise<boolean> => {
    loading.value = true
    errorMsg.value = ''

    try {
      const api = useDepartmentApi()
      const payload: UpdateDepartmentRequest = {
        department_name: form.department_name || undefined,
        department_description: form.department_description || undefined,
        pic_id: (form.pic_id && form.pic_id !== '__none__') ? form.pic_id : '',
        level: form.level || undefined,
        company_id: form.company_id || undefined,
        business_unit_id: (form.business_unit_id && form.business_unit_id !== '__none__') ? form.business_unit_id : '',
        is_active: form.is_active
      }

      await api.updateDepartment(id, payload)
      await fetchDepartments()
      return true
    } catch (error: any) {
      console.error('Failed to update department:', error)
      errorMsg.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.errors.updateDepartment' })
      return false
    } finally {
      loading.value = false
    }
  }

  /**
   * Delete department
   */
  const deleteDepartment = async (id: string): Promise<boolean> => {
    loading.value = true
    errorMsg.value = ''

    try {
      const api = useDepartmentApi()
      await api.deleteDepartment(id)
      await fetchDepartments()
      return true
    } catch (error: any) {
      console.error('Failed to delete department:', error)
      errorMsg.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.errors.deleteDepartment' })
      return false
    } finally {
      loading.value = false
    }
  }

  // ============= UI Actions =============

  /**
   * Open modal for creating new department
   */
  const openCreateModal = () => {
    isEditing.value = false
    editingId.value = null
    resetForm()
    showModal.value = true
  }

  /**
   * Open modal for editing existing department
   */
  const handleEdit = (department: Department) => {
    isEditing.value = true
    editingId.value = department.id

    // Fill form with existing data
    form.department_code = department.department_code
    form.department_name = department.department_name
    form.department_description = department.department_description || ''
    form.pic_id = department.pic_id || ''
    form.level = department.level
    form.company_id = department.company_id
    form.business_unit_id = department.business_unit_id || ''
    form.is_active = department.is_active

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
  }

  /**
   * Reset form to default values
   */
  const resetForm = () => {
    form.department_code = ''
    form.department_name = ''
    form.department_description = ''
    form.pic_id = ''
    form.level = 1
    form.company_id = ''
    form.business_unit_id = ''
    form.is_active = true
  }

  /**
   * Handle form submit
   */
  const handleSubmit = async () => {
    // Validation
    if (!form.department_code.trim()) {
      errorMsg.value = t('masterData.validation.departmentCodeRequired')
      return
    }
    if (!form.department_name.trim()) {
      errorMsg.value = t('masterData.validation.departmentNameRequired')
      return
    }
    if (!form.company_id.trim()) {
      errorMsg.value = 'Company is required.'
      return
    }

    try {
      if (isEditing.value && editingId.value) {
        const success = await updateDepartment(editingId.value)
        if (success) {
          useAppToast().success(t('masterData.department.messages.updated'))
          closeModal()
        }
      } else {
        const success = await createDepartment()
        if (success) {
          useAppToast().success(t('masterData.department.messages.created'))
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
  const handleDelete = async (department: Department) => {
    if (!await useGlobalModalStore().confirmDelete({ description: t('masterData.department.deleteConfirm', { name: department.department_name }) })) {
      return
    }

    const success = await deleteDepartment(department.id)
    if (success) {
      useAppToast().success(t('masterData.department.deleted'))
    }
  }

  /**
   * Pagination controls
   */
  const setPage = (page: number) => {
    pagination.value.page = page
    fetchDepartments()
  }

  const setPageSize = (size: number) => {
    pagination.value.page_size = size
    pagination.value.page = 1
    fetchDepartments()
  }

  const setSearch = (value: string) => {
    search.value = value
    pagination.value.page = 1
    fetchDepartments()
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
    departments,
    loading,
    errorMsg,
    showModal,
    isEditing,
    editingId,
    pagination,
    search,
    form,
    columns,

    // Getters
    totalPages,
    hasNextPage,
    hasPrevPage,

    // Actions
    fetchDepartments,
    getDepartmentById,
    createDepartment,
    updateDepartment,
    deleteDepartment,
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
