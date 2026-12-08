<template>
  <dl
    v-if="rows.length || rootCauses.length || actionPlans.length"
    class="space-y-1.5 text-xs font-normal"
    :class="print ? 'text-slate-700' : 'text-gray-600 dark:text-gray-400'"
  >
    <div
      v-for="row in rows"
      :key="row.key"
    >
      <dt class="font-semibold inline">
        {{ row.label }}:
      </dt>
      <dd class="inline whitespace-pre-line break-words">
        {{ row.value }}
      </dd>
    </div>

    <div v-if="rootCauses.length">
      <dt class="font-semibold">
        {{ t('aoiApproval.finding.rootCause') }}:
      </dt>
      <dd>
        <ul class="list-disc pl-4">
          <li
            v-for="(rca, i) in rootCauses"
            :key="i"
          >
            {{ rca.method }}: {{ [rca.w1, rca.w2, rca.w3].filter(Boolean).join(' / ') }}
          </li>
        </ul>
      </dd>
    </div>

    <div v-if="actionPlans.length">
      <dt class="font-semibold">
        {{ t('aoiApproval.finding.actionPlans') }}:
      </dt>
      <dd>
        <ol class="list-decimal pl-4 space-y-1">
          <li
            v-for="(plan, i) in actionPlans"
            :key="i"
          >
            <span class="whitespace-pre-line break-words">{{ plan.action || '-' }}</span>
            <div
              v-for="meta in planMeta(plan)"
              :key="meta.key"
            >
              {{ meta.label }}: {{ meta.value }}
            </div>
          </li>
        </ol>
      </dd>
    </div>
  </dl>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from '~/composables/useI18n'
import type { ActionPlanItem, FindingItem } from '~/stores/audit-result-report'

const props = defineProps<{
  finding: FindingItem
  /** Light-only styling for the printed document. */
  print?: boolean
}>()

const { t } = useI18n()

const label = (key: string) => t(`aoiApproval.finding.${key}`)

const rows = computed(() => {
  const f = props.finding
  const level = String(f.riskLevel || '').replace(/^level\s*/i, '')
  const recommendations = (f.recommendations || []).filter(Boolean)
  return [
    { key: 'riskEvent', value: f.riskEvent },
    { key: 'riskLevel', value: level ? `Level ${level}` : '' },
    { key: 'cause', value: f.cause },
    { key: 'criteria', value: f.criteria },
    { key: 'impact', value: f.impact },
    { key: 'mitigationPlanOption', value: f.mitigationPlanOption },
    { key: 'recommendations', value: recommendations.map((r, i) => `${recommendations.length > 1 ? `${i + 1}. ` : ''}${r}`).join('\n') },
    { key: 'auditeeResponse', value: f.auditeeResponse }
  ]
    .filter(row => String(row.value || '').trim())
    .map(row => ({ ...row, label: label(row.key) }))
})

const rootCauses = computed(() => (props.finding.rootCause || []).filter(r => r.w1 || r.w2 || r.w3))
const actionPlans = computed(() => props.finding.actionPlans || [])

const planMeta = (plan: ActionPlanItem) => (['targetDate', 'pic', 'finalApprover', 'evidence'] as const)
  .filter(key => plan[key]?.trim())
  .map(key => ({ key, label: label(key), value: plan[key] }))
</script>
