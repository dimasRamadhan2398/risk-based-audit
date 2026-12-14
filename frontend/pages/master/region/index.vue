<template>
  <div class="p-4 sm:p-6 max-w-full mx-auto space-y-6 min-w-0">
    <!-- Page Header -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-2xl font-bold text-gray-900 dark:text-white">
          {{ t('masterData.region.title') }}
        </h1>
        <p class="text-gray-500 dark:text-gray-400 mt-1">
          {{ t('masterData.region.subtitle') }}
        </p>
      </div>
      <ImportWizardModal
        module-id="master.region"
        @imported="regionStore.fetchRegions()"
      />
    </div>

    <!-- Region Table -->
    <MasterRegionTable />

    <!-- Region Form Modal (writers only; the backend enforces it too) -->
    <MasterRegionForm v-if="canWriteMasterData" />

    <!-- Region Detail Modal: head and branches -->
    <MasterRegionDetail />
  </div>
</template>

<script setup lang="ts">
import MasterRegionTable from '~/components/master/RegionTable.vue'
import MasterRegionForm from '~/components/master/RegionForm.vue'
import MasterRegionDetail from '~/components/master/RegionDetail.vue'
import ImportWizardModal from '~/components/import-center/ImportWizardModal.vue'
import { useRegionStore } from '~/stores/region'
import { useRbac } from '~/composables/useRbac'
import { useI18n } from '~/composables/useI18n'

const { t } = useI18n()
const { canWriteMasterData } = useRbac()
const regionStore = useRegionStore()

definePageMeta({
  layout: 'default',
  middleware: 'auth'
})
</script>
