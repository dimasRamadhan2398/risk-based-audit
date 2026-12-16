<template>
  <div class="max-w-7xl mx-auto py-4 sm:py-8 px-3 sm:px-6 lg:px-8">
    <!-- Header Card -->
    <UCard :ui="{ body: { padding: 'p-0' } }" class="mb-8 overflow-visible border-gray-200 dark:border-gray-800">
      <div class="p-4 sm:p-6 flex flex-col md:flex-row md:items-center justify-between gap-6">
        <div class="flex items-center gap-3 sm:gap-4">
          <div class="w-12 h-12 sm:w-14 sm:h-14 rounded-xl bg-primary text-white flex items-center justify-center shadow-lg shadow-primary/20 shrink-0">
            <UIcon name="i-heroicons-fire" class="w-7 h-7 sm:w-8 sm:h-8" />
          </div>
          <div>
            <h1 class="text-xl sm:text-2xl font-extrabold tracking-tight">{{ t('riskProfile.title') }}</h1>
            <p class="text-xs sm:text-sm text-gray-500">{{ t('riskProfile.subtitle', { year: store.selectedYear, period: store.selectedPeriod }) }}</p>
          </div>
        </div>
        
        <div class="flex flex-wrap items-center gap-3 sm:gap-4">
          <div class="flex gap-3 sm:gap-4">
            <div class="px-3 sm:px-4 py-2 rounded-lg border border-gray-100 dark:border-gray-700 text-center min-w-[70px] sm:min-w-[80px]">
              <span class="block text-lg sm:text-xl font-black tabular-nums">{{ totalRisks }}</span>
              <span class="block text-[9px] sm:text-[10px] font-bold uppercase tracking-widest">{{ t('riskProfile.total') }}</span>
            </div>
            <div class="px-3 sm:px-4 py-2 bg-orange-100 dark:bg-orange-900/50 rounded-lg border border-orange-100 dark:border-orange-900/50 text-center min-w-[70px] sm:min-w-[80px]">
              <span class="block text-lg sm:text-xl text-warning-500 font-black tabular-nums">{{ priorityCount }}</span>
              <span class="block text-[9px] sm:text-[10px] font-bold text-warning-500 uppercase tracking-widest">{{ t('riskProfile.priority') }}</span>
            </div>
          </div>
          
          <div class="flex flex-wrap items-center gap-2 w-full sm:w-auto justify-end">
            <ImportWizardModal
              module-id="risk.corporate_risk_profile"
              size="lg"
              @imported="handleImported"
            />
            <UModal 
              v-model:open="isAddModalOpen"
            :title="t('riskProfile.addModal.title')" 
            :description="t('riskProfile.addModal.desc')"
            :ui="{
              content: 'w-[calc(100vw-2rem)] sm:w-full sm:max-w-4xl max-h-[90vh] flex flex-col bg-white dark:bg-gray-900 text-gray-900 dark:text-white border border-gray-200 dark:border-gray-800 rounded-2xl shadow-xl overflow-hidden',
              header: 'border-b border-gray-100 dark:border-gray-800 p-4 sm:p-5 text-gray-900 dark:text-white font-bold shrink-0',
              body: 'p-4 sm:p-6 space-y-5 bg-white dark:bg-gray-900 text-gray-900 dark:text-white overflow-y-auto max-h-[calc(90vh-130px)] flex-1',
              footer: 'border-t border-gray-100 dark:border-gray-800 p-4 shrink-0',
              overlay: 'bg-gray-900/50 dark:bg-black/80 backdrop-blur-md'
            }"
          >
            <UButton 
              icon="i-heroicons-plus"
              :label="t('riskProfile.addRisk')"
              color="primary"
              size="lg"
              class="font-bold shadow-md shadow-primary/20 w-full sm:w-auto justify-center text-center"
            />

            <template #body>
              <UForm @submit.prevent="submitNewRisk" class="space-y-4">
                <UFormField :label="t('riskProfile.addModal.name')" required>
                  <UInput 
                  v-model="newRisk.name" 
                  :placeholder="t('riskProfile.addModal.namePlaceholder')" 
                  class="w-full" 
                  type="text"
                  maxlength="100"
                  @invalid="$event.target['setCustomValidity'] && $event.target['setCustomValidity']('Nama Risiko wajib diisi dan maksimal 100 karakter')"
                  @input="$event.target['setCustomValidity'] && $event.target['setCustomValidity']('')"
                  />
                  <div class="text-xs text-gray-500 mt-1 text-right">
                    {{ newRisk.name ? newRisk.name.length : 0 }}/100
                  </div>
                </UFormField>

                <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
                  <UFormField :label="t('riskProfile.addModal.category')">
                    <USelect v-model="newRisk.category" :items="categoryOptions" class="w-full" />
                  </UFormField>
                  <UFormField :label="t('riskProfile.addModal.branch')" :error="branchFieldError">
                    <USelect
                      v-model="newRisk.location_id"
                      :items="locationOptions"
                      :placeholder="t('riskProfile.selectBranch')"
                      :loading="store.branchesLoading"
                      :disabled="!!store.branchesError"
                      class="w-full"
                    />
                  </UFormField>
                </div>

                <!-- Quarterly Residual Score Inputs -->
                <div class="border border-gray-200 dark:border-gray-700 rounded-xl p-4 bg-gray-50/50 dark:bg-gray-900/50 space-y-4">
                  <span class="block text-md font-black tracking-wider text-primary-500">{{ t('riskProfile.addModal.quarterlyTitle', { year: store.selectedYear }) }}</span>
                  <div class="grid grid-cols-2 sm:grid-cols-4 gap-4">
                    <div v-for="q in ['q1', 'q2', 'q3', 'q4']" :key="q" class="space-y-2 border-r last:border-0 border-gray-200 dark:border-gray-700 pr-2">
                      <span class="text-md font-black text-gray-500">{{ q }}</span>
                      <UFormField :label="t('riskProfile.addModal.impact')">
                        <USelect v-model.number="newRisk[`impact_${q}`]" :items="[1,2,3,4,5]" class="w-full" />
                      </UFormField>
                      <UFormField :label="t('riskProfile.addModal.likelihood')">
                        <USelect v-model.number="newRisk[`likelihood_${q}`]" :items="[1,2,3,4,5]" class="w-full" />
                      </UFormField>
                    </div>
                  </div>
                </div>

                <UFormField :label="t('riskProfile.addModal.description')">
                  <UTextarea v-model="newRisk.description" :placeholder="t('riskProfile.addModal.descriptionPlaceholder')" class="w-full" />
                </UFormField>
              </UForm>
            </template>

            <template #footer>
              <div class="flex flex-col-reverse sm:flex-row justify-end gap-3 w-full">
                <UButton
                  :label="t('common.cancel')"
                  color="neutral"
                  variant="ghost"
                  class="w-full sm:w-auto justify-center text-center"
                  @click="isAddModalOpen = false"
                />
                <UButton
                  :label="t('riskProfile.addModal.saveBtn')"
                  color="primary"
                  class="w-full sm:w-auto font-bold justify-center text-center"
                  @click="submitNewRisk"
                />
              </div>
            </template>
            </UModal>
          </div>
        </div>
      </div>
    </UCard>

    <!-- Risk load error (no mock fallback: the list stays empty) -->
    <UAlert
      v-if="store.risksLoadError"
      color="error"
      variant="soft"
      icon="i-heroicons-exclamation-circle"
      :title="t('riskProfile.risksLoadError')"
      :description="store.risksLoadError"
      :actions="[{ label: t('riskProfile.retry'), color: 'error', variant: 'outline', onClick: () => store.fetchRisks() }]"
      class="mb-6"
    />

<div class="grid grid-cols-1 sm:grid-cols-2 gap-4 sm:gap-6 mb-8">
  <div class="h-full flex flex-col justify-center align-middle">
    <QuickTip
      class="h-full flex flex-row justify-center items-center align-middle"
      :title="t('riskProfile.quickTip.title')"
      :description="t('riskProfile.quickTip.desc')"
      :ui="{ icon: 'shrink-0 size-10 lamp-resonate' }"
    />
  </div>

  <div class="flex h-full flex-col justify-between gap-4">
    <UFormField
      :label="t('riskProfile.filterBranch')"
      size="sm"
      class="font-bold"
      :error="branchFieldError"
      :help="!store.branchesError && !store.branchesLoading && store.locations.length === 0 ? t('riskProfile.noBranches') : undefined"
    >
      <USelect
        v-model="selectedBranch"
        :items="branchOptions"
        icon="i-heroicons-building-office"
        :loading="store.branchesLoading"
        :disabled="!!store.branchesError"
        class="w-full"
      />
    </UFormField>

    <UFormField :label="t('riskProfile.filterCategory')" size="sm" class="font-bold">
      <USelect
        v-model="selectedCategory"
        :items="categoryFilterOptions"
        icon="i-heroicons-tag"
        :disabled="store.risks.length === 0"
        class="w-full"
      />
    </UFormField>

    <div class="flex gap-4">
      <UFormField :label="t('riskProfile.fiscalYear')" size="sm" class="font-bold w-1/2">
        <USelect
          v-model.number="store.selectedYear"
          :items="fiscalYears"
          icon="i-heroicons-calendar"
          class="w-full"
        />
      </UFormField>

      <UFormField :label="t('riskProfile.period')" size="sm" class="font-bold w-1/2">
        <USelect
          v-model="store.selectedPeriod"
          :items="['Q1', 'Q2', 'Q3', 'Q4']"
          icon="i-heroicons-clock"
          class="w-full"
        />
      </UFormField>
    </div>
  </div>
</div>

    <!-- Legend -->
    <div class="border border-gray-200 dark:border-gray-800 rounded-xl p-4 mb-10 flex flex-wrap items-center gap-x-8 gap-y-3">
      <span class="text-sm text-primary font-bold tracking-wide">{{ t('riskProfile.riskLevels') }}:</span>
      <div class="flex flex-wrap gap-6">
        <div v-for="(config, key) in riskLevelConfig" :key="key" class="flex items-center gap-2">
          <div class="w-3.5 h-3.5 rounded-sm shadow-sm" :class="getRiskLevelDotClass(key)"></div>
          <span class="text-md font-bold">{{ getRiskLevelLabel(key) }}</span>
          <UIcon v-if="config.priority" name="i-lucide-triangle-alert" class="w-3.5 h-3.5 text-warning-500" />
        </div>
      </div>
    </div>

    <!-- Heat Map Grid -->
    <div class="w-full pb-4">
      <div class="w-full relative pl-0 sm:pl-10 md:pl-12 mb-8 sm:mb-16 select-none">
        <!-- Y-axis Label (Desktop/Tablet: Rotated left, Mobile: Compact Header) -->
        <div class="hidden sm:block absolute -left-16 md:-left-20 top-1/2 -translate-y-1/2 -rotate-90 origin-center whitespace-nowrap text-[9px] sm:text-[10px] font-black uppercase tracking-[0.2em] sm:tracking-[0.3em]">
          {{ t('riskProfile.likelihoodLevel') }}
        </div>
        
        <!-- Mobile Axis Direction Indicator -->
        <div class="flex sm:hidden items-center justify-between text-[10px] font-bold text-gray-500 uppercase tracking-wider mb-2 px-1">
          <span class="flex items-center gap-1">
            <UIcon name="i-lucide-arrow-up" class="w-3.5 h-3.5 text-primary" />
            {{ t('riskProfile.likelihoodLevel') }}
          </span>
          <span class="flex items-center gap-1">
            {{ t('riskProfile.impactLevel') }}
            <UIcon name="i-lucide-arrow-right" class="w-3.5 h-3.5 text-primary" />
          </span>
        </div>

        <div class="flex gap-1.5 sm:gap-3 md:gap-4">
          <!-- Y-axis Ticks -->
          <!-- Y-axis Ticks -->
          <div class="flex flex-col w-5 sm:w-20 md:w-28 shrink-0">
            <div v-for="l in likelihoodLevels" :key="`y-${l}`" class="flex-1 flex items-center justify-end gap-1 sm:gap-2 md:gap-3 pr-1 sm:pr-2 min-h-[52px] sm:min-h-[85px] md:min-h-[110px]">
              <span class="hidden sm:inline text-xs md:text-md font-bold text-right leading-tight max-w-[70px] uppercase truncate">{{ getLikelihoodLabel(l) }}</span>
              <span class="text-xs sm:text-lg md:text-xl font-black tabular-nums">{{ l }}</span>
            </div>
          </div>

          <!-- Main Grid Area -->
          <div class="flex-1 min-w-0">
            <div class="p-0.5 sm:p-1 rounded-xl shadow-lg sm:shadow-2xl border border-gray-200 dark:border-gray-700">
              <div class="grid grid-rows-5 gap-0.5 sm:gap-1 rounded-lg overflow-hidden border border-gray-200 dark:border-gray-700">
                <div v-for="l in likelihoodLevels" :key="`row-${l}`" class="grid grid-cols-5 gap-0.5 sm:gap-1">
                  <div
                    v-for="i in impactLevels"
                    :key="`cell-${l}-${i}`"
                    :id="`cell-${l}-${i}`"
                    class="relative min-h-[52px] sm:min-h-[85px] md:min-h-[110px] p-0.5 sm:p-1.5 md:p-2 flex flex-col items-center justify-center transition-all duration-300 group"
                    :class="[
                      getCellBgClass(l, i),
                      dragOverCell === `${l}-${i}` ? 'ring-2 sm:ring-4 ring-primary ring-inset z-10 scale-[1.02] shadow-2xl' : ''
                    ]"
                    @dragover.prevent="onDragOver($event, l, i)"
                    @dragleave="onDragLeave"
                    @drop="onDrop($event, l, i)"
                  >
                    <!-- Cell Labels -->
                    <div class="absolute inset-x-0.5 top-0.5 sm:inset-x-2 sm:top-2 flex justify-between items-start pointer-events-none opacity-20 sm:opacity-30 group-hover:opacity-40 sm:group-hover:opacity-60 transition-opacity">
                      <span class="hidden sm:inline text-[7px] md:text-[8px] font-black lowercase tracking-wider max-w-[60%] leading-tight">{{ getRiskLevelLabel(getRiskLevel(l, i)) }}</span>
                      <span class="text-[7px] sm:text-[9px] md:text-[10px] font-black ml-auto tabular-nums">{{ getRiskScore(l, i) }}</span>
                    </div>

                    <!-- Badges Container -->
                    <div class="flex flex-wrap gap-0.5 sm:gap-1.5 justify-center items-center py-0.5 sm:py-2 md:py-4">
                      <RiskBadge
                        v-for="(risk, idx) in getCellRisks(l, i)"
                        :key="risk.id"
                        :risk="risk"
                        :z-index="getCellRisks(l, i).length - idx"
                        @drag-start="onRiskDragStart"
                        @drag-end="onRiskDragEnd"
                        @click="onBadgeClick"
                      />
                    </div>
                  </div>
                </div>
              </div>
            </div>

            <!-- X-axis Ticks -->
            <div class="flex mt-1.5 sm:mt-3 md:mt-4 ml-0">
              <div v-for="i in impactLevels" :key="`x-${i}`" class="flex-1 flex flex-col items-center gap-0.5 sm:gap-1">
                <span class="text-xs sm:text-lg md:text-xl font-black tabular-nums">{{ i }}</span>
                <span class="text-[7px] sm:text-[9px] md:text-[10px] font-bold uppercase tracking-tighter text-center max-w-[48px] sm:max-w-[70px] md:max-w-[80px] leading-tight truncate sm:whitespace-normal">{{ getImpactLabel(i) }}</span>
              </div>
            </div>

            <!-- X-axis Label (Desktop/Tablet) -->
            <div class="hidden sm:block mt-4 sm:mt-6 md:mt-8 text-center text-[9px] sm:text-[10px] font-black uppercase tracking-[0.2em] sm:tracking-[0.3em]">
              {{ t('riskProfile.impactLevel') }}
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Risk List Panel -->
    <UCard :ui="{ body: { padding: 'p-0' } }" class="overflow-hidden border-gray-200 dark:border-gray-800">
      <UTabs v-model="activeRiskTab" :items="tabItems" class="w-full">
        <template #content="{ item }">
          <div class="p-3 sm:p-6">
            
            <!-- Tab: Progress spreadsheet-like table -->
            <div v-if="item.key === 'progress'">
              <!-- Desktop View (>= md): Full 14-Column Matrix Table -->
              <div class="hidden md:block overflow-x-auto border border-gray-200 dark:border-gray-800 rounded-xl shadow-inner bg-white dark:bg-gray-900">
                <table class="w-full text-left border-collapse text-md font-sans">
                  <thead>
                    <tr class="bg-gray-100/80 dark:bg-gray-800/80 border-b border-gray-200 dark:border-gray-800 font-bold uppercase tracking-wider text-[9px] text-gray-500 text-center">
                      <th class="py-4 px-3 border-r border-gray-200 dark:border-gray-800 text-left min-w-[40px]" rowspan="2">{{ t('riskProfile.table.no') }}</th>
                      <th class="py-4 px-4 border-r border-gray-200 dark:border-gray-800 text-left min-w-[300px]" rowspan="2">{{ t('riskProfile.table.riskEvent') }}</th>
                      <th class="py-2 px-3 border-r border-gray-200 dark:border-gray-800 border-b" colspan="4">{{ t('riskProfile.table.impactScale') }}</th>
                      <th class="py-2 px-3 border-r border-gray-200 dark:border-gray-800 border-b" colspan="4">{{ t('riskProfile.table.likelihoodScale') }}</th>
                      <th class="py-2 px-3 border-b" colspan="4">{{ t('riskProfile.table.riskLevel') }}</th>
                    </tr>
                    <tr class="bg-gray-50/50 dark:bg-gray-800/40 border-b border-gray-200 dark:border-gray-800 font-bold text-[8px] text-gray-400 text-center uppercase">
                      <!-- Dampak Q1-Q4 -->
                      <th class="py-2 px-2 border-r border-gray-200 dark:border-gray-800">Q1</th>
                      <th class="py-2 px-2 border-r border-gray-200 dark:border-gray-800">Q2</th>
                      <th class="py-2 px-2 border-r border-gray-200 dark:border-gray-800">Q3</th>
                      <th class="py-2 px-2 border-r border-gray-200 dark:border-gray-800">Q4</th>
                      <!-- Kemungkinan Q1-Q4 -->
                      <th class="py-2 px-2 border-r border-gray-200 dark:border-gray-800">Q1</th>
                      <th class="py-2 px-2 border-r border-gray-200 dark:border-gray-800">Q2</th>
                      <th class="py-2 px-2 border-r border-gray-200 dark:border-gray-800">Q3</th>
                      <th class="py-2 px-2 border-r border-gray-200 dark:border-gray-800">Q4</th>
                      <!-- Level Q1-Q4 -->
                      <th class="py-2 px-3 border-r border-gray-200 dark:border-gray-800">Q1</th>
                      <th class="py-2 px-3 border-r border-gray-200 dark:border-gray-800">Q2</th>
                      <th class="py-2 px-3 border-r border-gray-200 dark:border-gray-800">Q3</th>
                      <th class="py-2 px-3">Q4</th>
                    </tr>
                  </thead>
                  <tbody>
                    <tr v-if="progressPage.items.length === 0">
                      <td colspan="14" class="py-12 text-center text-gray-500 dark:text-gray-400">
                        <UIcon name="i-heroicons-inbox" class="w-8 h-8 mx-auto text-gray-400 mb-2" />
                        <p class="font-medium text-sm">{{ t('riskProfile.emptyTitle', { year: store.selectedYear }) }}</p>
                        <p class="text-xs text-gray-400 mt-1">{{ emptyDescText }}</p>
                      </td>
                    </tr>
                    <tr 
                      v-else
                      v-for="(risk, index) in progressPage.items" 
                      :key="risk.id" 
                      class="border-b border-gray-200 dark:border-gray-800 hover:bg-gray-50/50 dark:hover:bg-gray-800/20 text-center font-medium"
                    >
                      <td class="py-3.5 px-3 border-r border-gray-200 dark:border-gray-800 text-left font-bold text-gray-400">{{ (progressPage.page - 1) * progressPage.pageSize + index + 1 }}</td>
                      <td class="py-3.5 px-4 border-r border-gray-200 dark:border-gray-800 text-left font-bold leading-normal text-gray-700 dark:text-gray-200 max-w-[300px] whitespace-normal">
                        {{ risk.name }}
                      </td>
                      
                      <!-- Skala Dampak Q1-Q4 -->
                      <td class="py-3.5 px-2 border-r border-gray-200 dark:border-gray-800 text-gray-600 dark:text-gray-400 font-semibold">{{ getQVal(risk, 'impact', 'q1') }}</td>
                      <td class="py-3.5 px-2 border-r border-gray-200 dark:border-gray-800 text-gray-600 dark:text-gray-400 font-semibold">{{ getQVal(risk, 'impact', 'q2') }}</td>
                      <td class="py-3.5 px-2 border-r border-gray-200 dark:border-gray-800 text-gray-600 dark:text-gray-400 font-semibold">{{ getQVal(risk, 'impact', 'q3') }}</td>
                      <td class="py-3.5 px-2 border-r border-gray-200 dark:border-gray-800 text-gray-600 dark:text-gray-400 font-semibold">{{ getQVal(risk, 'impact', 'q4') }}</td>

                      <!-- Skala Kemungkinan Q1-Q4 -->
                      <td class="py-3.5 px-2 border-r border-gray-200 dark:border-gray-800 text-gray-600 dark:text-gray-400 font-semibold">{{ getQVal(risk, 'likelihood', 'q1') }}</td>
                      <td class="py-3.5 px-2 border-r border-gray-200 dark:border-gray-800 text-gray-600 dark:text-gray-400 font-semibold">{{ getQVal(risk, 'likelihood', 'q2') }}</td>
                      <td class="py-3.5 px-2 border-r border-gray-200 dark:border-gray-800 text-gray-600 dark:text-gray-400 font-semibold">{{ getQVal(risk, 'likelihood', 'q3') }}</td>
                      <td class="py-3.5 px-2 border-r border-gray-200 dark:border-gray-800 text-gray-600 dark:text-gray-400 font-semibold">{{ getQVal(risk, 'likelihood', 'q4') }}</td>

                      <!-- Level Risiko Q1-Q4 (Cell Tints + Badge) -->
                      <td class="py-2.5 px-2.5 border-r border-gray-200 dark:border-gray-800" :style="getQLevelCellStyle(risk, 'q1')">
                        <span class="inline-block px-2.5 py-1 rounded text-[10px] font-black tracking-tight" :class="getQLevelBadgeClass(risk, 'q1')">
                          {{ getQLevelLabel(risk, 'q1') }}
                        </span>
                      </td>
                      <td class="py-2.5 px-2.5 border-r border-gray-200 dark:border-gray-800" :style="getQLevelCellStyle(risk, 'q2')">
                        <span class="inline-block px-2.5 py-1 rounded text-[10px] font-black tracking-tight" :class="getQLevelBadgeClass(risk, 'q2')">
                          {{ getQLevelLabel(risk, 'q2') }}
                        </span>
                      </td>
                      <td class="py-2.5 px-2.5 border-r border-gray-200 dark:border-gray-800" :style="getQLevelCellStyle(risk, 'q3')">
                        <span class="inline-block px-2.5 py-1 rounded text-[10px] font-black tracking-tight" :class="getQLevelBadgeClass(risk, 'q3')">
                          {{ getQLevelLabel(risk, 'q3') }}
                        </span>
                      </td>
                      <td class="py-2.5 px-2.5" :style="getQLevelCellStyle(risk, 'q4')">
                        <span class="inline-block px-2.5 py-1 rounded text-[10px] font-black tracking-tight" :class="getQLevelBadgeClass(risk, 'q4')">
                          {{ getQLevelLabel(risk, 'q4') }}
                        </span>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
              <!-- Mobile & Tablet View (< md): Stacked Quarterly Progress Cards -->
              <div class="block md:hidden">
                <div v-if="progressPage.items.length === 0" class="text-center py-12 px-4 rounded-xl border border-dashed border-gray-200 dark:border-gray-800 bg-gray-50/50 dark:bg-gray-900/30">
                  <UIcon name="i-heroicons-inbox" class="w-8 h-8 mx-auto text-gray-400 mb-2" />
                  <p class="font-medium text-sm text-gray-700 dark:text-gray-300">{{ t('riskProfile.emptyTitle', { year: store.selectedYear }) }}</p>
                  <p class="text-xs text-gray-400 mt-1">{{ emptyDescText }}</p>
                </div>
                <div v-else class="space-y-4">
                  <div
                    v-for="(risk, index) in progressPage.items"
                    :key="risk.id"
                    class="p-4 rounded-xl border border-gray-200 dark:border-gray-800 bg-white dark:bg-gray-900 shadow-xs space-y-3"
                  >
                    <!-- Card Top: Number & Risk Event Name -->
                    <div class="flex items-start gap-2.5">
                      <span class="shrink-0 inline-flex items-center justify-center font-mono text-[11px] font-bold text-slate-600 dark:text-slate-300 bg-slate-100 dark:bg-slate-800 px-2 py-0.5 rounded-md border border-slate-200/80 dark:border-slate-700">
                        #{{ (progressPage.page - 1) * progressPage.pageSize + index + 1 }}
                      </span>
                      <h4 class="text-sm font-bold text-gray-800 dark:text-gray-100 leading-snug flex-1">
                        {{ risk.name }}
                      </h4>
                    </div>

                    <!-- Card Body: 4 Quarters Progress Grid -->
                    <div class="grid grid-cols-4 gap-2 pt-2 border-t border-gray-100 dark:border-gray-800">
                      <div
                        v-for="q in ['q1', 'q2', 'q3', 'q4']"
                        :key="q"
                        class="flex flex-col items-center justify-between p-2 rounded-lg border border-gray-100 dark:border-gray-800 text-center"
                        :style="getQLevelCellStyle(risk, q)"
                      >
                        <span class="text-[10px] font-black uppercase text-gray-500 mb-1">{{ q.toUpperCase() }}</span>
                        <!-- Skala Dampak & Kemungkinan -->
                        <div class="text-[10px] text-gray-500 dark:text-gray-400 mb-1 leading-tight">
                          <span>D:{{ getQVal(risk, 'impact', q) }}</span>
                          <span class="mx-0.5">·</span>
                          <span>K:{{ getQVal(risk, 'likelihood', q) }}</span>
                        </div>
                        <!-- Level Badge -->
                        <span
                          class="inline-block px-1.5 py-0.5 rounded text-[8px] font-black tracking-tight leading-tight w-full truncate"
                          :class="getQLevelBadgeClass(risk, q)"
                        >
                          {{ getQLevelLabel(risk, q) }}
                        </span>
                      </div>
                    </div>
                  </div>
                </div>
              </div>

              <RiskPagination
                :page="progressPage.page"
                :page-size="progressPage.pageSize"
                :total="progressPage.total"
                @update:page="p => store.fetchRiskPage('progress', p)"
              />
            </div>

            <!-- Tabs: Priority / All List -->
            <div v-else>
              <div 
                v-if="getTabRisks(item.key).length === 0 && !tabLoading(item.key)" 
                class="text-center py-12 px-4 rounded-xl border border-dashed border-gray-200 dark:border-gray-800 bg-gray-50/50 dark:bg-gray-900/30 space-y-3"
              >
                <div class="w-12 h-12 rounded-full bg-primary/10 text-primary flex items-center justify-center mx-auto">
                  <UIcon name="i-heroicons-inbox" class="w-6 h-6" />
                </div>
                <div>
                  <h4 class="text-sm font-bold text-gray-800 dark:text-gray-200">
                    {{ t('riskProfile.emptyTitle', { year: store.selectedYear }) }}
                  </h4>
                  <p class="text-xs text-gray-500 dark:text-gray-400 mt-1 max-w-sm mx-auto">
                    {{ emptyDescText }}
                  </p>
                </div>
                <UButton
                  icon="i-heroicons-plus"
                  :label="t('riskProfile.addRisk')"
                  color="primary"
                  size="sm"
                  variant="outline"
                  @click="isAddModalOpen = true"
                />
              </div>
              <TransitionGroup 
                v-else
                name="list" 
                tag="div" 
                class="space-y-3"
              >
                <div
                  v-for="risk in getTabRisks(item.key)"
                  :key="risk.id"
                  class="group flex flex-col sm:flex-row sm:items-center justify-between gap-3 sm:gap-4 p-3.5 sm:p-4 rounded-xl border transition-all duration-200 hover:shadow-md"
                  :class="getItemBorderClass(risk)"
                >
                  <!-- Left side: Badge & Risk Info -->
                  <div class="flex items-center gap-3 min-w-0 flex-1">
                    <!-- Formatted ID Badge -->
                    <div 
                      class="w-12 h-12 sm:w-14 sm:h-14 shrink-0 rounded-lg flex flex-col items-center justify-center shadow-md tabular-nums text-white"
                      :style="{ background: riskLevelConfig[getRiskLevel(risk.likelihood, risk.impact)].color }"
                    >
                      <span class="text-[8px] font-bold opacity-75 uppercase">{{ getPrefix(risk) }}</span>
                      <span class="text-xs sm:text-sm font-black">{{ getNumber(risk) }}</span>
                    </div>

                    <!-- Info -->
                    <div class="flex-1 min-w-0">
                      <h4 class="text-sm font-bold group-hover:text-primary transition-colors text-gray-800 dark:text-gray-100 break-words sm:truncate">
                        {{ risk.name }}
                      </h4>
                      <div class="flex items-center gap-2 mt-1 text-gray-500">
                        <span class="text-[10px] sm:text-xs font-semibold inline-flex items-center gap-1">
                          <UIcon :name="getCategoryIcon(risk.category)" class="w-3 h-3 sm:w-3.5 sm:h-3.5 shrink-0 text-gray-400 dark:text-gray-500" />
                          {{ risk.category }}
                        </span>
                      </div>
                    </div>
                  </div>

                  <!-- Right side: Score & Actions -->
                  <div class="flex items-center justify-between sm:justify-end gap-3 sm:gap-4 pt-2 sm:pt-0 border-t sm:border-t-0 border-gray-100 dark:border-gray-800 shrink-0">
                    <!-- Score -->
                    <div class="text-left sm:text-right px-2 sm:px-4 sm:border-r border-gray-100 dark:border-gray-800">
                      <div class="text-[9px] sm:text-[10px] font-black uppercase tracking-loose leading-none" :style="{ color: riskLevelConfig[getRiskLevel(risk.likelihood, risk.impact)].color }">
                        {{ getRiskLevelLabel(getRiskLevel(risk.likelihood, risk.impact)) }}
                      </div>
                      <div class="text-xl sm:text-2xl font-black leading-tight text-gray-700 dark:text-gray-300 tabular-nums">
                        {{ getRiskScore(risk.likelihood, risk.impact) }}
                      </div>
                    </div>

                    <!-- Actions -->
                    <div class="flex items-center gap-1">
                      <UModal 
                        :title="t('riskProfile.detailModal.title', { id: store.getFormattedId(risk) })"
                        :description="t('riskProfile.detailModal.desc')"
                        :ui="{
                          content: 'w-[calc(100vw-2rem)] sm:w-full sm:max-w-4xl max-h-[90vh] flex flex-col bg-white dark:bg-gray-900 text-gray-900 dark:text-white border border-gray-200 dark:border-gray-800 rounded-2xl shadow-xl overflow-hidden',
                          header: 'border-b border-gray-100 dark:border-gray-800 p-4 sm:p-5 text-gray-900 dark:text-white font-bold shrink-0',
                          body: 'p-4 sm:p-6 space-y-5 bg-white dark:bg-gray-900 text-gray-900 dark:text-white overflow-y-auto max-h-[calc(90vh-130px)] flex-1',
                          footer: 'border-t border-gray-100 dark:border-gray-800 p-4 shrink-0',
                          overlay: 'bg-gray-900/50 dark:bg-black/80 backdrop-blur-md'
                        }"
                      >
                        <UTooltip text="View Risk">
                          <UButton
                            icon="i-heroicons-eye"
                            color="neutral"
                            variant="ghost"
                            size="md"
                          />
                        </UTooltip>

                        <template #body>
                          <div class="space-y-6">
                            <!-- Status Banner -->
                            <div class="flex items-center justify-between p-4 rounded-xl border border-gray-100 dark:border-gray-800 bg-gray-50/50 dark:bg-gray-900/50">
                              <div class="flex items-center gap-3">
                                <UIcon :name="getCategoryIcon(risk.category)" class="w-8 h-8 shrink-0 text-gray-500 dark:text-gray-400" />
                                <div>
                                  <div class="text-[10px] font-black uppercase tracking-widest text-gray-400">{{ t('riskProfile.detailModal.category') }}</div>
                                  <div class="text-sm font-bold text-gray-700 dark:text-gray-200">{{ risk.category }}</div>
                                </div>
                              </div>
                              <div class="text-right">
                                <div class="text-[10px] font-black uppercase tracking-widest mb-1 text-gray-400">{{ t('riskProfile.detailModal.riskLevel') }}</div>
                                <span
                                  class="inline-flex items-center px-2 py-1 rounded-md text-xs font-black"
                                  :class="getRiskLevelColorClass(getRiskLevel(risk.likelihood, risk.impact))"
                                >
                                  {{ getRiskLevelLabel(getRiskLevel(risk.likelihood, risk.impact)) }}
                                </span>
                              </div>
                            </div>

                            <!-- Basic Info -->
                            <div class="space-y-1">
                              <div class="text-[10px] font-black uppercase tracking-widest text-gray-400">{{ t('riskProfile.detailModal.riskEventName') }}</div>
                              <h3 class="text-xl font-black leading-tight text-gray-800 dark:text-gray-100">{{ risk.name }}</h3>
                            </div>

                            <!-- Assessment Grid -->
                            <div class="grid grid-cols-2 gap-6 pt-4 border-t border-gray-100 dark:border-gray-800">
                              <div class="space-y-1.5">
                                <div class="flex items-center justify-between">
                                  <span class="text-[10px] font-black uppercase tracking-wider text-gray-400">{{ t('riskProfile.detailModal.impactPeriod', { period: store.selectedPeriod }) }}</span>
                                  <span class="text-md font-bold text-gray-700 dark:text-gray-300">{{ risk.impact }}/5</span>
                                </div>
                                <div class="text-sm font-bold text-gray-700 dark:text-gray-200 tracking-wider">{{ getImpactLabel(risk.impact) }}</div>
                              </div>
                              <div class="space-y-1.5">
                                <div class="flex items-center justify-between">
                                  <span class="text-[10px] font-black uppercase tracking-wider text-gray-400">{{ t('riskProfile.detailModal.likelihoodPeriod', { period: store.selectedPeriod }) }}</span>
                                  <span class="text-md font-bold text-gray-700 dark:text-gray-300">{{ risk.likelihood }}/5</span>
                                </div>
                                <div class="text-sm font-bold text-gray-700 dark:text-gray-200 tracking-wider">{{ getLikelihoodLabel(risk.likelihood) }}</div>
                              </div>
                            </div>

                            <!-- Description -->
                            <div v-if="risk.description" class="space-y-1 pt-4 border-t border-gray-100 dark:border-gray-800">
                              <div class="text-[10px] font-black uppercase tracking-widest text-gray-400">{{ t('riskProfile.detailModal.description') }}</div>
                              <p class="text-sm leading-relaxed italic text-gray-600 dark:text-gray-400">
                                "{{ risk.description }}"
                              </p>
                            </div>

                            <!-- Mitigation Link -->
                            <div class="pt-6 border-t border-gray-100 dark:border-gray-800">
                              <UButton
                                icon="i-heroicons-shield-check"
                                :label="t('riskProfile.detailModal.mitigationBtn')"
                                color="primary"
                                variant="soft"
                                class="w-full justify-center font-bold animate-pulse bg-primary-100 dark:bg-primary-900/40 text-primary-700 dark:text-primary-200 border border-primary-300 dark:border-primary-700 hover:bg-primary-200 dark:hover:bg-primary-900/60 hover:text-primary-800 dark:hover:text-primary-100 focus-visible:ring-2 focus-visible:ring-primary-500 dark:focus-visible:ring-primary-400"
                                :to="`/mitigation?id=${risk.id}`"
                              />
                            </div>
                          </div>
                        </template>
                      </UModal>

                      <!-- Move Position Button (Mobile only) -->
                      <UTooltip class="md:hidden" :text="t('riskProfile.moveModal.buttonTooltip')">
                        <UButton
                          icon="i-lucide-move"
                          color="primary"
                          variant="ghost"
                          size="md"
                          @click="openMoveModal(risk)"
                        />
                      </UTooltip>

                      <!-- Edit Risk Button -->
                      <UTooltip :text="t('riskProfile.editModal.titleDefault')">
                        <UButton
                          icon="i-lucide-edit"
                          color="warning"
                          variant="ghost"
                          size="md"
                          @click="handleOpenEditModal(risk)"
                        />
                      </UTooltip>

                      <UTooltip :text="t('workingPaper.common.deleteRisk')">
                        <UButton
                          icon="i-heroicons-trash"
                          color="error"
                          variant="ghost"
                          size="md"
                          @click="promptDeleteRisk(risk)"
                        /> 
                      </UTooltip>
                    </div>
                  </div>
                </div>  
              </TransitionGroup>
              <RiskPagination
                :page="tabPagination(item.key).page"
                :page-size="tabPagination(item.key).pageSize"
                :total="tabPagination(item.key).total"
                @update:page="p => setTabPage(item.key, p)"
              />
            </div>

          </div>
        </template>
      </UTabs>
    </UCard>

    <!-- Global Edit Risk Modal -->
    <UModal 
      v-model:open="store.isFormOpen"
      :title="store.selectedRisk ? t('riskProfile.editModal.title', { name: store.selectedRisk.name }) : t('riskProfile.editModal.titleDefault')"
      :description="t('riskProfile.editModal.desc')"
      :ui="{
        content: 'w-[calc(100vw-2rem)] sm:w-full sm:max-w-4xl max-h-[90vh] flex flex-col bg-white dark:bg-gray-900 text-gray-900 dark:text-white border border-gray-200 dark:border-gray-800 rounded-2xl shadow-xl overflow-hidden',
        header: 'border-b border-gray-100 dark:border-gray-800 p-4 sm:p-5 text-gray-900 dark:text-white font-bold shrink-0',
        body: 'p-4 sm:p-6 space-y-5 bg-white dark:bg-gray-900 text-gray-900 dark:text-white overflow-y-auto max-h-[calc(90vh-130px)] flex-1',
        footer: 'border-t border-gray-100 dark:border-gray-800 p-4 shrink-0',
        overlay: 'bg-gray-900/50 dark:bg-black/80 backdrop-blur-md'
      }"
    >
      <template #body>
        <div v-if="store.selectedRisk" class="space-y-4">
          <UFormField :label="t('riskProfile.addModal.name')" required>
            <UInput 
              v-model="store.selectedRisk.name" 
              class="w-full"
              type="text"
              maxlength="100"
              @invalid="$event.target['setCustomValidity'] && $event.target['setCustomValidity']('Nama Risiko wajib diisi dan maksimal 100 karakter')"
              @input="$event.target['setCustomValidity'] && $event.target['setCustomValidity']('')"
            />
            <div class="text-xs text-gray-500 mt-1 text-right">
              {{ store.selectedRisk.name ? store.selectedRisk.name.length : 0 }}/100
            </div>
          </UFormField>

          <div class="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <UFormField :label="t('riskProfile.addModal.category')">
              <USelect v-model="store.selectedRisk.category" :items="categoryOptions" class="w-full" />
            </UFormField>
            <UFormField :label="t('riskProfile.addModal.branch')" :error="branchFieldError">
              <USelect
                v-model="store.selectedRisk.location_id"
                :items="locationOptions"
                :placeholder="t('riskProfile.selectBranch')"
                :loading="store.branchesLoading"
                :disabled="!!store.branchesError"
                class="w-full"
              />
            </UFormField>
          </div>

          <!-- Quarterly residual inputs for editing -->
          <div class="border border-gray-200 dark:border-gray-700 rounded-xl p-4 bg-gray-50/50 dark:bg-gray-900/50 space-y-4">
            <span class="block text-md font-black tracking-wider text-primary">{{ t('riskProfile.addModal.quarterlyTitle', { year: store.selectedYear }) }}</span>
            <div class="grid grid-cols-2 sm:grid-cols-4 gap-4">
              <div v-for="q in ['q1', 'q2', 'q3', 'q4']" :key="q" class="space-y-2 border-r last:border-0 border-gray-200 dark:border-gray-700 pr-2">
                <span class="text-md font-black uppercase text-gray-500">{{ q }}</span>
                <UFormField :label="t('riskProfile.addModal.impact')">
                  <USelect v-model.number="store.selectedRisk[`impact_${q}`]" :items="[1,2,3,4,5]" class="w-full" />
                </UFormField>
                <UFormField :label="t('riskProfile.addModal.likelihood')">
                  <USelect v-model.number="store.selectedRisk[`likelihood_${q}`]" :items="[1,2,3,4,5]" class="w-full" />
                </UFormField>
              </div>
            </div>
          </div>

          <UFormField :label="t('riskProfile.addModal.description')">
            <UTextarea v-model="store.selectedRisk.description" class="w-full" />
          </UFormField>
        </div>
      </template>

      <template #footer>
        <div class="flex flex-col-reverse sm:flex-row justify-end gap-2 sm:gap-3 w-full">
          <UButton 
            :label="t('common.cancel')" 
            color="neutral" 
            variant="ghost" 
            class="w-full sm:w-auto justify-center text-cente"
            @click="store.isFormOpen = false" 
          />
          <UButton 
            :label="t('riskProfile.editModal.updateBtn')" 
            color="primary" 
            class="w-full sm:w-auto justify-center text-center"
            @click="submitEditRisk" 
          />
        </div>
      </template>
    </UModal>

    <!-- Quick Move Risk Position Modal -->
    <UModal 
      v-model:open="isMoveModalOpen"
      :ui="{
        content: 'w-[calc(100vw-2rem)] sm:w-full sm:max-w-lg max-h-[90vh] flex flex-col bg-white dark:bg-gray-900 text-gray-900 dark:text-white border border-gray-200 dark:border-gray-800 rounded-2xl shadow-xl overflow-hidden',
        header: 'border-b border-gray-100 dark:border-gray-800 p-4 sm:p-5 text-gray-900 dark:text-white font-bold shrink-0',
        body: 'p-4 sm:p-6 space-y-5 bg-white dark:bg-gray-900 text-gray-900 dark:text-white overflow-y-auto max-h-[calc(90vh-130px)] flex-1',
        footer: 'border-t border-gray-100 dark:border-gray-800 p-4 shrink-0',
        overlay: 'bg-gray-900/50 dark:bg-black/80 backdrop-blur-md'
      }"
    >
      <template #header>
        <div class="flex items-center justify-between w-full">
          <div class="flex items-center gap-2.5">
            <div class="w-8 h-8 rounded-lg bg-primary/10 text-primary flex items-center justify-center shrink-0">
              <UIcon name="i-lucide-move" class="w-4 h-4" />
            </div>
            <div>
              <h3 class="text-base font-bold text-gray-900 dark:text-white leading-tight">
                {{ t('riskProfile.moveModal.title') }}
              </h3>
              <p class="text-xs text-gray-500 font-normal">
                {{ t('riskProfile.moveModal.desc') }}
              </p>
            </div>
          </div>
          <UButton color="neutral" variant="ghost" icon="i-heroicons-x-mark-20-solid" class="-my-1" @click="isMoveModalOpen = false" />
        </div>
      </template>

      <template #body>
        <div v-if="selectedMoveRisk" class="space-y-4">
          <!-- Selected Risk Info Banner -->
          <div class="flex items-center gap-3 p-3.5 rounded-xl border border-gray-200 dark:border-gray-800 bg-gray-50/70 dark:bg-gray-800/40">
            <div
              class="w-10 h-10 shrink-0 rounded-lg flex flex-col items-center justify-center font-mono font-bold text-white shadow-xs text-xs"
              :style="{ background: riskLevelConfig[getRiskLevel(selectedMoveRisk.likelihood, selectedMoveRisk.impact)]?.color || '#6366f1' }"
            >
              {{ store.getFormattedId(selectedMoveRisk) }}
            </div>
            <div class="min-w-0 flex-1">
              <h4 class="text-sm font-bold text-gray-900 dark:text-white truncate">
                {{ selectedMoveRisk.name }}
              </h4>
              <p class="text-xs text-gray-500 mt-0.5">
                {{ t('riskProfile.period') }}: <span class="font-bold text-primary-600 dark:text-primary-400">{{ store.selectedPeriod }} {{ store.selectedYear }}</span>
              </p>
            </div>
          </div>

          <!-- Impact Selector (X-axis) -->
          <div class="space-y-2">
            <div class="flex items-center justify-between">
              <label class="text-xs font-bold text-gray-700 dark:text-gray-300">
                {{ t('riskProfile.addModal.impact') }} (X):
              </label>
              <span class="text-xs font-semibold text-primary-600 dark:text-primary-400">
                {{ moveImpact }} - {{ getImpactLabel(moveImpact) }}
              </span>
            </div>
            <div class="grid grid-cols-5 gap-1.5 sm:gap-2">
              <button
                v-for="val in impactLevels"
                :key="`impact-${val}`"
                type="button"
                @click="moveImpact = val"
                class="py-2.5 px-1 rounded-xl text-center border font-bold transition-all text-xs sm:text-sm flex flex-col items-center justify-center cursor-pointer"
                :class="moveImpact === val ? 'bg-primary text-white border-primary shadow-sm scale-[1.02]' : 'bg-gray-50 dark:bg-gray-800 text-gray-700 dark:text-gray-300 border-gray-200 dark:border-gray-700 hover:bg-gray-100 dark:hover:bg-gray-750'"
              >
                <span class="text-base font-black">{{ val }}</span>
                <span class="text-[9px] font-medium truncate max-w-full opacity-85 leading-tight">{{ getImpactLabel(val) }}</span>
              </button>
            </div>
          </div>

          <!-- Likelihood Selector (Y-axis) -->
          <div class="space-y-2">
            <div class="flex items-center justify-between">
              <label class="text-xs font-bold text-gray-700 dark:text-gray-300">
                {{ t('riskProfile.addModal.likelihood') }} (Y):
              </label>
              <span class="text-xs font-semibold text-primary-600 dark:text-primary-400">
                {{ moveLikelihood }} - {{ getLikelihoodLabel(moveLikelihood) }}
              </span>
            </div>
            <div class="grid grid-cols-5 gap-1.5 sm:gap-2">
              <button
                v-for="val in likelihoodLevels"
                :key="`likelihood-${val}`"
                type="button"
                @click="moveLikelihood = val"
                class="py-2.5 px-1 rounded-xl text-center border font-bold transition-all text-xs sm:text-sm flex flex-col items-center justify-center cursor-pointer"
                :class="moveLikelihood === val ? 'bg-primary text-white border-primary shadow-sm scale-[1.02]' : 'bg-gray-50 dark:bg-gray-800 text-gray-700 dark:text-gray-300 border-gray-200 dark:border-gray-700 hover:bg-gray-100 dark:hover:bg-gray-750'"
              >
                <span class="text-base font-black">{{ val }}</span>
                <span class="text-[9px] font-medium truncate max-w-full opacity-85 leading-tight">{{ getLikelihoodLabel(val) }}</span>
              </button>
            </div>
          </div>

          <!-- Position & Level Preview -->
          <div class="flex items-center justify-between p-3 rounded-xl border border-dashed border-gray-200 dark:border-gray-700 bg-gray-50/50 dark:bg-gray-900/40 text-xs">
            <div class="flex items-center gap-2">
              <UIcon name="i-lucide-activity" class="w-4 h-4 text-primary-500" />
              <span class="font-semibold text-gray-600 dark:text-gray-300">{{ t('riskProfile.moveModal.targetCell') }}:</span>
              <span class="font-mono font-bold text-gray-800 dark:text-gray-100">D: {{ moveImpact }} × K: {{ moveLikelihood }} = {{ moveImpact * moveLikelihood }}</span>
            </div>
            <div>
              <span
                class="inline-block px-2.5 py-1 rounded text-[10px] font-black"
                :class="getRiskLevelColorClass(getRiskLevel(moveLikelihood, moveImpact))"
              >
                {{ getRiskLevelLabel(getRiskLevel(moveLikelihood, moveImpact)) }}
              </span>
            </div>
          </div>
        </div>
      </template>

      <template #footer>
        <div class="flex flex-col-reverse sm:flex-row justify-end gap-2 sm:gap-3 w-full">
          <UButton
            :label="t('common.cancel')"
            color="neutral"
            variant="ghost"
            class="w-full sm:w-auto justify-center text-center"
            @click="isMoveModalOpen = false"
          />
          <UButton
            :label="t('riskProfile.moveModal.saveBtn')"
            color="primary"
            icon="i-lucide-move"
            :loading="isMoving"
            class="w-full sm:w-auto font-bold justify-center text-center"
            @click="submitMoveRisk"
          />
        </div>
      </template>
    </UModal>
  </div>
</template>

<script setup>
import { ref, computed, watch, onMounted } from 'vue'
import RiskBadge from './RiskBadge.vue'
import RiskPagination from './RiskPagination.vue'
import ImportWizardModal from '~/components/import-center/ImportWizardModal.vue'
import { useI18n } from '~/composables/useI18n'
import { useGlobalModalStore } from '~/stores/global-modal'
import {
  useRiskProfileStore,
  RISK_PAGE_SIZE,
  riskLevelConfig, 
  categoryIcons, 
  getCategoryIcon,
  impactLabels, 
  likelihoodLabels,
  ALL_BRANCHES,
  UNASSIGNED_BRANCH
} from '~/stores/risk-profile'
import { useToastNotification } from '~/components/shared/ToastNotification.vue'
import { useFiscalYear } from '~/composables/useFiscalYear'
import { getRiskLevelColorClass, getRiskLevelDotClass } from '~/utils/riskLevelBadge'
import {
  ALL_RISK_CATEGORIES,
  filterRisksByCategory,
  getDistinctRiskCategories,
  getRiskCategoryI18nKey
} from '~/utils/riskCategoryFilter'
import { paginateList } from '~/utils/clientPagination'

const store = useRiskProfileStore()
const { getRiskLevel, getRiskScore } = store
const { t } = useI18n()
const toast = useToastNotification()
const { fiscalYears } = useFiscalYear()

// Local state for UI
const dragOverCell = ref(null)
const activeRiskTab = ref('priority')
const isAddModalOpen = ref(false)

// Quick move state
const isMoveModalOpen = ref(false)
const selectedMoveRisk = ref(null)
const moveImpact = ref(1)
const moveLikelihood = ref(1)
const isMoving = ref(false)

function onBadgeClick(risk) {
  // Hanya buka dialog pemindahan pada mode mobile / tablet kecil (< 768px),
  // sedangkan di desktop (>= 768px) pengguna cukup drag & drop dengan mouse
  if (typeof window !== 'undefined' && window.innerWidth < 768) {
    openMoveModal(risk)
  }
}

function openMoveModal(risk) {
  selectedMoveRisk.value = risk
  moveImpact.value = risk.impact
  moveLikelihood.value = risk.likelihood
  isMoveModalOpen.value = true
}

async function submitMoveRisk() {
  if (!selectedMoveRisk.value) return
  if (selectedMoveRisk.value.impact === moveImpact.value && selectedMoveRisk.value.likelihood === moveLikelihood.value) {
    isMoveModalOpen.value = false
    return
  }

  isMoving.value = true
  try {
    const ok = await store.updateRisk({
      ...selectedMoveRisk.value,
      likelihood: moveLikelihood.value,
      impact: moveImpact.value
    })

    if (!ok) {
      toast.showError(store.errorMsg || t('riskProfile.toasts.positionUpdateFailed'))
      return
    }

    toast.showSuccess(t('riskProfile.toasts.positionUpdated', {
      name: selectedMoveRisk.value.name,
      l: moveLikelihood.value,
      i: moveImpact.value,
      period: store.selectedPeriod
    }))
    isMoveModalOpen.value = false
  } catch (err) {
    console.error('Move failed:', err)
    toast.showError(t('riskProfile.toasts.positionUpdateFailed'))
  } finally {
    isMoving.value = false
  }
}

// Form state for new risk. location_id is a Location master ID (no default
// branch: the user picks one from the master data).
const emptyNewRisk = () => ({
  name: '',
  category: 'Strategic',
  impact: 3,
  likelihood: 3,
  severity: 50,
  description: '',
  location_id: undefined,
  impact_q1: 3,
  impact_q2: 3,
  impact_q3: 3,
  impact_q4: 3,
  likelihood_q1: 3,
  likelihood_q2: 3,
  likelihood_q3: 3,
  likelihood_q4: 3
})
const newRisk = ref(emptyNewRisk())

// Branch selects in the add/edit modals: Location master only.
const locationOptions = computed(() =>
  store.locations.map(l => ({ label: l.name, value: l.id }))
)

const branchFieldError = computed(() =>
  store.branchesError ? t('riskProfile.branchesLoadError') : undefined
)

// Localized helper labels
function getRiskLevelLabel(levelKey) {
  return t(`riskProfile.riskLevelLabels.${levelKey}`) || riskLevelConfig[levelKey]?.label || levelKey
}

function getImpactLabel(val) {
  return t(`riskProfile.impactLabels.${val}`) || impactLabels[val] || val
}

function getLikelihoodLabel(val) {
  return t(`riskProfile.likelihoodLabels.${val}`) || likelihoodLabels[val] || val
}

// Options for selects
const categoryOptions = Object.keys(categoryIcons).map(cat => ({ 
  label: `${cat}`, 
  value: cat 
}))

// Computed so the labels follow the active locale without a reload.
const impactOptions = computed(() => Object.keys(impactLabels).map(val => ({
  label: `${val} - ${getImpactLabel(val)}`,
  value: Number(val)
})))

const likelihoodOptions = computed(() => Object.keys(likelihoodLabels).map(val => ({
  label: `${val} - ${getLikelihoodLabel(val)}`,
  value: Number(val)
})))

async function submitNewRisk() {
  if (!newRisk.value.name) {
    toast.showError(t('riskProfile.toasts.nameRequired'))
    return
  }

  // Map fields into structured assessments
  const payload = {
    name: newRisk.value.name,
    category: newRisk.value.category,
    impact: newRisk.value.impact_q1 || 3,
    likelihood: newRisk.value.likelihood_q1 || 3,
    severity: 50,
    description: newRisk.value.description,
    location_id: newRisk.value.location_id,
    branch: store.locationName(newRisk.value.location_id),
    assessments: [
      {
        year: store.selectedYear,
        impact_q1: newRisk.value.impact_q1,
        impact_q2: newRisk.value.impact_q2,
        impact_q3: newRisk.value.impact_q3,
        impact_q4: newRisk.value.impact_q4,
        likelihood_q1: newRisk.value.likelihood_q1,
        likelihood_q2: newRisk.value.likelihood_q2,
        likelihood_q3: newRisk.value.likelihood_q3,
        likelihood_q4: newRisk.value.likelihood_q4
      }
    ]
  }

  const ok = await store.addRisk(payload)
  if (!ok) {
    // Keep the modal open with the user's input so they can fix and retry.
    toast.showError(store.errorMsg || t('riskProfile.toasts.saveFailed'))
    return
  }
  toast.showSuccess(t('riskProfile.toasts.riskAdded', { name: payload.name }))
  
  // Reset form
  newRisk.value = emptyNewRisk()
  isAddModalOpen.value = false
}

// Grid levels
const likelihoodLevels = [5, 4, 3, 2, 1]
const impactLevels = [1, 2, 3, 4, 5]

// Map store state to local-like computed
const risks = computed(() => store.risks)
const selectedBranch = computed({
  get: () => store.selectedBranch,
  set: (val) => store.selectedBranch = val
})

// Filtering by location_id lives in the store (store.filteredRisks).
// Category filter is applied on top of it, so heat map, priority and register all follow both.
const selectedCategory = computed({
  get: () => store.selectedCategory,
  set: (val) => { store.selectedCategory = val }
})
const filteredRisks = computed(() => filterRisksByCategory(store.filteredRisks, selectedCategory.value))

// Options come from GET /risks/categories (independent of the branch filter, so choosing a
// branch never removes a category). If that call failed, fall back to the loaded risks.
const categoryNames = computed(() =>
  store.categories.length > 0 ? store.categories : getDistinctRiskCategories(store.risks)
)
const categoryFilterOptions = computed(() => [
  { label: t('riskProfile.allCategories'), value: ALL_RISK_CATEGORIES },
  ...categoryNames.value.map(category => {
    const key = getRiskCategoryI18nKey(category)
    return { label: key ? t(`riskProfile.categories.${key}`) : category, value: category }
  })
])

// Drop a category that no longer exists in the data (e.g. last risk of that category removed).
watch(categoryFilterOptions, (options) => {
  if (store.risks.length === 0 && store.categories.length === 0) return // nothing loaded yet
  if (!options.some(o => o.value === selectedCategory.value)) {
    selectedCategory.value = ALL_RISK_CATEGORIES
  }
})

const emptyDescText = computed(() =>
  store.selectedYear > new Date().getFullYear()
    ? t('riskProfile.emptyDesc')
    : t('riskProfile.emptyDescNoData')
)

const totalRisks = computed(() => filteredRisks.value.length)

const priorityRisks = computed(() => store.sortPriorityRisks(filteredRisks.value))

// Priority is derived from the period's computed risk level, so it pages client-side
// over the full filtered list (the heat map and tab counts use that list too).
const priorityPageData = computed(() => paginateList(priorityRisks.value, store.priorityPage, RISK_PAGE_SIZE))
const allPage = computed(() => store.riskPages.all)
const progressPage = computed(() => store.riskPages.progress)

const tabPagination = (key) => {
  if (key === 'priority') return priorityPageData.value
  return allPage.value
}
const tabLoading = (key) => key === 'priority' ? false : allPage.value.loading
const setTabPage = (key, page) => {
  if (key === 'priority') store.priorityPage = page
  else store.fetchRiskPage('all', page)
}

// Load the visible server-paged table; filters reset to page 1 inside the store.
const loadActiveTab = () => {
  if (activeRiskTab.value === 'all') store.fetchRiskPage('all')
  else if (activeRiskTab.value === 'progress') store.fetchRiskPage('progress')
}
watch(
  () => [store.selectedBranch, store.selectedCategory, store.selectedYear, store.selectedPeriod, store.searchQuery, activeRiskTab.value],
  loadActiveTab
)
onMounted(() => {
  store.syncDefaultPeriod()
  store.fetchCategories()
  loadActiveTab()
})

async function handleImported() {
  await Promise.all([
    store.fetchRisks(),
    store.fetchCategories(),
    store.refreshRiskPages()
  ])
}

const priorityCount = computed(() => priorityRisks.value.length)

// Branch filter: "All", the active Location master rows, and "Unassigned" only
// while some risks have no location. Never a hardcoded branch list.
const branchOptions = computed(() => [
  { label: t('riskProfile.allBranches'), value: ALL_BRANCHES },
  ...locationOptions.value,
  ...(store.hasUnassignedRisks ? [{ label: t('riskProfile.unassignedBranch'), value: UNASSIGNED_BRANCH }] : [])
])

// Drop a selection that is no longer offered (location deactivated, master
// failed to load, last unassigned risk got a branch).
watch(branchOptions, (options) => {
  if (store.branchesLoading) return
  if (!options.some(o => o.value === selectedBranch.value)) {
    selectedBranch.value = ALL_BRANCHES
  }
})

const tabItems = computed(() => [
  {
    key: 'priority',
    value: 'priority',
    label: t('riskProfile.tabs.priority', { count: priorityRisks.value.length }),
    icon: 'i-lucide-triangle-alert'
  },
  {
    key: 'all',
    value: 'all',
    label: t('riskProfile.tabs.all', { count: totalRisks.value }),
    icon: 'i-heroicons-list-bullet'
  },
  {
    key: 'progress',
    value: 'progress',
    label: t('riskProfile.tabs.progress'),
    icon: 'i-heroicons-arrow-trending-up'
  }
])

// Helpers

const getPrefix = (risk) => store.getFormattedId(risk).split('-')[0]
const getNumber = (risk) => store.getFormattedId(risk).split('-')[1]

function getCellRisks(likelihood, impact) {
  return filteredRisks.value
    .filter(r => r.likelihood === likelihood && r.impact === impact)
    .sort((a, b) => b.severity - a.severity)
}

function getTabRisks(key) {
  if (key === 'priority') return priorityPageData.value.items
  return allPage.value.items
}

const getCellBgClass = (l, i) => {
  const level = store.getRiskLevel(l, i)
  const map = {
    'low': 'bg-green-500/10 dark:bg-green-500/5 hover:bg-green-500/20',
    'low-moderate': 'bg-lime-500/15 dark:bg-lime-500/10 hover:bg-lime-500/25',
    'moderate': 'bg-yellow-500/20 dark:bg-yellow-500/15 hover:bg-yellow-500/30',
    'moderate-high': 'bg-orange-500/25 dark:bg-orange-500/20 hover:bg-orange-500/35',
    'high': 'bg-red-500/30 dark:bg-red-500/25 hover:bg-red-500/40'
  }
  return map[level]
}

const getItemBorderClass = (risk) => {
  const level = store.getRiskLevel(risk.likelihood, risk.impact)
  const map = {
    'low': 'border-green-500/30 bg-green-50 dark:bg-green-500/10 hover:bg-green-100 dark:hover:bg-green-500/20',
    'low-moderate': 'border-lime-500/30 bg-lime-50 dark:bg-lime-500/10 hover:bg-lime-100 dark:hover:bg-lime-500/20',
    'moderate': 'border-yellow-500/30 bg-yellow-50 dark:bg-yellow-500/10 hover:bg-yellow-100 dark:hover:bg-yellow-500/20',
    'moderate-high': 'border-orange-500/30 bg-orange-50 dark:bg-orange-500/10 hover:bg-orange-100 dark:hover:bg-orange-500/20',
    'high': 'border-red-500/30 bg-red-50 dark:bg-red-500/10 hover:bg-red-100 dark:hover:bg-red-500/20'
  }
  return map[level]
}

// Mapped quarterly values helpers
function getQVal(risk, type, quarter) {
  const ast = risk.assessments?.find(a => a.year === store.selectedYear)
  if (!ast) return risk[type] || 0
  return ast[`${type}_${quarter}`] || 0
}

function getQLevelLabel(risk, quarter) {
  const impact = getQVal(risk, 'impact', quarter)
  const likelihood = getQVal(risk, 'likelihood', quarter)
  const level = store.getRiskLevel(likelihood, impact)
  return getRiskLevelLabel(level)
}

function getQLevelBadgeClass(risk, quarter) {
  const impact = getQVal(risk, 'impact', quarter)
  const likelihood = getQVal(risk, 'likelihood', quarter)
  return getRiskLevelColorClass(store.getRiskLevel(likelihood, impact))
}

function getQLevelCellStyle(risk, quarter) {
  const impact = getQVal(risk, 'impact', quarter)
  const likelihood = getQVal(risk, 'likelihood', quarter)
  const level = store.getRiskLevel(likelihood, impact)
  return {
    backgroundColor: (riskLevelConfig[level]?.color || '#4CAF50') + '15' // Tint cell background
  }
}

async function submitEditRisk() {
  const ok = await store.updateRisk(store.selectedRisk);
  if (!ok) {
    toast.showError(store.errorMsg || t('riskProfile.toasts.saveFailed'));
    return;
  }
  toast.showSuccess(t('riskProfile.toasts.riskUpdated'));
  store.isFormOpen = false;
}

function handleOpenEditModal(risk) {
  const ast = risk.assessments?.find(a => a.year === store.selectedYear)
  const mappedRisk = {
    ...risk,
    // Pre-select the master location (rows not linked yet match by branch name)
    location_id: store.riskLocationId(risk) ?? undefined,
    impact_q1: ast ? ast.impact_q1 : risk.impact,
    impact_q2: ast ? ast.impact_q2 : risk.impact,
    impact_q3: ast ? ast.impact_q3 : risk.impact,
    impact_q4: ast ? ast.impact_q4 : risk.impact,
    likelihood_q1: ast ? ast.likelihood_q1 : risk.likelihood,
    likelihood_q2: ast ? ast.likelihood_q2 : risk.likelihood,
    likelihood_q3: ast ? ast.likelihood_q3 : risk.likelihood,
    likelihood_q4: ast ? ast.likelihood_q4 : risk.likelihood
  }
  store.openEditModal(mappedRisk)
}

// Event Handlers
function onRiskDragStart(risk) {
  // Drag start
}

function onRiskDragEnd() {
  dragOverCell.value = null
}

function onDragOver(e, l, i) {
  e.dataTransfer.dropEffect = 'move'
  dragOverCell.value = `${l}-${i}`
}

function onDragLeave() {
  dragOverCell.value = null
}

async function onDrop(e, newLikelihood, newImpact) {
  dragOverCell.value = null
  try {
    const riskDataStr = e.dataTransfer?.getData('application/json')
    if (!riskDataStr) return

    const droppedRisk = JSON.parse(riskDataStr)
    if (droppedRisk.likelihood === newLikelihood && droppedRisk.impact === newImpact) return

    const ok = await store.updateRisk({ ...droppedRisk, likelihood: newLikelihood, impact: newImpact })
    if (!ok) {
      toast.showError(store.errorMsg || t('riskProfile.toasts.positionUpdateFailed'))
      return
    }
    
    toast.showSuccess(t('riskProfile.toasts.positionUpdated', { name: droppedRisk.name, l: newLikelihood, i: newImpact, period: store.selectedPeriod }))
  } catch (err) {
    console.error('Drop failed:', err)
    toast.showError(t('riskProfile.toasts.positionUpdateFailed'))
  }
}

async function promptDeleteRisk(risk) {
  const confirmed = await useGlobalModalStore().confirmDelete({
    description: t('globalConfirmation.delete.titleWithItem', { itemName: risk.name })
  })
  if (!confirmed) return

  await store.deleteRisk(risk.id)
  toast.showSuccess(t('riskProfile.toasts.riskDeleted', { name: risk.name }))
}

</script>

<style scoped>
.list-enter-active { transition: all 0.3s ease-out; }
.list-leave-active { transition: all 0.2s ease-in; }
.list-enter-from { opacity: 0; transform: translateX(-20px); }
.list-leave-to { opacity: 0; transform: translateX(20px); }
.list-move { transition: transform 0.3s ease; }

.grid-cell:hover {
  z-index: 50;
}

/* Quick tip lamp: gentle swing + glow pulse */
:deep(.lamp-resonate) {
  transform-origin: 50% 0%;
  animation: lamp-resonate 2.4s ease-in-out infinite;
}

@keyframes lamp-resonate {
  0%, 100% { transform: rotate(0deg) scale(1); color: var(--ui-primary); }
  20% { transform: rotate(-8deg) scale(1.06); }
  40% { transform: rotate(6deg) scale(1.12); color: var(--color-amber-400); }
  60% { transform: rotate(-4deg) scale(1.06); }
  80% { transform: rotate(2deg) scale(1.02); }
}

@media (prefers-reduced-motion: reduce) {
  :deep(.lamp-resonate) { animation: none; }
}
</style>
