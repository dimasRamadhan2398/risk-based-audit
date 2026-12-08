import { computed, ref } from 'vue'
import {
  getAuditServiceBaseUrl,
  getAuthServiceBaseUrl,
  getMasterServiceBaseUrl,
  getRiskServiceBaseUrl
} from '~/composables/useApiUrl'
import {
  SETUP_STEPS,
  readSetupCount,
  resolveSetupSteps,
  type SetupCheck,
  type SetupService,
  type SetupStepDef,
  type SetupStepId
} from '~/utils/setupChecklist'

const baseUrls: Record<SetupService, () => string> = {
  auth: getAuthServiceBaseUrl,
  master: getMasterServiceBaseUrl,
  audit: getAuditServiceBaseUrl,
  risk: getRiskServiceBaseUrl
}

/**
 * Runs the setup checks. State is per caller, so every visit to the dashboard
 * counts again. The token is attached by plugins/api-auth.client.ts.
 */
export const useSetupChecklist = () => {
  const checks = ref<Partial<Record<SetupStepId, SetupCheck>>>({})
  const retrying = ref<Partial<Record<SetupStepId, boolean>>>({})
  /** False until every step has answered once, so a finished tenant never sees the card. */
  const loaded = ref(false)

  const check = async (step: SetupStepDef) => {
    let count: number | null = null
    try {
      const body = await $fetch<unknown>(`${baseUrls[step.service]()}${step.path}`, {
        method: 'GET',
        params: step.params,
        timeout: 15000
      })
      count = readSetupCount(step, body)
    } catch {
      // Shown as "could not check" with a retry; no toast
    }
    checks.value = { ...checks.value, [step.id]: { count } }
  }

  const load = async () => {
    await Promise.all(SETUP_STEPS.map(check))
    loaded.value = true
  }

  const retry = async (id: SetupStepId) => {
    const step = SETUP_STEPS.find(s => s.id === id)
    if (!step || retrying.value[id]) return
    retrying.value = { ...retrying.value, [id]: true }
    await check(step)
    retrying.value = { ...retrying.value, [id]: false }
  }

  const steps = computed(() => resolveSetupSteps(checks.value))
  const total = SETUP_STEPS.length
  const doneCount = computed(() => steps.value.filter(s => s.status === 'done').length)
  const visible = computed(() => loaded.value && doneCount.value < total)

  return { steps, total, doneCount, visible, retrying, load, retry }
}
