<template>
    <div class="mt-4 space-y-6">
        <div class="mt-10">
        <TableEntities
          :data="store.filteredDataF04"
          :columns="store.columnsF04"
          :empty-state="store.hasAssignmentLetter ? { icon: 'i-heroicons-circle-stack', label: 'Belum ada data tersimpan.' } : { icon: 'i-heroicons-document-magnifying-glass', label: t('workingPaper.index.selectLetterFirst') }"
          :ui="{ td: '!whitespace-normal' }"
        >
            <template #condition-cell="{ row }">
              <div
                class="w-full min-w-0 whitespace-normal break-words leading-relaxed text-sm text-gray-600 dark:text-gray-300"
                style="white-space: normal !important; word-break: break-word !important; overflow-wrap: anywhere !important;"
              >
                {{ row.original.condition || '-' }}
              </div>
            </template>

            <template #riskLevel-cell="{ row }">
              <UBadge
                v-if="row.original.riskLevel"
                :color="getRiskLevelColor(row.original.riskLevel)"
                variant="subtle"
                size="sm"
              >
                Level {{ String(row.original.riskLevel).replace(/^level\s*/i, '') }}
              </UBadge>
              <span v-else class="text-gray-400">-</span>
            </template>

            <template #criteria-cell="{ row }">
              <div
                class="w-full min-w-0 whitespace-normal break-words leading-relaxed text-sm text-gray-600 dark:text-gray-300"
                style="white-space: normal !important; word-break: break-word !important; overflow-wrap: anywhere !important;"
              >
                {{ row.original.criteria || '-' }}
              </div>
            </template>

            <template #recommendations-cell="{ row }">
              <div v-if="Array.isArray(row.original.recommendations) && row.original.recommendations.length > 0" class="space-y-1 py-1">
                <div
                  v-for="(rec, idx) in row.original.recommendations"
                  :key="rec.id || idx"
                  class="text-xs leading-relaxed text-gray-700 dark:text-gray-300"
                >
                  <span class="font-semibold">{{ idx + 1 }}.</span> {{ typeof rec === 'string' ? rec : rec.recommendation }}
                </div>
              </div>
              <span v-else class="text-gray-400">-</span>
            </template>

            <template #actionPlan-cell="{ row }">
              <div class="space-y-1 text-xs text-gray-600 dark:text-gray-300">
                <div class="whitespace-normal break-words leading-relaxed">
                  {{ row.original.actionPlan || '-' }}
                </div>
                <div v-if="row.original.targetDate" class="text-[11px] text-gray-400">
                  {{ t('workingPaper.causeTable.target') }}: {{ row.original.targetDate }}
                </div>
              </div>
            </template>

            <template #pic-cell="{ row }">
              <div class="space-y-0.5 text-xs">
                <div class="font-medium text-gray-700 dark:text-gray-200 whitespace-nowrap">
                  {{ store.formatEmployeeName(row.original.pic) }}
                </div>
                <div v-if="row.original.finalApprover" class="text-[11px] text-gray-400 whitespace-nowrap">
                  {{ t('workingPaper.causeTable.approver') }}: {{ store.formatEmployeeName(row.original.finalApprover) }}
                </div>
              </div>
            </template>

            <template #evidenceFile-cell="{ row }">
              <div v-if="row.original.evidences?.length" class="space-y-1">
                <div v-for="evidence in row.original.evidences" :key="evidence.id" class="flex items-center gap-1 text-xs">
                  <UButton
                    v-if="canAccessFiles"
                    color="primary"
                    variant="link"
                    size="xs"
                    icon="i-heroicons-paper-clip"
                    class="p-0 max-w-[180px]"
                    :title="evidence.fileName"
                    :aria-label="t('aoiApproval.evidence.download', { name: evidence.fileName })"
                    @click="downloadEvidence(row.original.id, evidence)"
                  >
                    <span class="truncate">{{ evidence.fileName }}</span>
                  </UButton>
                  <span v-else class="truncate max-w-[180px]" :title="evidence.fileName">{{ evidence.fileName }}</span>
                </div>
              </div>
              <div
                v-else-if="row.original.evidenceFile || row.original.actionEvidence"
                class="space-y-1 text-xs text-gray-500 break-words"
              >
                <div v-if="row.original.evidenceFile">{{ row.original.evidenceFile }}</div>
                <div v-if="row.original.actionEvidence">{{ row.original.actionEvidence }}</div>
              </div>
              <span v-else class="text-gray-400">-</span>
            </template>

            <template #approvalStatus-cell="{ row }">
              <div class="space-y-1">
                <UBadge :color="aoiStatusColor(row.original)" variant="subtle" size="sm">
                  {{ t(aoiStatusLabelKey(row.original)) }}
                </UBadge>
                <p
                  v-if="aoiStatus(row.original) === 'REJECTED' && row.original.approvalNote"
                  class="text-xs text-error-600 dark:text-error-400 whitespace-pre-line break-words"
                >
                  {{ t('aoiApproval.rejectionNote') }}: {{ row.original.approvalNote }}
                </p>
                <UButton
                  v-if="canWrite && canSubmitAoi(row.original)"
                  size="xs"
                  variant="soft"
                  icon="i-lucide-send"
                  :label="t('aoiApproval.submit.action')"
                  @click="store.submitF04ForApproval(row.original)"
                />
                <UButton
                  v-else-if="row.original.canApprove"
                  size="xs"
                  variant="soft"
                  icon="i-lucide-clipboard-check"
                  :label="t('aoiApproval.inbox.review')"
                  @click="aoiApprovalStore.reviewing = row.original"
                />
              </div>
            </template>

            <template #rootCause-cell="{ row }">
                <div class="space-y-2 py-2">
                    <div v-for="rca in row.original.rootCause" :key="rca.id" class="text-[11px] leading-tight border-l-2 border-orange-400 pl-2">
                        <div class="font-bold text-lg text-gray-700">{{ rca.method }}</div>
                    <div class="text-gray-500 text-sm italic">
                        {{ t('workingPaper.common.why') }}: {{ rca.w1 || '-' }} <br>
                    </div>
                    </div>
                </div>
            </template>

            <template #actions-cell="{ row }">
                <div class="flex gap-2">
                <UTooltip v-if="canWrite" :text="isAoiLocked(row.original) ? t('aoiApproval.locked') : t('workingPaper.common.edit')">
                <UButton 
                    size="md" 
                    color="warning" 
                    variant="ghost" 
                    icon="i-lucide-edit" 
                    :disabled="isAoiLocked(row.original)"
                    :aria-label="t('workingPaper.common.edit')"
                    @click="store.requestEditF04(row.original)" 
                />
                </UTooltip>
                <UTooltip v-if="canWrite" :text="isAoiLocked(row.original) ? t('aoiApproval.locked') : t('workingPaper.common.delete')">
                <UButton 
                    size="md" 
                    color="error" 
                    variant="ghost" 
                    icon="i-lucide-trash-2" 
                    :disabled="isAoiLocked(row.original)"
                    :aria-label="t('workingPaper.common.delete')"
                    @click="store.handleDeleteF04(row.original.id)" 
                />
                </UTooltip>
                </div>
            </template>
        </TableEntities>
        </div>
    </div>
</template>

<script setup lang="ts">
import { onMounted } from 'vue'
import { useRbac } from '~/composables/useRbac'
import { useWorkingPaperStore } from '~/stores/working-paper'
import { useAoiApprovalStore } from '~/stores/aoi-approval'
import { useI18n } from '~/composables/useI18n'
import { useToastNotification } from '~/components/shared/ToastNotification.vue'
import type { AoiEvidence } from '~/types/audit'
import { aoiStatus, aoiStatusColor, aoiStatusLabelKey, canSubmitAoi, downloadAoiEvidence, isAoiLocked } from '~/utils/aoiApproval'
import { extractErrorMessage, parseBlobErrorBody } from '~/utils/error'

const { t } = useI18n()
const { canWrite, canAccessFiles } = useRbac()
const store = useWorkingPaperStore()
const aoiApprovalStore = useAoiApprovalStore()
const toast = useToastNotification()

const downloadEvidence = async (causeId: string | undefined, evidence: AoiEvidence) => {
  if (!causeId) return
  try {
    await downloadAoiEvidence(causeId, evidence)
  } catch (error) {
    const detail = extractErrorMessage(await parseBlobErrorBody(error), t('aoiApproval.evidence.downloadFailed'))
    toast.showError(t('aoiApproval.evidence.downloadFailed'), detail)
  }
}

const getRiskLevelColor = (level?: string) => {
  const num = String(level || '').replace(/^level\s*/i, '').trim()
  if (num === '5' || num === '4') return 'error'
  if (num === '3') return 'warning'
  if (num === '2') return 'info'
  return 'success'
}

onMounted(() => {
  store.fetchEmployees?.()
})
</script>