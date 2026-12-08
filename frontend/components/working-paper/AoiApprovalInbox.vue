<template>
  <div class="min-w-0">
    <!-- AOIs waiting for this user's decision; hidden for people with nothing to approve -->
    <section
      v-if="store.items.length || store.errorMsg"
      class="mt-6 space-y-3 rounded-xl border border-warning-300 dark:border-warning-800 bg-warning-50/50 dark:bg-warning-950/20 p-4"
    >
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <div>
          <h2 class="text-base font-bold text-gray-900 dark:text-white">
            {{ t('aoiApproval.inbox.title') }}
          </h2>
          <p class="text-xs text-gray-500">
            {{ t('aoiApproval.inbox.subtitle') }}
          </p>
        </div>
        <UButton
          color="neutral"
          variant="outline"
          size="sm"
          icon="i-lucide-refresh-cw"
          :label="t('aoiApproval.inbox.refresh')"
          :loading="store.loading"
          class="justify-center"
          @click="store.fetchPending()"
        />
      </div>

      <UAlert
        v-if="store.errorMsg"
        color="error"
        variant="subtle"
        icon="i-heroicons-exclamation-triangle"
        :title="t('aoiApproval.inbox.loadFailed')"
        :description="store.errorMsg"
      />

      <UCard
        v-for="aoi in store.items"
        :key="aoi.id"
        class="border border-[var(--border-main)]"
      >
        <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
          <div class="min-w-0 space-y-1">
            <p class="font-semibold break-words text-gray-900 dark:text-white">
              {{ aoi.condition || '-' }}
            </p>
            <p class="text-xs text-gray-500">
              {{ t('aoiApproval.detail.assignmentLetter') }}: {{ aoi.workingPaperId || aoi.assignmentLetterId || '-' }}
              <template v-if="aoi.submittedAt">
                · {{ t('aoiApproval.detail.submittedAt') }}: {{ formatDateTime(aoi.submittedAt) }}
              </template>
            </p>
          </div>
          <UButton
            icon="i-lucide-eye"
            :label="t('aoiApproval.inbox.review')"
            class="shrink-0 justify-center"
            @click="open(aoi)"
          />
        </div>
      </UCard>
    </section>

    <UModal
      :open="!!selected"
      :title="t('aoiApproval.detail.title')"
      :description="selected?.workingPaperId || selected?.assignmentLetterId || ''"
      :ui="{ content: 'sm:max-w-3xl' }"
      @update:open="(value: boolean) => { if (!value) store.reviewing = null }"
    >
      <template #body>
        <div
          v-if="selected"
          class="space-y-5"
        >
          <dl class="space-y-3">
            <div
              v-for="field in textFields"
              :key="field.key"
            >
              <dt class="text-xs font-semibold text-gray-500">
                {{ field.label }}
              </dt>
              <dd class="text-sm whitespace-pre-line break-words">
                {{ field.value || '-' }}
              </dd>
            </div>

            <div>
              <dt class="text-xs font-semibold text-gray-500">
                {{ t('workingPaper.causeForm.rootCauseAnalysis') }}
              </dt>
              <dd class="text-sm">
                <ul
                  v-if="selected.rootCause?.length"
                  class="list-disc pl-5"
                >
                  <li
                    v-for="(rca, i) in selected.rootCause"
                    :key="i"
                  >
                    <span class="font-medium">{{ rca.method }}:</span>
                    {{ [rca.w1, rca.w2, rca.w3].filter(Boolean).join(' / ') || '-' }}
                  </li>
                </ul>
                <span v-else>-</span>
              </dd>
            </div>

            <div>
              <dt class="text-xs font-semibold text-gray-500">
                {{ t('workingPaper.causeForm.recommendations') }}
              </dt>
              <dd class="text-sm">
                <ol
                  v-if="selected.recommendations?.length"
                  class="list-decimal pl-5"
                >
                  <li
                    v-for="(rec, i) in selected.recommendations"
                    :key="i"
                  >
                    {{ typeof rec === 'string' ? rec : rec.recommendation }}
                  </li>
                </ol>
                <span v-else>-</span>
              </dd>
            </div>
          </dl>

          <div
            v-for="kind in EVIDENCE_KINDS"
            :key="kind"
            class="space-y-1"
          >
            <p class="text-xs font-semibold text-gray-500">
              {{ t(`aoiApproval.evidence.kind.${kind}`) }}
            </p>
            <AoiEvidenceList
              :cause-id="selected.id"
              :evidences="evidencesOfKind(selected, kind)"
            />
            <p
              v-if="legacyText(kind)"
              class="text-xs text-gray-500"
            >
              {{ t('aoiApproval.evidence.legacy') }}: {{ legacyText(kind) }}
            </p>
          </div>

          <UFormField
            v-if="selected.canApprove"
            :label="t('aoiApproval.detail.note')"
            :help="t('aoiApproval.detail.noteHelp')"
          >
            <UTextarea
              v-model="note"
              :rows="3"
              class="w-full"
            />
          </UFormField>
          <UAlert
            v-else
            color="warning"
            variant="subtle"
            :title="t('aoiApproval.detail.cannotDecide')"
          />
        </div>
      </template>

      <template #footer>
        <div class="flex w-full flex-col-reverse sm:flex-row sm:justify-end gap-2">
          <UButton
            color="neutral"
            variant="ghost"
            :label="t('common.close')"
            class="justify-center"
            @click="() => { store.reviewing = null }"
          />
          <template v-if="selected?.canApprove">
            <UButton
              color="error"
              variant="outline"
              icon="i-lucide-x"
              :label="t('aoiApproval.detail.reject')"
              :disabled="!note.trim() || store.deciding"
              class="justify-center"
              @click="decide('reject')"
            />
            <UButton
              color="success"
              icon="i-lucide-check"
              :label="t('aoiApproval.detail.approve')"
              :loading="store.deciding"
              class="justify-center"
              @click="decide('approve')"
            />
          </template>
        </div>
      </template>
    </UModal>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { AoiEvidenceKind, WorkingPaperCause } from '~/types/audit'
import AoiEvidenceList from '~/components/working-paper/AoiEvidenceList.vue'
import { useI18n } from '~/composables/useI18n'
import { useAoiApprovalStore } from '~/stores/aoi-approval'
import { useGlobalModalStore } from '~/stores/global-modal'
import { useWorkingPaperStore } from '~/stores/working-paper'
import { evidencesOfKind } from '~/utils/aoiApproval'

const EVIDENCE_KINDS: AoiEvidenceKind[] = ['condition', 'action']

const { t, locale } = useI18n()
const store = useAoiApprovalStore()

// Held in the store so the AOI table can open the same review modal
const selected = computed(() => store.reviewing)
const note = ref('')
watch(() => store.reviewing?.id, () => { note.value = '' })

const formatDateTime = (value?: string | null) => {
  if (!value) return '-'
  const date = new Date(value)
  if (isNaN(date.getTime())) return value
  return date.toLocaleString(locale.value === 'en' ? 'en-US' : 'id-ID', { dateStyle: 'medium', timeStyle: 'short' })
}

const textFields = computed(() => {
  const a = selected.value
  if (!a) return []
  const form = (key: string) => t(`workingPaper.causeForm.${key}`)
  const level = String(a.riskLevel || '').replace(/^level\s*/i, '')
  return [
    { key: 'condition', label: form('condition'), value: a.condition },
    { key: 'riskEvent', label: form('riskEvent'), value: a.riskEvent },
    { key: 'cause', label: form('cause'), value: a.cause },
    { key: 'riskLevel', label: form('riskLevel'), value: level ? `Level ${level}` : '' },
    { key: 'mitigationPlanOption', label: form('mitigationPlanOption'), value: a.mitigationPlanOption },
    { key: 'criteria', label: form('criteria'), value: a.criteria },
    { key: 'impact', label: form('impact'), value: a.impact },
    { key: 'auditeeResponse', label: form('auditeeResponse'), value: a.auditeeResponse },
    { key: 'actionPlan', label: form('actionPlan'), value: a.actionPlan },
    { key: 'targetDate', label: form('targetDate'), value: a.targetDate },
    { key: 'pic', label: form('pic'), value: a.pic },
    { key: 'finalApprover', label: form('finalApprover'), value: a.finalApprover }
  ]
})

const legacyText = (kind: AoiEvidenceKind) =>
  (kind === 'condition' ? selected.value?.evidenceFile : selected.value?.actionEvidence) || ''

const open = (aoi: WorkingPaperCause) => {
  store.reviewing = aoi
}

const decide = async (decision: 'approve' | 'reject') => {
  const aoi = selected.value
  if (!aoi?.id) return
  const confirmed = await useGlobalModalStore().confirmSubmit({
    title: t(`aoiApproval.confirm.${decision}Title`),
    description: aoi.condition,
    body: [t(`aoiApproval.confirm.${decision}Body`)],
    confirmLabel: t(`aoiApproval.detail.${decision}`)
  })
  if (!confirmed) return
  const done = await store.decide(aoi.id, decision, note.value)
  // On failure keep the typed note, unless the AOI is no longer waiting for this user.
  if (done || !store.items.some(item => item.id === aoi.id)) store.reviewing = null
  // The AOI table shows the approval status
  if (done) await useWorkingPaperStore().fetchAllData()
}
</script>
