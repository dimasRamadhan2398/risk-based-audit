<template>
  <div class="space-y-4">
    <!-- Header with Statistics and Add Button -->
    <div class="flex flex-col sm:flex-row justify-between items-center">
      <div>
        <h3 class="text-lg font-semibold">{{ t('auditFieldwork.testControls.title') }}</h3>
        <p class="text-sm text-gray-500">{{ t('auditFieldwork.testControls.subtitle') }}</p>
      </div>
      <div class="flex gap-2">
        <div v-if="store.testControls.length > 0" class="flex gap-2 mr-2">
          <span class="inline-flex items-center px-2 py-1 rounded-md text-xs font-medium" :class="getControlEffectivenessColorClass('Effective')">{{ t('auditFieldwork.testControls.effectiveCount', { count: store.effectiveControls }) }}</span>
          <span class="inline-flex items-center px-2 py-1 rounded-md text-xs font-medium" :class="getControlEffectivenessColorClass('Ineffective')">{{ t('auditFieldwork.testControls.ineffectiveCount', { count: store.ineffectiveControls }) }}</span>
        </div>
        <UButton v-if="canWrite" color="primary" icon="i-heroicons-plus" :label="t('auditFieldwork.testControls.addBtn')" @click="store.openTestControlModal()" />
      </div>
    </div>

    <!-- Test Controls List via TableEntities -->
    <TableEntities
      :data="store.testControls"
      :columns="columns"
      :empty-state="{
        icon: 'i-heroicons-shield-check',
        label: t('auditFieldwork.testControls.empty')
      }"
      :ui="{ td: '!whitespace-normal' }"
      class="w-full"
    >
      <template #controlName-cell="{ row }">
        <span class="font-medium text-gray-900 dark:text-white">{{ row.original.controlName }}</span>
      </template>
      <template #controlType-cell="{ row }">
        <UBadge :color="getControlTypeColor(row.original.controlType)" variant="subtle">{{ row.original.controlType }}</UBadge>
      </template>
      <template #unitDivision-cell="{ row }">
        <span class="text-sm text-gray-600 dark:text-gray-300 whitespace-nowrap">{{ store.formatDepartmentName(row.original.unitDivision) }}</span>
      </template>
      <template #testResult-cell="{ row }">
        <span class="inline-flex items-center px-2 py-1 rounded-md text-xs font-medium" :class="getControlEffectivenessColorClass(row.original.testResult)">{{ row.original.testResult }}</span>
      </template>
      <template #finding-cell="{ row }">
        <div
          class="w-full min-w-0 whitespace-normal break-words leading-relaxed text-sm text-gray-600 dark:text-gray-300"
          style="white-space: normal !important; word-break: break-word !important; overflow-wrap: anywhere !important;"
        >
          {{ row.original.finding || '-' }}
        </div>
      </template>
      <template #mitigationPlan-cell="{ row }">
        <div
          class="w-full min-w-0 whitespace-normal break-words leading-relaxed text-sm text-gray-600 dark:text-gray-300"
          style="white-space: normal !important; word-break: break-word !important; overflow-wrap: anywhere !important;"
        >
          {{ row.original.mitigationPlan || '-' }}
        </div>
      </template>
      <template #pic-cell="{ row }">
        <span class="text-sm text-gray-600 dark:text-gray-300 whitespace-nowrap">{{ store.formatEmployeeName(row.original.pic) }}</span>
      </template>
      <template #dueDate-cell="{ row }">
        <span class="text-sm text-gray-600 dark:text-gray-300 whitespace-nowrap">{{ formatDate(row.original.dueDate) || '-' }}</span>
      </template>
      <template #actions-cell="{ row }">
        <div class="flex items-center justify-center gap-1">
          <UTooltip :text="t('common.actions.view') || 'Lihat'">
            <UButton 
              icon="i-heroicons-eye" 
              color="neutral" 
              variant="ghost" 
              size="sm"  
              @click="store.viewTestControl(row.original)" />
          </UTooltip>
          <UTooltip v-if="canWrite" :text="t('common.actions.edit') || 'Ubah'">
            <UButton 
              icon="i-heroicons-pencil-square" 
              color="primary" 
              variant="ghost" 
              size="sm"
              @click="store.editTestControl(row.original)" />
          </UTooltip>
          <UTooltip v-if="canWrite" :text="t('common.actions.delete') || 'Hapus'">
            <UButton 
              icon="i-heroicons-trash" 
              color="error" 
              variant="ghost" 
              size="sm" 
              @click="store.deleteTestControl(row.original)" />
          </UTooltip>
        </div>
      </template>
    </TableEntities>

    <!-- Test Control Modal -->
    <AuditFieldworkTestControlsModal />
  </div>
</template>

<script setup lang="ts">
import { useRbac } from '~/composables/useRbac'
import { computed, onMounted } from 'vue'
import { useAuditFieldworkStore } from '~/stores/audit-fieldwork'
import { useI18n } from '~/composables/useI18n'
import TableEntities from '~/components/shared/TableEntities.vue'
import { formatDate } from '~/utils/dateConverter'
import { getControlEffectivenessColorClass } from '~/utils/riskLevelBadge'
import AuditFieldworkTestControlsModal from '~/components/audit-fieldwork/AuditFieldworkTestControlsModal.vue'

const store = useAuditFieldworkStore()
const { t } = useI18n()
const { canWrite } = useRbac()

const columns = computed(() => [
  { key: 'controlName', accessorKey: 'controlName', header: t('auditFieldwork.testControls.columns.name'), class: 'w-56 min-w-[180px]' },
  { key: 'controlType', accessorKey: 'controlType', header: t('auditFieldwork.testControls.columns.type'), class: 'w-36 min-w-[120px] whitespace-nowrap' },
  { key: 'unitDivision', accessorKey: 'unitDivision', header: t('auditFieldwork.testControls.columns.unitDivision') || t('auditFieldwork.testControls.unitDivision') || 'Unit Divisi', class: 'w-44 min-w-[140px] whitespace-nowrap' },
  { key: 'testResult', accessorKey: 'testResult', header: t('auditFieldwork.testControls.columns.result'), class: 'w-36 min-w-[130px] whitespace-nowrap' },
  {
    key: 'finding',
    accessorKey: 'finding',
    header: t('auditFieldwork.testControls.columns.finding'),
    class: 'w-80 min-w-[240px] max-w-sm !whitespace-normal break-words',
    tdClass: '!whitespace-normal break-words'
  },
  {
    key: 'mitigationPlan',
    accessorKey: 'mitigationPlan',
    header: t('auditFieldwork.testControls.columns.mitigation'),
    class: 'w-80 min-w-[240px] max-w-sm !whitespace-normal break-words',
    tdClass: '!whitespace-normal break-words'
  },
  { key: 'pic', accessorKey: 'pic', header: t('auditFieldwork.testControls.columns.pic') || t('auditFieldwork.testControls.pic') || 'PIC', class: 'w-44 min-w-[140px] whitespace-nowrap' },
  { key: 'dueDate', accessorKey: 'dueDate', header: t('auditFieldwork.testControls.columns.dueDate') || t('auditFieldwork.testControls.dueDate'), class: 'w-36 min-w-[120px] whitespace-nowrap' },
  { key: 'actions', accessorKey: 'actions', header: t('auditFieldwork.testControls.columns.actions'), class: 'w-24 min-w-[90px] whitespace-nowrap text-center' }
])

const getControlTypeColor = (type: string) => {
  const colors: Record<string, "success" | "warning" | "info" | "neutral" | "primary"> = {
    'Preventive': 'success',
    'Detective': 'warning',
    'Corrective': 'info',
    'Manual': 'neutral',
    'Automated': 'primary'
  }
  return colors[type] || 'neutral'
}

onMounted(() => {
  store.fetchEmployees()
  store.fetchDepartments()
})
</script>
