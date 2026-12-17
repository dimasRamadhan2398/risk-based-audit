<template>
  <!-- Several roots on purpose: each field is a cell of the parent form's grid. -->
  <UFormField
    v-if="hasCountry"
    :label="countryLabel"
    size="lg"
  >
    <USelectMenu
      v-if="countryMode === 'select'"
      :model-value="country || undefined"
      :items="countryItems"
      value-key="value"
      :filter-fields="['label', 'description']"
      :loading="status.countries.loading"
      :placeholder="t('masterData.referenceRegion.countryPlaceholder')"
      :search-input="{ placeholder: t('masterData.referenceRegion.searchPlaceholder') }"
      class="w-full"
      @update:model-value="selectCountry"
    />
    <UInput
      v-else
      v-model="country"
      type="text"
      :placeholder="t('masterData.referenceRegion.countryTypePlaceholder')"
      class="w-full"
    />
    <p
      v-if="status.countries.failed"
      class="text-xs text-error-600 mt-1"
    >
      {{ t('masterData.referenceRegion.loadFailed') }}
      <button
        type="button"
        class="underline font-medium"
        @click="load"
      >
        {{ t('masterData.referenceRegion.retry') }}
      </button>
    </p>
    <p
      v-else-if="countryIsUnlisted"
      class="text-xs text-gray-500 mt-1"
    >
      {{ t('masterData.referenceRegion.unlistedHint') }}
    </p>
  </UFormField>

  <UFormField
    :label="provinceLabel"
    size="lg"
  >
    <USelectMenu
      v-if="provinceMode === 'select'"
      :model-value="province || undefined"
      :items="provinceItems"
      value-key="value"
      :loading="status.provinces.loading"
      :clear="true"
      :placeholder="t('masterData.referenceRegion.provincePlaceholder')"
      :search-input="{ placeholder: t('masterData.referenceRegion.searchPlaceholder') }"
      class="w-full"
      @update:model-value="selectProvince"
    />
    <UInput
      v-else
      v-model="province"
      type="text"
      :placeholder="t('masterData.referenceRegion.provinceTypePlaceholder')"
      class="w-full"
    />
    <p
      v-if="isIndonesia && status.provinces.failed"
      class="text-xs text-error-600 mt-1"
    >
      {{ t('masterData.referenceRegion.loadFailed') }}
      <button
        type="button"
        class="underline font-medium"
        @click="load"
      >
        {{ t('masterData.referenceRegion.retry') }}
      </button>
    </p>
    <p
      v-else-if="provinceMode === 'select' && provinceIsUnlisted"
      class="text-xs text-gray-500 mt-1"
    >
      {{ t('masterData.referenceRegion.unlistedHint') }}
    </p>
  </UFormField>

  <UFormField
    :label="cityLabel"
    size="lg"
  >
    <USelectMenu
      v-if="cityMode === 'select'"
      :model-value="city || undefined"
      :items="cityItems"
      value-key="value"
      :filter-fields="['label', 'description']"
      :loading="status.regencies.loading"
      :clear="true"
      :placeholder="selectedProvince
        ? t('masterData.referenceRegion.cityPlaceholder')
        : t('masterData.referenceRegion.cityPlaceholderAll')"
      :search-input="{ placeholder: t('masterData.referenceRegion.searchPlaceholder') }"
      class="w-full"
      @update:model-value="selectCity"
    />
    <UInput
      v-else
      v-model="city"
      type="text"
      :placeholder="t('masterData.referenceRegion.cityTypePlaceholder')"
      class="w-full"
    />
    <p
      v-if="isIndonesia && status.regencies.failed"
      class="text-xs text-error-600 mt-1"
    >
      {{ t('masterData.referenceRegion.loadFailed') }}
      <button
        type="button"
        class="underline font-medium"
        @click="load"
      >
        {{ t('masterData.referenceRegion.retry') }}
      </button>
    </p>
    <p
      v-else-if="cityMode === 'select' && cityIsUnlisted"
      class="text-xs text-gray-500 mt-1"
    >
      {{ t('masterData.referenceRegion.unlistedHint') }}
    </p>
  </UFormField>
</template>

<script setup lang="ts">
import { onMounted } from 'vue'
import { useI18n } from '~/composables/useI18n'
import { useRegionNameFields } from '~/composables/useRegionNameFields'

const props = withDefaults(defineProps<{
  /** Show the country picker (bind v-model:country too). */
  withCountry?: boolean
  countryLabel?: string
  provinceLabel: string
  cityLabel: string
}>(), {
  withCountry: false,
  countryLabel: ''
})

const country = defineModel<string>('country', { default: '' })
const province = defineModel<string>('province', { default: '' })
const city = defineModel<string>('city', { default: '' })

const { t } = useI18n()

const {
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
} = useRegionNameFields({
  country: props.withCountry ? country : undefined,
  province,
  city
})

// Lists are cached, so reopening the form does not refetch them.
onMounted(load)
</script>
