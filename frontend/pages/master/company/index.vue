<template>
  <div class="p-4 sm:p-6 max-w-full mx-auto space-y-6 min-w-0">
    <!-- Page Header -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-2xl font-bold text-gray-900 dark:text-white">{{ t('masterData.company.title') }}</h1>
        <p class="text-gray-500 dark:text-gray-400 mt-1">{{ t('masterData.company.subtitle') }}</p>
      </div>
      <ImportWizardModal
        module-id="master.company"
        @imported="companyStore.fetchCompanies()"
      />
    </div>

    <!-- Company Table -->
    <MasterCompanyTable />

    <!-- Company Form Modal -->
    <MasterCompanyForm />
  </div>
</template>

<script setup lang="ts">
import MasterCompanyTable from '~/components/master/CompanyTable.vue'
import MasterCompanyForm from '~/components/master/CompanyForm.vue'
import ImportWizardModal from '~/components/import-center/ImportWizardModal.vue'
import { useCompanyStore } from '~/stores/company'

const { t } = useI18n()
const companyStore = useCompanyStore()

definePageMeta({
  layout: 'default',
  middleware: 'auth'
})
</script>
