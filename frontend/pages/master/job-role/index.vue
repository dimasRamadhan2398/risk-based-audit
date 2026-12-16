<template>
  <div class="p-4 sm:p-6 max-w-full mx-auto space-y-6 min-w-0">
    <!-- Page Header -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-2xl font-bold text-gray-900 dark:text-white">
          {{ t('masterData.jobRole.title') }}
        </h1>
        <p class="text-gray-500 dark:text-gray-400 mt-1">
          {{ t('masterData.jobRole.subtitle') }}
        </p>
      </div>
      <ImportWizardModal
        module-id="master.job_role"
        @imported="handleImported"
      />
    </div>

    <!-- Job Role Table -->
    <MasterJobRoleTable />

    <!-- Job Role Form Modal -->
    <MasterJobRoleForm />
  </div>
</template>

<script setup lang="ts">
import MasterJobRoleTable from '~/components/master/JobRoleTable.vue'
import MasterJobRoleForm from '~/components/master/JobRoleForm.vue'
import ImportWizardModal from '~/components/import-center/ImportWizardModal.vue'
import { useJobRoleStore } from '~/stores/job-role'
import { useMasterOptionsStore } from '~/stores/master-options'

const { t } = useI18n()
const jobRoleStore = useJobRoleStore()
const masterOptionsStore = useMasterOptionsStore()

const handleImported = async () => {
  await jobRoleStore.fetchJobRoles()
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
