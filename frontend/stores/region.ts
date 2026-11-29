// Region Store - Pinia State Management
//
// Region master data (docs/region-master-plan.md): a region groups branches
// (locations) and has an optional head. GET /regions is a flat list filtered
// server-side by scope and q; there is no pagination, so paging is client-side.
import { defineStore } from 'pinia'
import { ref, reactive, computed } from 'vue'
import type { TableColumn } from '@nuxt/ui'
import type { Region, RegionDetail, RegionScope } from '~/types/master'
import { getUserErrorMessage } from '~/utils/error'
import { useI18n } from '~/composables/useI18n'
import { useRegionApi } from '~/composables/useRegionApi'
import {
  buildCreateRegionPayload,
  buildUpdateRegionPayload,
  emptyRegionForm,
  regionToForm,
  validateRegionForm,
  type RegionFormState
} from '~/utils/region'

export const useRegionStore = defineStore('region', () => {
  // ============= State =============
  const regions = ref<Region[]>([])
  const loading = ref(false)
  const errorMsg = ref('')
  const deleteError = ref('')
  const { t } = useI18n()

  // Filters (sent to GET /regions)
  const search = ref('')
  /** '' = all scopes */
  const scopeFilter = ref<RegionScope | ''>('')

  // Form modal
  const showModal = ref(false)
  const isEditing = ref(false)
  const editingId = ref<string | null>(null)
  /** The row being edited, to send only changed fields on PUT. */
  const editingOriginal = ref<Region | null>(null)
  const saving = ref(false)
  const formError = ref('')
  const form = reactive<RegionFormState>(emptyRegionForm())

  // Detail modal
  const showDetail = ref(false)
  const detail = ref<RegionDetail | null>(null)
  const detailLoading = ref(false)
  const detailError = ref('')

  // Table Columns
  const columns = computed<TableColumn<Region>[]>(() => [
    { accessorKey: 'code', header: t('masterData.region.columns.code') },
    { accessorKey: 'name', header: t('masterData.region.columns.name') },
    { accessorKey: 'scope', header: t('masterData.region.columns.scope') },
    { accessorKey: 'head_employee_name', header: t('masterData.region.columns.head') },
    { accessorKey: 'branch_count', header: t('masterData.region.columns.branches') },
    { accessorKey: 'is_active', header: t('masterData.region.columns.status') },
    { accessorKey: 'actions', header: t('common.columns.actions') }
  ])

  // ============= Getters =============
  const total = computed(() => regions.value.length)
  const hasFilters = computed(() => !!search.value.trim() || !!scopeFilter.value)

  // ============= Actions =============

  const fetchRegions = async () => {
    loading.value = true
    errorMsg.value = ''

    try {
      const api = useRegionApi()
      regions.value = await api.getRegions({
        scope: scopeFilter.value || undefined,
        q: search.value.trim() || undefined
      })
    } catch (error) {
      console.error('Failed to fetch regions:', error)
      errorMsg.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.region.errors.fetch' })
      regions.value = []
    } finally {
      loading.value = false
    }
  }

  const createRegion = async (): Promise<boolean> => {
    saving.value = true
    formError.value = ''

    try {
      await useRegionApi().createRegion(buildCreateRegionPayload(form))
      await fetchRegions()
      return true
    } catch (error) {
      console.error('Failed to create region:', error)
      formError.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.region.errors.create' })
      return false
    } finally {
      saving.value = false
    }
  }

  const updateRegion = async (id: string): Promise<boolean> => {
    const original = editingOriginal.value
    if (!original) return false

    const payload = buildUpdateRegionPayload(form, original)
    // Nothing changed: no request, just close.
    if (Object.keys(payload).length === 0) return true

    saving.value = true
    formError.value = ''

    try {
      await useRegionApi().updateRegion(id, payload)
      await fetchRegions()
      return true
    } catch (error) {
      console.error('Failed to update region:', error)
      formError.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.region.errors.update' })
      return false
    } finally {
      saving.value = false
    }
  }

  /**
   * Delete failures (e.g. 409 REGION_IN_USE, mapped in errors.codes) go to
   * deleteError, not errorMsg, so the list stays visible; the table toasts it.
   */
  const deleteRegion = async (id: string): Promise<boolean> => {
    deleteError.value = ''

    try {
      await useRegionApi().deleteRegion(id)
      await fetchRegions()
      return true
    } catch (error) {
      console.error('Failed to delete region:', error)
      deleteError.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.region.errors.delete' })
      return false
    }
  }

  // ============= UI Actions =============

  const resetForm = () => {
    Object.assign(form, emptyRegionForm())
    formError.value = ''
  }

  const openCreateModal = () => {
    isEditing.value = false
    editingId.value = null
    editingOriginal.value = null
    resetForm()
    showModal.value = true
  }

  const handleEdit = (region: Region) => {
    isEditing.value = true
    editingId.value = region.id
    editingOriginal.value = { ...region }
    Object.assign(form, regionToForm(region))
    formError.value = ''
    showModal.value = true
  }

  const closeModal = () => {
    showModal.value = false
    isEditing.value = false
    editingId.value = null
    editingOriginal.value = null
    resetForm()
  }

  const handleSubmit = async (): Promise<boolean> => {
    const invalidKey = validateRegionForm(form)
    if (invalidKey) {
      formError.value = t(invalidKey)
      return false
    }

    const success = isEditing.value && editingId.value
      ? await updateRegion(editingId.value)
      : await createRegion()

    if (success) closeModal()
    return success
  }

  const handleDelete = async (region: Region): Promise<boolean> => {
    deleteError.value = ''
    const confirmed = await useGlobalModalStore().confirmDelete({
      description: t('masterData.region.deleteConfirm', { name: region.name })
    })
    if (!confirmed) return false

    return await deleteRegion(region.id)
  }

  /** Open the detail modal and load head + branches from GET /regions/:id. */
  const openDetail = async (region: Region) => {
    showDetail.value = true
    detailError.value = ''
    // Show the list row right away; branches arrive with the detail call.
    detail.value = { ...region, branches: [] }
    detailLoading.value = true

    try {
      const loaded = await useRegionApi().getRegion(region.id)
      // Ignore a late answer for a region the user already closed or switched from.
      if (showDetail.value && detail.value?.id === region.id) detail.value = loaded
    } catch (error) {
      console.error('Failed to fetch region detail:', error)
      if (detail.value?.id === region.id) {
        detailError.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.region.errors.fetchDetail' })
      }
    } finally {
      if (detail.value?.id === region.id) detailLoading.value = false
    }
  }

  const closeDetail = () => {
    showDetail.value = false
    detail.value = null
    detailError.value = ''
    detailLoading.value = false
  }

  const setSearch = (value: string) => {
    search.value = value
    return fetchRegions()
  }

  const setScopeFilter = (value: RegionScope | '' | null | undefined) => {
    scopeFilter.value = value || ''
    return fetchRegions()
  }

  // ============= Return =============
  return {
    // State
    regions,
    loading,
    errorMsg,
    deleteError,
    search,
    scopeFilter,
    showModal,
    isEditing,
    editingId,
    saving,
    formError,
    form,
    showDetail,
    detail,
    detailLoading,
    detailError,
    columns,

    // Getters
    total,
    hasFilters,

    // Actions
    fetchRegions,
    createRegion,
    updateRegion,
    deleteRegion,
    openCreateModal,
    handleEdit,
    handleDelete,
    closeModal,
    handleSubmit,
    resetForm,
    openDetail,
    closeDetail,
    setSearch,
    setScopeFilter
  }
})
