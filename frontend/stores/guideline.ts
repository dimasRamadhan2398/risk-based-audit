import type { TableColumn } from '@nuxt/ui'
import { defineStore } from 'pinia'
import { ref, reactive, computed } from 'vue'
import { useToastNotification } from '~/components/shared/ToastNotification.vue'
import { useI18n } from '~/composables/useI18n'
import { extractErrorMessage } from '~/utils/error'
import { getAuditServiceBaseUrl } from '~/composables/useApiUrl'

export interface AuditGuideline {
  id: string
  name: string
  status: string // "Aktif" | "Sedang Diperbarui"
  effective_date: string // "YYYY-MM"
  file_url: string
  file_name: string
  file_size: number
  created_at?: string
  updated_at?: string
}

export const useGuidelineStore = defineStore('guideline', () => {
  const defaultGuidelines: AuditGuideline[] = [
    {
      id: '1',
      name: 'Pedoman Audit Berbasis Risiko (Risk-Based Audit)',
      status: 'Aktif',
      effective_date: '2026-01',
      file_url: '#',
      file_name: 'Pedoman_Audit_Berbasis_Risiko_2026.pdf',
      file_size: 3270000,
    },
    {
      id: '2',
      name: 'Pedoman Pengujian Pengendalian Internal COSO',
      status: 'Aktif',
      effective_date: '2025-11',
      file_url: '#',
      file_name: 'Pedoman_Evaluasi_COSO_2025.pdf',
      file_size: 2150000,
    }
  ]

  const guidelines = ref<AuditGuideline[]>([...defaultGuidelines])
  const loading = ref(false)
  const errorMsg = ref('')
  const toast = useToastNotification()
  const { t } = useI18n()

  // Pagination State
  const pagination = ref({
    page: 1,
    page_size: 20,
    total: 0,
    total_pages: 0
  })

  // Modal & Form State
  const showModal = ref(false)
  const isEditing = ref(false)
  const editingId = ref<string | null>(null)

  const columns = computed<(TableColumn<AuditGuideline> & { class?: string, thClass?: string, tdClass?: string })[]>(() => [
    { accessorKey: 'no', header: t('auditCharter.guideline.columns.no'), class: 'w-16 whitespace-nowrap text-center' },
    { accessorKey: 'name', header: t('auditCharter.guideline.columns.name'), class: 'w-[130px] min-w-[130px] max-w-[130px] sm:w-[220px] sm:min-w-[220px] sm:max-w-[220px] whitespace-normal break-words sticky left-0 border-r border-[var(--border-main)] shadow-[2px_0_4px_-2px_rgba(0,0,0,0.15)]', thClass: 'z-20 !bg-[var(--bg-surface)]', tdClass: 'z-10 bg-[var(--bg-main)]' },
    { accessorKey: 'status', header: t('auditCharter.guideline.columns.status'), class: 'w-32 whitespace-nowrap text-center' },
    { accessorKey: 'effective_date', header: t('auditCharter.guideline.columns.effectiveDate'), class: 'w-36 whitespace-nowrap text-center' },
    { accessorKey: 'file_name', header: t('auditCharter.guideline.columns.fileName'), class: 'min-w-[220px]' },
    { accessorKey: 'actions', header: t('common.columns.actions'), class: 'w-28 whitespace-nowrap text-center' }
  ])

  const form = reactive({
    name: '',
    status: 'Aktif',
    effective_date: new Date().toISOString().slice(0, 7), // "YYYY-MM"
    file: null as File | null,
    fileName: '',
    fileUrl: '',
    fileSize: 0
  })



  const fetchGuidelines = async (page?: number, pageSize?: number) => {
    if (page !== undefined) pagination.value.page = page
    if (pageSize !== undefined) pagination.value.page_size = pageSize

    loading.value = true
    errorMsg.value = ''
    try {
      const baseUrl = getAuditServiceBaseUrl()
      const authStore = useAuthStore()
      const response: any = await $fetch(
        `${baseUrl}/audit-guidelines?page=${pagination.value.page}&page_size=${pagination.value.page_size}`,
        {
          method: 'GET',
          cache: 'no-store',
          headers: {
            Authorization: `Bearer ${authStore.token}`
          }
        }
      )
      if (response && response.data && Array.isArray(response.data.items)) {
        const items = response.data.items
        const nextPagination = response.data.pagination
          ? { ...pagination.value, ...response.data.pagination }
          : pagination.value
        if (items.length === 0 && nextPagination.total > 0 && nextPagination.total_pages > 0 && pagination.value.page > nextPagination.total_pages) {
          pagination.value.page = nextPagination.total_pages
          await fetchGuidelines(nextPagination.total_pages)
          return
        }
        guidelines.value = items
        pagination.value = nextPagination
      } else {
        guidelines.value = [...defaultGuidelines]
      }
    } catch (err: any) {
      console.warn('Backend unavailable, using authentic seed guidelines fallback:', err)
      errorMsg.value = extractErrorMessage(err, t('auditCharter.toasts.guideline.loadFailed'))
      guidelines.value = [...defaultGuidelines]
    } finally {
      loading.value = false
    }
  }

  const setPage = (page: number) => {
    fetchGuidelines(page)
  }

  const setPageSize = (size: number) => {
    fetchGuidelines(1, size)
  }

  const handleFileChange = (event: Event) => {
    const target = event.target as HTMLInputElement
    const file = target.files?.[0]
    if (!file) return

    if (file.size > 10 * 1024 * 1024) {
      errorMsg.value = t('common.fileInput.tooLarge', { size: 10 })
      form.file = null
      target.value = ''
      return
    }

    errorMsg.value = ''
    form.file = file
    form.fileName = file.name
    form.fileSize = file.size
  }

  const uploadFile = async (): Promise<{ fileUrl: string; fileName: string; fileSize: number } | null> => {
    if (!form.file) return null
    try {
      const baseUrl = getAuditServiceBaseUrl()
      const authStore = useAuthStore()

      const formData = new FormData()
      formData.append('file', form.file)
      formData.append('folder', 'Auditsphere/guidelines')
      formData.append('feature_name', 'guidelines')

      const response: any = await $fetch(`${baseUrl}/media/upload`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${authStore.token}`
        },
        body: formData
      })

      if (response?.success === true && response?.data) {
        const { filePath, fileName, fileSize } = response.data

        if (!filePath) {
          throw new Error('Upload response did not contain filePath')
        }

        return {
          fileUrl: filePath,
          fileName,
          fileSize
        }
      }

      throw new Error(
        response?.error?.message || 'Invalid media upload response'
      )
    } catch (err) {
      console.error('Failed to upload file:', err)
      const detail = extractErrorMessage(err, t('auditCharter.toasts.guideline.uploadFailed'))
      errorMsg.value = detail
      toast.showError(t('auditCharter.toasts.guideline.uploadFailed'), detail)
      throw err
    }
  }

  const addGuideline = async () => {
    if (!form.file && !form.fileUrl) {
      errorMsg.value = t('auditCharter.guidelineForm.fileRequired')
      return
    }

    loading.value = true
    errorMsg.value = ''
    try {
      let fileUrl = form.fileUrl
      let fileName = form.fileName
      let fileSize = form.fileSize

      if (form.file) {
        const uploadResult = await uploadFile()
        if (uploadResult) {
          fileUrl = uploadResult.fileUrl
          fileName = uploadResult.fileName
          fileSize = uploadResult.fileSize
        }
      }

      const baseUrl = getAuditServiceBaseUrl()
      const authStore = useAuthStore()

      await $fetch(`${baseUrl}/audit-guidelines`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${authStore.token}`,
          'Content-Type': 'application/json'
        },
        body: {
          name: form.name,
          status: form.status,
          effective_date: form.effective_date,
          file_url: fileUrl,
          file_name: fileName,
          file_size: fileSize
        }
      })

      toast.showSuccess(t('auditCharter.toasts.guideline.added'))
      await fetchGuidelines()
      closeModal()
    } catch (err: any) {
      console.error('Failed to add guideline:', err)
      const detail = extractErrorMessage(err, t('auditCharter.toasts.guideline.addFailed'))
      errorMsg.value = detail
      toast.showError(t('auditCharter.toasts.guideline.addFailed'), detail)
    } finally {
      loading.value = false
    }
  }

  const updateGuideline = async () => {
    if (!editingId.value) return
    loading.value = true
    errorMsg.value = ''
    try {
      let fileUrl = form.fileUrl
      let fileName = form.fileName
      let fileSize = form.fileSize

      if (form.file) {
        const uploadResult = await uploadFile()
        if (uploadResult) {
          fileUrl = uploadResult.fileUrl
          fileName = uploadResult.fileName
          fileSize = uploadResult.fileSize
        }
      }

      const baseUrl = getAuditServiceBaseUrl()
      const authStore = useAuthStore()

      await $fetch(`${baseUrl}/audit-guidelines/${editingId.value}`, {
        method: 'PUT',
        headers: {
          Authorization: `Bearer ${authStore.token}`,
          'Content-Type': 'application/json'
        },
        body: {
          name: form.name,
          status: form.status,
          effective_date: form.effective_date,
          file_url: fileUrl,
          file_name: fileName,
          file_size: fileSize
        }
      })

      toast.showSuccess(t('auditCharter.toasts.guideline.updated'))
      await fetchGuidelines()
      closeModal()
    } catch (err: any) {
      console.error('Failed to update guideline:', err)
      const detail = extractErrorMessage(err, t('auditCharter.toasts.guideline.updateFailed'))
      errorMsg.value = detail
      toast.showError(t('auditCharter.toasts.guideline.updateFailed'), detail)
    } finally {
      loading.value = false
    }
  }

  const deleteGuideline = async (id: string) => {
    loading.value = true
    errorMsg.value = ''
    try {
      const baseUrl = getAuditServiceBaseUrl()
      const authStore = useAuthStore()

      await $fetch(`${baseUrl}/audit-guidelines/${id}`, {
        method: 'DELETE',
        headers: {
          Authorization: `Bearer ${authStore.token}`
        }
      })

      toast.showSuccess(t('auditCharter.toasts.guideline.deleted'))
      await fetchGuidelines()
    } catch (err: any) {
      console.error('Failed to delete guideline:', err)
      const detail = extractErrorMessage(err, t('auditCharter.toasts.guideline.deleteFailed'))
      errorMsg.value = detail
      toast.showError(t('auditCharter.toasts.guideline.deleteFailed'), detail)
    } finally {
      loading.value = false
    }
  }

  const handleEdit = (item: AuditGuideline) => {
    isEditing.value = true
    editingId.value = item.id
    showModal.value = true

    form.name = item.name
    form.status = item.status
    form.effective_date = item.effective_date
    form.file = null
    form.fileName = item.file_name
    form.fileUrl = item.file_url
    form.fileSize = item.file_size
    errorMsg.value = ''
  }

  const closeModal = () => {
    showModal.value = false
    isEditing.value = false
    editingId.value = null

    form.name = ''
    form.status = 'Aktif'
    form.effective_date = new Date().toISOString().slice(0, 7)
    form.file = null
    form.fileName = ''
    form.fileUrl = ''
    form.fileSize = 0
    errorMsg.value = ''
  }

  return {
    guidelines,
    loading,
    errorMsg,
    pagination,
    showModal,
    isEditing,
    columns,
    form,
    fetchGuidelines,
    setPage,
    setPageSize,
    handleFileChange,
    addGuideline,
    updateGuideline,
    deleteGuideline,
    handleEdit,
    closeModal
  }
})
