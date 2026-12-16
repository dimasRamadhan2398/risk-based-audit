<template>
  <div class="p-4 sm:p-6 max-w-full mx-auto space-y-6 min-w-0">
    <!-- Page Header -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-2xl font-bold text-gray-900 dark:text-white">{{ t('masterData.department.title') }}</h1>
        <p class="text-gray-500 dark:text-gray-400 mt-1">{{ t('masterData.department.subtitle') }}</p>
      </div>
      <ImportWizardModal
        module-id="master.department"
        @imported="handleImported"
      />
    </div>

    <!-- Department Table -->
    <MasterDepartmentTable />

    <!-- Department Form Modal -->
    <MasterDepartmentForm />
  </div>
</template>

<script setup lang="ts">
import MasterDepartmentTable from '~/components/master/DepartmentTable.vue'
import MasterDepartmentForm from '~/components/master/DepartmentForm.vue'
import ImportWizardModal from '~/components/import-center/ImportWizardModal.vue'
import { useDepartmentStore } from '~/stores/department'
import { useMasterOptionsStore } from '~/stores/master-options'

const { t } = useI18n()
const departmentStore = useDepartmentStore()
const masterOptionsStore = useMasterOptionsStore()

const handleImported = async () => {
  await departmentStore.fetchDepartments()
  try {
    await masterOptionsStore.fetchAll(true)
  } catch {
    // Best-effort refresh of shared master options.
  }
}

definePageMeta({
  layout: 'default',
  middleware: 'auth'
})
</script>
