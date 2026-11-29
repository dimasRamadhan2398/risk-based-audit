<template>
  <div class="space-y-4">
    <div>
      <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <h2 class="text-lg font-bold">
          {{ t('masterData.region.listTitle') }}
        </h2>
        <UButton
          v-if="canWriteMasterData"
          :label="t('masterData.region.add')"
          icon="i-heroicons-plus"
          color="primary"
          class="w-full sm:w-auto justify-center text-center"
          @click="store.openCreateModal"
        />
      </div>
    </div>

    <!-- Search & Filter -->
    <div class="mb-4 flex flex-wrap gap-2 sm:gap-4 items-center w-full">
      <CommonSearchInput
        v-model="searchInput"
        :placeholder="t('masterData.region.searchPlaceholder')"
        class="w-full sm:w-64"
        @keyup.enter="handleSearch"
        @clear="handleSearch"
      />
      <USelectMenu
        :model-value="store.scopeFilter || ALL_SCOPES"
        :items="scopeFilterItems"
        value-key="value"
        :search-input="false"
        class="w-full sm:w-56"
        @update:model-value="onScopeChange"
      />
    </div>

    <!-- Loading State -->
    <div
      v-if="store.loading"
      class="flex justify-center py-8"
    >
      <ULoadingIcon />
    </div>

    <!-- Error State -->
    <div
      v-else-if="store.errorMsg"
      class="py-4"
    >
      <UAlert
        color="error"
        variant="soft"
        :title="store.errorMsg"
        icon="i-heroicons-exclamation-circle"
      />
    </div>

    <!-- Empty State -->
    <div
      v-else-if="store.regions.length === 0"
      class="py-8 text-center"
    >
      <UIcon
        name="i-heroicons-globe-asia-australia"
        class="text-4xl text-gray-400 mb-2"
      />
      <p class="text-gray-500">
        {{ store.hasFilters ? t('masterData.region.emptyFiltered') : t('masterData.region.empty') }}
      </p>
    </div>

    <!-- Table & Pagination via TableEntities (client-side: the API returns a flat list) -->
    <div
      v-else
      class="space-y-4"
    >
      <!-- Desktop View (>= md): Full Table Entities -->
      <div class="hidden md:block">
        <TableEntities
          v-model:page="regionPage"
          :items-per-page="itemsPerPage"
          :data="store.regions"
          :columns="store.columns"
          :loading="store.loading"
          :show-pagination="true"
        >
          <template #code-cell="{ row }">
            <span class="font-mono text-xs font-bold">{{ row.original.code }}</span>
          </template>

          <template #name-cell="{ row }">
            <button
              type="button"
              class="font-medium text-primary-600 hover:underline text-left"
              @click="store.openDetail(row.original)"
            >
              {{ row.original.name }}
            </button>
          </template>

          <template #scope-cell="{ row }">
            <UBadge
              :color="row.original.scope === 'INTERNATIONAL' ? 'info' : 'primary'"
              variant="subtle"
            >
              {{ t(regionScopeLabelKey(row.original.scope)) }}
            </UBadge>
          </template>

          <template #head_employee_name-cell="{ row }">
            <span class="text-sm">{{ row.original.head_employee_name || '-' }}</span>
          </template>

          <template #branch_count-cell="{ row }">
            <span class="text-sm">{{ row.original.branch_count ?? 0 }}</span>
          </template>

          <template #is_active-cell="{ row }">
            <UBadge
              :color="row.original.is_active ? 'secondary' : 'error'"
              variant="subtle"
            >
              {{ row.original.is_active ? t('masterData.region.active') : t('masterData.region.inactive') }}
            </UBadge>
          </template>

          <template #actions-cell="{ row }">
            <div class="flex gap-1">
              <UButton
                icon="i-heroicons-eye"
                color="neutral"
                variant="ghost"
                size="sm"
                :aria-label="t('masterData.region.detail.open')"
                @click="store.openDetail(row.original)"
              />
              <UButton
                v-if="canWriteMasterData"
                icon="i-heroicons-pencil"
                color="primary"
                variant="ghost"
                size="sm"
                @click="store.handleEdit(row.original)"
              />
              <UButton
                v-if="canWriteMasterData"
                icon="i-heroicons-trash"
                color="error"
                variant="ghost"
                size="sm"
                @click="handleDelete(row.original)"
              />
            </div>
          </template>
        </TableEntities>
      </div>

      <!-- Mobile & Tablet View (< md): Stacked Cards List -->
      <div class="block md:hidden space-y-3">
        <div
          v-for="(region, index) in paginatedRegions"
          :key="region.id || index"
          class="p-4 rounded-xl border border-gray-200 dark:border-gray-800 bg-[var(--bg-surface)] hover:border-primary-500/40 dark:hover:border-primary-500/40 transition-all shadow-xs space-y-3"
        >
          <!-- Card Header: Code + Scope + Active Badge -->
          <div class="flex items-center justify-between gap-2">
            <span class="inline-flex items-center gap-1 font-mono text-[11px] font-bold text-primary-600 dark:text-primary-400 bg-primary-50 dark:bg-primary-950/40 px-2 py-0.5 rounded-md border border-primary-200/50 dark:border-primary-800/40">
              <UIcon
                name="i-heroicons-globe-asia-australia"
                class="size-3"
              />
              {{ region.code }}
            </span>
            <div class="flex items-center gap-1">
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

          <!-- Card Body: Name, Head, Branch count -->
          <div>
            <button
              type="button"
              class="text-sm font-bold text-gray-900 dark:text-white leading-snug text-left hover:underline"
              @click="store.openDetail(region)"
            >
              {{ region.name }}
            </button>
            <div class="flex items-center gap-1.5 text-xs text-slate-500 dark:text-slate-400 mt-1">
              <UIcon
                name="i-heroicons-user"
                class="size-3.5 text-slate-400 shrink-0"
              />
              <span class="truncate">{{ region.head_employee_name || t('masterData.region.detail.noHead') }}</span>
            </div>
            <div class="flex items-center gap-1.5 text-xs text-slate-500 dark:text-slate-400 mt-1">
              <UIcon
                name="i-heroicons-map-pin"
                class="size-3.5 text-slate-400 shrink-0"
              />
              <span>{{ t('masterData.region.detail.branchCount', { count: region.branch_count ?? 0 }) }}</span>
            </div>
          </div>

          <!-- Card Footer: Index & Action Buttons -->
          <div class="flex items-center justify-between pt-2 border-t border-gray-100 dark:border-gray-800">
            <span class="text-xs text-slate-400 font-mono">
              #{{ (regionPage - 1) * itemsPerPage + index + 1 }}
            </span>
            <div class="flex items-center gap-1">
              <UButton
                icon="i-heroicons-eye"
                color="neutral"
                variant="ghost"
                size="md"
                :aria-label="t('masterData.region.detail.open')"
                @click="store.openDetail(region)"
              />
              <UButton
                v-if="canWriteMasterData"
                icon="i-heroicons-pencil"
                color="warning"
                variant="ghost"
                size="md"
                @click="store.handleEdit(region)"
              />
              <UButton
                v-if="canWriteMasterData"
                icon="i-heroicons-trash"
                color="error"
                variant="ghost"
                size="md"
                @click="handleDelete(region)"
              />
            </div>
          </div>
        </div>

        <!-- Mobile Pagination Controls -->
        <div
          v-if="store.regions.length > itemsPerPage"
          class="flex flex-col sm:flex-row items-center justify-between gap-3 pt-3 border-t border-slate-100 dark:border-slate-800"
        >
          <span class="text-xs text-slate-500 dark:text-slate-400">
            {{ (regionPage - 1) * itemsPerPage + 1 }}-{{ Math.min(regionPage * itemsPerPage, store.regions.length) }} / {{ store.regions.length }}
          </span>
          <UPagination
            v-model:page="regionPage"
            :items-per-page="itemsPerPage"
            :total="store.regions.length"
            size="sm"
            active-color="primary"
            color="neutral"
            variant="outline"
            class="max-w-full overflow-x-auto"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted } from 'vue'
import { useRbac } from '~/composables/useRbac'
import { REGION_SCOPES } from '~/types/master'
import type { Region } from '~/types/master'
import { useRegionStore } from '~/stores/region'
import { useI18n } from '~/composables/useI18n'
import { isRegionScope, regionScopeLabelKey } from '~/utils/region'

const store = useRegionStore()
const toast = useAppToast()
const { t } = useI18n()
const { canWriteMasterData } = useRbac()

// Local search state
const searchInput = ref(store.search)
const regionPage = ref(1)
const itemsPerPage = ref(10)

// Select items need a non-empty value; 'ALL' maps to "no scope filter".
const ALL_SCOPES = 'ALL'
const scopeFilterItems = computed(() => [
  { label: t('masterData.region.scope.all'), value: ALL_SCOPES },
  ...REGION_SCOPES.map(s => ({ label: t(regionScopeLabelKey(s)), value: s }))
])

const onScopeChange = (value: string | null | undefined) => {
  store.setScopeFilter(isRegionScope(value) ? value : '')
}

const paginatedRegions = computed(() => {
  const start = (regionPage.value - 1) * itemsPerPage.value
  return store.regions.slice(start, start + itemsPerPage.value)
})

watch(() => [store.search, store.scopeFilter], () => {
  regionPage.value = 1
})

const handleSearch = () => {
  store.setSearch(searchInput.value)
}

const handleDelete = async (region: Region) => {
  const deleted = await store.handleDelete(region)
  if (deleted) {
    toast.success(t('masterData.region.deleted'))
  } else if (store.deleteError) {
    toast.error(store.deleteError)
  }
}

// Fetch data on mount
onMounted(() => {
  store.fetchRegions()
})
</script>
