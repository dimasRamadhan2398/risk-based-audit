import { defineStore } from 'pinia'
import { ref } from 'vue'
import type { WorkingPaperCause } from '~/types/audit'
import { useI18n } from '~/composables/useI18n'
import { useToastNotification } from '~/components/shared/ToastNotification.vue'
import { aoiUrl } from '~/utils/aoiApproval'
import { extractErrorMessage } from '~/utils/error'

/** Inbox of AOIs waiting for the logged-in user's decision. */
export const useAoiApprovalStore = defineStore('aoi-approval', () => {
  const { t } = useI18n()
  const toast = useToastNotification()

  const items = ref<WorkingPaperCause[]>([])
  const loading = ref(false)
  const errorMsg = ref('')
  const deciding = ref(false)
  /** The AOI open in the review modal. */
  const reviewing = ref<WorkingPaperCause | null>(null)

  const fetchPending = async () => {
    loading.value = true
    errorMsg.value = ''
    try {
      const res = await $fetch<{ data?: WorkingPaperCause[] | { items?: WorkingPaperCause[] } }>(aoiUrl('/pending-approval'), { method: 'GET' })
      const data = res?.data
      items.value = Array.isArray(data) ? data : (data?.items ?? [])
    } catch (error) {
      console.error('Failed to fetch pending AOI approvals:', error)
      errorMsg.value = extractErrorMessage(error, t('aoiApproval.inbox.loadFailed'))
      items.value = []
    } finally {
      loading.value = false
    }
  }

  /** Approve (note optional) or reject (note required). True when the server accepted it. */
  const decide = async (id: string, decision: 'approve' | 'reject', note = ''): Promise<boolean> => {
    const text = note.trim()
    if (deciding.value || (decision === 'reject' && !text)) return false
    deciding.value = true
    try {
      await $fetch(aoiUrl(`/${id}/${decision}`), { method: 'POST', body: text ? { note: text } : {} })
      toast.showSuccess(t(decision === 'approve' ? 'aoiApproval.inbox.approved' : 'aoiApproval.inbox.rejected'))
      await fetchPending()
      return true
    } catch (error) {
      toast.showError(t('aoiApproval.inbox.decisionFailed'), extractErrorMessage(error, t('aoiApproval.inbox.decisionFailed')))
      // It may have been decided or withdrawn meanwhile.
      await fetchPending()
      return false
    } finally {
      deciding.value = false
    }
  }

  return { items, loading, errorMsg, deciding, reviewing, fetchPending, decide }
})
