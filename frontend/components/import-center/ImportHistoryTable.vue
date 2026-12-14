<template>
  <div class="space-y-4">
    <!-- Filter Bar -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex items-center gap-2">
        <select
          v-model="moduleFilter"
          class="rounded-lg border border-gray-300 dark:border-gray-700 bg-white dark:bg-gray-900 px-3 py-1.5 text-sm text-gray-900 dark:text-white"
        >
          <option value="">
            {{ t('importCenter.history.filterAllModules') }}
          </option>
          <option v-for="m in modules" :key="m.module" :value="m.module">
            {{ m.title }}
          </option>
        </select>
      </div>

      <UButton
        icon="i-lucide-refresh-cw"
        color="neutral"
        variant="outline"
        size="sm"
        :loading="loading"
        :label="t('importCenter.history.refresh')"
        @click="loadJobs"
      />
    </div>

    <div v-if="loading && jobs.length === 0" class="py-10 flex justify-center">
      <UIcon name="i-lucide-loader-2" class="w-6 h-6 animate-spin text-primary-500" />
    </div>

    <UAlert
      v-else-if="jobs.length === 0"
      color="neutral"
      variant="soft"
      icon="i-lucide-history"
      :title="t('importCenter.history.empty')"
    />

    <div v-else class="overflow-x-auto rounded-xl border border-gray-200 dark:border-gray-800">
      <table class="min-w-full text-sm">
        <thead class="bg-gray-50 dark:bg-gray-900 text-xs uppercase text-gray-500 dark:text-gray-400">
          <tr>
            <th class="px-3 py-2.5 text-left">{{ t('importCenter.history.colDate') }}</th>
            <th class="px-3 py-2.5 text-left">{{ t('importCenter.history.colModule') }}</th>
            <th class="px-3 py-2.5 text-left">{{ t('importCenter.history.colFile') }}</th>
            <th class="px-3 py-2.5 text-left">{{ t('importCenter.history.colStatus') }}</th>
            <th class="px-3 py-2.5 text-left">{{ t('importCenter.history.colSummary') }}</th>
            <th class="px-3 py-2.5 text-right">{{ t('importCenter.history.colActions') }}</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-gray-200 dark:divide-gray-800">
          <tr v-for="job in jobs" :key="job.id" class="bg-white dark:bg-gray-950/40">
            <td class="px-3 py-2.5 text-xs text-gray-500 whitespace-nowrap">
              {{ formatDate(job.created_at) }}
            </td>
            <td class="px-3 py-2.5 font-medium text-gray-900 dark:text-white">
              {{ moduleTitle(job.module) }}
            </td>
            <td class="px-3 py-2.5 text-xs text-gray-700 dark:text-gray-300">
              {{ job.file_name }}
            </td>
            <td class="px-3 py-2.5">
              <UBadge :color="jobStatusBadgeColor(job.status)" variant="subtle" size="xs">
                {{ t(`importCenter.history.statusLabels.${job.status}`) }}
              </UBadge>
            </td>
            <td class="px-3 py-2.5 text-xs text-gray-600 dark:text-gray-300 whitespace-nowrap">
              +{{ job.created }} / ~{{ job.updated }} / ={{ job.unchanged }} / !{{ job.invalid + job.failed }}
            </td>
            <td class="px-3 py-2.5 text-right">
              <div class="inline-flex items-center gap-1.5">
                <UButton
                  v-if="job.invalid + job.failed > 0 && job.service"
                  icon="i-lucide-download"
                  color="neutral"
                  variant="ghost"
                  size="xs"
                  :title="t('importCenter.preview.downloadErrors')"
                  @click="handleDownloadErrors(job)"
                />
                <UButton
                  color="neutral"
                  variant="outline"
                  size="xs"
                  :label="t('importCenter.history.viewDetail')"
                  @click="openDetail(job)"
                />
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Job Detail Modal -->
    <UModal
      v-model:open="detailOpen"
      :ui="{ content: 'w-[calc(100vw-2rem)] sm:w-full sm:max-w-3xl max-h-[90vh] flex flex-col bg-white dark:bg-gray-900 border border-gray-200 dark:border-gray-800 rounded-2xl shadow-xl overflow-hidden' }"
    >
      <template #content>
        <div class="flex flex-col max-h-[90vh]">
          <div class="px-5 py-4 border-b border-gray-200 dark:border-gray-800 flex items-center justify-between">
            <h3 class="text-base font-bold text-gray-900 dark:text-white">
              {{ t('importCenter.history.jobDetailTitle') }}
            </h3>
            <UButton
              icon="i-lucide-x"
              color="neutral"
              variant="ghost"
              size="sm"
              @click="detailOpen = false"
            />
          </div>

          <div class="p-5 overflow-y-auto space-y-4">
            <div v-if="detailLoading" class="py-8 flex justify-center">
              <UIcon name="i-lucide-loader-2" class="w-6 h-6 animate-spin text-primary-500" />
            </div>
            <template v-else-if="detailJob">
              <div class="grid grid-cols-1 sm:grid-cols-2 gap-3 text-xs rounded-lg border border-gray-200 dark:border-gray-800 p-3.5">
                <div>
                  <span class="text-gray-500">{{ t('importCenter.history.colFile') }}:</span>
                  <span class="ml-1 font-medium text-gray-900 dark:text-white">{{ detailJob.file_name }}</span>
                </div>
                <div>
                  <span class="text-gray-500">{{ t('importCenter.history.colStatus') }}:</span>
                  <UBadge :color="jobStatusBadgeColor(detailJob.status)" variant="subtle" size="xs" class="ml-1">
                    {{ t(`importCenter.history.statusLabels.${detailJob.status}`) }}
                  </UBadge>
                </div>
                <div>
                  <span class="text-gray-500">{{ t('importCenter.history.createdBy') }}:</span>
                  <span class="ml-1 font-mono text-gray-800 dark:text-gray-200">{{ detailJob.created_by }}</span>
                </div>
                <div v-if="detailJob.committed_by">
                  <span class="text-gray-500">{{ t('importCenter.history.committedBy') }}:</span>
                  <span class="ml-1 font-mono text-gray-800 dark:text-gray-200">{{ detailJob.committed_by }}</span>
                </div>
                <div class="sm:col-span-2">
                  <span class="text-gray-500">{{ t('importCenter.history.fileHash') }}:</span>
                  <span class="ml-1 font-mono text-gray-700 dark:text-gray-300 break-all">{{ detailJob.file_sha256 }}</span>
                </div>
              </div>

              <div v-if="detailJob.report?.errors?.length" class="space-y-2">
                <div class="flex items-center justify-between">
                  <p class="text-xs font-semibold text-gray-700 dark:text-gray-300">
                    {{ t('importCenter.preview.tabErrors', { count: detailJob.report.errors.length }) }}
                  </p>
                  <UButton
                    v-if="detailJob.service"
                    size="xs"
                    color="neutral"
                    variant="outline"
                    icon="i-lucide-download"
                    :label="t('importCenter.preview.downloadErrors')"
                    @click="handleDownloadErrors(detailJob)"
                  />
                </div>
                <div class="max-h-60 overflow-auto rounded-lg border border-gray-200 dark:border-gray-800">
                  <table class="min-w-full text-xs">
                    <thead class="bg-gray-50 dark:bg-gray-900 text-gray-500">
                      <tr>
                        <th class="px-2.5 py-1.5 text-left">{{ t('importCenter.preview.colRow') }}</th>
                        <th class="px-2.5 py-1.5 text-left">{{ t('importCenter.preview.colColumn') }}</th>
                        <th class="px-2.5 py-1.5 text-left">{{ t('importCenter.preview.colCode') }}</th>
                        <th class="px-2.5 py-1.5 text-left">{{ t('importCenter.preview.colMessage') }}</th>
                      </tr>
                    </thead>
                    <tbody class="divide-y divide-gray-200 dark:divide-gray-800">
                      <tr v-for="(err, idx) in detailJob.report.errors" :key="idx">
                        <td class="px-2.5 py-1.5 text-gray-500">{{ err.row }}</td>
                        <td class="px-2.5 py-1.5 font-medium">{{ err.header || err.column || '—' }}</td>
                        <td class="px-2.5 py-1.5 font-mono text-red-600">{{ err.code }}</td>
                        <td class="px-2.5 py-1.5">{{ err.message }}</td>
                      </tr>
                    </tbody>
                  </table>
                </div>
              </div>
            </template>
          </div>
        </div>
      </template>
    </UModal>
  </div>
</template>

<script setup lang="ts">
import { ref, watch, onMounted } from 'vue'
import { useI18n } from '~/composables/useI18n'
import { useAppToast } from '~/composables/useAppToast'
import { useImportApi, extractImportApiError } from '~/composables/useImportApi'
import { jobStatusBadgeColor } from '~/utils/importCenter'
import type { ImportJob, ImportModuleInfo } from '~/types/import'

const props = defineProps<{
  modules: ImportModuleInfo[]
  refreshKey?: number
}>()

const { t } = useI18n()
const toast = useAppToast()
const api = useImportApi()

const jobs = ref<ImportJob[]>([])
const loading = ref(false)
const moduleFilter = ref('')

const detailOpen = ref(false)
const detailLoading = ref(false)
const detailJob = ref<ImportJob | null>(null)

const loadJobs = async () => {
  loading.value = true
  try {
    jobs.value = await api.fetchJobs({
      module: moduleFilter.value || undefined,
      limit: 50,
    })
  } catch (err) {
    toast.error(extractImportApiError(err).message)
  } finally {
    loading.value = false
  }
}

watch(() => [moduleFilter.value, props.refreshKey], loadJobs)
onMounted(loadJobs)

const moduleTitle = (moduleId: string): string =>
  props.modules.find(m => m.module === moduleId)?.title || moduleId

const formatDate = (iso: string): string => {
  try {
    return new Date(iso).toLocaleString()
  } catch {
    return iso
  }
}

const openDetail = async (job: ImportJob) => {
  if (!job.service) return
  detailOpen.value = true
  detailLoading.value = true
  detailJob.value = null
  try {
    detailJob.value = await api.fetchJobDetail(job.service, job.id)
  } catch (err) {
    toast.error(extractImportApiError(err).message)
    detailOpen.value = false
  } finally {
    detailLoading.value = false
  }
}

const handleDownloadErrors = async (job: ImportJob) => {
  if (!job.service) return
  try {
    await api.downloadJobErrors(job.service, job.id)
  } catch (err) {
    toast.error(extractImportApiError(err).message)
  }
}
</script>
