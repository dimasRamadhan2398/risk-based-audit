<template>
  <template v-if="canImportData">
    <UButton
      icon="i-lucide-file-spreadsheet"
      color="neutral"
      variant="outline"
      :size="size"
      :label="buttonLabel || t('importCenter.wizard.contextualButton')"
      @click="openModal"
    />

    <UModal
      v-model:open="open"
      :ui="{ content: 'w-[calc(100vw-2rem)] sm:w-full sm:max-w-5xl max-h-[92vh] flex flex-col bg-white dark:bg-gray-900 border border-gray-200 dark:border-gray-800 rounded-2xl shadow-xl overflow-hidden' }"
    >
      <template #content>
        <div class="flex flex-col max-h-[92vh]">
          <div class="px-5 py-4 border-b border-gray-200 dark:border-gray-800 flex items-center justify-between">
            <div class="flex items-center gap-2.5">
              <UIcon name="i-lucide-file-spreadsheet" class="w-5 h-5 text-primary-500" />
              <div>
                <h3 class="text-base font-bold text-gray-900 dark:text-white">
                  {{ moduleInfo?.title || t('importCenter.title') }}
                </h3>
                <p class="text-xs text-gray-500 dark:text-gray-400">
                  {{ t('importCenter.wizard.contextualButton') }}
                </p>
              </div>
            </div>
            <UButton
              icon="i-lucide-x"
              color="neutral"
              variant="ghost"
              size="sm"
              @click="open = false"
            />
          </div>

          <div class="p-5 overflow-y-auto">
            <div v-if="loadingModule" class="py-10 flex justify-center">
              <UIcon name="i-lucide-loader-2" class="w-6 h-6 animate-spin text-primary-500" />
            </div>
            <UAlert
              v-else-if="loadError"
              color="error"
              variant="soft"
              :title="loadError"
            />
            <ImportWizard
              v-else-if="moduleInfo"
              :module-info="moduleInfo"
              compact
              @completed="handleCompleted"
              @close="open = false"
            />
          </div>
        </div>
      </template>
    </UModal>
  </template>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import ImportWizard from '~/components/import-center/ImportWizard.vue'
import { useI18n } from '~/composables/useI18n'
import { useRbac } from '~/composables/useRbac'
import { useImportApi, extractImportApiError } from '~/composables/useImportApi'
import { useAuthStore } from '~/stores/auth'
import type { CommitResponse, ImportModuleInfo, ImportServiceKey } from '~/types/import'

const props = withDefaults(
  defineProps<{
    moduleId: string
    buttonLabel?: string
    size?: 'xs' | 'sm' | 'md' | 'lg'
  }>(),
  {
    buttonLabel: undefined,
    size: 'md',
  },
)

const emit = defineEmits<{
  imported: [res: CommitResponse]
}>()

const { t } = useI18n()
const { canImportData } = useRbac()
const api = useImportApi()
const authStore = useAuthStore()

const open = ref(false)
const loadingModule = ref(false)
const loadError = ref('')
const moduleInfo = ref<ImportModuleInfo | null>(null)

const targetService = (): ImportServiceKey | undefined => {
  if (props.moduleId.startsWith('master.')) return 'master'
  if (props.moduleId.startsWith('risk.')) return 'risk'
  return undefined
}

const openModal = async () => {
  if (!authStore.token) {
    open.value = false
    authStore._clearState()
    await navigateTo('/auth/login')
    return
  }
  open.value = true
  if (moduleInfo.value?.module === props.moduleId) return
  loadingModule.value = true
  loadError.value = ''
  try {
    const mods = await api.fetchModules(targetService())
    const found = mods.find(m => m.module === props.moduleId) ?? null
    if (!found) {
      loadError.value = t('importCenter.catalog.noModules')
    } else {
      moduleInfo.value = found
    }
  } catch (err) {
    const info = extractImportApiError(err)
    const status = (err as any)?.status ?? (err as any)?.statusCode ?? (err as any)?.response?.status
    if (status === 401 || info.code === 'UNAUTHORIZED') {
      open.value = false
      loadError.value = ''
      authStore._clearState()
      await navigateTo('/auth/login')
      return
    }
    loadError.value = info.message
  } finally {
    loadingModule.value = false
  }
}

const handleCompleted = (res: CommitResponse) => {
  emit('imported', res)
}
</script>
