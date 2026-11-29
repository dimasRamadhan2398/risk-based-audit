<template>
  <UModal
    v-model:open="open"
    dismissible
    :ui="{ content: 'w-[calc(100vw-2rem)] sm:w-full sm:max-w-2xl max-h-[90vh] flex flex-col bg-white dark:bg-gray-900 border border-gray-200 dark:border-gray-800 rounded-2xl shadow-xl overflow-hidden' }"
  >
    <template #content>
      <div
        v-if="region"
        class="relative bg-[var(--bg-main)] rounded-xl shadow-2xl flex flex-col max-h-[90vh] border border-[var(--border-main)] transition-colors duration-300"
      >
        <!-- Header -->
        <div class="px-4 sm:px-6 py-4 border-b border-[var(--border-main)] bg-[var(--bg-surface)] rounded-t-xl flex justify-between items-start gap-3 transition-colors duration-300">
          <div class="flex items-start gap-3 min-w-0">
            <UIcon
              name="i-heroicons-globe-asia-australia"
              class="text-primary-500 text-2xl shrink-0 mt-0.5"
            />
            <div class="min-w-0">
              <h3 class="text-lg font-bold text-[var(--text-main)] break-words">
                {{ region.name }}
              </h3>
              <div class="flex flex-wrap items-center gap-2 mt-1">
                <span class="font-mono text-xs font-bold text-gray-500">{{ region.code }}</span>
                <UBadge
                  :color="region.scope === 'INTERNATIONAL' ? 'info' : 'primary'"
                  variant="subtle"
                  size="sm"
                >
                  {{ t(regionScopeLabelKey(region.scope)) }}
                </UBadge>
                <UBadge
                  :color="region.is_active ? 'secondary' : 'error'"
                  variant="subtle"
                  size="sm"
                >
                  {{ region.is_active ? t('masterData.region.active') : t('masterData.region.inactive') }}
                </UBadge>
              </div>
            </div>
          </div>
          <UIcon
            name="i-heroicons-x-mark"
            class="text-primary-400 hover:text-primary-600 text-2xl cursor-pointer shrink-0"
            @click="store.closeDetail"
          />
        </div>

        <!-- Body -->
        <div class="p-4 sm:p-6 overflow-y-auto space-y-6">
          <dl class="grid grid-cols-1 sm:grid-cols-2 gap-4 text-sm">
            <div>
              <dt class="text-xs uppercase tracking-wide text-gray-500">
                {{ t('masterData.region.detail.head') }}
              </dt>
              <dd class="mt-1 font-medium">
                {{ region.head_employee_name || t('masterData.region.detail.noHead') }}
              </dd>
            </div>
            <div>
              <dt class="text-xs uppercase tracking-wide text-gray-500">
                {{ t('masterData.region.detail.sortOrder') }}
              </dt>
              <dd class="mt-1 font-medium">
                {{ region.sort_order ?? 0 }}
              </dd>
            </div>
            <div class="sm:col-span-2">
              <dt class="text-xs uppercase tracking-wide text-gray-500">
                {{ t('masterData.region.detail.description') }}
              </dt>
              <dd class="mt-1 whitespace-pre-line">
                {{ region.description || '-' }}
              </dd>
            </div>
          </dl>

          <div class="space-y-3">
            <h4 class="text-sm uppercase tracking-wide text-primary-500 font-bold border-b border-[var(--border-main)] pb-2">
              {{ t('masterData.region.detail.branches') }}
              <span
                v-if="!store.detailLoading && !store.detailError"
                class="text-gray-500 font-normal normal-case"
              >
                ({{ region.branches.length }})
              </span>
            </h4>

            <div
              v-if="store.detailLoading"
              class="flex justify-center py-6"
            >
              <ULoadingIcon />
            </div>

            <UAlert
              v-else-if="store.detailError"
              color="error"
              variant="soft"
              :title="store.detailError"
              icon="i-heroicons-exclamation-circle"
            />

            <p
              v-else-if="region.branches.length === 0"
              class="text-sm text-gray-500 py-2"
            >
              {{ t('masterData.region.detail.noBranches') }}
            </p>

            <ul
              v-else
              class="divide-y divide-gray-100 dark:divide-gray-800 rounded-lg border border-gray-200 dark:border-gray-800"
            >
              <li
                v-for="branch in region.branches"
                :key="branch.id"
                class="px-3 py-2 flex items-center justify-between gap-3"
              >
                <div class="min-w-0">
                  <p class="text-sm font-medium truncate">
                    {{ branch.name }}
                  </p>
                  <p class="text-xs text-gray-500 truncate">
                    {{ branchPlace(branch) }}
                  </p>
                </div>
                <UBadge
                  :color="branch.is_active ? 'secondary' : 'error'"
                  variant="subtle"
                  size="sm"
                  class="shrink-0"
                >
                  {{ branch.is_active ? t('masterData.region.active') : t('masterData.region.inactive') }}
                </UBadge>
              </li>
            </ul>
          </div>
        </div>

        <!-- Footer -->
        <div class="px-4 sm:px-6 py-4 bg-[var(--bg-surface)] border-t border-[var(--border-main)] rounded-b-xl flex flex-col-reverse sm:flex-row justify-end gap-3">
          <UButton
            v-if="canWriteMasterData"
            :label="t('masterData.region.detail.edit')"
            icon="i-heroicons-pencil"
            color="primary"
            variant="soft"
            class="w-full sm:w-auto justify-center text-center"
            @click="editFromDetail"
          />
          <UButton
            :label="t('masterData.region.detail.close')"
            color="neutral"
            variant="ghost"
            class="w-full sm:w-auto justify-center text-center"
            @click="store.closeDetail"
          />
        </div>
      </div>
    </template>
  </UModal>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { RegionBranch } from '~/types/master'
import { useRbac } from '~/composables/useRbac'
import { useRegionStore } from '~/stores/region'
import { useI18n } from '~/composables/useI18n'
import { regionScopeLabelKey } from '~/utils/region'

const store = useRegionStore()
const { t } = useI18n()
const { canWriteMasterData } = useRbac()

const region = computed(() => store.detail)

const open = computed({
  get: () => store.showDetail,
  set: (value: boolean) => {
    if (!value) store.closeDetail()
  }
})

const branchPlace = (branch: RegionBranch) =>
  [branch.city, branch.province, branch.country].filter(Boolean).join(', ') || '-'

const editFromDetail = () => {
  const current = store.detail
  if (!current) return
  // The detail payload is a full Region plus branches; edit the Region part.
  const { branches: _branches, ...row } = current
  store.closeDetail()
  store.handleEdit(row)
}
</script>
