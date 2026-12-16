<template>
  <div class="space-y-5">
    <!-- Stepper -->
    <div class="grid grid-cols-2 sm:grid-cols-4 gap-2">
      <div
        v-for="(item, idx) in wizardSteps"
        :key="item.key"
        class="flex items-center gap-2 rounded-lg border px-3 py-2 text-xs font-medium transition-colors"
        :class="
          step === item.key
            ? 'border-primary-500 bg-primary-50 text-primary-700 dark:bg-primary-950/40 dark:text-primary-300'
            : idx < currentStepIndex
              ? 'border-emerald-200 bg-emerald-50/70 text-emerald-700 dark:border-emerald-900 dark:bg-emerald-950/30 dark:text-emerald-300'
              : 'border-gray-200 dark:border-gray-800 text-gray-500 dark:text-gray-400'
        "
      >
        <UIcon
          :name="idx < currentStepIndex ? 'i-lucide-check-circle-2' : item.icon"
          class="w-4 h-4 shrink-0"
        />
        <span class="truncate">{{ item.label }}</span>
      </div>
    </div>

    <!-- Error Banner -->
    <UAlert
      v-if="errorMessage"
      color="error"
      variant="soft"
      icon="i-lucide-alert-circle"
      :title="errorMessage"
    >
      <template v-if="errorDetails.length > 0" #description>
        <ul class="list-disc pl-4 mt-1 text-xs space-y-0.5">
          <li v-for="d in errorDetails" :key="d">
            {{ d }}
          </li>
        </ul>
      </template>
    </UAlert>

    <!-- STEP 1: UPLOAD -->
    <div v-if="step === 'upload'" class="space-y-5">
      <!-- Mode Selector -->
      <div class="grid grid-cols-1 md:grid-cols-2 gap-3">
        <button
          type="button"
          class="text-left rounded-xl border p-4 transition-all cursor-pointer"
          :class="
            mode === 'template'
              ? 'border-primary-500 bg-primary-50/60 dark:bg-primary-950/30 ring-1 ring-primary-500'
              : 'border-gray-200 dark:border-gray-800 hover:border-gray-300 dark:hover:border-gray-700'
          "
          @click="mode = 'template'"
        >
          <div class="flex items-start gap-3">
            <UIcon name="i-lucide-file-check-2" class="w-5 h-5 text-primary-500 mt-0.5 shrink-0" />
            <div>
              <p class="font-semibold text-sm text-gray-900 dark:text-white">
                {{ t('importCenter.wizard.modeTemplate') }}
              </p>
              <p class="text-xs text-gray-500 dark:text-gray-400 mt-1">
                {{ t('importCenter.wizard.modeTemplateDesc') }}
              </p>
            </div>
          </div>
        </button>

        <button
          type="button"
          class="text-left rounded-xl border p-4 transition-all cursor-pointer"
          :class="
            mode === 'custom'
              ? 'border-primary-500 bg-primary-50/60 dark:bg-primary-950/30 ring-1 ring-primary-500'
              : 'border-gray-200 dark:border-gray-800 hover:border-gray-300 dark:hover:border-gray-700'
          "
          @click="mode = 'custom'"
        >
          <div class="flex items-start gap-3">
            <UIcon name="i-lucide-wand-sparkles" class="w-5 h-5 text-primary-500 mt-0.5 shrink-0" />
            <div>
              <p class="font-semibold text-sm text-gray-900 dark:text-white">
                {{ t('importCenter.wizard.modeCustom') }}
              </p>
              <p class="text-xs text-gray-500 dark:text-gray-400 mt-1">
                {{ t('importCenter.wizard.modeCustomDesc') }}
              </p>
            </div>
          </div>
        </button>
      </div>

      <!-- Download Template Bar + Optional Saved Profile -->
      <div class="flex flex-col sm:flex-row sm:items-end justify-between gap-3 rounded-lg bg-gray-50 dark:bg-gray-900/60 border border-gray-200 dark:border-gray-800 p-3.5">
        <div class="flex flex-wrap items-center gap-2">
          <UButton
            icon="i-lucide-download"
            color="neutral"
            variant="outline"
            size="sm"
            :loading="downloadingTemplate"
            :label="t('importCenter.wizard.downloadTemplate')"
            @click="handleDownloadTemplate"
          />
          <span class="text-xs text-gray-500 dark:text-gray-400">
            {{ t('importCenter.catalog.columnsCount', { count: moduleInfo.columns.length }) }}
            &middot;
            {{ t('importCenter.catalog.requiredCount', { count: requiredCount }) }}
          </span>
        </div>

        <div v-if="mode === 'custom' && profiles.length > 0" class="w-full sm:w-72">
          <label class="block text-xs font-medium text-gray-600 dark:text-gray-300 mb-1">
            {{ t('importCenter.wizard.savedProfileOptional') }}
          </label>
          <select
            v-model="selectedProfileId"
            class="w-full rounded-lg border border-gray-300 dark:border-gray-700 bg-white dark:bg-gray-900 px-3 py-1.5 text-sm text-gray-900 dark:text-white"
          >
            <option value="">
              {{ t('importCenter.wizard.autoDetectProfile') }}
            </option>
            <option v-for="p in profiles" :key="p.id" :value="p.id">
              {{ p.name }}
            </option>
          </select>
        </div>
      </div>

      <!-- File Dropzone -->
      <div
        class="rounded-xl border-2 border-dashed p-6 text-center transition-colors cursor-pointer"
        :class="
          isDragging
            ? 'border-primary-500 bg-primary-50/50 dark:bg-primary-950/20'
            : 'border-gray-300 dark:border-gray-700 hover:border-primary-400'
        "
        @dragover.prevent="isDragging = true"
        @dragleave.prevent="isDragging = false"
        @drop.prevent="handleDrop"
        @click="fileInputRef?.click()"
      >
        <input
          ref="fileInputRef"
          type="file"
          accept=".xlsx"
          class="hidden"
          @change="handleFileInput"
        >
        <UIcon name="i-lucide-file-spreadsheet" class="w-10 h-10 text-primary-500 mx-auto mb-2" />
        <template v-if="!selectedFile">
          <p class="text-sm font-medium text-gray-800 dark:text-gray-200">
            {{ t('importCenter.wizard.dropzonePrompt') }}
          </p>
          <p class="text-xs text-gray-500 dark:text-gray-400 mt-1">
            {{
              t('importCenter.wizard.dropzoneHint', {
                maxSize: formatFileSize(moduleInfo.limits.max_file_bytes || DEFAULT_MAX_IMPORT_BYTES),
                maxRows: moduleInfo.limits.max_rows || 5000,
              })
            }}
          </p>
        </template>
        <template v-else>
          <p class="text-xs uppercase tracking-wider text-gray-500 dark:text-gray-400">
            {{ t('importCenter.wizard.selectedFile') }}
          </p>
          <p class="text-sm font-semibold text-gray-900 dark:text-white mt-0.5">
            {{ selectedFile.name }} ({{ formatFileSize(selectedFile.size) }})
          </p>
          <UButton
            size="xs"
            color="neutral"
            variant="ghost"
            :label="t('importCenter.wizard.clearFile')"
            class="mt-2"
            @click.stop="clearSelectedFile"
          />
        </template>
      </div>

      <!-- Step 1 Actions -->
      <div class="flex flex-wrap items-center justify-between gap-3">
        <UButton
          v-if="mode === 'template' && selectedFile"
          variant="link"
          color="neutral"
          size="xs"
          :disabled="busy"
          :label="t('importCenter.wizard.manualMapLink')"
          @click="handleInspect"
        />
        <span v-else />

        <div class="flex items-center gap-2">
          <UButton
            v-if="compact"
            color="neutral"
            variant="ghost"
            :label="t('importCenter.result.close')"
            @click="emit('close')"
          />
          <UButton
            v-if="mode === 'template'"
            icon="i-lucide-arrow-right"
            color="primary"
            :disabled="!selectedFile || busy"
            :loading="busy"
            :label="t('importCenter.wizard.previewDirectly')"
            @click="handleDirectPreview"
          />
          <UButton
            v-else
            icon="i-lucide-wand-sparkles"
            color="primary"
            :disabled="!selectedFile || busy"
            :loading="busy"
            :label="t('importCenter.wizard.inspectAndMap')"
            @click="handleInspect"
          />
        </div>
      </div>
    </div>

    <!-- STEP 2: MAPPING -->
    <div v-else-if="step === 'mapping' && inspectResult" class="space-y-4">
      <UAlert
        v-if="inspectResult.matched_profile"
        color="success"
        variant="soft"
        icon="i-lucide-sparkles"
        :title="
          t('importCenter.mapping.matchedProfileBanner', {
            name: inspectResult.matched_profile.name,
            ratio: Math.round(inspectResult.matched_profile.match_ratio * 100),
          })
        "
      />

      <!-- Sheet & Header Row selector -->
      <div class="flex flex-wrap items-end gap-3 rounded-lg border border-gray-200 dark:border-gray-800 bg-gray-50 dark:bg-gray-900/50 p-3">
        <div class="min-w-[180px] flex-1">
          <label class="block text-xs font-medium text-gray-600 dark:text-gray-300 mb-1">
            {{ t('importCenter.mapping.sheetLabel') }}
          </label>
          <select
            v-model="mappingSheet"
            class="w-full rounded-lg border border-gray-300 dark:border-gray-700 bg-white dark:bg-gray-900 px-2.5 py-1.5 text-sm text-gray-900 dark:text-white"
          >
            <option v-for="sh in inspectResult.sheets" :key="sh" :value="sh">
              {{ sh }}
            </option>
          </select>
        </div>

        <div class="w-32">
          <label class="block text-xs font-medium text-gray-600 dark:text-gray-300 mb-1">
            {{ t('importCenter.mapping.headerRowLabel') }}
          </label>
          <input
            v-model.number="mappingHeaderRow"
            type="number"
            min="1"
            max="50"
            class="w-full rounded-lg border border-gray-300 dark:border-gray-700 bg-white dark:bg-gray-900 px-2.5 py-1.5 text-sm text-gray-900 dark:text-white"
          >
        </div>

        <UButton
          icon="i-lucide-refresh-cw"
          color="neutral"
          variant="outline"
          size="sm"
          :loading="busy"
          :label="t('importCenter.mapping.redetect')"
          @click="handleReinspect"
        />
      </div>

      <!-- Missing required fields alert -->
      <UAlert
        v-if="missingRequiredCols.length > 0"
        color="warning"
        variant="soft"
        icon="i-lucide-alert-triangle"
        :title="
          t('importCenter.mapping.missingRequiredWarning', {
            fields: missingRequiredCols.map(c => c.header).join(', '),
          })
        "
      />

      <!-- Column Mapping Table -->
      <div class="overflow-x-auto rounded-xl border border-gray-200 dark:border-gray-800">
        <table class="min-w-full text-sm">
          <thead class="bg-gray-50 dark:bg-gray-900 text-xs uppercase text-gray-500 dark:text-gray-400">
            <tr>
              <th class="px-3 py-2.5 text-left font-semibold">
                {{ t('importCenter.mapping.schemaField') }}
              </th>
              <th class="px-3 py-2.5 text-left font-semibold">
                {{ t('importCenter.mapping.excelColumn') }}
              </th>
              <th class="px-3 py-2.5 text-left font-semibold">
                {{ t('importCenter.mapping.confidence') }}
              </th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-200 dark:divide-gray-800">
            <tr
              v-for="col in moduleInfo.columns"
              :key="col.key"
              class="bg-white dark:bg-gray-950/40"
            >
              <td class="px-3 py-2.5 align-top">
                <div class="flex items-center gap-1.5 font-medium text-gray-900 dark:text-white">
                  <span>{{ col.header }}</span>
                  <span v-if="col.required" class="text-red-500">*</span>
                  <UBadge color="neutral" variant="subtle" size="xs">
                    {{ col.type }}
                  </UBadge>
                </div>
                <p v-if="col.help" class="text-xs text-gray-500 dark:text-gray-400 mt-0.5">
                  {{ col.help }}
                </p>
              </td>
              <td class="px-3 py-2.5 align-top min-w-[230px]">
                <select
                  :value="columnMap[col.key] ?? ''"
                  class="w-full rounded-lg border border-gray-300 dark:border-gray-700 bg-white dark:bg-gray-900 px-2.5 py-1.5 text-sm text-gray-900 dark:text-white"
                  @change="onSelectSourceColumn(col.key, ($event.target as HTMLSelectElement).value)"
                >
                  <option value="">
                    {{ t('importCenter.mapping.unmappedOption') }}
                  </option>
                  <option
                    v-for="h in inspectResult.headers"
                    :key="h.index"
                    :value="h.index"
                  >
                    {{ h.letter }} &mdash; {{ h.name }} ({{ h.inferred_type }})
                  </option>
                </select>
                <p
                  v-if="sourceColumnFor(columnMap[col.key])?.sample_values?.length"
                  class="text-xs text-gray-500 dark:text-gray-400 mt-1 truncate max-w-xs"
                >
                  {{ sourceColumnFor(columnMap[col.key])?.sample_values?.slice(0, 3).join(' · ') }}
                </p>
              </td>
              <td class="px-3 py-2.5 align-top">
                <template v-if="suggestionByKey[col.key] && columnMap[col.key] === suggestionByKey[col.key]?.source_index">
                  <div class="flex flex-col items-start gap-1">
                    <UBadge
                      :color="confidenceBadgeMeta(suggestionByKey[col.key]!.tier, suggestionByKey[col.key]!.reason).color"
                      variant="subtle"
                      size="xs"
                    >
                      {{
                        t(confidenceBadgeMeta(suggestionByKey[col.key]!.tier, suggestionByKey[col.key]!.reason).labelKey, {
                          pct: Math.round(suggestionByKey[col.key]!.confidence * 100),
                        })
                      }}
                    </UBadge>
                    <span
                      v-if="mappingReasonKey(suggestionByKey[col.key]!.reason)"
                      class="text-xs text-gray-500 dark:text-gray-400"
                    >
                      {{ t(mappingReasonKey(suggestionByKey[col.key]!.reason)) }}
                    </span>
                  </div>
                </template>
                <span v-else-if="columnMap[col.key] !== null && columnMap[col.key] !== undefined" class="text-xs text-gray-500">
                  Manual
                </span>
                <span v-else class="text-xs text-gray-400">—</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- Enum Value Conversion Rules -->
      <div
        v-if="activeValueSuggestions.length > 0"
        class="rounded-xl border border-amber-200 dark:border-amber-900/60 bg-amber-50/40 dark:bg-amber-950/20 p-4 space-y-3"
      >
        <div>
          <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('importCenter.mapping.valueMappingTitle') }}
          </h4>
          <p class="text-xs text-gray-600 dark:text-gray-300 mt-0.5">
            {{ t('importCenter.mapping.valueMappingDesc') }}
          </p>
        </div>

        <div class="overflow-x-auto">
          <table class="min-w-full text-xs">
            <thead class="text-gray-500 dark:text-gray-400 border-b border-amber-200/70 dark:border-amber-900/50">
              <tr>
                <th class="py-1.5 pr-3 text-left">{{ t('importCenter.mapping.schemaField') }}</th>
                <th class="py-1.5 pr-3 text-left">{{ t('importCenter.mapping.rawValue') }}</th>
                <th class="py-1.5 pr-3 text-left">{{ t('importCenter.mapping.occurrences') }}</th>
                <th class="py-1.5 text-left">{{ t('importCenter.mapping.targetValue') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-amber-200/50 dark:divide-amber-900/40">
              <tr v-for="vs in activeValueSuggestions" :key="`${vs.column_key}:${vs.raw_value}`">
                <td class="py-2 pr-3 font-medium text-gray-800 dark:text-gray-200">
                  {{ columnHeaderByKey(vs.column_key) }}
                </td>
                <td class="py-2 pr-3 font-mono text-gray-700 dark:text-gray-300">
                  {{ vs.raw_value }}
                </td>
                <td class="py-2 pr-3 text-gray-500">
                  {{ vs.count }}
                </td>
                <td class="py-2">
                  <select
                    :value="valueMaps[vs.column_key]?.[vs.raw_value] || ''"
                    class="rounded-md border border-gray-300 dark:border-gray-700 bg-white dark:bg-gray-900 px-2 py-1 text-xs text-gray-900 dark:text-white"
                    @change="onSelectValueMap(vs.column_key, vs.raw_value, ($event.target as HTMLSelectElement).value)"
                  >
                    <option value="">
                      {{ t('importCenter.mapping.selectTargetValue') }}
                    </option>
                    <option
                      v-for="opt in enumOptionsByKey(vs.column_key)"
                      :key="opt"
                      :value="opt"
                    >
                      {{ opt }}
                    </option>
                  </select>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- Save Mapping Profile -->
      <div class="rounded-lg border border-gray-200 dark:border-gray-800 p-3.5 space-y-2.5">
        <UCheckbox
          v-model="saveProfile"
          :label="t('importCenter.mapping.saveProfileCheckbox')"
        />
        <div v-if="saveProfile" class="grid grid-cols-1 sm:grid-cols-2 gap-2.5 pt-1">
          <UInput
            v-model="newProfileName"
            :placeholder="t('importCenter.mapping.profileNamePlaceholder')"
            size="sm"
          />
          <UInput
            v-model="newProfileDesc"
            :placeholder="t('importCenter.mapping.profileDescPlaceholder')"
            size="sm"
          />
        </div>
      </div>

      <!-- Sample Rows Preview -->
      <div v-if="inspectResult.sample_rows?.length" class="space-y-1.5">
        <p class="text-xs font-semibold text-gray-600 dark:text-gray-300">
          {{ t('importCenter.mapping.sampleRowsTitle') }}
        </p>
        <div class="overflow-x-auto rounded-lg border border-gray-200 dark:border-gray-800">
          <table class="min-w-full text-xs">
            <thead class="bg-gray-50 dark:bg-gray-900 text-gray-500">
              <tr>
                <th v-for="h in inspectResult.headers" :key="h.index" class="px-2.5 py-1.5 text-left font-medium">
                  {{ h.name }}
                </th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-200 dark:divide-gray-800">
              <tr v-for="(r, rIdx) in inspectResult.sample_rows" :key="rIdx">
                <td v-for="(_, cIdx) in inspectResult.headers" :key="cIdx" class="px-2.5 py-1.5 text-gray-700 dark:text-gray-300 whitespace-nowrap">
                  {{ r[cIdx] || '—' }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- Step 2 Actions -->
      <div class="flex items-center justify-between gap-3 pt-1">
        <UButton
          color="neutral"
          variant="outline"
          icon="i-lucide-arrow-left"
          :disabled="busy"
          :label="t('importCenter.preview.back')"
          @click="step = 'upload'"
        />
        <UButton
          color="primary"
          icon="i-lucide-arrow-right"
          :disabled="busy || missingRequiredCols.length > 0 || (saveProfile && !newProfileName.trim())"
          :loading="busy"
          :label="t('importCenter.mapping.continueToPreview')"
          @click="handleContinueFromMapping"
        />
      </div>
    </div>

    <!-- STEP 3: PREVIEW -->
    <div v-else-if="step === 'preview' && previewResult" class="space-y-4">
      <UAlert
        color="info"
        variant="soft"
        icon="i-lucide-shield-check"
        :title="t('importCenter.preview.dryRunNotice')"
      />

      <!-- Stat Cards -->
      <div class="grid grid-cols-2 sm:grid-cols-4 gap-3">
        <div class="rounded-xl border border-gray-200 dark:border-gray-800 p-3 bg-white dark:bg-gray-950/40">
          <p class="text-xs text-gray-500">{{ t('importCenter.preview.totalRows') }}</p>
          <p class="text-xl font-bold text-gray-900 dark:text-white mt-0.5">{{ previewResult.report.total }}</p>
        </div>
        <div class="rounded-xl border border-emerald-200 dark:border-emerald-900/60 p-3 bg-emerald-50/40 dark:bg-emerald-950/20">
          <p class="text-xs text-emerald-700 dark:text-emerald-300">{{ t('importCenter.preview.toCreate') }}</p>
          <p class="text-xl font-bold text-emerald-700 dark:text-emerald-300 mt-0.5">{{ previewResult.report.create }}</p>
        </div>
        <div class="rounded-xl border border-blue-200 dark:border-blue-900/60 p-3 bg-blue-50/40 dark:bg-blue-950/20">
          <p class="text-xs text-blue-700 dark:text-blue-300">{{ t('importCenter.preview.toUpdate') }}</p>
          <p class="text-xl font-bold text-blue-700 dark:text-blue-300 mt-0.5">{{ previewResult.report.update }}</p>
        </div>
        <div class="rounded-xl border border-red-200 dark:border-red-900/60 p-3 bg-red-50/40 dark:bg-red-950/20">
          <p class="text-xs text-red-700 dark:text-red-300">{{ t('importCenter.preview.invalidRows') }}</p>
          <p class="text-xl font-bold text-red-700 dark:text-red-300 mt-0.5">{{ previewResult.report.invalid }}</p>
        </div>
      </div>

      <UAlert
        v-if="previewResult.report.ignored_columns?.length"
        color="neutral"
        variant="soft"
        icon="i-lucide-info"
        :title="t('importCenter.preview.ignoredColumnsNotice', { columns: previewResult.report.ignored_columns.join(', ') })"
      />

      <!-- Preview Tabs -->
      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-200 dark:border-gray-800 pb-2">
        <div class="flex items-center gap-2">
          <UButton
            size="xs"
            :color="previewTab === 'rows' ? 'primary' : 'neutral'"
            :variant="previewTab === 'rows' ? 'solid' : 'ghost'"
            :label="t('importCenter.preview.tabRows', { count: previewRows.length })"
            @click="previewTab = 'rows'"
          />
          <UButton
            size="xs"
            :color="previewTab === 'errors' ? 'error' : 'neutral'"
            :variant="previewTab === 'errors' ? 'solid' : 'ghost'"
            :label="t('importCenter.preview.tabErrors', { count: previewErrors.length })"
            @click="previewTab = 'errors'"
          />
        </div>

        <UButton
          v-if="previewErrors.length > 0"
          size="xs"
          color="neutral"
          variant="outline"
          icon="i-lucide-download"
          :label="t('importCenter.preview.downloadErrors')"
          @click="handleDownloadErrors(previewResult.job_id)"
        />
      </div>

      <!-- Rows Table -->
      <div v-if="previewTab === 'rows'" class="max-h-72 overflow-auto rounded-lg border border-gray-200 dark:border-gray-800">
        <table class="min-w-full text-xs">
          <thead class="bg-gray-50 dark:bg-gray-900 sticky top-0 text-gray-500">
            <tr>
              <th class="px-3 py-2 text-left">{{ t('importCenter.preview.colRow') }}</th>
              <th class="px-3 py-2 text-left">{{ t('importCenter.preview.colKey') }}</th>
              <th class="px-3 py-2 text-left">{{ t('importCenter.preview.colAction') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-gray-200 dark:divide-gray-800">
            <tr v-for="r in previewRows" :key="r.row">
              <td class="px-3 py-2 text-gray-500">{{ r.row }}</td>
              <td class="px-3 py-2 font-medium text-gray-900 dark:text-white">{{ r.key || '—' }}</td>
              <td class="px-3 py-2">
                <UBadge :color="rowActionBadgeColor(r.action)" variant="subtle" size="xs">
                  {{ t(`importCenter.preview.actions.${r.action}`) }}
                </UBadge>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- Errors Table -->
      <div v-else class="space-y-2">
        <UAlert
          v-if="previewResult.report.errors_truncated"
          color="warning"
          variant="soft"
          :title="t('importCenter.preview.errorsTruncatedNotice', { count: previewErrors.length })"
        />
        <div class="max-h-72 overflow-auto rounded-lg border border-gray-200 dark:border-gray-800">
          <table class="min-w-full text-xs">
            <thead class="bg-gray-50 dark:bg-gray-900 sticky top-0 text-gray-500">
              <tr>
                <th class="px-3 py-2 text-left">{{ t('importCenter.preview.colRow') }}</th>
                <th class="px-3 py-2 text-left">{{ t('importCenter.preview.colColumn') }}</th>
                <th class="px-3 py-2 text-left">{{ t('importCenter.preview.colCode') }}</th>
                <th class="px-3 py-2 text-left">{{ t('importCenter.preview.colMessage') }}</th>
                <th class="px-3 py-2 text-left">{{ t('importCenter.preview.colValue') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-200 dark:divide-gray-800">
              <tr v-for="(err, idx) in previewErrors" :key="idx">
                <td class="px-3 py-2 text-gray-500">{{ err.row }}</td>
                <td class="px-3 py-2 font-medium text-gray-900 dark:text-white">{{ err.header || err.column || '—' }}</td>
                <td class="px-3 py-2 font-mono text-red-600 dark:text-red-400">{{ err.code }}</td>
                <td class="px-3 py-2 text-gray-700 dark:text-gray-300">{{ formatCellErrorMessage(err) }}</td>
                <td class="px-3 py-2 font-mono text-gray-500">{{ err.value || '—' }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <div v-if="previewResult.report.invalid > 0" class="rounded-lg border border-amber-200 dark:border-amber-900/60 bg-amber-50/40 dark:bg-amber-950/20 p-3">
        <UCheckbox
          v-model="skipInvalid"
          :label="t('importCenter.preview.skipInvalidLabel', { count: previewResult.report.invalid })"
        />
      </div>

      <!-- Step 3 Actions -->
      <div class="flex items-center justify-between gap-3 pt-1">
        <UButton
          color="neutral"
          variant="outline"
          icon="i-lucide-arrow-left"
          :disabled="busy"
          :label="t('importCenter.preview.back')"
          @click="step = inspectResult ? 'mapping' : 'upload'"
        />
        <UButton
          color="primary"
          icon="i-lucide-check"
          :disabled="busy || (previewResult.report.invalid > 0 && !skipInvalid)"
          :loading="busy"
          :label="t('importCenter.preview.confirmCommit')"
          @click="handleCommit"
        />
      </div>
    </div>

    <!-- STEP 4: RESULT -->
    <div v-else-if="step === 'result' && commitResult" class="space-y-4">
      <UAlert
        :color="commitResult.status === 'completed' ? 'success' : commitResult.status === 'partial' ? 'warning' : 'error'"
        variant="soft"
        :icon="commitResult.status === 'completed' ? 'i-lucide-check-circle-2' : 'i-lucide-alert-triangle'"
        :title="
          commitResult.status === 'completed'
            ? t('importCenter.result.statusCompleted')
            : commitResult.status === 'partial'
              ? t('importCenter.result.statusPartial')
              : t('importCenter.result.statusFailed')
        "
      />

      <div class="grid grid-cols-2 sm:grid-cols-5 gap-3">
        <div class="rounded-xl border border-emerald-200 dark:border-emerald-900/60 p-3 text-center">
          <p class="text-xs text-gray-500">{{ t('importCenter.result.created') }}</p>
          <p class="text-xl font-bold text-emerald-600 mt-0.5">{{ commitResult.report.create }}</p>
        </div>
        <div class="rounded-xl border border-blue-200 dark:border-blue-900/60 p-3 text-center">
          <p class="text-xs text-gray-500">{{ t('importCenter.result.updated') }}</p>
          <p class="text-xl font-bold text-blue-600 mt-0.5">{{ commitResult.report.update }}</p>
        </div>
        <div class="rounded-xl border border-gray-200 dark:border-gray-800 p-3 text-center">
          <p class="text-xs text-gray-500">{{ t('importCenter.result.unchanged') }}</p>
          <p class="text-xl font-bold text-gray-700 dark:text-gray-300 mt-0.5">{{ commitResult.report.unchanged }}</p>
        </div>
        <div class="rounded-xl border border-amber-200 dark:border-amber-900/60 p-3 text-center">
          <p class="text-xs text-gray-500">{{ t('importCenter.result.skipped') }}</p>
          <p class="text-xl font-bold text-amber-600 mt-0.5">{{ commitResult.report.skipped }}</p>
        </div>
        <div class="rounded-xl border border-red-200 dark:border-red-900/60 p-3 text-center">
          <p class="text-xs text-gray-500">{{ t('importCenter.result.failed') }}</p>
          <p class="text-xl font-bold text-red-600 mt-0.5">{{ commitResult.report.failed }}</p>
        </div>
      </div>

      <div v-if="provisionedAccounts.length > 0" class="space-y-3 rounded-xl border border-amber-200 dark:border-amber-900/60 bg-amber-50/40 dark:bg-amber-950/20 p-4">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h4 class="text-sm font-semibold text-gray-900 dark:text-white">
              {{ t('importCenter.result.accounts.title') }}
            </h4>
            <p class="text-xs text-amber-700 dark:text-amber-300 mt-0.5">
              {{ t('importCenter.result.accounts.warning') }}
            </p>
          </div>
          <UButton
            size="xs"
            color="primary"
            variant="soft"
            icon="i-lucide-download"
            :label="t('importCenter.result.accounts.downloadCsv')"
            @click="downloadProvisionedCsv"
          />
        </div>

        <div class="max-h-60 overflow-auto rounded-lg border border-gray-200 dark:border-gray-800 bg-white dark:bg-gray-950">
          <table class="min-w-full text-xs">
            <thead class="bg-gray-50 dark:bg-gray-900 sticky top-0 text-gray-500">
              <tr>
                <th class="px-3 py-2 text-left">{{ t('importCenter.result.accounts.colCode') }}</th>
                <th class="px-3 py-2 text-left">{{ t('importCenter.result.accounts.colName') }}</th>
                <th class="px-3 py-2 text-left">{{ t('importCenter.result.accounts.colUsername') }}</th>
                <th class="px-3 py-2 text-left">{{ t('importCenter.result.accounts.colStatus') }}</th>
                <th class="px-3 py-2 text-left">{{ t('importCenter.result.accounts.colPassword') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-200 dark:divide-gray-800">
              <tr v-for="acc in provisionedAccounts" :key="`${acc.row}-${acc.employee_code}`">
                <td class="px-3 py-2 font-mono font-medium">{{ acc.employee_code }}</td>
                <td class="px-3 py-2">{{ acc.full_name }}</td>
                <td class="px-3 py-2 font-mono">{{ acc.username }}</td>
                <td class="px-3 py-2">
                  <div class="flex flex-wrap items-center gap-1">
                    <UBadge
                      :color="acc.status === 'created' ? 'success' : acc.status === 'linked' ? 'info' : 'neutral'"
                      variant="subtle"
                      size="xs"
                    >
                      {{
                        acc.status === 'created'
                          ? t('importCenter.result.accounts.statusCreated')
                          : acc.status === 'linked'
                            ? t('importCenter.result.accounts.statusLinked')
                            : t('importCenter.result.accounts.statusExists')
                      }}
                    </UBadge>
                    <UBadge v-if="acc.seat_downgraded" color="warning" variant="subtle" size="xs">
                      {{ t('importCenter.result.accounts.seatDowngraded') }}
                    </UBadge>
                  </div>
                </td>
                <td class="px-3 py-2">
                  <div v-if="acc.temporary_password" class="flex items-center gap-1.5">
                    <code class="px-1.5 py-0.5 rounded bg-gray-100 dark:bg-gray-800 font-mono text-[11px]">
                      {{ acc.temporary_password }}
                    </code>
                    <UButton
                      size="xs"
                      color="neutral"
                      variant="ghost"
                      :icon="copiedAccountKey === `${acc.row}-${acc.employee_code}` ? 'i-lucide-check' : 'i-lucide-copy'"
                      :aria-label="t('importCenter.result.accounts.copyPassword')"
                      @click="copyTemporaryPassword(acc)"
                    />
                  </div>
                  <span v-else class="text-gray-400">—</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="flex flex-wrap items-center justify-between gap-3 pt-1">
        <UButton
          v-if="commitErrors.length > 0"
          color="neutral"
          variant="outline"
          icon="i-lucide-download"
          :label="t('importCenter.preview.downloadErrors')"
          @click="handleDownloadErrors(commitResult.job_id)"
        />
        <span v-else />

        <div class="flex items-center gap-2">
          <UButton
            color="neutral"
            variant="outline"
            icon="i-lucide-rotate-ccw"
            :label="t('importCenter.result.importAnother')"
            @click="resetWizard"
          />
          <UButton
            v-if="compact"
            color="primary"
            :label="t('importCenter.result.close')"
            @click="emit('close')"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import { useI18n } from '~/composables/useI18n'
import { useAppToast } from '~/composables/useAppToast'
import { useImportApi, extractImportApiError } from '~/composables/useImportApi'
import {
  DEFAULT_MAX_IMPORT_BYTES,
  buildInitialColumnMap,
  buildInitialValueMaps,
  buildMappingSpecFromInspect,
  buildProvisionedAccountsCsv,
  confidenceBadgeMeta,
  formatFileSize,
  getMissingRequiredColumns,
  mapImportErrorCode,
  mappingReasonKey,
  validateImportFile,
} from '~/utils/importCenter'
import type {
  ColumnSuggestion,
  CommitResponse,
  ImportCellError,
  ImportModuleInfo,
  ImportRowAction,
  InspectResult,
  MappingProfile,
  PreviewResponse,
  ProvisionedAccountItem,
  SourceColumn,
} from '~/types/import'

type WizardStep = 'upload' | 'mapping' | 'preview' | 'result'

const props = defineProps<{
  moduleInfo: ImportModuleInfo
  compact?: boolean
}>()

const emit = defineEmits<{
  completed: [res: CommitResponse]
  close: []
}>()

const { t } = useI18n()
const toast = useAppToast()
const api = useImportApi()

const step = ref<WizardStep>('upload')
const mode = ref<'template' | 'custom'>('template')
const busy = ref(false)
const downloadingTemplate = ref(false)
const isDragging = ref(false)
const errorMessage = ref('')
const errorDetails = ref<string[]>([])

const fileInputRef = ref<HTMLInputElement | null>(null)
const selectedFile = ref<File | null>(null)

const profiles = ref<MappingProfile[]>([])
const selectedProfileId = ref('')

const inspectResult = ref<InspectResult | null>(null)
const mappingSheet = ref('')
const mappingHeaderRow = ref(1)
const columnMap = ref<Record<string, number | null>>({})
const valueMaps = ref<Record<string, Record<string, string>>>({})
const saveProfile = ref(false)
const newProfileName = ref('')
const newProfileDesc = ref('')

const previewResult = ref<PreviewResponse | null>(null)
const previewTab = ref<'rows' | 'errors'>('rows')
const skipInvalid = ref(false)
const commitResult = ref<CommitResponse | null>(null)
const copiedAccountKey = ref('')

const provisionedAccounts = computed<ProvisionedAccountItem[]>(() =>
  Array.isArray(commitResult.value?.extras?.provisioned_accounts)
    ? commitResult.value!.extras!.provisioned_accounts!
    : [],
)
const previewRows = computed(() => previewResult.value?.report?.rows ?? [])
const previewErrors = computed(() => previewResult.value?.report?.errors ?? [])
const commitErrors = computed(() => commitResult.value?.report?.errors ?? [])

const wizardSteps = computed(() => [
  { key: 'upload' as WizardStep, label: t('importCenter.wizard.stepUpload'), icon: 'i-lucide-upload' },
  { key: 'mapping' as WizardStep, label: t('importCenter.wizard.stepMapping'), icon: 'i-lucide-git-compare' },
  { key: 'preview' as WizardStep, label: t('importCenter.wizard.stepPreview'), icon: 'i-lucide-eye' },
  { key: 'result' as WizardStep, label: t('importCenter.wizard.stepResult'), icon: 'i-lucide-check-circle' },
])

const currentStepIndex = computed(() => wizardSteps.value.findIndex(s => s.key === step.value))
const requiredCount = computed(() => props.moduleInfo.columns.filter(c => c.required).length)
const missingRequiredCols = computed(() => getMissingRequiredColumns(props.moduleInfo, columnMap.value))

const suggestionByKey = computed<Record<string, ColumnSuggestion>>(() => {
  const out: Record<string, ColumnSuggestion> = {}
  for (const sg of inspectResult.value?.suggestions ?? []) {
    out[sg.column_key] = sg
  }
  return out
})

const activeValueSuggestions = computed(() => {
  const list = inspectResult.value?.value_suggestions ?? []
  return list.filter(vs => columnMap.value[vs.column_key] !== null && columnMap.value[vs.column_key] !== undefined)
})

const clearErrors = () => {
  errorMessage.value = ''
  errorDetails.value = []
}

const showApiError = (err: unknown, fallback = 'Error') => {
  const parsed = extractImportApiError(err, fallback)
  const i18nKey = mapImportErrorCode(parsed.code)
  errorMessage.value = i18nKey ? t(i18nKey) : parsed.message
  errorDetails.value = parsed.details ?? []
}

const loadProfiles = async () => {
  try {
    profiles.value = await api.fetchProfiles(props.moduleInfo)
  } catch {
    profiles.value = []
  }
}

const resetWizard = () => {
  step.value = 'upload'
  clearErrors()
  selectedFile.value = null
  if (fileInputRef.value) fileInputRef.value.value = ''
  inspectResult.value = null
  columnMap.value = {}
  valueMaps.value = {}
  saveProfile.value = false
  newProfileName.value = ''
  newProfileDesc.value = ''
  previewResult.value = null
  skipInvalid.value = false
  commitResult.value = null
}

watch(
  () => props.moduleInfo.module,
  () => {
    selectedProfileId.value = ''
    resetWizard()
    loadProfiles()
  },
)

onMounted(() => {
  loadProfiles()
})

const acceptFile = (file: File | null | undefined) => {
  clearErrors()
  if (!file) return
  const check = validateImportFile(file, props.moduleInfo.limits.max_file_bytes || DEFAULT_MAX_IMPORT_BYTES)
  if (!check.ok) {
    errorMessage.value = t(`importCenter.errorCodes.${check.code}`)
    return
  }
  selectedFile.value = file
}

const handleFileInput = (ev: Event) => {
  const target = ev.target as HTMLInputElement
  acceptFile(target.files?.[0])
}

const handleDrop = (ev: DragEvent) => {
  isDragging.value = false
  acceptFile(ev.dataTransfer?.files?.[0])
}

const clearSelectedFile = () => {
  selectedFile.value = null
  if (fileInputRef.value) fileInputRef.value.value = ''
  clearErrors()
}

const handleDownloadTemplate = async () => {
  downloadingTemplate.value = true
  try {
    await api.downloadTemplate(props.moduleInfo)
    toast.success(t('importCenter.wizard.templateDownloaded'))
  } catch (err) {
    toast.error(t('importCenter.wizard.templateDownloadFailed'), extractImportApiError(err).message)
  } finally {
    downloadingTemplate.value = false
  }
}

const applyInspectResult = (res: InspectResult) => {
  inspectResult.value = res
  mappingSheet.value = res.selected_sheet
  mappingHeaderRow.value = res.header_row || 1
  columnMap.value = buildInitialColumnMap(res)
  valueMaps.value = buildInitialValueMaps(res)
}

const handleInspect = async () => {
  if (!selectedFile.value) return
  clearErrors()
  busy.value = true
  try {
    const res = await api.inspectFile(props.moduleInfo, selectedFile.value, {
      profileId: selectedProfileId.value || undefined,
    })
    applyInspectResult(res)
    step.value = 'mapping'
  } catch (err) {
    showApiError(err)
  } finally {
    busy.value = false
  }
}

const handleReinspect = async () => {
  if (!selectedFile.value) return
  clearErrors()
  busy.value = true
  try {
    const res = await api.inspectFile(props.moduleInfo, selectedFile.value, {
      sheet: mappingSheet.value || undefined,
      headerRow: mappingHeaderRow.value || undefined,
      profileId: selectedProfileId.value || undefined,
    })
    applyInspectResult(res)
  } catch (err) {
    showApiError(err)
  } finally {
    busy.value = false
  }
}

const handleDirectPreview = async () => {
  if (!selectedFile.value) return
  clearErrors()
  busy.value = true
  try {
    const res = await api.previewFile(props.moduleInfo, selectedFile.value)
    previewResult.value = res
    skipInvalid.value = false
    previewTab.value = (res.report?.invalid ?? 0) > 0 ? 'errors' : 'rows'
    step.value = 'preview'
  } catch (err) {
    showApiError(err)
  } finally {
    busy.value = false
  }
}

const onSelectSourceColumn = (colKey: string, rawVal: string) => {
  const nextVal = rawVal === '' ? null : Number(rawVal)
  if (nextVal !== null) {
    for (const [k, v] of Object.entries(columnMap.value)) {
      if (k !== colKey && v === nextVal) {
        columnMap.value[k] = null
      }
    }
  }
  columnMap.value[colKey] = nextVal
}

const onSelectValueMap = (colKey: string, rawVal: string, targetVal: string) => {
  if (!valueMaps.value[colKey]) {
    valueMaps.value[colKey] = {}
  }
  if (!targetVal) {
    delete valueMaps.value[colKey]![rawVal]
  } else {
    valueMaps.value[colKey]![rawVal] = targetVal
  }
}

const sourceColumnFor = (idx: number | null | undefined): SourceColumn | undefined => {
  if (idx === null || idx === undefined) return undefined
  return inspectResult.value?.headers.find(h => h.index === idx)
}

const columnHeaderByKey = (colKey: string): string =>
  props.moduleInfo.columns.find(c => c.key === colKey)?.header || colKey

const enumOptionsByKey = (colKey: string): string[] =>
  props.moduleInfo.columns.find(c => c.key === colKey)?.enum ?? []

const handleContinueFromMapping = async () => {
  if (!selectedFile.value || !inspectResult.value) return
  clearErrors()
  busy.value = true
  try {
    const spec = buildMappingSpecFromInspect(
      {
        ...inspectResult.value,
        selected_sheet: mappingSheet.value || inspectResult.value.selected_sheet,
        header_row: mappingHeaderRow.value || inspectResult.value.header_row,
      },
      columnMap.value,
      valueMaps.value,
    )

    if (saveProfile.value && newProfileName.value.trim()) {
      await api.createProfile(props.moduleInfo, {
        name: newProfileName.value.trim(),
        description: newProfileDesc.value.trim() || undefined,
        mapping: spec,
        source_headers: (inspectResult.value.headers ?? []).map(h => h.name),
      })
      toast.success(t('importCenter.mapping.profileSaved'))
      saveProfile.value = false
      await loadProfiles()
    }

    const res = await api.previewFile(props.moduleInfo, selectedFile.value, { mapping: spec })
    previewResult.value = res
    skipInvalid.value = false
    previewTab.value = (res.report?.invalid ?? 0) > 0 ? 'errors' : 'rows'
    step.value = 'preview'
  } catch (err) {
    showApiError(err)
  } finally {
    busy.value = false
  }
}

const handleCommit = async () => {
  if (!previewResult.value) return
  clearErrors()
  busy.value = true
  try {
    const res = await api.commitJob(props.moduleInfo.service, previewResult.value.job_id, skipInvalid.value)
    commitResult.value = res
    step.value = 'result'
    emit('completed', res)
  } catch (err) {
    showApiError(err)
  } finally {
    busy.value = false
  }
}

const handleDownloadErrors = async (jobId: string) => {
  try {
    await api.downloadJobErrors(props.moduleInfo.service, jobId)
  } catch (err) {
    toast.error(extractImportApiError(err).message)
  }
}

const copyTemporaryPassword = async (acc: ProvisionedAccountItem) => {
  if (!acc.temporary_password || typeof navigator === 'undefined' || !navigator.clipboard) return
  try {
    await navigator.clipboard.writeText(acc.temporary_password)
    copiedAccountKey.value = `${acc.row}-${acc.employee_code}`
    toast.success(t('importCenter.result.accounts.copied'))
  } catch {
    // Ignore clipboard failure in restricted browsers.
  }
}

const downloadProvisionedCsv = () => {
  if (!provisionedAccounts.value.length || typeof window === 'undefined') return
  const csv = buildProvisionedAccountsCsv(provisionedAccounts.value)
  const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = `credentials-${props.moduleInfo.module}-${commitResult.value?.job_id?.slice(0, 8) || 'import'}.csv`
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}

onBeforeUnmount(() => {
  commitResult.value = null
})

const rowActionBadgeColor = (action: ImportRowAction) => {
  switch (action) {
    case 'create':
      return 'success'
    case 'update':
      return 'info'
    case 'invalid':
    case 'failed':
      return 'error'
    case 'skipped':
      return 'warning'
    default:
      return 'neutral'
  }
}

const formatCellErrorMessage = (err: ImportCellError): string => {
  const key = mapImportErrorCode(err.code)
  return key ? t(key) : err.message
}
</script>
