// Linked country -> province -> kabupaten/kota pickers (components/master/RegionNameFields.vue).
//
// The model refs hold the canonical NAMES the backend stores. Values are only
// changed by the select* handlers, i.e. by a user's pick: loading the lists or
// opening a record for edit never rewrites them, and a saved value that is not
// in the list stays visible as an extra "(saved value)" item. Province and city
// are pickers only for Indonesia (or an empty country, as on the backend);
// otherwise, or when a list cannot be loaded, they are free text.
import { computed, reactive, ref, type Ref } from 'vue'
import type { ReferenceCountry, ReferenceProvince, ReferenceRegency } from '~/types/reference'
import { useReferenceApi } from '~/composables/useReferenceApi'
import { useI18n } from '~/composables/useI18n'
import {
  afterCountryChange,
  afterProvinceChange,
  buildCityItems,
  buildCountryItems,
  buildProvinceItems,
  findProvince,
  isIndonesiaCountry,
  provinceForCity,
  regenciesOf
} from '~/utils/referenceRegion'

export interface RegionNameModel {
  /** Omit when the record has no country (employee residence: always Indonesia). */
  country?: Ref<string | null | undefined>
  province: Ref<string | null | undefined>
  city: Ref<string | null | undefined>
}

interface ListStatus {
  loading: boolean
  failed: boolean
}

type FieldMode = 'select' | 'text'

const text = (value: string | null | undefined) => String(value ?? '')

export const useRegionNameFields = (model: RegionNameModel) => {
  const { t, locale } = useI18n()
  const api = useReferenceApi()

  const provinces = ref<ReferenceProvince[]>([])
  const regencies = ref<ReferenceRegency[]>([])
  const countries = ref<ReferenceCountry[]>([])
  const status = reactive<Record<'provinces' | 'regencies' | 'countries', ListStatus>>({
    provinces: { loading: false, failed: false },
    regencies: { loading: false, failed: false },
    countries: { loading: false, failed: false }
  })

  /** An empty list counts as a failure: nothing could be picked from it. */
  const loadList = async <T>(target: Ref<T[]>, state: ListStatus, fetcher: () => Promise<T[]>) => {
    state.loading = true
    state.failed = false
    try {
      target.value = await fetcher()
      state.failed = target.value.length === 0
    } catch (error) {
      console.error('Failed to load reference data:', error)
      target.value = []
      state.failed = true
    } finally {
      state.loading = false
    }
  }

  /** Load (or reload after a failure) the lists. Never throws. */
  const load = async () => {
    await Promise.all([
      loadList(provinces, status.provinces, api.getProvinces),
      loadList(regencies, status.regencies, api.getRegencies),
      model.country ? loadList(countries, status.countries, api.getCountries) : Promise.resolve()
    ])
  }

  const savedLabel = (value: string) => t('masterData.referenceRegion.savedValue', { value })
  /** Mark unlisted values only once the list is there (not while loading). */
  const formatFor = (loaded: boolean) => (loaded ? savedLabel : undefined)

  const hasCountry = !!model.country
  const isIndonesia = computed(() => !model.country || isIndonesiaCountry(model.country.value, countries.value))

  const countryMode = computed<FieldMode>(() => (status.countries.failed ? 'text' : 'select'))
  const provinceMode = computed<FieldMode>(() => (isIndonesia.value && !status.provinces.failed ? 'select' : 'text'))
  const cityMode = computed<FieldMode>(() => (isIndonesia.value && !status.regencies.failed ? 'select' : 'text'))

  /** The chosen province when it resolves (lenient, as the backend). */
  const selectedProvince = computed(() => findProvince(provinces.value, model.province.value))

  const countryItems = computed(() =>
    buildCountryItems(countries.value, model.country?.value, locale.value, formatFor(countries.value.length > 0)))
  const provinceItems = computed(() =>
    buildProvinceItems(provinces.value, model.province.value, formatFor(provinces.value.length > 0)))
  const cityItems = computed(() =>
    buildCityItems(
      regencies.value,
      provinces.value,
      selectedProvince.value?.code,
      model.city.value,
      formatFor(regencies.value.length > 0)
    ))

  // Saved values that are not in the list: kept as they are unless changed.
  const countryIsUnlisted = computed(() => {
    const value = text(model.country?.value)
    return !!value.trim() && countries.value.length > 0
      && !countries.value.some(c => c.name_en === value || c.name_id === value)
  })
  const provinceIsUnlisted = computed(() => {
    const value = text(model.province.value)
    return !!value.trim() && provinces.value.length > 0 && !provinces.value.some(p => p.name === value)
  })
  const cityIsUnlisted = computed(() => {
    const value = text(model.city.value)
    return !!value.trim() && regencies.value.length > 0
      && !regenciesOf(regencies.value, selectedProvince.value?.code).some(r => r.name === value)
  })

  // ============= User picks =============

  /** Another country: the province and city of the previous one are cleared. */
  const selectCountry = (value: string | null | undefined) => {
    if (!model.country) return
    const next = text(value)
    const previous = text(model.country.value)
    if (next === previous) return
    const kept = afterCountryChange(previous, next, {
      province: text(model.province.value),
      city: text(model.city.value)
    }, countries.value)
    model.country.value = next
    model.province.value = kept.province
    model.city.value = kept.city
  }

  /** Another province: a city outside it is cleared (or a short name completed). */
  const selectProvince = (value: string | null | undefined) => {
    const next = text(value)
    const previous = text(model.province.value)
    if (next === previous) return
    model.city.value = afterProvinceChange(previous, next, model.city.value, provinces.value, regencies.value)
    model.province.value = next
  }

  /** A city picked without a province fills in its province. */
  const selectCity = (value: string | null | undefined) => {
    const next = text(value)
    model.city.value = next
    model.province.value = provinceForCity(model.province.value, next, provinces.value, regencies.value)
  }

  return {
    hasCountry,
    isIndonesia,
    status,
    countryMode,
    provinceMode,
    cityMode,
    selectedProvince,
    countryItems,
    provinceItems,
    cityItems,
    countryIsUnlisted,
    provinceIsUnlisted,
    cityIsUnlisted,
    load,
    selectCountry,
    selectProvince,
    selectCity
  }
}
