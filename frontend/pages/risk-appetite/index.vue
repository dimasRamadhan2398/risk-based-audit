<template>
  <div class="p-4 sm:p-6 max-w-full mx-auto space-y-6 sm:space-y-8 bg-gray-50 dark:bg-gray-950 min-h-screen min-w-0">
    <!-- Header -->
    <div class="flex flex-wrap justify-between items-center gap-3 pb-4 border-b border-gray-200 dark:border-gray-800">
      <div>
        <h1 class="text-xl sm:text-2xl font-bold text-gray-900 dark:text-white tracking-wider">{{ t('riskAppetite.title') }}</h1>
        <p class="text-xs sm:text-sm text-gray-500 dark:text-gray-400">{{ t('riskAppetite.subtitle') }}</p>
      </div>
      <!-- <ImportWizardModal
        module-id="risk.risk_appetite"
        @imported="handleStatementsImported"
      /> -->
    </div>

    <!-- KPI Summary Section -->
    <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4 sm:gap-6">
      <UCard :ui="{ body: 'p-5' }" class="group shadow-md border border-gray-200 dark:border-gray-800 dark:bg-gray-900 hover:shadow-lg transition-all duration-300">
        <div class="flex items-center justify-between">
          <div>
            <p class="text-md font-bold text-gray-500 dark:text-gray-400 uppercase tracking-wider">{{ t('riskAppetite.kpi.complianceLevel') }}</p>
            <h3 class="text-2xl font-black mt-1 tabular-nums" :class="complianceColor">
              {{ compliancePercentage }}%
            </h3>
          </div>
          <div class="size-12 rounded-xl flex items-center justify-center ring-1 shadow-xs transition-all duration-300 group-hover:scale-105" :class="complianceBg">
            <UIcon :name="complianceIcon" class="size-6" />
          </div>
        </div>
        <p class="text-[10px] text-gray-400 mt-2 font-medium">
          {{ t('riskAppetite.kpi.compliantSubtitle', { compliant: compliantCount, total: totalRisks }) }}
        </p>
      </UCard>

      <UCard :ui="{ body: 'p-5' }" class="group shadow-md border border-gray-200 dark:border-gray-800 dark:bg-gray-900 hover:shadow-lg transition-all duration-300">
        <div class="flex items-center justify-between">
          <div>
            <p class="text-md font-bold text-gray-500 dark:text-gray-400 uppercase tracking-wider">{{ t('riskAppetite.kpi.totalRisks') }}</p>
            <h3 class="text-2xl font-black mt-1 text-gray-900 dark:text-white tabular-nums">
              {{ totalRisks }}
            </h3>
          </div>
          <div class="size-12 rounded-xl flex items-center justify-center ring-1 ring-primary-500/20 bg-primary-500/10 text-primary-600 dark:text-primary-400 shadow-xs transition-all duration-300 group-hover:scale-105">
            <UIcon name="i-heroicons-chart-bar" class="size-6" />
          </div>
        </div>
        <p class="text-[10px] text-gray-400 dark:text-gray-500 mt-2 font-medium">{{ t('riskAppetite.kpi.totalSubtitle') }}</p>
      </UCard>

      <UCard :ui="{ body: 'p-5' }" class="group shadow-md border border-gray-200 dark:border-gray-800 dark:bg-gray-900 hover:shadow-lg transition-all duration-300">
        <div class="flex items-center justify-between">
          <div>
            <p class="text-md font-bold text-gray-500 dark:text-gray-400 uppercase tracking-wider">{{ t('riskAppetite.kpi.acceptableRisks') }}</p>
            <h3 class="text-2xl font-black mt-1 text-emerald-600 dark:text-emerald-400 tabular-nums">
              {{ acceptableCount }}
            </h3>
          </div>
          <div class="size-12 rounded-xl flex items-center justify-center ring-1 ring-emerald-500/20 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400 shadow-xs transition-all duration-300 group-hover:scale-105">
            <UIcon name="i-heroicons-check-circle" class="size-6" />
          </div>
        </div>
        <p class="text-[10px] text-gray-400 dark:text-gray-500 mt-2 font-medium">{{ t('riskAppetite.kpi.acceptableSubtitle') }}</p>
      </UCard>

      <UCard :ui="{ body: 'p-5' }" class="group shadow-md border border-gray-200 dark:border-gray-800 dark:bg-gray-900 hover:shadow-lg transition-all duration-300">
        <div class="flex items-center justify-between">
          <div>
            <p class="text-md font-bold text-gray-500 dark:text-gray-400 uppercase tracking-wider">{{ t('riskAppetite.kpi.appetiteViolations') }}</p>
            <h3 class="text-2xl font-black mt-1" :class="violatingCount > 0 ? 'text-rose-600 dark:text-rose-400' : 'text-gray-900 dark:text-white'">
              {{ violatingCount }}
            </h3>
          </div>
          <div
            class="size-12 rounded-xl flex items-center justify-center ring-1 shadow-xs transition-all duration-300 group-hover:scale-105"
            :class="violatingCount > 0 ? 'ring-rose-500/20 bg-rose-500/10 text-rose-600 dark:text-rose-400 animate-pulse' : 'ring-neutral-500/20 bg-neutral-500/10 text-neutral-500 dark:text-neutral-400'"
          >
            <UIcon name="i-heroicons-exclamation-triangle" class="size-6" />
          </div>
        </div>
        <p class="text-[10px] text-gray-400 dark:text-gray-500 mt-2 font-medium">{{ t('riskAppetite.kpi.violationsSubtitle') }}</p>
      </UCard>
    </div>

    <!-- Tabs Container -->
    <UCard :ui="{ root: 'bg-transparent!', body: 'p-0 bg-transparent!' }" class="overflow-hidden border border-gray-200 dark:border-gray-800">
      <UTabs v-model="activeTab" :items="tabs" class="w-full">
        <template #content="{ item }">
          <!-- Tab 1: Guidelines & Rules -->
          <div v-if="item.key === 'overview'" class="p-4 sm:p-6 space-y-6">
            <div class="bg-blue-50/50 dark:bg-blue-900/20 border border-blue-100 dark:border-blue-900/50 rounded-xl p-4 sm:p-5 space-y-3">
              <h3 class="text-base font-bold text-blue-900 dark:text-blue-100 flex items-center gap-2">
                <UIcon name="i-heroicons-information-circle" class="w-5 h-5" />
                {{ t('riskAppetite.guidelines.title') }}
              </h3>
              <p class="text-md text-blue-800 dark:text-blue-200 leading-relaxed">
                {{ t('riskAppetite.guidelines.desc') }}
              </p>
            </div>

            <div class="grid grid-cols-1 md:grid-cols-2 gap-6">
              <!-- Zone 1: Acceptable -->
              <div class="border border-green-600 bg-green-600 dark:bg-green-900 dark:border-green-900 rounded-xl p-4 sm:p-6 space-y-4">
                <div class="flex items-center gap-3">
                  <div class="p-2 bg-white/20 text-white rounded-lg">
                    <UIcon name="i-heroicons-check-badge" class="w-6 h-6" />
                  </div>
                  <div>
                    <h4 class="font-extrabold text-white!">{{ t('riskAppetite.guidelines.acceptableZone.title') }}</h4>
                    <p class="text-md text-white/90!">{{ t('riskAppetite.guidelines.acceptableZone.desc') }}</p>
                  </div>
                </div>

                <div class="space-y-2">
                  <div class="flex items-center gap-2 text-md font-bold text-white">
                    <div class="w-3 h-3 rounded ring-2 ring-white" :class="getRiskLevelDotClass('Low')"></div>
                    <span>{{ t('riskAppetite.guidelines.acceptableZone.low') }}</span>
                  </div>
                  <div class="flex items-center gap-2 text-md font-bold text-white">
                    <div class="w-3 h-3 rounded ring-2 ring-white" :class="getRiskLevelDotClass('Low to Medium')"></div>
                    <span>{{ t('riskAppetite.guidelines.acceptableZone.lowMod') }}</span>
                  </div>
                </div>

                <p class="text-md leading-normal text-white/90! italic">
                  {{ t('riskAppetite.guidelines.acceptableZone.note') }}
                </p>
              </div>

              <!-- Zone 2: Mitigation Required -->
              <div class="border border-orange-500 bg-orange-500 dark:bg-orange-900 dark:border-orange-900 rounded-xl p-4 sm:p-6 space-y-4">
                <div class="flex items-center gap-3">
                  <div class="p-2 bg-white/20 text-white rounded-lg">
                    <UIcon name="i-heroicons-shield-exclamation" class="w-6 h-6" />
                  </div>
                  <div>
                    <h4 class="font-extrabold text-white!">{{ t('riskAppetite.guidelines.actionZone.title') }}</h4>
                    <p class="text-md text-white/90!">{{ t('riskAppetite.guidelines.actionZone.desc') }}</p>
                  </div>
                </div>

                <div class="space-y-2">
                  <div class="flex items-center gap-2 text-md font-bold text-white">
                    <div class="w-3 h-3 rounded ring-2 ring-white" :class="getRiskLevelDotClass('Medium')"></div>
                    <span>{{ t('riskAppetite.guidelines.actionZone.mod') }}</span>
                  </div>
                  <div class="flex items-center gap-2 text-md font-bold text-white">
                    <div class="w-3 h-3 rounded ring-2 ring-white" :class="getRiskLevelDotClass('Medium to High')"></div>
                    <span>{{ t('riskAppetite.guidelines.actionZone.modHigh') }}</span>
                  </div>
                  <div class="flex items-center gap-2 text-md font-bold text-white">
                    <div class="w-3 h-3 rounded ring-2 ring-white" :class="getRiskLevelDotClass('High')"></div>
                    <span>{{ t('riskAppetite.guidelines.actionZone.high') }}</span>
                  </div>
                </div>

                <p class="text-md leading-normal text-white/90! italic">
                  {{ t('riskAppetite.guidelines.actionZone.note') }}
                </p>
              </div>
            </div>
          </div>

          <!-- Tab 2: Compliance Validation -->
          <div v-else-if="item.key === 'compliance'" class="p-4 sm:p-6 space-y-6">
            <!-- Filter & View Controls -->
            <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-4 border-b border-gray-100 dark:border-gray-800">
              <div>
                <h3 class="text-lg font-bold text-gray-900 dark:text-white">{{ t('riskAppetite.compliance.registryTitle') }}</h3>
                <p class="text-md text-gray-500 dark:text-gray-400">{{ t('riskAppetite.compliance.registryDesc') }}</p>
              </div>
              <div class="flex gap-3 w-full sm:w-auto">
                <USelect v-model="complianceFilter" :items="complianceFilters" value-key="value" class="w-full sm:w-auto min-w-[19rem] max-w-full" />
              </div>
            </div>

            <!-- Desktop View (>= md): Full Table Entities -->
            <div class="hidden md:block">
              <TableEntities
                v-model:page="compliancePage"
                :data="filteredComplianceRisks"
                :columns="appetiteStore.columns"
                :loading="loading"
                :items-per-page="complianceItemsPerPage"
                :show-pagination="true"
              >
                <template #id-cell="{ row }">
                  <span class="font-mono text-md font-bold text-gray-500 dark:text-gray-400">
                    {{ profileStore.getFormattedId(row.original) }}
                  </span>
                </template>

                <template #name-cell="{ row }">
                  <div class="min-w-0 whitespace-normal break-words">
                    <p class="font-bold text-gray-900 dark:text-white text-md line-clamp-5">{{ row.original.name }}</p>
                    <p class="text-[10px] text-gray-400 dark:text-gray-500 mt-0.5">{{ row.original.category }} · {{ row.original.branch || 'Head Office' }}</p>
                  </div>
                </template>

                <template #level-cell="{ row }">
                  <span
                    class="inline-block px-2 py-0.5 rounded text-[10px] font-black"
                    :class="getRiskLevelBadgeColorClass(row.original)"
                  >
                    {{ getRiskLevelLabel(row.original) }}
                  </span>
                </template>

                <template #appetite-cell="{ row }">
                  <UBadge 
                    :color="isAppetiteAcceptable(row.original) ? 'success' : 'warning'" 
                    variant="subtle"
                    class="font-black text-[9px]"
                  >
                    {{ isAppetiteAcceptable(row.original) ? t('riskAppetite.compliance.acceptableBadge') : t('riskAppetite.compliance.requiredBadge') }}
                  </UBadge>
                </template>

                <template #mitigationStatus-cell="{ row }">
                  <div class="flex items-center gap-2">
                    <template v-if="hasMitigation(row.original.id)">
                      <UBadge v-if="isMitigationSelesai(row.original.id)" color="success" variant="outline" class="font-black text-[9px]">
                        {{ t('riskAppetite.compliance.done') }}
                      </UBadge>
                      <UBadge v-else color="secondary" variant="outline" class="font-black text-[9px]">
                        {{ t('riskAppetite.compliance.activePlan', { count: getMitigationCount(row.original.id) }) }}
                      </UBadge>
                    </template>
                    <template v-else-if="isAppetiteAcceptable(row.original)">
                      <span class="text-md text-gray-400 dark:text-gray-500 italic">{{ t('riskAppetite.compliance.noneRequired') }}</span>
                    </template>
                    <template v-else>
                      <div class="flex items-center gap-1.5 text-red-600 dark:text-red-500 animate-pulse">
                        <UIcon name="i-heroicons-exclamation-triangle" class="w-4 h-4" />
                        <span class="text-[10px] font-bold uppercase tracking-wider">{{ t('riskAppetite.compliance.missingPlan') }}</span>
                      </div>
                    </template>
                  </div>
                </template>

                <template #actions-cell="{ row }">
                  <div class="flex items-center gap-2">
                    <UButton 
                      v-if="!isAppetiteAcceptable(row.original)"
                      :icon="hasMitigation(row.original.id) ? 'i-heroicons-eye' : 'i-heroicons-plus-circle'" 
                      :label="hasMitigation(row.original.id) ? t('riskAppetite.compliance.viewMitigation') : t('riskAppetite.compliance.addMitigation')" 
                      :color="hasMitigation(row.original.id) ? 'primary' : 'error'" 
                      variant="soft" 
                      size="sm" 
                      class="font-bold"
                      :to="`/mitigation?id=${row.original.id}`" 
                    />
                    <span v-else class="text-md text-gray-400 dark:text-gray-500">-</span>
                  </div>
                </template>
              </TableEntities>
            </div>

            <!-- Mobile & Tablet View (< md): Stacked Cards List -->
            <div class="block md:hidden">
              <!-- Loading Skeleton -->
              <div v-if="loading" class="space-y-3">
                <div
                  v-for="i in 3"
                  :key="i"
                  class="p-4 rounded-xl border border-gray-200 dark:border-gray-800 bg-[var(--bg-surface)] animate-pulse space-y-2.5"
                >
                  <div class="flex justify-between items-center">
                    <div class="h-4 w-20 bg-gray-200 dark:bg-gray-700 rounded"></div>
                    <div class="h-5 w-16 bg-gray-200 dark:bg-gray-700 rounded-full"></div>
                  </div>
                  <div class="h-4 w-3/4 bg-gray-200 dark:bg-gray-700 rounded"></div>
                  <div class="h-8 bg-gray-100 dark:bg-gray-800 rounded-lg"></div>
                </div>
              </div>

              <!-- Empty State -->
              <div
                v-else-if="!filteredComplianceRisks.length"
                class="py-8 px-4 text-center border border-dashed border-gray-200 dark:border-gray-800 rounded-xl bg-[var(--bg-surface)]"
              >
                <UIcon name="i-heroicons-circle-stack-20-solid" class="size-8 mx-auto text-gray-400 mb-2" />
                <p class="text-xs text-[var(--text-muted)]">{{ t('riskAppetite.compliance.empty') }}</p>
              </div>

              <!-- Cards List -->
              <div v-else class="space-y-3">
                <div
                  v-for="(risk, index) in paginatedComplianceRisks"
                  :key="risk.id || index"
                  class="p-4 rounded-xl border border-gray-200 dark:border-gray-800 bg-[var(--bg-surface)] hover:border-primary-500/40 dark:hover:border-primary-500/40 transition-all shadow-xs space-y-3"
                >
                  <!-- Card Header: Formatted ID + Appetite Rule Badge & Level Badge -->
                  <div class="flex items-center justify-between gap-2">
                    <div class="flex items-center gap-1.5 flex-wrap">
                      <span class="inline-flex items-center gap-1 font-mono text-[11px] font-bold text-primary-600 dark:text-primary-400 bg-primary-50 dark:bg-primary-950/40 px-2 py-0.5 rounded-md border border-primary-200/50 dark:border-primary-800/40">
                        <UIcon name="i-lucide-file-text" class="size-3" />
                        {{ profileStore.getFormattedId(risk) }}
                      </span>
                      <UBadge 
                        :color="isAppetiteAcceptable(risk) ? 'success' : 'warning'" 
                        variant="subtle"
                        class="font-black text-[9px]"
                      >
                        {{ isAppetiteAcceptable(risk) ? t('riskAppetite.compliance.acceptableBadge') : t('riskAppetite.compliance.requiredBadge') }}
                      </UBadge>
                    </div>
                    <span
                      class="inline-block px-2 py-0.5 rounded text-[10px] font-black shrink-0"
                      :class="getRiskLevelBadgeColorClass(risk)"
                    >
                      {{ getRiskLevelLabel(risk) }}
                    </span>
                  </div>

                  <!-- Card Body: Risk Name & Category / Branch -->
                  <div>
                    <h4 class="text-sm font-bold text-gray-900 dark:text-white leading-snug">
                      {{ risk.name }}
                    </h4>
                    <div class="flex items-center gap-1.5 text-xs text-slate-500 dark:text-slate-400 mt-1">
                      <UIcon name="i-lucide-tag" class="size-3 text-slate-400 shrink-0" />
                      <span class="truncate">{{ risk.category }} · {{ risk.branch || 'Head Office' }}</span>
                    </div>
                  </div>

                  <!-- Mitigation Status Box -->
                  <div class="p-2.5 rounded-lg bg-gray-50 dark:bg-gray-800/60 border border-gray-100 dark:border-gray-800 flex items-center justify-between text-xs">
                    <span class="text-slate-500 dark:text-slate-400 font-medium text-[11px]">
                      {{ t('riskAppetite.compliance.columns.status') }}:
                    </span>
                    <div class="flex items-center gap-2">
                      <template v-if="hasMitigation(risk.id)">
                        <UBadge v-if="isMitigationSelesai(risk.id)" color="success" variant="outline" class="font-black text-[9px]">
                          {{ t('riskAppetite.compliance.done') }}
                        </UBadge>
                        <UBadge v-else color="secondary" variant="outline" class="font-black text-[9px]">
                          {{ t('riskAppetite.compliance.activePlan', { count: getMitigationCount(risk.id) }) }}
                        </UBadge>
                      </template>
                      <template v-else-if="isAppetiteAcceptable(risk)">
                        <span class="text-xs text-gray-400 dark:text-gray-500 italic">{{ t('riskAppetite.compliance.noneRequired') }}</span>
                      </template>
                      <template v-else>
                        <div class="flex items-center gap-1 text-red-600 dark:text-red-500 animate-pulse">
                          <UIcon name="i-heroicons-exclamation-triangle" class="w-3.5 h-3.5 shrink-0" />
                          <span class="text-[10px] font-bold uppercase tracking-wider">{{ t('riskAppetite.compliance.missingPlan') }}</span>
                        </div>
                      </template>
                    </div>
                  </div>

                  <!-- Card Footer: Index & Action Button -->
                  <div class="flex items-center justify-between pt-2 border-t border-gray-100 dark:border-gray-800">
                    <span class="text-xs text-slate-400 font-mono">
                      #{{ (compliancePage - 1) * complianceItemsPerPage + index + 1 }}
                    </span>
                    <div>
                      <UButton 
                        v-if="!isAppetiteAcceptable(risk)"
                        :icon="hasMitigation(risk.id) ? 'i-heroicons-eye' : 'i-heroicons-plus-circle'" 
                        :label="hasMitigation(risk.id) ? t('riskAppetite.compliance.viewMitigation') : t('riskAppetite.compliance.addMitigation')" 
                        :color="hasMitigation(risk.id) ? 'primary' : 'error'" 
                        variant="soft" 
                        size="xs" 
                        class="font-bold"
                        :to="`/mitigation?id=${risk.id}`" 
                      />
                      <span v-else class="text-xs text-gray-400 dark:text-gray-500 italic">-</span>
                    </div>
                  </div>
                </div>

                <!-- Mobile Pagination Controls -->
                <div v-if="filteredComplianceRisks.length > complianceItemsPerPage" class="flex flex-col sm:flex-row items-center justify-between gap-3 pt-3 border-t border-slate-100 dark:border-slate-800">
                  <span class="text-xs text-slate-500 dark:text-slate-400">
                    {{ (compliancePage - 1) * complianceItemsPerPage + 1 }}-{{ Math.min(compliancePage * complianceItemsPerPage, filteredComplianceRisks.length) }} of {{ filteredComplianceRisks.length }}
                  </span>
                  <UPagination
                    v-model:page="compliancePage"
                    :items-per-page="complianceItemsPerPage"
                    :total="filteredComplianceRisks.length"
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

          <!-- Tab 3: Statements Registry (CRUD) -->
          <div v-else-if="item.key === 'statements'" class="p-4 sm:p-6 space-y-6">
            <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-3 pb-4 border-b border-gray-100 dark:border-gray-800">
              <div>
                <h3 class="text-lg font-bold text-gray-900 dark:text-white">{{ t('riskAppetite.statements.title') }}</h3>
                <p class="text-md text-gray-500 dark:text-gray-400">{{ t('riskAppetite.statements.subtitle') }}</p>
              </div>
              <UButton 
                v-if="canEditRiskAppetite"
                :label="t('riskAppetite.statements.newBtn')" 
                icon="i-heroicons-plus" 
                color="primary" 
                class="w-full sm:w-auto justify-center"
                @click="openAddModal" 
              />
            </div>

            <!-- Empty State -->
            <div v-if="appetiteStore.statements.length === 0" class="py-16 text-center space-y-4 bg-white dark:bg-gray-900 rounded-xl border border-gray-200 dark:border-gray-800">
              <div class="inline-flex p-4 bg-gray-100 dark:bg-gray-800 rounded-full text-gray-400 dark:text-gray-500">
                <UIcon name="i-heroicons-clipboard-document-list" class="w-12 h-12" />
              </div>
              <div class="max-w-md mx-auto">
                <h3 class="text-md font-bold text-gray-900 dark:text-white">{{ t('riskAppetite.statements.emptyTitle') }}</h3>
                <p class="text-md text-gray-500 dark:text-gray-400 mt-1">{{ t('riskAppetite.statements.emptyDesc') }}</p>
              </div>
            </div>

            <!-- List Grid -->
            <div v-else class="grid grid-cols-1 gap-4">
              <UCard 
                v-for="stmt in appetiteStore.statements" 
                :key="stmt.id" 
                class="border border-gray-200 dark:border-gray-800 dark:bg-gray-900 shadow-md hover:shadow transition-shadow"
                :ui="{ body: 'p-5' }"
              >
                <div class="flex justify-between items-start gap-4">
                  <div class="space-y-2 flex-1">
                    <div class="flex items-center gap-3">
                      <UBadge 
                        :color="stmt.status === 'APPROVED' ? 'success' : stmt.status === 'SUBMITTED' ? 'warning' : 'neutral'" 
                        size="md" 
                        variant="solid"
                        class="font-bold"
                      >
                        {{ statementStatusLabel(stmt.status) }}
                      </UBadge>
                      <span class="text-[10px] font-mono text-gray-400 dark:text-gray-500">{{ t('riskAppetite.statements.limitThreshold', { limit: stmt.threshold_limit }) }}</span>
                    </div>
                    <p class="text-md font-bold text-slate-800 dark:text-slate-200 leading-relaxed">
                      "{{ stmt.statement }}"
                    </p>
                  </div>

                  <div v-if="canEditRiskAppetite" class="flex gap-1.5 shrink-0">
                    <UTooltip :text="t('riskAppetite.statements.modal.editTitle')">
                      <UButton 
                        icon="i-lucide-edit" 
                        color="warning" 
                        variant="ghost" 
                        size="md" 
                        @click="openEditModal(stmt)"
                      />
                    </UTooltip>
                    <UTooltip :text="t('riskAppetite.deleteStatement')">
                      <UButton 
                        icon="i-heroicons-trash" 
                        color="error" 
                        variant="ghost" 
                        size="md" 
                        @click="handleDelete(stmt.id)" 
                      />
                    </UTooltip>
                  </div>
                </div>
              </UCard>
            </div>
          </div>
        </template>
      </UTabs>
    </UCard>

    <!-- CRUD Form Modal -->
    <UModal 
      v-model:open="isModalOpen" 
      :dismissible="false"
      :ui="{
        content: 'w-[calc(100vw-2rem)] sm:w-full sm:max-w-4xl max-h-[90vh] flex flex-col bg-white dark:bg-gray-900 text-gray-900 dark:text-white border border-gray-200 dark:border-gray-800 rounded-2xl shadow-xl overflow-hidden',
        header: 'border-b border-gray-100 dark:border-gray-800 p-4 sm:p-5 text-gray-900 dark:text-white font-bold shrink-0',
        body: 'p-4 sm:p-6 space-y-5 bg-white dark:bg-gray-900 text-gray-900 dark:text-white overflow-y-auto max-h-[calc(90vh-130px)] flex-1',
        overlay: 'bg-gray-900/50 dark:bg-black/80 backdrop-blur-md'
      }"
    >
      <template #content>
        <UForm @submit.prevent="handleSubmit">
          <div class="px-4 pt-5 pb-4 sm:p-6 sm:pb-4">
            <div class="flex justify-between items-center mb-4">
              <h3 class="text-lg leading-6 font-bold" id="modal-title">
                {{ isEditing ? t('riskAppetite.statements.modal.editTitle') : t('riskAppetite.statements.modal.newTitle') }}
              </h3>
              <UButton
                color="neutral"
                variant="ghost"
                icon="i-lucide-x"
                @click="() => { isModalOpen = false }"
              />
            </div>

            <div class="space-y-4">
              <UFormField :label="t('riskAppetite.statements.modal.statementLabel')" required class="block text-sm font-medium" size="lg">
                <UTextarea 
                  v-model="form.statement" 
                  :placeholder="t('riskAppetite.statements.modal.statementPlaceholder')" 
                  :rows="4" 
                  class="mt-1 block w-full rounded-md" 
                  required 
                />
              </UFormField>

              <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
                <UFormField :label="t('riskAppetite.statements.modal.thresholdLabel')" required class="block text-sm font-medium" size="lg">
                  <UInput 
                    v-model.number="form.threshold_limit" 
                    type="number" 
                    step="0.01" 
                    placeholder="10.00" 
                    class="mt-1 block w-full rounded-md" 
                    required 
                  />
                </UFormField>

                <UFormField :label="t('riskAppetite.statements.modal.statusLabel')" required class="block text-sm font-medium" size="lg">
                  <USelect 
                    v-model="form.status" 
                    :items="statusOptions" 
                    value-key="value"
                    class="mt-1 block w-full rounded-md" 
                    required 
                  />
                </UFormField>
              </div>
            </div>
          </div>
          <div class="border-t border-gray-100 dark:border-gray-800 bg-transparent px-4 py-3 sm:px-6 flex flex-col-reverse sm:flex-row justify-end gap-2 sm:gap-3 rounded-b-2xl">
            <UButton
              type="button"
              color="neutral"
              variant="outline"
              size="md"
              class="w-full sm:w-auto font-bold justify-center text-center"
              @click="() => { isModalOpen = false }"
            >
              {{ t('riskAppetite.statements.modal.cancel') }}
            </UButton>
            <UButton
              type="submit"
              :loading="appetiteStore.loading"
              color="primary"
              variant="solid"
              size="md"
              class="w-full sm:w-auto font-bold justify-center text-center"
            >
              {{ isEditing ? t('riskAppetite.statements.modal.save') : t('riskAppetite.statements.modal.create') }}
            </UButton>
          </div>
        </UForm>
      </template>
    </UModal>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'
import TableEntities from '~/components/shared/TableEntities.vue'
import ImportWizardModal from '~/components/import-center/ImportWizardModal.vue'
import { useI18n } from '~/composables/useI18n'
import { useAppToast } from '~/composables/useAppToast'
import { useRbac } from '~/composables/useRbac'
import { useRiskProfileStore } from '~/stores/risk-profile'
import { useMitigationStore } from '~/stores/mitigation-risk'
import { useRiskAppetiteStore, type RiskAppetite } from '~/stores/risk-appetite'
import { RiskLevel } from '~/types/risk'
import { getRiskLevelColorClass, getRiskLevelDotClass } from '~/utils/riskLevelBadge'
import { useGlobalModalStore } from '~/stores/global-modal'

const { t } = useI18n()
const appToast = useAppToast()
const { canEditRiskAppetite } = useRbac()
const profileStore = useRiskProfileStore()
const mitigationStore = useMitigationStore()
const appetiteStore = useRiskAppetiteStore()

const activeTab = ref('overview')
// Filter values are locale-independent keys; only the labels are translated.
const complianceFilter = ref<'all' | 'required' | 'acceptable' | 'violating'>('all')

const isModalOpen = ref(false)
const isEditing = ref(false)
const editingId = ref('')

const form = ref({
  statement: '',
  threshold_limit: 10.00,
  status: 'DRAFT'
})

const statusOptions = computed(() => [
  { label: t('riskAppetite.statements.status.DRAFT'), value: 'DRAFT' },
  { label: t('riskAppetite.statements.status.SUBMITTED'), value: 'SUBMITTED' },
  { label: t('riskAppetite.statements.status.APPROVED'), value: 'APPROVED' }
])

const statementStatusLabel = (status: string) =>
  ['DRAFT', 'SUBMITTED', 'APPROVED'].includes(status)
    ? t(`riskAppetite.statements.status.${status}`)
    : status

const tabs = computed(() => [
  { label: t('riskAppetite.tabs.overview'), key: 'overview' as const, value: 'overview', icon: 'i-heroicons-information-circle' },
  { label: t('riskAppetite.tabs.compliance'), key: 'compliance' as const, value: 'compliance', icon: 'i-heroicons-shield-check' },
  { label: t('riskAppetite.tabs.statements'), key: 'statements' as const, value: 'statements', icon: 'i-heroicons-clipboard-document-list' }
])

const complianceFilters = computed(() => [
  { label: t('riskAppetite.compliance.filters.all'), value: 'all' },
  { label: t('riskAppetite.compliance.filters.required'), value: 'required' },
  { label: t('riskAppetite.compliance.filters.acceptable'), value: 'acceptable' },
  { label: t('riskAppetite.compliance.filters.violating'), value: 'violating' }
])



const loading = ref(false)

onMounted(async () => {
  loading.value = true
  try {
    await Promise.all([
      profileStore.fetchRisks(),
      mitigationStore.fetchMitigations(),
      appetiteStore.fetchStatements()
    ])
  } finally {
    loading.value = false
  }
})

// Helpers
const getRiskLevelBadgeColorClass = (risk: any) =>
  getRiskLevelColorClass(profileStore.getRiskLevel(risk.likelihood, risk.impact))

const getRiskLevelLabel = (risk: any) => {
  const level = profileStore.getRiskLevel(risk.likelihood, risk.impact)
  return t(`riskProfile.riskLevelLabels.${level}`)
}

const isAppetiteAcceptable = (risk: any): boolean => {
  const level = profileStore.getRiskLevel(risk.likelihood, risk.impact)
  return level === RiskLevel.LOW || level === RiskLevel.LOW_MODERATE
}

const hasMitigation = (riskId: string): boolean => {
  return mitigationStore.mitigations.some(m => m.riskId === String(riskId) || m.riskId === String(riskId))
}

const getMitigationCount = (riskId: string): number => {
  return mitigationStore.mitigations.filter(m => m.riskId === String(riskId)).length
}

const isMitigationSelesai = (riskId: string): boolean => {
  const mits = mitigationStore.mitigations.filter(m => m.riskId === String(riskId))
  if (mits.length === 0) return false
  
  let allSelesai = true
  for (const row of mits) {
    if (!row.monitoring) {
      allSelesai = false
      break
    }
    
    const total = row.monitoring.length
    const actual = row.monitoring.filter((check: any) => check.checked).length
    
    if (total === 0 || actual < total) {
      allSelesai = false
      break
    }
  }
  return allSelesai
}

// KPI Computations
const totalRisks = computed(() => profileStore.risks.length)

const acceptableCount = computed(() => {
  return profileStore.risks.filter(r => isAppetiteAcceptable(r)).length
})

const compliantCount = computed(() => {
  return profileStore.risks.filter(r => {
    if (isAppetiteAcceptable(r)) return true
    return hasMitigation(r.id)
  }).length
})

const violatingCount = computed(() => {
  return profileStore.risks.filter(r => {
    if (isAppetiteAcceptable(r)) return false
    return !hasMitigation(r.id)
  }).length
})

const compliancePercentage = computed(() => {
  if (totalRisks.value === 0) return 0
  return Math.round((compliantCount.value / totalRisks.value) * 100)
})

// Compliance Colors
const complianceColor = computed(() => {
  const p = compliancePercentage.value
  if (p >= 90) return 'text-emerald-600 dark:text-emerald-400'
  if (p >= 70) return 'text-amber-600 dark:text-amber-400'
  return 'text-rose-600 dark:text-rose-400'
})

const complianceBg = computed(() => {
  const p = compliancePercentage.value
  if (p >= 90) return 'ring-emerald-500/20 bg-emerald-500/10 text-emerald-600 dark:text-emerald-400'
  if (p >= 70) return 'ring-amber-500/20 bg-amber-500/10 text-amber-600 dark:text-amber-400'
  return 'ring-rose-500/20 bg-rose-500/10 text-rose-600 dark:text-rose-400'
})

const complianceIcon = computed(() => {
  const p = compliancePercentage.value
  if (p >= 90) return 'i-heroicons-shield-check'
  return 'i-heroicons-shield-exclamation'
})

// Filtered Compliance Risks
const filteredComplianceRisks = computed(() => {
  return profileStore.risks.filter(r => {
    if (complianceFilter.value === 'all') return true
    
    const acceptable = isAppetiteAcceptable(r)
    if (complianceFilter.value === 'acceptable') return acceptable
    if (complianceFilter.value === 'required') return !acceptable
    
    // Non-Compliant
    if (complianceFilter.value === 'violating') {
      return !acceptable && !hasMitigation(r.id)
    }
    return true
  })
})

// Pagination for compliance table
const compliancePage = ref(1)
const complianceItemsPerPage = ref(10)

const paginatedComplianceRisks = computed(() => {
  const start = (compliancePage.value - 1) * complianceItemsPerPage.value
  return filteredComplianceRisks.value.slice(start, start + complianceItemsPerPage.value)
})

watch(complianceFilter, () => {
  compliancePage.value = 1
})

// CRUD actions
const openAddModal = () => {
  isEditing.value = false
  form.value = {
    statement: '',
    threshold_limit: 10.00,
    status: 'DRAFT'
  }
  isModalOpen.value = true
}

const openEditModal = (stmt: RiskAppetite) => {
  isEditing.value = true
  editingId.value = stmt.id
  form.value = {
    statement: stmt.statement,
    threshold_limit: stmt.threshold_limit,
    status: stmt.status
  }
  isModalOpen.value = true
}

const handleSubmit = async () => {
  try {
    const rawStatus = typeof form.value.status === 'object' && form.value.status !== null
      ? (form.value.status as any).value
      : form.value.status

    const payload = {
      statement: form.value.statement,
      threshold_limit: Number(form.value.threshold_limit),
      status: rawStatus || 'DRAFT'
    }

    if (isEditing.value) {
      await appetiteStore.updateStatement(editingId.value, payload)
    } else {
      await appetiteStore.createStatement(payload)
    }
    isModalOpen.value = false
  } catch (error) {
    appToast.error(t('riskAppetite.statements.saveError'))
  }
}

const handleDelete = async (id: string) => {
  if (await useGlobalModalStore().confirmDelete({ description: t('riskAppetite.statements.deleteConfirm') })) {
    try {
      await appetiteStore.deleteStatement(id)
    } catch (error) {
      appToast.error(t('riskAppetite.statements.deleteError'))
    }
  }
}

const handleStatementsImported = async () => {
  await appetiteStore.fetchStatements()
  activeTab.value = 'statements'
}
</script>

<style scoped>
/* Below md (768px) the registry rows stack as cards so no horizontal scroll is needed. */
@media (max-width: 767px) {
  .compliance-registry :deep(thead) {
    display: none;
  }
  .compliance-registry :deep(table),
  .compliance-registry :deep(tbody),
  .compliance-registry :deep(tr),
  .compliance-registry :deep(td) {
    display: block;
    width: 100%;
    min-width: 0;
  }
  .compliance-registry :deep(tr) {
    border: 1px solid #e5e7eb;
    border-radius: 0.75rem;
    padding: 0.75rem 1rem;
    margin-bottom: 0.75rem;
  }
  .compliance-registry :deep(td) {
    border-bottom-width: 0;
    padding: 0.375rem 0;
  }
}
.dark .compliance-registry :deep(tr) {
  border-color: #1f2937;
}
</style>
