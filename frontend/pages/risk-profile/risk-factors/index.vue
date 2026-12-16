<template>
  <div class="space-y-6 sm:space-y-8 p-4 sm:p-6 max-w-full mx-auto">
    <!-- Header -->
    <div class="flex flex-col md:flex-row md:items-center justify-between gap-4 border-b border-[var(--border-main)] pb-5">
      <div>
        <h1 class="text-2xl sm:text-3xl font-extrabold tracking-tight text-slate-900 dark:text-white font-space">
          {{ t('riskFactors.title') }}
        </h1>
        <p class="text-sm text-slate-500 dark:text-slate-400 mt-1">
          {{ t('riskFactors.subtitle') }}
        </p>
      </div>
      <div class="flex flex-wrap items-center gap-3">
        <ImportWizardModal
          module-id="risk.risk_factor"
          size="md"
          @imported="handleRiskFactorsImported"
        />
        <UButton
          to="/risk-profile"
          icon="i-lucide-arrow-left"
          color="neutral"
          variant="outline"
        >
          {{ t('riskFactors.backToHeatmap') }}
        </UButton>
      </div>
    </div>

    <!-- Alert Message -->
    <Transition name="fade">
      <UAlert
        v-if="alertMessage"
        :color="alertType === 'success' ? 'success' : 'error'"
        variant="outline"
        :title="alertType === 'success' ? t('common.success') : t('common.error')"
        :description="alertMessage"
        icon="i-lucide-info"
        :ui="{ description: 'text-white dark:text-white' }"
        class="shadow-md"
        closable
        @close="alertMessage = ''"
      >
        <template #description>
          <span class="text-white">{{ alertMessage }}</span>
        </template>
      </UAlert>
    </Transition>

    <!-- Tabs Navigation -->
    <UTabs :items="tabItems" class="w-full">
      <!-- Tab 1: Corporate Weighting -->
      <template #weighting>
        <div class="space-y-6 mt-6">
          <div class="flex flex-col gap-8">
            <!-- Catalog Explorer -->
            <div class="space-y-6">
              <UCard class="shadow-sm border border-[var(--border-main)]">
                <template #header>
                  <div class="space-y-3">
                    <div class="flex items-center justify-between gap-4">
                      <h2 class="text-base font-bold text-slate-800 dark:text-slate-100 font-space flex items-center gap-2">
                        {{ t('riskFactors.weighting.standardFactorsTitle') }}
                      </h2>
                      <UButton
                        v-if="canEditRiskFactors"
                        icon="i-lucide-plus"
                        color="primary"
                        size="sm"
                        variant="solid"
                        @click="openAddFactorModal"
                      >
                        {{ t('riskFactors.weighting.addFactor') }}
                      </UButton>
                    </div>
                    <CommonSearchInput
                      v-model="searchQuery"
                      size="sm"
                      :placeholder="t('riskFactors.weighting.searchPlaceholder')"
                      color="neutral"
                      class="w-full"
                    />
                  </div>
                </template>

                <div class="max-h-[500px] overflow-y-auto pr-2 divide-y divide-slate-100 dark:divide-slate-800 space-y-2">
                  <div 
                    v-for="factor in filteredStandardFactors" 
                    :key="factor.id"
                    class="py-3 flex items-start justify-between gap-4 hover:bg-slate-50 dark:hover:bg-slate-800/40 p-2 rounded-lg transition-colors duration-200 group"
                  >
                    <div class="cursor-pointer flex-1" @click="openGuidelines(factor)">
                      <h3 class="text-md font-semibold text-slate-800 dark:text-slate-200 group-hover:text-primary-600 dark:group-hover:text-primary-400 transition-colors">
                        {{ factorName(factor) }}
                      </h3>
                      <p class="text-[10px] text-slate-500 dark:text-slate-400 mt-0.5 line-clamp-2">
                        {{ factorDescription(factor) }}
                      </p>
                    </div>
                    <div class="flex items-center gap-1.5 shrink-0">
                      <UTooltip :text="t('riskFactors.weighting.viewGuidelines')">
                        <UButton
                          icon="i-lucide-book-open"
                          color="neutral"
                          variant="ghost"
                          size="md"
                          @click.stop="openGuidelines(factor)"
                        />
                      </UTooltip>
                      <template v-if="canEditRiskFactors">
                        <UTooltip :text="t('riskFactors.weighting.editFactor')">
                          <UButton
                            icon="i-lucide-edit"
                            color="warning"
                            variant="ghost"
                            size="md"
                            @click.stop="openEditFactorModal(factor)"
                          />
                        </UTooltip>
                        <UTooltip :text="t('riskFactors.weighting.deleteFactor')">
                          <UButton
                            icon="i-lucide-trash-2"
                            color="error"
                            variant="ghost"
                            size="md"
                            @click.stop="openDeleteFactorModal(factor)"
                          />
                        </UTooltip>
                      </template>
                      <div class="ml-1 pl-2 border-l border-slate-200 dark:border-slate-700">
                        <UCheckbox
                          :model-value="isFactorSelected(factor.id)"
                          @update:model-value="toggleFactorSelection(factor)"
                        />
                      </div>
                    </div>
                  </div>
                  <div v-if="filteredStandardFactors.length === 0" class="text-center py-8 text-md text-slate-400">
                    {{ t('riskFactors.weighting.noMatchingFactors') }}
                  </div>
                </div>
              </UCard>
            </div>
            <UCard 
            class="shadow-sm transition-all duration-300 rounded-xl"
            :class="isValidWeightSum 
              ? 'bg-emerald-600 dark:bg-emerald-600 text-white border-0' 
              : 'bg-rose-600 dark:bg-rose-600 text-white border-0'"
            :ui="{ body: 'p-4 sm:p-4' }"
          >
            <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
              <div class="flex items-center gap-3">
                <UIcon 
                  :name="isValidWeightSum ? 'i-lucide-check-circle-2' : 'i-lucide-alert-triangle'" 
                  class="w-6 h-6 text-white shrink-0"
                />
                <div>
                  <p class="text-sm font-semibold text-white">
                    <span class="font-bold text-base text-white">{{ t('riskFactors.weighting.totalWeight', { total: totalWeight }) }}</span>
                  </p>
                  <p class="text-sm text-white!">
                    {{ isValidWeightSum ? t('riskFactors.weighting.validSum') : t('riskFactors.weighting.invalidSum') }}
                  </p>
                </div>
              </div>
              <div class="flex items-center gap-3 shrink-0">
                <UBadge 
                  :color="isValidWeightSum ? 'success' : 'error'" 
                  size="md" 
                  variant="solid"
                  class="bg-white/20 text-white border border-white/30 backdrop-blur-sm"
                >
                  {{ isValidWeightSum ? t('riskFactors.weighting.badgeValid') : t('riskFactors.weighting.badgeInvalid') }}
                </UBadge>
                <UButton
                  v-if="canEditRiskFactors"
                  icon="i-lucide-save"
                  color="neutral"
                  variant="solid"
                  class="!bg-white !text-slate-900 hover:!bg-slate-100 active:!bg-slate-100 focus-visible:!bg-slate-100 dark:!bg-primary-600/90 dark:!text-slate-100 dark:hover:!bg-primary-600/90 dark:active:!bg-primary-600/90 dark:focus-visible:!bg-primary-600/90 font-semibold shadow-sm"
                  :loading="store.loading"
                  :disabled="!isValidWeightSum"
                  @click="saveChanges"
                >
                  {{ t('riskFactors.weighting.saveWeights') }}
                </UButton>
              </div>
            </div>
          </UCard>
            <div>
              <UCard :ui="{ root: 'bg-transparent!' }" class="rounded-xl border border-gray-200 dark:border-gray-800 shadow-sm ring-0 divide-gray-200 dark:divide-gray-800">
                <template #header>
                  <div class="flex items-center justify-between">
                    <div>
                      <h2 class="text-base font-bold text-slate-800 dark:text-slate-100 font-space flex items-center gap-2">
                        {{ t('riskFactors.weighting.selectedWeightsTitle') }}
                      </h2>
                    </div>
                    <UBadge color="neutral" variant="outline">
                      {{ t('riskFactors.weighting.activeFactorsCount', { count: selectedCorporateList.length }) }}
                    </UBadge>
                  </div>
                </template>

                <div v-if="selectedCorporateList.length > 0" class="overflow-x-auto">
                  <table class="min-w-full divide-y divide-slate-200 dark:divide-slate-800 text-sm">
                    <thead class="bg-gray-100 dark:bg-gray-800/50">
                      <tr>
                        <th scope="col" class="px-4 py-3 text-left font-semibold text-slate-700 dark:text-slate-300 w-12">{{ t('riskFactors.weighting.no') }}</th>
                        <th scope="col" class="px-4 py-3 text-left font-semibold text-slate-700 dark:text-slate-300">{{ t('riskFactors.weighting.riskFactor') }}</th>
                        <th scope="col" class="px-4 py-3 text-left font-semibold text-slate-700 dark:text-slate-300 w-32">{{ t('riskFactors.weighting.weightCol') }}</th>
                        <th scope="col" class="px-4 py-3 text-center font-semibold text-slate-700 dark:text-slate-300 w-20">{{ t('riskFactors.weighting.action') }}</th>
                      </tr>
                    </thead>
                    <tbody class="divide-y divide-slate-100 dark:divide-slate-800">
                      <tr 
                        v-for="(item, idx) in selectedCorporateList" 
                        :key="item.standard_risk_factor_id"
                        class="hover:bg-slate-50/50 dark:hover:bg-slate-800/20"
                      >
                        <td class="px-4 py-3 text-slate-500">{{ idx + 1 }}</td>
                        <td class="px-4 py-3">
                          <span 
                            class="font-medium text-slate-800 dark:text-slate-200 cursor-pointer hover:underline"
                            @click="openGuidelines(item.standard_risk_factor)"
                          >
                            {{ factorName(item.standard_risk_factor) }}
                          </span>
                          <p class="text-md text-slate-400 mt-0.5 line-clamp-1">
                            {{ factorDescription(item.standard_risk_factor) }}
                          </p>
                        </td>
                        <td class="px-4 py-3">
                          <UInput
                            v-model.number="item.weight"
                            type="number"
                            step="0.5"
                            min="0"
                            size="sm"
                            placeholder="0"
                            color="neutral"
                            class="w-28"
                            trailing-icon="i-lucide-percent"
                            @blur="item.weight = normalizeWeightPercent(item.weight)"
                          />
                        </td>
                        <td class="px-4 py-3 text-center">
                          <UButton v-if="canWrite"
                            icon="i-lucide-trash-2"
                            color="error"
                            variant="ghost"
                            size="md"
                            @click="removeFactorFromCorporate(item)"
                          />
                        </td>
                      </tr>
                    </tbody>
                  </table>
                </div>

                <div v-else class="text-center py-16 border-2 border-dashed border-slate-200 dark:border-slate-800 rounded-xl">
                  <UIcon name="i-lucide-alert-circle" class="w-8 h-8 text-slate-400 mx-auto" />
                  <h3 class="mt-2 text-sm font-semibold text-slate-700 dark:text-slate-300">{{ t('riskFactors.weighting.noFactorsTitle') }}</h3>
                  <p class="mt-1 text-md text-slate-500 dark:text-slate-400">
                    {{ t('riskFactors.weighting.noFactorsDesc') }}
                  </p>
                </div>
              </UCard>
            </div>
          </div>
        </div>
      </template>

      <!-- Tab 2: Scoring Workspace -->
      <template #scoring>
        <div class="mt-6">
          <UCard :ui="{ root: 'bg-transparent!' }" class="shadow-sm border border-[var(--border-main)]">
            <template #header>
              <div class="flex flex-col md:flex-row md:items-center justify-between gap-4">
                <div>
                  <h2 class="text-base font-bold text-slate-800 dark:text-slate-100 font-space flex items-center gap-2">
                    {{ t('riskFactors.scoring.title') }}
                  </h2>
                  <p class="text-md text-slate-500 mt-0.5">
                    {{ t('riskFactors.scoring.subtitle') }}
                  </p>
                </div>
                
                <div class="flex items-center gap-3">
                  <div class="flex items-center gap-2">
                    <span class="text-md font-semibold text-slate-500">{{ t('riskFactors.scoring.yearLabel') }}</span>
                    <USelect
                      v-model.number="selectedYear"
                      :items="fiscalYears"
                      size="sm"
                      color="neutral"
                      class="w-24"
                      @update:model-value="fetchYearlyUniverse"
                    />
                  </div>
                  <div class="flex items-center gap-2">
                    <span class="text-md font-semibold text-slate-500">{{ t('riskFactors.scoring.entityLabel') }}</span>
                    <USelectMenu
                      v-model="selectedEntityId"
                      :items="dropdownEntities"
                      label-key="label"
                      value-key="value"
                      :placeholder="t('riskFactors.scoring.selectEntityPlaceholder')"
                      class="w-56"
                      @update:model-value="selectEntityForScoringById"
                    >
                      <template #item="{ item }">
                        <span>{{ item.label }}</span>
                      </template>
                    </USelectMenu>
                  </div>
                </div>
              </div>
            </template>

            <!-- Scoring Area when activeYearlyEntity is selected -->
            <div v-if="activeYearlyEntity" class="space-y-6">
              <!-- Calculations overview: saved values come from the server; while editing, a labelled preview -->
              <div class="space-y-2">
                <div class="flex flex-wrap items-center gap-2">
                  <UBadge v-if="scoringSummary.isPreview" color="warning" variant="subtle">
                    {{ t('riskFactors.scoring.previewLabel') }}
                  </UBadge>
                  <UBadge v-else-if="!scoringSummary.scored" color="neutral" variant="subtle">
                    {{ t('riskFactors.scoring.notScored') }}
                  </UBadge>
                  <span class="text-xs text-slate-500">
                    {{ scoringSummary.isPreview ? t('riskFactors.scoring.previewHint') : (!scoringSummary.scored ? t('riskFactors.scoring.entityNotScored') : '') }}
                  </span>
                </div>
                <div class="grid grid-cols-1 sm:grid-cols-3 gap-4 bg-slate-50 dark:bg-slate-850/50 p-4 rounded-xl border border-slate-100 dark:border-slate-800">
                  <div class="text-center border-b sm:border-b-0 sm:border-r border-slate-200 dark:border-slate-800 pb-3 sm:pb-0">
                    <p class="text-md text-slate-500">{{ t('riskFactors.scoring.weightedScoreSum') }}</p>
                    <p class="text-lg font-black text-slate-800 dark:text-slate-100 mt-1">{{ scoringSummary.scored ? scoringSummary.weightedSum.toFixed(2) : '–' }}</p>
                  </div>
                  <div class="text-center border-b sm:border-b-0 sm:border-r border-slate-200 dark:border-slate-800 pb-3 sm:pb-0">
                    <p class="text-md text-slate-500">{{ t('riskFactors.scoring.riskIndex') }}</p>
                    <p class="text-lg font-black text-slate-800 dark:text-slate-100 mt-1">{{ scoringSummary.scored ? `${scoringSummary.riskIndex.toFixed(1)}%` : '–' }}</p>
                    <span
                      v-if="scoringSummary.scored && scoringSummary.riskLevel"
                      class="inline-flex items-center px-2 py-0.5 mt-1 rounded text-xs font-bold"
                      :class="getRiskLevelColorClass(scoringSummary.riskLevel)"
                    >
                      {{ formatRiskLevel(scoringSummary.riskLevel) }}
                    </span>
                  </div>
                  <div class="text-center">
                    <p class="text-md text-slate-500">{{ t('riskFactors.scoring.auditPriority') }}</p>
                    <UBadge v-if="!scoringSummary.scored" color="neutral" variant="outline" class="mt-1">
                      {{ t('riskFactors.scoring.notScored') }}
                    </UBadge>
                    <UBadge v-else :color="scoringSummary.auditPriority ? 'success' : 'neutral'" variant="subtle" class="mt-1">
                      {{ scoringSummary.auditPriority ? t('riskFactors.scoring.priorityYes') : t('riskFactors.scoring.priorityNo') }}
                    </UBadge>
                  </div>
                </div>
                <p v-if="unscoredFactorCount > 0" class="text-xs text-slate-500">
                  {{ t('riskFactors.scoring.unscoredFactorsCount', { count: unscoredFactorCount, total: scoringRows.length }) }}
                </p>
              </div>

              <!-- Scoring list -->
              <div class="mt-6 space-y-4 max-h-[380px] overflow-y-auto pr-2 divide-y divide-slate-100 dark:divide-slate-800">
                <div 
                  v-for="score in scoringRows" 
                  :key="score.corporate_risk_factor_id"
                  class="pt-3 flex flex-col md:flex-row md:items-center justify-between gap-4 p-2 rounded-lg hover:bg-slate-50/50"
                >
                  <div class="flex-1 cursor-pointer" @click="openGuidelines(score.rubric)">
                    <h3 class="text-md font-bold text-slate-800 dark:text-slate-200">
                      {{ score.factor_name }}
                    </h3>
                    <p class="text-[10px] text-slate-500 dark:text-slate-400 mt-0.5">
                      {{ t('riskFactors.scoring.weightInfo', { weight: weightFractionToPercent(score.weight), weighted: score.score === null ? '–' : (score.weight * score.score).toFixed(2) }) }}
                    </p>
                    <p v-if="score.score === null" class="text-[10px] text-slate-400 italic mt-0.5">
                      {{ t('riskFactors.scoring.notScoredHint') }}
                    </p>
                  </div>
                  <div class="flex items-center gap-3">
                    <USelect
                      :model-value="score.score ?? undefined"
                      :items="[1, 2, 3, 4, 5]"
                      placeholder="–"
                      size="sm"
                      color="neutral"
                      class="w-20"
                      @update:model-value="(val: number) => onScoreChange(score, val)"
                    />
                    <UTooltip :text="t('riskFactors.scoring.guidelinesTooltip')">
                      <UButton
                        icon="i-lucide-info"
                        color="neutral"
                        variant="ghost"
                        size="md"
                        @click="openGuidelines(score.rubric)"
                      />
                    </UTooltip>
                  </div>
                </div>
              </div>
            </div>

            <!-- Empty State when no entity is selected -->
            <div v-else class="text-center py-20 border border-dashed border-slate-200 dark:border-slate-800 rounded-xl bg-slate-50/20 dark:bg-slate-900/10">
              <UIcon name="i-lucide-clipboard" class="w-12 h-12 text-slate-300 mx-auto" />
              <h3 class="mt-4 text-sm font-semibold text-slate-700 dark:text-slate-300">{{ t('riskFactors.scoring.selectEntityTitle') }}</h3>
              <p class="mt-1 text-md text-slate-500 dark:text-slate-400">
                {{ t('riskFactors.scoring.selectEntityDesc') }}
              </p>
            </div>

            <template #footer v-if="activeYearlyEntity">
              <div v-if="canEditRiskFactors" class="flex justify-end gap-3">
                <UButton
                  icon="i-lucide-save"
                  color="primary"
                  :label="t('riskFactors.scoring.saveBtn')"
                  :loading="auditStore.loading"
                  @click="saveEntityScoring"
                />
              </div>
            </template>
          </UCard>
        </div>
      </template>
    </UTabs>

    <!-- Scoring Scale Guidelines Modal -->
    <UModal 
      v-model:open="guidelinesModalOpen"
      :ui="{ content: 'w-[calc(100vw-2rem)] sm:w-full sm:max-w-xl bg-[var(--bg-main)] border border-[var(--border-main)] rounded-2xl shadow-2xl overflow-hidden' }"
    >
      <template #content>
        <div class="relative flex flex-col max-h-[85vh] transition-colors duration-300">
          <div class="flex items-center justify-between px-4 sm:px-6 py-4 border-b border-[var(--border-main)] bg-[var(--bg-surface)]">
            <div class="flex items-center gap-3">
              <div class="p-2.5 rounded-xl bg-primary-500/10 text-primary-500 dark:bg-primary-500/20">
                <UIcon name="i-lucide-book-open" class="w-5 h-5" />
              </div>
              <div>
                <h3 class="font-bold text-base text-[var(--text-main)]">
                  {{ t('riskFactors.guidelines.modalTitle', { name: factorName(detailFactor) }) }}
                </h3>
                <p class="text-md text-[var(--text-muted)] mt-0.5">{{ t('riskFactors.weighting.guidelinesSection') }}</p>
              </div>
            </div>
            <UButton
              icon="i-lucide-x"
              color="neutral"
              variant="ghost"
              size="sm"
              class="rounded-lg text-[var(--text-muted)] hover:text-[var(--text-main)]"
              @click="() => { guidelinesModalOpen = false; }"
            />
          </div>
          
          <div v-if="detailFactor" class="p-6 overflow-y-auto space-y-4 flex-1">
            <div class="p-3.5 rounded-xl bg-slate-50 dark:bg-slate-900/50 border border-slate-200/60 dark:border-slate-800 text-md text-slate-600 dark:text-slate-300 leading-relaxed">
              <span class="font-semibold text-slate-800 dark:text-slate-200 block mb-0.5">{{ t('riskFactors.detailDescription') }}</span>
              {{ factorDescription(detailFactor) || '-' }}
            </div>
            <div class="space-y-2.5">
              <div 
                v-for="guide in parsedGuidelines" 
                :key="guide.score" 
                class="p-3 rounded-xl border border-slate-200/70 dark:border-slate-800 bg-white dark:bg-slate-900/40 flex items-start gap-3 shadow-md hover:border-slate-300 dark:hover:border-slate-700 transition-colors"
              >
                <div 
                  class="w-7 h-7 rounded-lg flex items-center justify-center text-md font-bold shrink-0 mt-0.5 shadow-md"
                  :class="getScoreColor(guide.score)"
                >
                  {{ guide.score }}
                </div>
                <div class="flex-1">
                  <p class="text-md font-bold text-slate-800 dark:text-slate-200">{{ getScoreLabel(guide.score) }}</p>
                  <p class="text-md text-slate-600 dark:text-slate-400 mt-0.5 leading-relaxed">{{ guidelineDesc(detailFactor, guide.score, guide.desc) }}</p>
                </div>
              </div>
            </div>
          </div>
        </div>
      </template>
    </UModal>

    <!-- Add / Edit Standard Risk Factor Modal -->
    <UModal 
      v-model:open="factorModalOpen"
      :ui="{ content: 'w-[calc(100vw-2rem)] sm:w-full sm:max-w-2xl md:max-w-3xl bg-[var(--bg-main)] border border-[var(--border-main)] rounded-2xl shadow-2xl overflow-hidden' }"
    >
      <template #content>
        <div class="relative flex flex-col max-h-[90vh] transition-colors duration-300">
          <div class="flex items-center justify-between px-4 sm:px-6 py-4 border-b border-[var(--border-main)] bg-[var(--bg-surface)]">
            <div class="flex items-center gap-3">
              <div 
                class="p-2.5 rounded-xl"
                :class="isEditingFactor ? 'bg-amber-500/10 text-amber-500 dark:bg-amber-500/20' : 'bg-primary-500/10 text-primary-500 dark:bg-primary-500/20'"
              >
                <UIcon :name="isEditingFactor ? 'i-lucide-edit-3' : 'i-lucide-plus-circle'" class="w-5 h-5" />
              </div>
              <div>
                <h3 class="font-bold text-base text-[var(--text-main)]">
                  {{ isEditingFactor ? t('riskFactors.weighting.editModalTitle') : t('riskFactors.weighting.addModalTitle') }}
                </h3>
                <p class="text-md text-[var(--text-muted)] mt-0.5">
                  {{ isEditingFactor ? t('riskFactors.weighting.editModalSubtitle') : t('riskFactors.weighting.addModalSubtitle') }}
                </p>
              </div>
            </div>
            <UButton
              icon="i-lucide-x"
              color="neutral"
              variant="ghost"
              size="sm"
              class="rounded-lg text-[var(--text-muted)] hover:text-[var(--text-main)]"
              @click="() => { factorModalOpen = false; }"
            />
          </div>

          <form @submit.prevent="saveFactorForm" class="px-4 sm:px-6 py-4 overflow-y-auto space-y-3.5 flex-1 max-h-[calc(90vh-130px)]">
            <!-- Factor Name -->
            <UFormField :label="t('riskFactors.weighting.factorName')" required>
              <UInput
                v-model="factorForm.name"
                :placeholder="t('riskFactors.weighting.factorNamePlaceholder')"
                class="w-full"
                maxlength="200"
                required
              />
            </UFormField>

            <!-- Factor Description -->
            <UFormField :label="t('riskFactors.weighting.factorDesc')">
              <UTextarea
                v-model="factorForm.description"
                :placeholder="t('riskFactors.weighting.factorDescPlaceholder')"
                class="w-full"
                :rows="2"
              />
            </UFormField>

            <!-- Score Guidelines Section -->
            <div class="space-y-2.5 pt-2.5 border-t border-[var(--border-main)]">
              <div class="flex items-center justify-between">
                <div>
                  <label class="text-md font-bold text-[var(--text-main)] uppercase tracking-wider block">
                    {{ t('riskFactors.weighting.guidelinesSection') }} <span class="text-error-500">*</span>
                  </label>
                  <p class="text-[11px] text-[var(--text-muted)] mt-0.5">
                    {{ t('riskFactors.weighting.guidelinesSubtitle') }}
                  </p>
                </div>
              </div>

              <div class="space-y-2">
                <div
                  v-for="scoreItem in factorForm.scores"
                  :key="scoreItem.score"
                  class="flex flex-col sm:flex-row sm:items-center gap-2.5 p-2 rounded-xl border border-slate-200/70 dark:border-slate-800 bg-slate-50/50 dark:bg-slate-900/30 hover:border-slate-300 dark:hover:border-slate-700 transition-colors"
                >
                  <div class="flex items-center gap-2 sm:w-44 shrink-0">
                    <div
                      class="w-6 h-6 rounded-md flex items-center justify-center text-md font-bold shrink-0 shadow-md"
                      :class="getScoreColor(scoreItem.score)"
                    >
                      {{ scoreItem.score }}
                    </div>
                    <span class="text-md font-semibold text-slate-700 dark:text-slate-200 truncate">
                      {{ getScoreLabel(scoreItem.score) }}
                    </span>
                  </div>
                  <div class="flex-1">
                    <UInput
                      v-model="scoreItem.desc"
                      size="sm"
                      :placeholder="getScorePlaceholder(scoreItem.score)"
                      :color="factorFormSubmitted && !scoreItem.desc.trim() ? 'error' : undefined"
                      :highlight="factorFormSubmitted && !scoreItem.desc.trim()"
                      required
                      class="w-full"
                    />
                    <p
                      v-if="factorFormSubmitted && !scoreItem.desc.trim()"
                      class="text-xs text-error-500 mt-1"
                    >
                      {{ t('riskFactors.messages.scoreGuidelineRequired', { score: scoreItem.score }) }}
                    </p>
                  </div>
                </div>
              </div>
            </div>
          </form>

          <div class="flex flex-col-reverse sm:flex-row items-center justify-end gap-2 sm:gap-2.5 px-4 sm:px-6 py-4 border-t border-[var(--border-main)] bg-[var(--bg-surface)]">
            <UButton
              color="neutral"
              variant="outline"
              size="md"
              class="w-full sm:w-auto rounded-xl font-medium"
              :label="t('riskFactors.weighting.cancel')"
              @click="() => { factorModalOpen = false; }"
            />
            <UButton
              color="primary"
              variant="solid"
              size="md"
              class="w-full sm:w-auto rounded-xl font-semibold shadow-sm"
              :loading="factorSubmitting"
              icon="i-lucide-save"
              :label="t('riskFactors.weighting.save')"
              @click="saveFactorForm"
            />
          </div>
        </div>
      </template>
    </UModal>

    <!-- Delete Confirmation Modal -->
    <UModal 
      v-model:open="deleteModalOpen"
      :ui="{ 
        content: 'w-[calc(100vw-2rem)] sm:w-full sm:max-w-md bg-[var(--bg-main)] border border-[var(--border-main)] rounded-2xl shadow-2xl overflow-hidden' 
      }"
    >
      <template #content>
        <div class="p-4 sm:p-6 space-y-4">
          <!-- Header with warning icon -->
          <div class="flex items-start gap-3.5">
            <div class="w-10 h-10 rounded-xl bg-error-50 dark:bg-error-950/50 text-error-600 dark:text-error-400 flex items-center justify-center shrink-0 ring-4 ring-error-500/10">
              <UIcon name="i-lucide-alert-triangle" class="w-5 h-5" />
            </div>
            <div class="flex-1 min-w-0 pt-0.5">
              <h3 class="text-base font-bold text-[var(--text-main)] leading-snug">
                {{ t('riskFactors.weighting.deleteModalTitle') }}
              </h3>
              <p class="text-md text-[var(--text-muted)] mt-1">
                {{ t('riskFactors.weighting.deleteConfirmDesc') }}
              </p>
            </div>
          </div>

          <!-- Highlight Factor Name pill -->
          <div v-if="factorToDelete" class="p-3 rounded-xl bg-error-50/50 dark:bg-error-950/30 border border-error-200 dark:border-error-800/60 flex items-center gap-2.5">
            <UIcon name="i-lucide-activity" class="w-4 h-4 text-error-600 dark:text-error-400 shrink-0" />
            <div class="min-w-0 flex-1">
              <p class="text-md font-semibold text-error-900 dark:text-error-200 truncate">
                {{ factorName(factorToDelete) }}
              </p>
              <p v-if="factorToDelete.description" class="text-[11px] text-error-700/80 dark:text-error-400/80 truncate mt-0.5">
                {{ factorDescription(factorToDelete) }}
              </p>
            </div>
          </div>

          <!-- Actions Footer -->
          <div class="flex flex-col-reverse sm:flex-row items-center justify-end gap-2 sm:gap-2.5 pt-2">
            <UButton
              color="neutral"
              variant="outline"
              size="md"
              class="w-full sm:w-auto rounded-xl font-medium"
              :label="t('riskFactors.weighting.cancel')"
              :disabled="deleteSubmitting"
              @click="() => { deleteModalOpen = false; }"
            />
            <UButton
              color="error"
              variant="solid"
              size="md"
              class="w-full sm:w-auto rounded-xl font-semibold shadow-sm"
              :loading="deleteSubmitting"
              icon="i-lucide-trash-2"
              :label="t('riskFactors.weighting.delete')"
              @click="confirmDeleteFactor"
            />
          </div>
        </div>
      </template>
    </UModal>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'
import ImportWizardModal from '~/components/import-center/ImportWizardModal.vue'
import { useRiskFactorsStore } from '~/stores/risk-factors'
import { useAuditUniverseStore } from '~/stores/audit-universe'
import { useI18n } from '~/composables/useI18n'
import { useRbac } from '~/composables/useRbac'
import { useToastNotification } from '~/components/shared/ToastNotification.vue'
import { useFiscalYear } from '~/composables/useFiscalYear'
import { getRiskLevelColorClass, isPriorityRiskLevel, RISK_LEVEL_LABEL_KEYS } from '~/utils/riskLevelBadge'
import {
  buildScoringRows,
  computeRiskIndexPreview,
  isUniverseYearScored,
  isWeightSumExactly100,
  normalizeWeightPercent,
  sumWeightPercents,
  weightFractionToPercent,
  type ScoringRow
} from '~/utils/riskScoring'

definePageMeta({
  middleware: 'auth'
})

const store = useRiskFactorsStore()
const auditStore = useAuditUniverseStore()
const { t } = useI18n()
const { factorName, factorDescription, guidelineDesc } = useRiskFactorText()
const { canEditRiskFactors, canWrite } = useRbac()
const toast = useToastNotification()

const tabItems = computed(() => [
  { slot: 'weighting', label: t('riskFactors.tabs.weight'), icon: 'i-lucide-activity' },
  { slot: 'scoring', label: t('riskFactors.tabs.score'), icon: 'i-lucide-award' }
])

// State
const searchQuery = ref('')
const selectedCorporateList = ref<any[]>([])
const detailFactor = ref<any>(null)
const guidelinesModalOpen = ref(false)
const alertMessage = ref('')
const alertType = ref('success')

// Modals for Standard Risk Factors CRUD
const factorModalOpen = ref(false)
const isEditingFactor = ref(false)
const editingFactorId = ref<string | null>(null)
const factorSubmitting = ref(false)
const factorFormSubmitted = ref(false)
const factorForm = ref({
  name: '',
  description: '',
  scores: [
    { score: 5, desc: '' },
    { score: 4, desc: '' },
    { score: 3, desc: '' },
    { score: 2, desc: '' },
    { score: 1, desc: '' }
  ]
})

const deleteModalOpen = ref(false)
const factorToDelete = ref<any>(null)
const deleteSubmitting = ref(false)

// For scoring workspace:
const { fiscalYears, selectedFiscalYear } = useFiscalYear()
const selectedYear = selectedFiscalYear
const selectedEntityId = ref<string | undefined>(undefined)
const activeYearlyEntity = ref<any>(null)
const scoringRows = ref<ScoringRow<any>[]>([])
// True once the user changes a score; the overview then shows a labelled preview instead of the saved values.
const scoresDirty = ref(false)

watch(selectedYear, async () => {
  await fetchYearlyUniverse()
})

// Lifecycle
onMounted(async () => {
  await store.fetchStandardFactors()
  await store.fetchCorporateFactors()
  await auditStore.fetchStandardUniverse()
  await auditStore.fetchCorporateUniverse()
  await fetchYearlyUniverse()
  
  // Set default details to Financial Materiality
  if (store.standardFactors.length > 0) {
    detailFactor.value = store.standardFactors[0]
  }

  // Populate local corporate selection from store
  selectedCorporateList.value = store.corporateFactors.map(cf => ({
    standard_risk_factor_id: cf.standard_risk_factor_id,
    weight: weightFractionToPercent(cf.weight), // convert 0.1525 to 15.25
    standard_risk_factor: cf.standard_risk_factor
  }))
})

const filteredStandardFactors = computed(() => {
  if (!searchQuery.value) return store.standardFactors
  const query = searchQuery.value.toLowerCase().trim()
  if (!query) return store.standardFactors

  const matched = store.standardFactors.filter(f => {
    const nameMatch = f.name?.toLowerCase().includes(query)
    const descMatch = f.description?.toLowerCase().includes(query)
    return nameMatch || descMatch
  })

  return matched.slice().sort((a, b) => {
    const nameA = (a.name || '').toLowerCase()
    const nameB = (b.name || '').toLowerCase()

    const getScore = (name: string, desc: string) => {
      if (name.startsWith(query)) return 1
      const words = name.split(/\s+/)
      if (words.some(w => w.startsWith(query))) return 2
      if (name.includes(query)) return 3
      if ((desc || '').toLowerCase().startsWith(query)) return 4
      return 5
    }

    const scoreA = getScore(nameA, a.description)
    const scoreB = getScore(nameB, b.description)

    if (scoreA !== scoreB) {
      return scoreA - scoreB
    }

    return nameA.localeCompare(nameB)
  })
})

const parsedGuidelines = computed(() => {
  if (!detailFactor.value?.score_guidelines) return []
  try {
    return JSON.parse(detailFactor.value.score_guidelines)
  } catch (e) {
    console.error('Failed to parse guidelines:', e)
    return []
  }
})

// Weights are percentages with up to 2 decimals; the total must be exactly 100 (compared in integer hundredths).
// The arrows step by 0.5 but typed values like 33.33 are kept — the input is not inside a <form>, so the
// native step constraint never blocks anything.
const totalWeight = computed(() => sumWeightPercents(selectedCorporateList.value.map(item => item.weight)))

const isValidWeightSum = computed(() => isWeightSumExactly100(selectedCorporateList.value.map(item => item.weight)))

const dropdownEntities = computed(() => {
  return auditStore.yearlyUniverse.map(item => ({
    label: item.corporate_audit_universe?.name || 'Unknown',
    value: item.id,
    original: item
  }))
})



const unscoredFactorCount = computed(() => scoringRows.value.filter(row => row.score === null).length)

// Saved data shows the server's risk_index / risk_level / audit_priority; edits show a preview using the backend formula.
const scoringSummary = computed(() => {
  const ent = activeYearlyEntity.value
  if (scoresDirty.value) {
    const preview = computeRiskIndexPreview(scoringRows.value)
    return {
      isPreview: true,
      scored: preview.scoredCount > 0,
      weightedSum: preview.weightedSum,
      riskIndex: preview.riskIndex,
      riskLevel: preview.riskLevel as string,
      auditPriority: preview.auditPriority
    }
  }
  const scored = isUniverseYearScored(ent)
  const riskIndex = Number(ent?.risk_index) || 0
  return {
    isPreview: false,
    scored,
    // Derived from the stored index so the two figures always agree.
    weightedSum: (riskIndex / 100) * 5,
    riskIndex,
    riskLevel: (ent?.risk_level || '') as string,
    auditPriority: scored && !!ent?.audit_priority
  }
})

const formatRiskLevel = (level?: string) => {
  if (!level) return ''
  return isPriorityRiskLevel(level) ? t(RISK_LEVEL_LABEL_KEYS[level]) : level
}

// Methods
const fetchYearlyUniverse = async () => {
  selectedEntityId.value = undefined
  activeYearlyEntity.value = null
  scoringRows.value = []
  scoresDirty.value = false
  await auditStore.fetchYearlyUniverse(selectedYear.value)
}

const handleRiskFactorsImported = async () => {
  await Promise.all([
    store.fetchStandardFactors(),
    store.fetchCorporateFactors(),
    fetchYearlyUniverse(),
  ])
  selectedCorporateList.value = store.corporateFactors.map(cf => ({
    standard_risk_factor_id: cf.standard_risk_factor_id,
    weight: weightFractionToPercent(cf.weight),
    standard_risk_factor: cf.standard_risk_factor,
  }))
}

const isFactorSelected = (id: string): boolean => {
  return selectedCorporateList.value.some(item => item.standard_risk_factor_id === id)
}

const toggleFactorSelection = (factor: any) => {
  const index = selectedCorporateList.value.findIndex(item => item.standard_risk_factor_id === factor.id)
  if (index >= 0) {
    selectedCorporateList.value.splice(index, 1)
  } else {
    const currentSum = sumWeightPercents(selectedCorporateList.value.map(i => i.weight))
    const remaining = normalizeWeightPercent(Math.max(0, 100 - currentSum))
    
    selectedCorporateList.value.push({
      standard_risk_factor_id: factor.id,
      weight: remaining,
      standard_risk_factor: factor
    })
  }
}

const removeFactorFromCorporate = (item: any) => {
  selectedCorporateList.value = selectedCorporateList.value.filter(
    i => i.standard_risk_factor_id !== item.standard_risk_factor_id
  )
  toast.showSuccess(t('riskFactors.messages.factorRemoved'))
}

const openGuidelines = (factor: any) => {
  if (factor) {
    detailFactor.value = factor
    guidelinesModalOpen.value = true
  }
}

const selectEntityForScoringById = (entityId?: string) => {
  if (!entityId) {
    selectEntityForScoring(null)
    return
  }

  const selected = dropdownEntities.value.find(
    item => item.value === entityId
  )

  selectEntityForScoring(selected?.original ?? null)
}

const selectEntityForScoring = (ent: any) => {
  scoresDirty.value = false
  if (!ent) {
    activeYearlyEntity.value = null
    scoringRows.value = []
    return
  }
  activeYearlyEntity.value = ent
  // A factor without a saved score row stays unscored (null); it is never defaulted.
  scoringRows.value = buildScoringRows(store.corporateFactors, ent.risk_scores)
}

// The store row is not touched; the overview switches to a preview of the edited scores.
const onScoreChange = (row: ScoringRow<any>, value: unknown) => {
  const score = Number(value)
  row.score = Number.isFinite(score) && score > 0 ? score : null
  scoresDirty.value = true
}

const saveEntityScoring = async () => {
  if (!activeYearlyEntity.value) return

  const scores = scoringRows.value
    .filter(row => row.score !== null)
    .map(row => ({
      corporate_risk_factor_id: row.corporate_risk_factor_id,
      score: row.score as number
    }))
  if (scores.length === 0) {
    toast.showError(t('riskFactors.scoring.noScoresToSave'))
    return
  }

  const payload = {
    audit_universe_year_id: activeYearlyEntity.value.id,
    scores
  }

  const year = selectedYear.value
  const entityId = activeYearlyEntity.value.id
  const res = await auditStore.scoreYearlyEntity(year, payload)
  if (res) {
    toast.showSuccess(t('riskFactors.messages.scoresSaved'))
    // The store already reloaded the year; show the server's recomputed values for the same entity.
    selectedEntityId.value = entityId
    selectEntityForScoring(auditStore.yearlyUniverse.find(item => item.id === entityId) ?? null)
  } else {
    toast.showError(auditStore.errorMsg || t('riskFactors.messages.scoresSaveFailed'))
  }
}

const saveChanges = async () => {
  if (!isValidWeightSum.value) {
    toast.showError(t('riskFactors.messages.weightSumMustBe100', { total: totalWeight.value }))
    return
  }

  // A 0% factor contributes nothing to the score, so drop it instead of blocking the save.
  const zeroWeight = selectedCorporateList.value.filter(item => normalizeWeightPercent(item.weight) <= 0)
  if (zeroWeight.length > 0) {
    selectedCorporateList.value = selectedCorporateList.value.filter(item => normalizeWeightPercent(item.weight) > 0)
  }

  const payload = selectedCorporateList.value.map(item => ({
    standard_risk_factor_id: item.standard_risk_factor_id,
    weight: normalizeWeightPercent(item.weight)
  }))

  const success = await store.saveCorporateFactors(payload)
  if (success) {
    toast.showSuccess(t('riskFactors.messages.weightsUpdated'))
    if (zeroWeight.length > 0) {
      const names = zeroWeight.map(item => item.standard_risk_factor?.name || item.standard_risk_factor_id).join(', ')
      toast.showInfo(t('riskFactors.messages.zeroWeightFactorsRemoved', { names }))
    }
    // The backend recomputes every entity's risk index after a weight change.
    await fetchYearlyUniverse()
  } else {
    toast.showError(store.errorMsg || t('riskFactors.messages.weightsUpdateFailed'))
  }
}

const getDefaultScores = () => [
  { score: 5, desc: '' },
  { score: 4, desc: '' },
  { score: 3, desc: '' },
  { score: 2, desc: '' },
  { score: 1, desc: '' }
]

const openAddFactorModal = () => {
  isEditingFactor.value = false
  editingFactorId.value = null
  factorFormSubmitted.value = false
  factorForm.value = {
    name: '',
    description: '',
    scores: getDefaultScores()
  }
  factorModalOpen.value = true
}

const openEditFactorModal = (factor: any) => {
  isEditingFactor.value = true
  editingFactorId.value = factor.id
  factorFormSubmitted.value = false
  let parsedScores = getDefaultScores()
  if (factor.score_guidelines) {
    try {
      const parsed = JSON.parse(factor.score_guidelines)
      if (Array.isArray(parsed)) {
        parsedScores = [5, 4, 3, 2, 1].map(scoreNum => {
          const found = parsed.find((item: any) => item.score === scoreNum)
          return {
            score: scoreNum,
            desc: found?.desc || ''
          }
        })
      }
    } catch (e) {
      console.error('Failed to parse guidelines for editing:', e)
    }
  }

  factorForm.value = {
    name: factor.name || '',
    description: factor.description || '',
    scores: parsedScores
  }
  factorModalOpen.value = true
}

const saveFactorForm = async () => {
  factorFormSubmitted.value = true
  if (!factorForm.value.name.trim()) {
    toast.showError(t('riskFactors.messages.nameRequired'))
    return
  }

  if (factorForm.value.scores.some(s => !s.desc.trim())) {
    toast.showError(t('riskFactors.messages.guidelinesRequired'))
    return
  }

  factorSubmitting.value = true
  try {
    const guidelinesJson = JSON.stringify(factorForm.value.scores.map(s => ({
      score: s.score,
      desc: s.desc.trim()
    })))

    const payload = {
      name: factorForm.value.name.trim(),
      description: factorForm.value.description.trim(),
      score_guidelines: guidelinesJson
    }

    if (isEditingFactor.value && editingFactorId.value) {
      const result = await store.updateStandardFactor(editingFactorId.value, payload)
      if (result) {
        toast.showSuccess(t('riskFactors.messages.factorUpdated'))
        factorModalOpen.value = false
        if (detailFactor.value?.id === editingFactorId.value) {
          detailFactor.value = result
        }
      } else {
        toast.showError(store.errorMsg || t('riskFactors.messages.factorUpdateFailed'))
      }
    } else {
      const result = await store.createStandardFactor(payload)
      if (result) {
        toast.showSuccess(t('riskFactors.messages.factorCreated'))
        factorModalOpen.value = false
      } else {
        toast.showError(store.errorMsg || t('riskFactors.messages.factorCreateFailed'))
      }
    }
  } catch (err: any) {
    toast.showError(err.message || t('riskFactors.messages.operationFailed'))
  } finally {
    factorSubmitting.value = false
  }
}

const openDeleteFactorModal = (factor: any) => {
  factorToDelete.value = factor
  deleteModalOpen.value = true
}

const confirmDeleteFactor = async () => {
  if (!factorToDelete.value) return
  deleteSubmitting.value = true
  try {
    const id = factorToDelete.value.id
    const success = await store.deleteStandardFactor(id)
    if (success) {
      toast.showSuccess(t('riskFactors.messages.factorDeleted'))
      const idx = selectedCorporateList.value.findIndex(item => item.standard_risk_factor_id === id)
      if (idx >= 0) {
        selectedCorporateList.value.splice(idx, 1)
      }
      if (detailFactor.value?.id === id) {
        detailFactor.value = store.standardFactors.length > 0 ? store.standardFactors[0] : null
      }
      deleteModalOpen.value = false
      factorToDelete.value = null
    } else {
      toast.showError(store.errorMsg || t('riskFactors.messages.factorDeleteFailed'))
    }
  } catch (err: any) {
    toast.showError(err.message || t('riskFactors.messages.deleteFailed'))
  } finally {
    deleteSubmitting.value = false
  }
}

const getScoreColor = (score: number) => {
  switch (score) {
    case 5: return 'bg-rose-100 text-rose-700 dark:bg-rose-900/40 dark:text-rose-300'
    case 4: return 'bg-orange-100 text-orange-700 dark:bg-orange-900/40 dark:text-orange-300'
    case 3: return 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300'
    case 2: return 'bg-lime-100 text-lime-700 dark:bg-lime-900/40 dark:text-lime-300'
    case 1: return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300'
    default: return 'bg-slate-100 text-slate-700'
  }
}

const getScoreLabel = (score: number) => {
  const labelKey = `riskFactors.scoreLabels.${score}`
  const label = t(labelKey)
  return label !== labelKey ? label : ''
}

const getScorePlaceholder = (score: number) => {
  const defaultKey = `riskFactors.defaultScores.${score}`
  const defaultText = t(defaultKey)
  return defaultText !== defaultKey
    ? defaultText
    : t('riskFactors.weighting.scoreDescPlaceholder', { score })
}



const showAlert = (msg: string, type: string) => {
  alertMessage.value = msg
  alertType.value = type
  setTimeout(() => {
    alertMessage.value = ''
  }, 4000)
}
</script>

<style scoped>
.fade-enter-active,
.fade-leave-active {
  transition: opacity 0.3s ease;
}
.fade-enter-from,
.fade-leave-to {
  opacity: 0;
}
</style>
