<template>
  <div class="space-y-2">
    <ul
      v-if="evidences.length || pending.length"
      class="space-y-1.5"
    >
      <li
        v-for="evidence in evidences"
        :key="evidence.id"
        class="flex items-center gap-2 rounded-lg border border-gray-200 dark:border-gray-800 px-3 py-1.5"
      >
        <UIcon
          name="i-lucide-paperclip"
          class="size-4 shrink-0 text-primary-500"
        />
        <span
          class="min-w-0 flex-1 truncate text-sm"
          :title="evidence.fileName"
        >{{ evidence.fileName }}</span>
        <span class="shrink-0 text-xs text-gray-400">{{ formatSize(evidence.fileSize) }}</span>
        <UButton
          v-if="canDownload"
          type="button"
          icon="i-lucide-download"
          color="neutral"
          variant="ghost"
          size="xs"
          :aria-label="t('aoiApproval.evidence.download', { name: evidence.fileName })"
          @click="download(evidence)"
        />
        <UButton
          v-if="editable"
          type="button"
          icon="i-lucide-trash-2"
          color="error"
          variant="ghost"
          size="xs"
          :aria-label="t('aoiApproval.evidence.delete', { name: evidence.fileName })"
          @click="emit('delete', evidence)"
        />
      </li>
      <li
        v-for="(file, index) in pending"
        :key="`${file.name}-${index}`"
        class="flex items-center gap-2 rounded-lg border border-dashed border-gray-300 dark:border-gray-700 px-3 py-1.5"
      >
        <UIcon
          name="i-lucide-file-up"
          class="size-4 shrink-0 text-gray-400"
        />
        <span
          class="min-w-0 flex-1 truncate text-sm"
          :title="file.name"
        >{{ file.name }}</span>
        <span class="shrink-0 text-xs text-gray-400">{{ t('aoiApproval.evidence.notUploadedYet') }}</span>
        <UButton
          type="button"
          icon="i-lucide-x"
          color="neutral"
          variant="ghost"
          size="xs"
          :aria-label="t('aoiApproval.evidence.removePending', { name: file.name })"
          @click="removePending(index)"
        />
      </li>
    </ul>
    <p
      v-else
      class="text-sm text-gray-400"
    >
      {{ t('aoiApproval.evidence.none') }}
    </p>

    <div
      v-if="editable"
      class="flex flex-wrap items-center gap-2"
    >
      <input
        ref="inputRef"
        type="file"
        multiple
        class="sr-only"
        tabindex="-1"
        :accept="accept"
        @change="onPick"
      >
      <UButton
        type="button"
        color="primary"
        variant="soft"
        size="sm"
        icon="i-lucide-paperclip"
        :label="t('aoiApproval.evidence.add')"
        @click="inputRef?.click()"
      />
      <span class="text-xs text-gray-400">{{ t('aoiApproval.evidence.hint') }}</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import type { AoiEvidence } from '~/types/audit'
import { useI18n } from '~/composables/useI18n'
import { useToastNotification } from '~/components/shared/ToastNotification.vue'
import { downloadAoiEvidence } from '~/utils/aoiApproval'
import { ATR_EVIDENCE_EXTENSIONS, atrEvidenceProblem } from '~/utils/actionTakenReport'
import { extractErrorMessage, parseBlobErrorBody } from '~/utils/error'

const props = withDefaults(defineProps<{
  causeId?: string | null
  evidences?: AoiEvidence[]
  /** Files chosen but not uploaded yet (v-model:pending). */
  pending?: File[]
  editable?: boolean
  canDownload?: boolean
}>(), {
  causeId: null,
  evidences: () => [],
  pending: () => [],
  editable: false,
  canDownload: true
})

const emit = defineEmits<{
  (e: 'update:pending', files: File[]): void
  (e: 'delete', evidence: AoiEvidence): void
}>()

const { t } = useI18n()
const toast = useToastNotification()
const inputRef = ref<HTMLInputElement | null>(null)
// Same upload rules as Action Taken Report evidence.
const accept = ATR_EVIDENCE_EXTENSIONS.join(',')

const formatSize = (bytes?: number) => {
  if (!bytes) return ''
  return bytes < 1024 * 1024 ? `${Math.max(1, Math.round(bytes / 1024))} KB` : `${(bytes / 1024 / 1024).toFixed(1)} MB`
}

const onPick = (event: Event) => {
  const input = event.target as HTMLInputElement
  const accepted: File[] = []
  const rejected: string[] = []
  for (const file of Array.from(input.files || [])) {
    const problem = file.size === 0 ? 'empty' : atrEvidenceProblem(file)
    if (problem) rejected.push(`${file.name}: ${t(`aoiApproval.evidence.problem.${problem}`)}`)
    else accepted.push(file)
  }
  if (rejected.length) toast.showError(t('aoiApproval.evidence.rejectedTitle'), rejected.join('; '))
  if (accepted.length) emit('update:pending', [...props.pending, ...accepted])
  // Allow choosing the same file again.
  input.value = ''
}

const removePending = (index: number) => {
  emit('update:pending', props.pending.filter((_, i) => i !== index))
}

const download = async (evidence: AoiEvidence) => {
  if (!props.causeId) return
  try {
    await downloadAoiEvidence(props.causeId, evidence)
  } catch (error) {
    const detail = extractErrorMessage(await parseBlobErrorBody(error), t('aoiApproval.evidence.downloadFailed'))
    toast.showError(t('aoiApproval.evidence.downloadFailed'), detail)
  }
}
</script>
