<template>
  <UCard :ui="{ body: 'p-4' }">
    <template #header>
      <div class="flex items-center justify-between">
        <div class="flex items-center gap-2">
          <UIcon name="i-lucide-bookmark" class="w-4 h-4 text-primary-500" />
          <h3 class="text-sm font-bold text-gray-900 dark:text-white">
            {{ t('importCenter.profiles.title') }}
          </h3>
        </div>
        <UBadge color="neutral" variant="subtle" size="xs">
          {{ profiles.length }}
        </UBadge>
      </div>
    </template>

    <div v-if="loading" class="py-4 flex justify-center">
      <UIcon name="i-lucide-loader-2" class="w-5 h-5 animate-spin text-primary-500" />
    </div>
    <p v-else-if="profiles.length === 0" class="text-xs text-gray-500 dark:text-gray-400">
      {{ t('importCenter.profiles.empty') }}
    </p>
    <div v-else class="divide-y divide-gray-200 dark:divide-gray-800">
      <div
        v-for="p in profiles"
        :key="p.id"
        class="py-2.5 first:pt-0 last:pb-0 flex items-center justify-between gap-3"
      >
        <div class="min-w-0">
          <p class="text-sm font-medium text-gray-900 dark:text-white truncate">
            {{ p.name }}
          </p>
          <p class="text-xs text-gray-500 dark:text-gray-400 truncate">
            {{ t('importCenter.profiles.mappedCount', { count: p.mapping?.columns?.length ?? 0 }) }}
            <template v-if="p.description">
              &middot; {{ p.description }}
            </template>
          </p>
        </div>
        <UButton
          icon="i-lucide-trash-2"
          color="error"
          variant="ghost"
          size="xs"
          :loading="deletingId === p.id"
          :aria-label="t('importCenter.profiles.delete')"
          @click="handleDelete(p)"
        />
      </div>
    </div>
  </UCard>
</template>

<script setup lang="ts">
import { ref, watch, onMounted } from 'vue'
import { useI18n } from '~/composables/useI18n'
import { useAppToast } from '~/composables/useAppToast'
import { useImportApi, extractImportApiError } from '~/composables/useImportApi'
import type { ImportModuleInfo, MappingProfile } from '~/types/import'

const props = defineProps<{
  moduleInfo: ImportModuleInfo
  refreshKey?: number
}>()

const emit = defineEmits<{
  changed: []
}>()

const { t } = useI18n()
const toast = useAppToast()
const api = useImportApi()

const profiles = ref<MappingProfile[]>([])
const loading = ref(false)
const deletingId = ref('')

const load = async () => {
  loading.value = true
  try {
    profiles.value = await api.fetchProfiles(props.moduleInfo)
  } catch {
    profiles.value = []
  } finally {
    loading.value = false
  }
}

watch(() => [props.moduleInfo.module, props.refreshKey], load)
onMounted(load)

const handleDelete = async (p: MappingProfile) => {
  if (typeof window !== 'undefined' && !window.confirm(t('importCenter.profiles.deleteConfirm', { name: p.name }))) {
    return
  }
  deletingId.value = p.id
  try {
    await api.deleteProfile(props.moduleInfo.service, p.id)
    toast.success(t('importCenter.profiles.deleted'))
    await load()
    emit('changed')
  } catch (err) {
    toast.error(extractImportApiError(err).message)
  } finally {
    deletingId.value = ''
  }
}
</script>
