<template>
  <div
    class="rounded-lg border border-[var(--border-main)] bg-[var(--bg-surface)]"
    data-testid="region-panel"
  >
    <!-- No region on the PKAT row -->
    <p
      v-if="!ids.length"
      class="flex items-center gap-1.5 px-3 py-2 text-xs text-[var(--text-muted)]"
      data-testid="region-panel-empty"
    >
      <UIcon
        name="i-lucide-map-pin-off"
        class="h-3.5 w-3.5 shrink-0"
      />
      {{ t('auditActivityPlan.region.none') }}
    </p>

    <template v-else>
      <button
        type="button"
        class="flex w-full items-center justify-between gap-2 px-3 py-2 text-left"
        :aria-expanded="open"
        data-testid="region-panel-toggle"
        @click="open = !open"
      >
        <span class="flex min-w-0 flex-wrap items-center gap-1.5">
          <UIcon
            name="i-lucide-map-pinned"
            class="h-4 w-4 shrink-0 text-primary"
          />
          <span class="text-xs font-semibold text-[var(--text-main)]">
            {{ t('auditActivityPlan.region.title', { count: ids.length }) }}
          </span>
          <template v-if="!open">
            <UBadge
              v-for="(name, i) in names"
              :key="`${ids[i]}-chip`"
              color="neutral"
              variant="soft"
              size="sm"
            >
              {{ name }}
            </UBadge>
          </template>
        </span>
        <UIcon
          :name="open ? 'i-lucide-chevron-up' : 'i-lucide-chevron-down'"
          class="h-4 w-4 shrink-0 text-[var(--text-muted)]"
        />
      </button>

      <div
        v-if="open"
        class="grid grid-cols-1 gap-3 border-t border-[var(--border-main)] p-3 md:grid-cols-2"
      >
        <div
          v-for="(id, i) in ids"
          :key="id"
          class="space-y-2 rounded-md border border-dashed border-[var(--border-main)] p-3 text-xs"
          data-testid="region-panel-item"
        >
          <div class="flex flex-wrap items-center gap-1.5">
            <span class="font-semibold text-sm text-[var(--text-main)]">
              {{ detailOf(id)?.name || names[i] }}
            </span>
            <UBadge
              v-if="detailOf(id)?.code"
              color="neutral"
              variant="outline"
              size="sm"
              class="font-mono"
            >
              {{ detailOf(id)?.code }}
            </UBadge>
            <UBadge
              v-if="detailOf(id)?.scope"
              color="primary"
              variant="subtle"
              size="sm"
            >
              {{ detailOf(id)?.scope === 'INTERNATIONAL' ? t('auditActivityPlan.region.scopeInternational') : t('auditActivityPlan.region.scopeDomestic') }}
            </UBadge>
            <UBadge
              v-if="detailOf(id) && detailOf(id)?.is_active === false"
              color="warning"
              variant="subtle"
              size="sm"
            >
              {{ t('auditActivityPlan.region.inactive') }}
            </UBadge>
          </div>

          <!-- Loading -->
          <p
            v-if="statusOf(id) === 'loading' || !statusOf(id)"
            class="flex items-center gap-1.5 text-[var(--text-muted)]"
          >
            <UIcon
              name="i-lucide-loader-2"
              class="h-3.5 w-3.5 animate-spin"
            />
            {{ t('auditActivityPlan.region.loading') }}
          </p>

          <!-- Error -->
          <div
            v-else-if="statusOf(id) === 'error'"
            class="flex flex-wrap items-center gap-2 text-error-600 dark:text-error-400"
            role="alert"
          >
            <UIcon
              name="i-lucide-circle-alert"
              class="h-3.5 w-3.5 shrink-0"
            />
            <span class="flex-1">{{ store.regionDetailError(id) }}</span>
            <UButton
              size="xs"
              color="error"
              variant="link"
              icon="i-lucide-refresh-cw"
              :label="t('auditActivityPlan.retry')"
              @click="store.loadRegionDetails([id], true)"
            />
          </div>

          <template v-else-if="detailOf(id)">
            <p class="flex items-center gap-1.5 text-[var(--text-main)]">
              <UIcon
                name="i-lucide-user-round"
                class="h-3.5 w-3.5 shrink-0 text-[var(--text-muted)]"
              />
              <span class="text-[var(--text-muted)]">{{ t('auditActivityPlan.region.head') }}:</span>
              <span class="font-medium">{{ detailOf(id)?.head_employee_name || t('auditActivityPlan.region.noHead') }}</span>
            </p>

            <div>
              <p class="mb-1 text-[var(--text-muted)]">
                {{ t('auditActivityPlan.region.branches', { count: branchesOf(id).length }) }}
              </p>
              <p
                v-if="!branchesOf(id).length"
                class="italic text-[var(--text-muted)]"
              >
                {{ t('auditActivityPlan.region.noBranches') }}
              </p>
              <ul
                v-else
                class="space-y-1"
              >
                <li
                  v-for="branch in visibleBranches(id)"
                  :key="branch.id"
                  class="flex items-start gap-1.5"
                  data-testid="region-panel-branch"
                >
                  <UIcon
                    name="i-lucide-building-2"
                    class="mt-0.5 h-3.5 w-3.5 shrink-0 text-[var(--text-muted)]"
                  />
                  <span class="min-w-0">
                    <span
                      class="font-medium text-[var(--text-main)]"
                      :class="branch.is_active === false ? 'line-through opacity-70' : ''"
                    >{{ branch.name }}</span>
                    <span
                      v-if="branchLocationLabel(branch)"
                      class="text-[var(--text-muted)]"
                    > · {{ branchLocationLabel(branch) }}</span>
                  </span>
                </li>
              </ul>
              <button
                v-if="branchesOf(id).length > REGION_BRANCH_PREVIEW"
                type="button"
                class="mt-1 font-medium text-primary hover:underline"
                @click="toggleBranches(id)"
              >
                {{ expandedBranches[id] ? t('auditActivityPlan.region.showLess') : t('auditActivityPlan.region.showAll', { count: branchesOf(id).length }) }}
              </button>
            </div>
          </template>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useActivityPlanStore } from '~/stores/activity-plan'
import { useI18n } from '~/composables/useI18n'
import type { RegionBranch, RegionDetail } from '~/types/master'
import {
  REGION_BRANCH_PREVIEW,
  branchLocationLabel,
  isRegionPanelLong,
  normalizeRegionIds,
  regionDisplayNames
} from '~/utils/regionDisplay'

/**
 * Regions of one RKA row (from its PKAT row): name, head and branches of each region, read live from
 * master-service GET /regions/:id through the store cache. Starts collapsed when the row has many
 * regions; details load when the panel is open.
 */
const props = defineProps<{
  regionIds?: string[] | null
  /** Server snapshot, same order as regionIds; shown until (or if) the detail does not load. */
  regionNames?: string[] | null
}>()

const { t } = useI18n()
const store = useActivityPlanStore()

const ids = computed(() => normalizeRegionIds(props.regionIds))
const names = computed(() => regionDisplayNames(ids.value, props.regionNames))

const open = ref(!isRegionPanelLong(ids.value.length))
const expandedBranches = reactive<Record<string, boolean>>({})

const detailOf = (id: string): RegionDetail | null => store.regionDetails[id]?.region ?? null
const statusOf = (id: string) => store.regionDetails[id]?.status
const branchesOf = (id: string): RegionBranch[] => detailOf(id)?.branches ?? []
const visibleBranches = (id: string) => expandedBranches[id] ? branchesOf(id) : branchesOf(id).slice(0, REGION_BRANCH_PREVIEW)
const toggleBranches = (id: string) => {
  expandedBranches[id] = !expandedBranches[id]
}

// Load only what is shown; the store skips ids already loaded (or failed: retry is explicit)
watch([open, ids], ([isOpen, list]) => {
  if (isOpen && list.length) void store.loadRegionDetails(list)
}, { immediate: true })
</script>
