// Location (Branch) Store - Pinia State Management
//
// Branch master data: the backend serves /api/v1/locations as a flat list
// (no pagination), so search and paging are done client-side here.
import { defineStore } from 'pinia'
import { ref, reactive, computed } from 'vue'
import type { TableColumn } from '@nuxt/ui'
import type {
  Location,
  LocationFormState,
  CreateLocationRequest,
  UpdateLocationRequest,
  Region
} from '~/types/master'
import { getUserErrorMessage } from '~/utils/error'
import { useI18n } from '~/composables/useI18n'
import { useLocationApi } from '~/composables/useLocationApi'
import { useRegionApi } from '~/composables/useRegionApi'
import {
  buildRegionOptions,
  coordinateToText,
  parseCoordinate,
  regionNameForLocation
} from '~/utils/locationForm'

/**
 * The fields this form edits. The office-structure fields of LocationFormState
 * (company, parent, level, ...) are deferred and left untouched by this form.
 */
export type LocationForm = Pick<LocationFormState,
  'name' | 'address' | 'city' | 'province' | 'postal_code' | 'country'
  | 'latitude' | 'longitude' | 'is_active' | 'region_id'>

export const useLocationStore = defineStore('location', () => {
  // ============= State =============
  const locations = ref<Location[]>([])
  const loading = ref(false)
  const errorMsg = ref('')
  const { t } = useI18n()

  // Modal State
  const showModal = ref(false)
  const isEditing = ref(false)
  const editingId = ref<string | null>(null)
  /** The row being edited, to send region_id only when it changed. */
  const editingOriginal = ref<Location | null>(null)

  const search = ref('')

  // Regions for the picker and the list column (GET /regions)
  const regions = ref<Region[]>([])
  const regionsLoading = ref(false)
  const regionsError = ref('')

  // Form State
  const form = reactive<LocationForm>({
    name: '',
    address: '',
    city: '',
    province: '',
    postal_code: '',
    country: 'Indonesia',
    latitude: '',
    longitude: '',
    is_active: true,
    region_id: ''
  })

  // Table Columns
  const columns = computed<TableColumn<Location>[]>(() => [
    { accessorKey: 'name', header: t('masterData.location.columns.name') },
    { accessorKey: 'region_name', header: t('masterData.region.locationForm.column') },
    { accessorKey: 'city', header: t('masterData.location.columns.city') },
    { accessorKey: 'province', header: t('masterData.location.columns.province') },
    { accessorKey: 'address', header: t('masterData.location.columns.address') },
    { accessorKey: 'is_active', header: t('masterData.location.columns.status') },
    { accessorKey: 'actions', header: t('common.columns.actions') }
  ])

  // ============= Getters =============
  const filteredLocations = computed(() => {
    const q = search.value.trim().toLowerCase()
    if (!q) return locations.value
    return locations.value.filter((l) =>
      [l.name, l.city, l.province, l.address, regionName(l)].some((field) =>
        (field || '').toLowerCase().includes(q)
      )
    )
  })

  const total = computed(() => filteredLocations.value.length)

  /** Branch names for risk/audit filters that group by branch. */
  const branchNames = computed(() =>
    locations.value.filter((l) => l.is_active).map((l) => l.name)
  )

  /** Region picker items: active regions plus the edited row's current one. */
  const regionOptions = computed(() =>
    buildRegionOptions(
      regions.value,
      form.region_id || editingOriginal.value?.region_id,
      ` (${t('masterData.region.inactive')})`
    )
  )

  /** Region name shown in the list ('' = none). */
  const regionName = (location: Location): string => regionNameForLocation(location, regions.value)

  // ============= Actions =============

  /**
   * Load regions for the picker. Never throws: the branch form still works
   * without them; regionsError tells the user why the picker is empty.
   */
  const fetchRegionOptions = async () => {
    regionsLoading.value = true
    regionsError.value = ''
    try {
      regions.value = await useRegionApi().getRegions()
    } catch (error) {
      console.error('Failed to fetch regions:', error)
      regionsError.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.region.locationForm.loadFailed' })
      regions.value = []
    } finally {
      regionsLoading.value = false
    }
  }

  /** i18n key of a coordinate problem, or null. */
  const coordinateError = (): string | null => {
    if (parseCoordinate(form.latitude, 'latitude') === undefined) return 'masterData.region.locationForm.invalidLatitude'
    if (parseCoordinate(form.longitude, 'longitude') === undefined) return 'masterData.region.locationForm.invalidLongitude'
    return null
  }

  const fetchLocations = async () => {
    loading.value = true
    errorMsg.value = ''

    try {
      const api = useLocationApi()
      locations.value = await api.getLocations()
    } catch (error: any) {
      console.error('Failed to fetch locations:', error)
      errorMsg.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.errors.fetchLocations' })
      locations.value = []
    } finally {
      loading.value = false
    }
  }

  const createLocation = async (): Promise<boolean> => {
    loading.value = true
    errorMsg.value = ''

    try {
      const api = useLocationApi()
      const payload: CreateLocationRequest = {
        name: form.name,
        address: form.address,
        city: form.city,
        province: form.province || undefined,
        postal_code: form.postal_code || undefined,
        country: form.country || 'Indonesia',
        latitude: parseCoordinate(form.latitude, 'latitude') ?? null,
        longitude: parseCoordinate(form.longitude, 'longitude') ?? null,
        is_active: form.is_active
      }
      if (form.region_id) payload.region_id = form.region_id

      await api.createLocation(payload)
      await fetchLocations()
      return true
    } catch (error: any) {
      console.error('Failed to create location:', error)
      errorMsg.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.errors.createLocation' })
      return false
    } finally {
      loading.value = false
    }
  }

  const updateLocation = async (id: string): Promise<boolean> => {
    loading.value = true
    errorMsg.value = ''

    try {
      const api = useLocationApi()
      // The backend replaces these fields as a set, so they are always sent,
      // including the coordinates (omitting them used to erase them).
      const payload: UpdateLocationRequest = {
        name: form.name || undefined,
        address: form.address || undefined,
        city: form.city || undefined,
        province: form.province || undefined,
        postal_code: form.postal_code || undefined,
        country: form.country || undefined,
        latitude: parseCoordinate(form.latitude, 'latitude') ?? null,
        longitude: parseCoordinate(form.longitude, 'longitude') ?? null,
        is_active: form.is_active
      }
      // region_id is partial: only send it when it changed (null clears it).
      const nextRegionId = form.region_id || null
      if (nextRegionId !== (editingOriginal.value?.region_id || null)) {
        payload.region_id = nextRegionId
      }

      await api.updateLocation(id, payload)
      await fetchLocations()
      return true
    } catch (error: any) {
      console.error('Failed to update location:', error)
      errorMsg.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.errors.updateLocation' })
      return false
    } finally {
      loading.value = false
    }
  }

  const deleteLocation = async (id: string): Promise<boolean> => {
    loading.value = true
    errorMsg.value = ''

    try {
      const api = useLocationApi()
      await api.deleteLocation(id)
      await fetchLocations()
      return true
    } catch (error: any) {
      console.error('Failed to delete location:', error)
      errorMsg.value = getUserErrorMessage(error, t, { fallbackKey: 'masterData.errors.deleteLocation' })
      return false
    } finally {
      loading.value = false
    }
  }

  // ============= UI Actions =============

  const resetForm = () => {
    form.name = ''
    form.address = ''
    form.city = ''
    form.province = ''
    form.postal_code = ''
    form.country = 'Indonesia'
    form.latitude = ''
    form.longitude = ''
    form.is_active = true
    form.region_id = ''
  }

  const openCreateModal = () => {
    isEditing.value = false
    editingId.value = null
    editingOriginal.value = null
    resetForm()
    showModal.value = true
  }

  const handleEdit = (location: Location) => {
    isEditing.value = true
    editingId.value = location.id
    editingOriginal.value = { ...location }

    form.name = location.name
    form.address = location.address || ''
    form.city = location.city || ''
    form.province = location.province || ''
    form.postal_code = location.postal_code || ''
    form.country = location.country || 'Indonesia'
    form.latitude = coordinateToText(location.latitude)
    form.longitude = coordinateToText(location.longitude)
    form.is_active = location.is_active
    form.region_id = location.region_id || ''

    showModal.value = true
  }

  const closeModal = () => {
    showModal.value = false
    isEditing.value = false
    editingId.value = null
    editingOriginal.value = null
    errorMsg.value = ''
    resetForm()
  }

  const handleSubmit = async (): Promise<boolean> => {
    if (!form.name.trim()) {
      errorMsg.value = t('masterData.validation.locationNameRequired')
      return false
    }
    if (!form.address.trim()) {
      errorMsg.value = t('masterData.validation.locationAddressRequired')
      return false
    }
    if (!form.city.trim()) {
      errorMsg.value = t('masterData.validation.locationCityRequired')
      return false
    }
    const invalidCoordinate = coordinateError()
    if (invalidCoordinate) {
      errorMsg.value = t(invalidCoordinate)
      return false
    }

    const success = isEditing.value && editingId.value
      ? await updateLocation(editingId.value)
      : await createLocation()

    if (success) closeModal()
    return success
  }

  const handleDelete = async (location: Location): Promise<boolean> => {
    const confirmed = await useGlobalModalStore().confirmDelete({
      description: t('masterData.location.deleteConfirm', { name: location.name })
    })
    if (!confirmed) return false

    return await deleteLocation(location.id)
  }

  const setSearch = (value: string) => {
    search.value = value
  }

  // ============= Return =============
  return {
    // State
    locations,
    loading,
    errorMsg,
    showModal,
    isEditing,
    editingId,
    search,
    form,
    columns,
    regions,
    regionsLoading,
    regionsError,

    // Getters
    filteredLocations,
    total,
    branchNames,
    regionOptions,
    regionName,

    // Actions
    fetchLocations,
    fetchRegionOptions,
    createLocation,
    updateLocation,
    deleteLocation,
    openCreateModal,
    handleEdit,
    handleDelete,
    closeModal,
    handleSubmit,
    resetForm,
    setSearch
  }
})
