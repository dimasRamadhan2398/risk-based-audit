<template>
  <section
    v-if="visible"
    class="dashboard-card rounded-xl"
    :class="hidden ? 'px-5 py-3' : 'p-5'"
    aria-labelledby="setup-checklist-title"
  >
    <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
      <div class="min-w-0">
        <div class="flex flex-wrap items-baseline gap-x-3">
          <h2
            id="setup-checklist-title"
            class="text-base font-bold text-slate-900 dark:text-white"
          >
            {{ t('setupChecklist.title') }}
          </h2>
          <span class="text-sm font-semibold text-slate-500 dark:text-slate-400 tabular-nums">
            {{ t('setupChecklist.progress', { done: doneCount, total }) }}
          </span>
        </div>
        <p
          v-if="!hidden"
          class="text-sm text-slate-500 dark:text-slate-400 mt-1"
        >
          {{ t('setupChecklist.subtitle') }}
        </p>
      </div>
      <UButton
        :label="hidden ? t('setupChecklist.show') : t('setupChecklist.hide')"
        :trailing-icon="hidden ? 'i-lucide-chevron-down' : 'i-lucide-chevron-up'"
        :aria-expanded="!hidden"
        color="neutral"
        variant="ghost"
        size="sm"
        class="cursor-pointer shrink-0"
        @click="toggleHidden"
      />
    </div>

    <template v-if="!hidden">
      <UProgress
        :model-value="doneCount"
        :max="total"
        size="sm"
        class="mt-3"
      />

      <ol class="mt-3 divide-y divide-slate-100 dark:divide-slate-800">
        <li
          v-for="step in steps"
          :key="step.id"
          class="flex flex-col sm:flex-row sm:items-center gap-2 sm:gap-4 py-3"
        >
          <div class="flex items-start gap-3 min-w-0 flex-1">
            <UIcon
              :name="statusIcon[step.status].name"
              :class="statusIcon[step.status].class"
              class="size-5 shrink-0 mt-0.5"
              aria-hidden="true"
            />
            <div class="min-w-0">
              <p
                class="text-sm font-semibold"
                :class="step.status === 'done' ? 'text-slate-500 dark:text-slate-400' : 'text-slate-900 dark:text-white'"
              >
                {{ t(`setupChecklist.steps.${step.id}.title`) }}
              </p>
              <template v-if="step.status !== 'done'">
                <p class="text-xs text-slate-500 dark:text-slate-400 mt-0.5">
                  {{ t(`setupChecklist.steps.${step.id}.description`) }}
                </p>
                <p
                  v-if="step.waitingFor"
                  class="text-xs text-amber-600 dark:text-amber-400 mt-1"
                >
                  {{ t('setupChecklist.waitingFor', { step: t(`setupChecklist.steps.${step.waitingFor}.title`) }) }}
                </p>
                <p
                  v-if="step.status === 'error'"
                  class="text-xs text-amber-600 dark:text-amber-400 mt-1"
                >
                  {{ t('setupChecklist.couldNotCheck') }}
                </p>
              </template>
            </div>
          </div>

          <div class="shrink-0 pl-8 sm:pl-0">
            <span
              v-if="step.status === 'done'"
              class="text-xs font-semibold text-emerald-600 dark:text-emerald-400"
            >
              {{ t('setupChecklist.done') }}
            </span>
            <UButton
              v-else-if="step.status === 'error'"
              :label="t('setupChecklist.retry')"
              :loading="retrying[step.id]"
              icon="i-lucide-rotate-cw"
              color="neutral"
              variant="outline"
              size="sm"
              class="cursor-pointer"
              @click="retry(step.id)"
            />
            <UButton
              v-else
              :to="step.to"
              :label="t(`setupChecklist.steps.${step.id}.action`)"
              :variant="step.waitingFor ? 'outline' : 'solid'"
              :color="step.waitingFor ? 'neutral' : 'primary'"
              trailing-icon="i-lucide-arrow-right"
              size="sm"
            />
          </div>
        </li>
      </ol>
    </template>
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from '~/composables/useI18n'
import { useRbac } from '~/composables/useRbac'
import { useSetupChecklist } from '~/composables/useSetupChecklist'
import { readSetupHidden, writeSetupHidden, type SetupStepStatus } from '~/utils/setupChecklist'

// Rendered for admins only (the parent guards with isAdmin), so nobody else triggers the checks
const { t } = useI18n()
const { getCurrentUserId } = useRbac()
const { steps, total, doneCount, visible, retrying, load, retry } = useSetupChecklist()

const statusIcon: Record<SetupStepStatus, { name: string, class: string }> = {
  checking: { name: 'i-lucide-loader-circle', class: 'animate-spin text-slate-400' },
  done: { name: 'i-lucide-circle-check', class: 'text-emerald-500' },
  todo: { name: 'i-lucide-circle', class: 'text-slate-300 dark:text-slate-600' },
  error: { name: 'i-lucide-circle-alert', class: 'text-amber-500' }
}

const hidden = ref(false)
const toggleHidden = () => {
  hidden.value = !hidden.value
  writeSetupHidden(getCurrentUserId(), hidden.value)
}

onMounted(() => {
  hidden.value = readSetupHidden(getCurrentUserId())
  load()
})
</script>
