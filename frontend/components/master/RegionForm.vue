<template>
  <UModal
    v-model:open="open"
    dismissible
    :ui="{ content: 'w-[calc(100vw-2rem)] sm:w-full sm:max-w-xl max-h-[90vh] flex flex-col bg-white dark:bg-gray-900 border border-gray-200 dark:border-gray-800 rounded-2xl shadow-xl overflow-hidden' }"
  >
    <template #content>
      <UForm
        :state="store.form"
        @submit.prevent="handleSubmit"
      >
        <div class="relative bg-[var(--bg-main)] rounded-xl shadow-2xl flex flex-col max-h-[90vh] border border-[var(--border-main)] transition-colors duration-300">
          <!-- Header -->
          <div class="px-4 sm:px-6 py-4 border-b border-[var(--border-main)] bg-[var(--bg-surface)] rounded-t-xl flex justify-between items-center transition-colors duration-300">
            <div class="flex items-center gap-3">
              <UIcon
                name="i-heroicons-globe-asia-australia"
                class="text-primary-500 text-2xl"
              />
              <h3 class="text-lg font-bold text-[var(--text-main)]">
                {{ store.isEditing ? t('masterData.region.editTitle') : t('masterData.region.createTitle') }}
              </h3>
            </div>
            <UIcon
              name="i-heroicons-x-mark"
              class="text-primary-400 hover:text-primary-600 text-2xl cursor-pointer"
              @click="store.closeModal"
            />
          </div>

          <!-- Body -->
          <div class="p-4 sm:p-6 overflow-y-auto space-y-4">
            <!-- Error Message -->
            <UAlert
              v-if="store.formError"
              color="error"
              variant="soft"
              :title="store.formError"
              icon="i-heroicons-exclamation-circle"
              class="mb-4"
            />

            <div class="space-y-4">
              <h4 class="text-sm uppercase tracking-wide text-primary-500 font-bold border-b border-[var(--border-main)] pb-2">
                {{ t('masterData.region.sectionInfo') }}
              </h4>

              <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
                <UFormField
                  :label="t('masterData.region.fieldCode')"
                  size="lg"
                >
                  <UInput
                    v-model="store.form.code"
                    type="text"
                    :maxlength="REGION_CODE_MAX"
                    :placeholder="t('masterData.region.fieldCodePlaceholder')"
                    class="w-full uppercase"
                    required
                  />
                  <p class="text-xs text-gray-500 mt-1">
                    {{ t('masterData.region.fieldCodeHelp') }}
                  </p>
                </UFormField>

                <UFormField
                  :label="t('masterData.region.fieldScope')"
                  size="lg"
                >
                  <USelectMenu
                    v-model="store.form.scope"
                    :items="scopeItems"
                    value-key="value"
                    :search-input="false"
                    class="w-full"
                  />
                </UFormField>

                <UFormField
                  :label="t('masterData.region.fieldName')"
                  size="lg"
                  class="md:col-span-2"
                >
                  <UInput
                    v-model="store.form.name"
                    type="text"
                    :maxlength="REGION_NAME_MAX"
                    :placeholder="t('masterData.region.fieldNamePlaceholder')"
                    class="w-full"
                    required
                  />
                </UFormField>

                <UFormField
                  :label="t('masterData.region.fieldHead')"
                  size="lg"
                  class="md:col-span-2"
                >
                  <USelectMenu
                    :model-value="store.form.head_employee_id || undefined"
                    :items="options.employeeOptions"
                    value-key="value"
                    :loading="options.loading"
                    :clear="true"
                    :placeholder="t('masterData.region.fieldHeadPlaceholder')"
                    class="w-full"
                    @update:model-value="(v: string | null | undefined) => (store.form.head_employee_id = v || '')"
                  />
                  <p class="text-xs text-gray-500 mt-1">
                    {{ t('masterData.region.fieldHeadHelp') }}
                  </p>
                </UFormField>

                <UFormField
                  :label="t('masterData.region.fieldDescription')"
                  size="lg"
                  class="md:col-span-2"
                >
                  <UTextarea
                    v-model="store.form.description"
                    :placeholder="t('masterData.region.fieldDescriptionPlaceholder')"
                    :rows="2"
                    autoresize
                    class="w-full"
                  />
                </UFormField>

                <UFormField
                  :label="t('masterData.region.fieldSortOrder')"
                  size="lg"
                >
                  <UInput
                    v-model="store.form.sort_order"
                    type="number"
                    step="1"
                    class="w-full"
                  />
                  <p class="text-xs text-gray-500 mt-1">
                    {{ t('masterData.region.fieldSortOrderHelp') }}
                  </p>
                </UFormField>

                <UFormField
                  :label="t('masterData.region.status')"
                  size="lg"
                >
                  <div class="flex items-center gap-4 h-10">
                    <label class="flex items-center gap-2 cursor-pointer">
                      <input
                        type="radio"
                        :checked="store.form.is_active"
                        class="w-4 h-4 text-primary-600"
                        @change="store.form.is_active = true"
                      >
                      <span>{{ t('masterData.region.active') }}</span>
                    </label>
                    <label class="flex items-center gap-2 cursor-pointer">
                      <input
                        type="radio"
                        :checked="!store.form.is_active"
                        class="w-4 h-4 text-error-600"
                        @change="store.form.is_active = false"
                      >
                      <span>{{ t('masterData.region.inactive') }}</span>
                    </label>
                  </div>
                </UFormField>
              </div>
            </div>
          </div>

          <!-- Footer -->
          <div class="px-4 sm:px-6 py-4 bg-[var(--bg-surface)] border-t border-[var(--border-main)] rounded-b-xl flex flex-col-reverse sm:flex-row justify-end gap-3">
            <UButton
              :label="t('common.cancel')"
              color="neutral"
              variant="ghost"
              class="w-full sm:w-auto justify-center text-center"
              @click="store.closeModal"
            />
            <UButton
              :label="store.isEditing ? t('common.update') : t('common.create')"
              color="primary"
              :loading="store.saving"
              class="w-full sm:w-auto font-bold justify-center text-center"
              type="submit"
            />
          </div>
        </div>
      </UForm>
    </template>
  </UModal>
</template>

<script setup lang="ts">
import { computed, watch } from 'vue'
import { REGION_SCOPES } from '~/types/master'
import { useRegionStore } from '~/stores/region'
import { useMasterOptionsStore } from '~/stores/master-options'
import { useI18n } from '~/composables/useI18n'
import { REGION_CODE_MAX, REGION_NAME_MAX, regionScopeLabelKey } from '~/utils/region'

const store = useRegionStore()
const options = useMasterOptionsStore()
const toast = useAppToast()
const { t } = useI18n()

// Closing via overlay / Esc must reset the form like the X button does.
const open = computed({
  get: () => store.showModal,
  set: (value: boolean) => {
    if (!value) store.closeModal()
  }
})

const scopeItems = computed(() =>
  REGION_SCOPES.map(s => ({ label: t(regionScopeLabelKey(s)), value: s }))
)

const handleSubmit = async () => {
  const wasEditing = store.isEditing
  const success = await store.handleSubmit()
  if (success) {
    toast.success(
      wasEditing ? t('masterData.region.updated') : t('masterData.region.created')
    )
  }
}

// Employees for the head picker
watch(
  () => store.showModal,
  (isOpen) => {
    if (isOpen) options.fetchAll()
  },
  { immediate: true }
)
</script>
