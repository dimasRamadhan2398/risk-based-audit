<template>
  <div class="p-4 sm:p-6 max-w-full mx-auto space-y-6 min-w-0">
    <!-- Header -->
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
      <div>
        <h1 class="text-2xl font-bold text-gray-900 dark:text-white flex items-center gap-2.5">
          <UIcon name="i-lucide-file-spreadsheet" class="w-7 h-7 text-primary-500" />
          {{ t('importCenter.title') }}
        </h1>
        <p class="text-sm text-gray-500 dark:text-gray-400 mt-1">
          {{ t('importCenter.subtitle') }}
        </p>
      </div>
    </div>

    <!-- Distinction notice: Import Data vs Upload Document -->
    <UAlert
      color="info"
      variant="soft"
      icon="i-lucide-info"
      :title="t('importCenter.documentUploadNote')"
    />

    <!-- Top Tabs -->
    <div class="flex items-center gap-2 border-b border-gray-200 dark:border-gray-800 pb-2">
      <UButton
        icon="i-lucide-upload-cloud"
        size="sm"
        :color="activeTab === 'import' ? 'primary' : 'neutral'"
        :variant="activeTab === 'import' ? 'solid' : 'ghost'"
        :label="t('importCenter.tabs.importData')"
        @click="activeTab = 'import'"
      />
      <UButton
        icon="i-lucide-history"
        size="sm"
        :color="activeTab === 'history' ? 'primary' : 'neutral'"
        :variant="activeTab === 'history' ? 'solid' : 'ghost'"
        :label="t('importCenter.tabs.history')"
        @click="activeTab = 'history'"
      />
    </div>

    <!-- Loading / Error -->
    <div v-if="loadingModules" class="py-12 flex justify-center">
      <UIcon name="i-lucide-loader-2" class="w-7 h-7 animate-spin text-primary-500" />
    </div>
    <UAlert
      v-else-if="loadError"
      color="error"
      variant="soft"
      icon="i-lucide-alert-circle"
      :title="loadError"
    />

    <!-- TAB 1: IMPORT DATA -->
    <template v-else-if="activeTab === 'import'">
      <UAlert
        v-if="modules.length === 0"
        color="neutral"
        variant="soft"
        icon="i-lucide-lock"
        :title="t('importCenter.catalog.noModules')"
      />

      <div v-else class="grid grid-cols-1 xl:grid-cols-12 gap-6 items-start">
        <!-- Module Catalog -->
        <div class="xl:col-span-4 space-y-5">
          <h2 class="text-sm font-bold uppercase tracking-wider text-gray-500 dark:text-gray-400">
            {{ t('importCenter.catalog.selectModule') }}
          </h2>

          <div v-for="grp in groupedModules" :key="grp.group" class="space-y-2.5">
            <p class="text-xs font-semibold text-gray-600 dark:text-gray-300">
              {{ grp.group }}
            </p>
            <div class="space-y-2">
              <button
                v-for="mod in grp.modules"
                :key="mod.module"
                type="button"
                class="w-full text-left rounded-xl border p-3.5 transition-all cursor-pointer"
                :class="
                  selectedModule?.module === mod.module
                    ? 'border-primary-500 bg-primary-50/70 dark:bg-primary-950/30 ring-1 ring-primary-500'
                    : 'border-gray-200 dark:border-gray-800 bg-white dark:bg-gray-900 hover:border-gray-300 dark:hover:border-gray-700'
                "
                @click="selectModule(mod)"
              >
                <div class="flex items-center justify-between gap-2">
                  <span class="font-semibold text-sm text-gray-900 dark:text-white">
                    {{ mod.title }}
                  </span>
                  <UBadge color="neutral" variant="subtle" size="xs">
                    {{ t('importCenter.catalog.columnsCount', { count: mod.columns.length }) }}
                  </UBadge>
                </div>
                <p class="text-xs text-gray-500 dark:text-gray-400 mt-1">
                  {{ t('importCenter.catalog.requiredCount', { count: mod.columns.filter(c => c.required).length }) }}
                  &middot;
                  {{ t('importCenter.catalog.maxRows', { count: mod.limits.max_rows }) }}
                </p>
              </button>
            </div>
          </div>

          <SavedProfilesPanel
            v-if="selectedModule"
            :module-info="selectedModule"
            :refresh-key="profileRefreshKey"
          />
        </div>

        <!-- Active Wizard -->
        <div class="xl:col-span-8">
          <UCard v-if="selectedModule" :ui="{ body: 'p-5' }">
            <template #header>
              <div class="flex items-center justify-between gap-3">
                <div>
                  <h2 class="text-lg font-bold text-gray-900 dark:text-white">
                    {{ selectedModule.title }}
                  </h2>
                  <p class="text-xs text-gray-500 dark:text-gray-400">
                    {{ selectedModule.group }}
                  </p>
                </div>
                <UBadge color="primary" variant="subtle" size="xs">
                  {{ selectedModule.module }}
                </UBadge>
              </div>
            </template>

            <ImportWizard
              :module-info="selectedModule"
              @completed="handleCompleted"
            />
          </UCard>
        </div>
      </div>
    </template>

    <!-- TAB 2: HISTORY -->
    <template v-else>
      <ImportHistoryTable
        :modules="modules"
        :refresh-key="historyRefreshKey"
      />
    </template>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { useRoute } from 'vue-router'
import ImportWizard from '~/components/import-center/ImportWizard.vue'
import SavedProfilesPanel from '~/components/import-center/SavedProfilesPanel.vue'
import ImportHistoryTable from '~/components/import-center/ImportHistoryTable.vue'
import { useI18n } from '~/composables/useI18n'
import { useImportApi, extractImportApiError } from '~/composables/useImportApi'
import { groupImportModules } from '~/utils/importCenter'
import type { CommitResponse, ImportModuleInfo } from '~/types/import'

definePageMeta({
  layout: 'default',
  middleware: 'auth',
})

const route = useRoute()
const { t } = useI18n()
const api = useImportApi()

const activeTab = ref<'import' | 'history'>('import')
const modules = ref<ImportModuleInfo[]>([])
const selectedModule = ref<ImportModuleInfo | null>(null)
const loadingModules = ref(true)
const loadError = ref('')
const historyRefreshKey = ref(0)
const profileRefreshKey = ref(0)

const groupedModules = computed(() => groupImportModules(modules.value))

const selectModule = (mod: ImportModuleInfo) => {
  selectedModule.value = mod
}

const handleCompleted = (_res: CommitResponse) => {
  historyRefreshKey.value++
  profileRefreshKey.value++
}

onMounted(async () => {
  loadingModules.value = true
  loadError.value = ''
  try {
    const list = await api.fetchModules()
    modules.value = list
    const qMod = typeof route.query.module === 'string' ? route.query.module.trim() : ''
    const matched = qMod ? list.find(m => m.module === qMod) : undefined
    selectedModule.value = matched ?? list[0] ?? null
  } catch (err) {
    loadError.value = extractImportApiError(err).message
  } finally {
    loadingModules.value = false
  }
})
</script>
