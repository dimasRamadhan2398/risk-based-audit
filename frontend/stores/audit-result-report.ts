import { defineStore } from 'pinia'
import { ref, computed, reactive, watch } from 'vue'
import { useAssignmentLetterStore } from './assignment-letter'
import { useWorkingPaperStore } from './working-paper'
import { useAuditFieldworkStore } from './audit-fieldwork'
import { useToastNotification } from '~/components/shared/ToastNotification.vue'
import { extractErrorMessage } from '~/utils/error'
import { getAuditServiceBaseUrl } from '~/composables/useApiUrl'
import { useI18n } from '~/composables/useI18n'
import { useGlobalModalStore } from '~/stores/global-modal'
import { useActionTakenReportStore } from '~/stores/action-taken-report'
import { isLhaApproved } from '~/utils/actionTakenReport'
import { isAoiApproved } from '~/utils/aoiApproval'

export type FindingCategory = 'Very Significant' | 'Significant' | 'Quite Significant' | 'Not Significant'

export const FINDING_CATEGORIES: FindingCategory[] = ['Very Significant', 'Significant', 'Quite Significant', 'Not Significant']

export const ROOT_CAUSE_METHODS = ['People', 'Process', 'Policy', 'System', 'Eksternal'] as const
export type RootCauseMethod = typeof ROOT_CAUSE_METHODS[number]

export interface RootCauseItem {
  id: number
  method: RootCauseMethod | string
  w1: string
  w2: string
  w3: string
}

export interface ActionPlanItem {
  action: string
  targetDate: string
  pic: string
  finalApprover: string
  evidence: string
}

export const emptyActionPlan = (): ActionPlanItem => ({ action: '', targetDate: '', pic: '', finalApprover: '', evidence: '' })

/** The 5 fixed root-cause rows, filled from any matching saved rows (matched by method, case-insensitive). */
export const buildRootCauseRows = (saved?: RootCauseItem[] | null): RootCauseItem[] =>
  ROOT_CAUSE_METHODS.map((method, i) => {
    const hit = (saved || []).find(r => String(r?.method || '').trim().toLowerCase() === method.toLowerCase())
    return { id: i + 1, method, w1: hit?.w1 || '', w2: hit?.w2 || '', w3: hit?.w3 || '' }
  })

const rootCauseHasContent = (r: Partial<RootCauseItem>) => !!(r.w1?.trim() || r.w2?.trim() || r.w3?.trim())
const actionPlanHasContent = (p: Partial<ActionPlanItem>) =>
  !!(p.action?.trim() || p.targetDate?.trim() || p.pic?.trim() || p.finalApprover?.trim() || p.evidence?.trim())

const cloneJson = <T>(v: T): T => JSON.parse(JSON.stringify(v))

const titleKey = (f: Pick<FindingItem, 'title'>) => String(f.title || '').trim().toLowerCase()
const isManualFinding = (f: FindingItem) => String(f.source || '').trim().toLowerCase() === 'manual'
const isFieldworkFinding = (f: FindingItem) => !f.sourceCauseId && String(f.source || '').includes('Fieldwork')
const isAoiFinding = (f: FindingItem) => !!f.sourceCauseId || String(f.source || '').includes('Working Paper')

/**
 * Index in `existing` of the finding that `detected` refers to: by sourceCauseId first, then by
 * title for findings that carry no AOI id. `used` indexes are skipped.
 */
export const findMatchingFinding = (detected: FindingItem, existing: FindingItem[], used: Set<number> = new Set()): number => {
  if (detected.sourceCauseId) {
    const byId = existing.findIndex((f, i) => !used.has(i) && f.sourceCauseId === detected.sourceCauseId)
    if (byId >= 0) return byId
  }
  return existing.findIndex((f, i) =>
    !used.has(i) && titleKey(f) === titleKey(detected) && (!f.sourceCauseId || !detected.sourceCauseId))
}

export interface FindingItem {
  /** Stable id from the backend; ATRs are bound to it, so it must be sent back unchanged on save. */
  id?: string
  /** AOI (working-paper cause) the finding came from; the server matches on it. */
  sourceCauseId?: string
  title: string
  category: FindingCategory
  action?: string
  source?: string
  impact?: string
  criteria?: string
  riskEvent?: string
  cause?: string
  riskLevel?: string
  mitigationPlanOption?: string
  recommendations?: string[]
  auditeeResponse?: string
  /** Root cause (5 Whys per category); same shape as the working-paper cause rootCause. */
  rootCause?: RootCauseItem[]
  /** Rencana Aksi rows; the ATR is derived from these on LHA approval. */
  actionPlans?: ActionPlanItem[]
}

/** Build the finding sent to the backend; new keys are omitted when empty (old shape). */
export const serializeFinding = (f: FindingItem) => {
  const rootCause = (f.rootCause || []).filter(rootCauseHasContent)
  const actionPlans = (f.actionPlans || []).filter(actionPlanHasContent)
  const recommendations = (f.recommendations || []).map(r => String(r || '').trim()).filter(Boolean)
  const planActions = actionPlans.map(p => (p.action || '').trim()).filter(Boolean)
  return {
    // Keep the finding id: the ATRs created on approval point at it.
    ...(f.id ? { id: f.id } : {}),
    ...(f.sourceCauseId ? { sourceCauseId: f.sourceCauseId } : {}),
    title: f.title,
    category: f.category,
    // Legacy single action stays populated for older views.
    action: planActions.length > 0 ? planActions.join('\n') : (f.action || ''),
    source: f.source || 'Audit Features',
    impact: f.impact || '',
    criteria: f.criteria || '',
    ...(f.riskEvent?.trim() ? { riskEvent: f.riskEvent.trim() } : {}),
    ...(f.cause?.trim() ? { cause: f.cause.trim() } : {}),
    ...(f.riskLevel?.trim() ? { riskLevel: f.riskLevel.trim() } : {}),
    ...(f.mitigationPlanOption?.trim() ? { mitigationPlanOption: f.mitigationPlanOption.trim() } : {}),
    ...(recommendations.length > 0 ? { recommendations } : {}),
    ...(f.auditeeResponse?.trim() ? { auditeeResponse: f.auditeeResponse.trim() } : {}),
    ...(rootCause.length > 0 ? { rootCause } : {}),
    ...(actionPlans.length > 0 ? { actionPlans } : {})
  }
}

export interface MemberSignature {
  name: string
  role?: string
  signature: string
  signedAt?: string
}

export interface AuditResultReport {
  id: string
  reportNumber: string
  assignmentLetterId: string
  reportTitle: string
  executiveSummary: string
  findings?: FindingItem[]
  reportDate: string
  status: 'Draft' | 'Final'
  findingsCount: number
  category?: 'Very Significant' | 'Significant' | 'Quite Significant' | 'Not Significant'
  department?: string
  companyId?: string
  companyName?: string
  signaturePlace?: string
  signatureDate?: string
  signatures?: MemberSignature[]
}

// GET /audit-result-reports/recent-findings item
export interface RecentFinding {
  title: string
  category: FindingCategory
  action: string
  source: string
  assignmentLetterId: string
  reportId: string | null
  date: string
}

export const normalizeReportNumber = (raw?: string | null): string => {
  if (!raw) return ''
  const trimmed = raw.trim()
  if (!trimmed) return ''

  // Already in target format: LHA-xxx/TEAM/yyyy
  if (/^LHA-\d+\/[^\/]+\/\d{4}$/i.test(trimmed)) {
    return trimmed
  }

  // Legacy full pattern: 021/LHA/01/KS IAD/2026
  const fullLegacy = trimmed.match(/^(\d+)\/LHA\/\d+\/(?:KS\s*IAD|[^\/]+)\/(\d{4})$/i)
  if (fullLegacy && fullLegacy[1] && fullLegacy[2]) {
    const seq = fullLegacy[1].padStart(3, '0')
    const year = fullLegacy[2]
    return `LHA-${seq}/SKAI/${year}`
  }

  // Generic /LHA/ pattern: (\d+)/LHA/...
  if (trimmed.includes('/LHA/')) {
    const parts = trimmed.split('/')
    if (parts.length >= 2) {
      const seq = (parts[0] || '').replace(/\D/g, '').padStart(3, '0')
      let year = new Date().getFullYear().toString()
      const lastPart = parts[parts.length - 1]
      if (lastPart && /^\d{4}$/.test(lastPart)) {
        year = lastPart
      }
      return `LHA-${seq}/SKAI/${year}`
    }
  }

  return trimmed
}

export const useAuditResultReportStore = defineStore('audit-result-report', () => {
  const assignmentLetterStore = useAssignmentLetterStore()
  const toast = useToastNotification()
  const { t } = useI18n()

  // State
  const selectedAssignmentLetter = ref<string>('')
  const reportList = ref<AuditResultReport[]>([])
  const showModal = ref(false)
  const isEditing = ref(false)
  const editingId = ref<string | null>(null)

  // Field validation errors for the ARR form, as i18n keys ('' = no error).
  const formErrors = reactive({ assignmentLetterId: '' })

  const reportForm = reactive({
    reportNumber: '',
    assignmentLetterId: '',
    reportTitle: '',
    reportDate: new Date().toISOString().split('T')[0] as string,
    status: 'Draft' as 'Draft' | 'Final',
    findingsCount: 0,
    findings: [] as FindingItem[],
    companyId: '',
    companyName: '',
    signaturePlace: 'Jakarta',
    signatureDate: new Date().toISOString().split('T')[0] as string,
    signatures: [] as MemberSignature[]
  })

  // Computed
  const publishedAssignmentLetters = computed(() => {
    return assignmentLetterStore.assignmentLetterList
      .filter((st: any) => st.status === 'Published')
      .map((st: any) => st.letterNumber)
  })

  const filteredReports = computed(() => {
    if (!selectedAssignmentLetter.value) return reportList.value
    return reportList.value.filter(r => r.assignmentLetterId === selectedAssignmentLetter.value)
  })

  const hasSelectedAssignmentLetter = computed(() => !!selectedAssignmentLetter.value && selectedAssignmentLetter.value !== '')

  const loading = ref(false)
  const errorMsg = ref('')

  const normalizeFindingCategory = (raw: unknown): FindingCategory => {
    if (raw === 'Moderately Significant') return 'Quite Significant'
    if (raw === 'Insignificant') return 'Not Significant'
    if (FINDING_CATEGORIES.includes(raw as FindingCategory)) return raw as FindingCategory
    return 'Quite Significant'
  }

  const generateReportNumber = (dateStr?: string, auditTeam: string = 'SKAI'): string => {
    let year = new Date().getFullYear().toString()
    if (dateStr) {
      const cleanDate = (dateStr.split('T')[0] || '').trim()
      const parts = cleanDate.split('-')
      if (parts.length === 3 && parts[0]) {
        year = parts[0]
      } else {
        const d = new Date(dateStr)
        if (!isNaN(d.getFullYear())) {
          year = d.getFullYear().toString()
        }
      }
    }

    let team = auditTeam || 'SKAI'
    if (team === 'SKAI') {
      const letter = reportForm.assignmentLetterId || selectedAssignmentLetter.value
      if (letter) {
        const st = assignmentLetterStore.assignmentLetterList.find(
          (s: any) => s.letterNumber === letter || s.id === letter
        )
        if (st && (st as any).auditTeam) {
          team = (st as any).auditTeam
        } else if (letter.includes('/')) {
          const parts = letter.split('/')
          if (parts[1]) team = parts[1]
        }
      }
    }

    let maxSeq = 0
    const lhaRegex = /(?:LHA-|^)(\d+)/i
    for (const r of reportList.value) {
      const num = r.reportNumber || (r as any).report_number
      if (num) {
        const match = num.match(lhaRegex)
        if (match && match[1]) {
          const parsed = parseInt(match[1], 10)
          if (!isNaN(parsed) && parsed > maxSeq) {
            maxSeq = parsed
          }
        }
      }
    }
    const nextSeq = (maxSeq + 1).toString().padStart(3, '0')
    return `LHA-${nextSeq}/${team.toUpperCase()}/${year}`
  }

  const mapReportItem = (item: any): AuditResultReport => {
    let dateVal = item.reportDate || item.report_date || item.created_at || ''
    if (typeof dateVal === 'string' && dateVal.includes('T')) {
      dateVal = dateVal.split('T')[0]
    }

    const rawFindings = item.findings || item.Findings
    const hasFindingsArray = Array.isArray(rawFindings)
    const findingsArr = hasFindingsArray ? rawFindings : []

    // Map legacy severity to category
    const mappedFindings = findingsArr.map((f: any) => ({
      ...f,
      category: normalizeFindingCategory(f.category || f.severity),
      source: f.source || 'Audit Features'
    }))

    const finalReportDate = dateVal || new Date().toISOString().split('T')[0]
    const rawNum = item.reportNumber || item.report_number || ''
    const normalizedNum = normalizeReportNumber(rawNum) || generateReportNumber(finalReportDate)

    return {
      ...item,
      reportNumber: normalizedNum,
      report_number: normalizedNum,
      findingsCount: hasFindingsArray ? mappedFindings.length : (item.findingsCount ?? item.findings_count ?? 0),
      findings: mappedFindings,
      reportDate: finalReportDate,
      companyId: item.companyId || item.company_id || '',
      companyName: item.companyName || item.company_name || '',
      signaturePlace: item.signaturePlace || item.signature_place || 'Jakarta',
      signatureDate: (item.signatureDate || item.signature_date || '').split('T')[0] || finalReportDate,
      signatures: Array.isArray(item.signatures) ? item.signatures : (Array.isArray(item.Signatures) ? item.Signatures : [])
    }
  }

  const fetchReports = async () => {
    loading.value = true
    errorMsg.value = ''
    try {
      const baseUrl = getAuditServiceBaseUrl()
      const response: any = await $fetch(`${baseUrl}/audit-result-reports`, { method: 'GET' })
      let items: any[] = []
      if (response && response.data && Array.isArray(response.data.items)) {
        items = response.data.items
      } else if (response && Array.isArray(response.items)) {
        items = response.items
      } else if (Array.isArray(response)) {
        items = response
      }

      reportList.value = items.map(mapReportItem)
    } catch (error) {
      console.error('Failed to fetch reports:', error)
      errorMsg.value = extractErrorMessage(error, t('toasts.auditResultReport.loadFailed'))
      reportList.value = []
    } finally {
      loading.value = false
    }
  }

  // Fetch on initialization
  fetchReports()

  // Dashboard "Recent Finding Issues": saved ARR findings merged server-side with
  // live KKA / fieldwork findings, deduped and sorted newest first.
  const recentFindings = ref<RecentFinding[]>([])
  const recentFindingsLoading = ref(false)
  const recentFindingsError = ref('')

  const fetchRecentFindings = async (limit = 5) => {
    recentFindingsLoading.value = true
    recentFindingsError.value = ''
    try {
      const baseUrl = getAuditServiceBaseUrl()
      const res = await $fetch<{ data?: { items?: Partial<RecentFinding>[] } }>(
        `${baseUrl}/audit-result-reports/recent-findings?limit=${limit}`,
        { method: 'GET' }
      )
      const items = Array.isArray(res?.data?.items) ? res.data.items : []
      recentFindings.value = items
        .map((f): RecentFinding => ({
          title: f.title || '',
          category: normalizeFindingCategory(f.category),
          action: f.action || '',
          source: f.source || '',
          assignmentLetterId: f.assignmentLetterId || '',
          reportId: f.reportId ?? null,
          date: f.date || ''
        }))
        .filter(f => f.title)
        // The backend already sorts; keep newest first even if it ever doesn't.
        .sort((a, b) => (Date.parse(b.date) || 0) - (Date.parse(a.date) || 0))
        .slice(0, limit)
    } catch (error) {
      console.error('Failed to fetch recent findings:', error)
      recentFindingsError.value = extractErrorMessage(error, t('toasts.auditResultReport.loadFindingsFailed'))
      recentFindings.value = []
    } finally {
      recentFindingsLoading.value = false
    }
  }

  const isAutoDetecting = ref(false)

  // Local fallback aggregation from Working Paper and Fieldwork stores. Only approved AOIs may feed
  // an LHA; `includeUnapproved` is for views that never write into one (auditor dashboard).
  const getLocalAutoFindings = (targetLetter: string, opts: { includeUnapproved?: boolean } = {}): FindingItem[] => {
    const findings: FindingItem[] = []
    const existingTitles = new Set<string>()
    const seenCauses = new Set<string>()

    const wpStore = useWorkingPaperStore()
    const fwStore = useAuditFieldworkStore()

    // 1. Digital Working Paper (AOI & RCA F04 + Plan F05 + Risk F02) — loaded data only
    const allCauses: any[] = wpStore.dataF04 || []
    const allPlans: any[] = wpStore.dataF05 || []
    const allRisks: any[] = wpStore.dataF02 || []

    const stCauses = allCauses.filter((c: any) => (c.workingPaperId || c.assignmentLetterId) === targetLetter)
    const stPlans = allPlans.filter((p: any) => (p.workingPaperId || p.assignmentLetterId) === targetLetter)
    const stRisks = allRisks.filter((r: any) => (r.workingPaperId || r.assignmentLetterId) === targetLetter)

    let defaultCat: 'Very Significant' | 'Significant' | 'Quite Significant' | 'Not Significant' = 'Significant'
    for (const r of stRisks) {
      const lvl = String(r.riskLevel || '').toUpperCase()
      if (lvl === 'HIGH' || lvl === 'CRITICAL') {
        defaultCat = 'Very Significant'
        break
      } else if (lvl === 'MODERATE' || lvl === 'MEDIUM') {
        defaultCat = 'Significant'
      } else if (lvl === 'LOW') {
        defaultCat = 'Quite Significant'
      }
    }

    const categoryFromRiskLevel = (riskLevel?: string): FindingCategory | null => {
      const normalized = String(riskLevel || '').trim().toLowerCase()
      if (normalized === '5' || normalized === 'level 5' || normalized === '4' || normalized === 'level 4') return 'Very Significant'
      if (normalized === '3' || normalized === 'level 3') return 'Significant'
      if (normalized === '2' || normalized === 'level 2') return 'Quite Significant'
      if (normalized === '1' || normalized === 'level 1') return 'Not Significant'
      return null
    }

    stCauses.forEach((cause: any, idx: number) => {
      if (!opts.includeUnapproved && !isAoiApproved(cause)) return
      const cond = (cause.condition || '').trim()
      if (!cond) return
      // Two AOIs may share a condition text; they are still separate findings.
      const key = cond.toLowerCase()
      if (cause.id ? seenCauses.has(String(cause.id)) : existingTitles.has(key)) return
      if (cause.id) seenCauses.add(String(cause.id))
      existingTitles.add(key)

      const evidenceNames = (cause.evidences || [])
        .filter((e: any) => e.kind === 'action')
        .map((e: any) => e.fileName)
        .join(', ')
      const actionEvidence = evidenceNames || (cause.actionEvidence || '').trim()

      const recommendations: string[] = Array.isArray(cause.recommendations)
        ? cause.recommendations
          .map((r: any) => (typeof r === 'string' ? r : r?.recommendation || '').trim())
          .filter(Boolean)
        : []

      const hasEmbeddedPlan = !!(
        cause.actionPlan?.trim()
        || cause.targetDate?.trim()
        || cause.pic?.trim()
        || cause.finalApprover?.trim()
        || actionEvidence
      )
      const actionPlans: ActionPlanItem[] = hasEmbeddedPlan
        ? [{
          action: (cause.actionPlan || '').trim(),
          targetDate: (cause.targetDate || '').trim(),
          pic: (cause.pic || '').trim(),
          finalApprover: (cause.finalApprover || '').trim(),
          evidence: actionEvidence
        }]
        : []

      let action = (cause.actionPlan || '').trim()
      if (!action && recommendations.length > 0) {
        action = recommendations.join('\n')
      }
      if (!action) {
        if (stPlans[idx]) {
          action = stPlans[idx]?.actionDescription || stPlans[idx]?.recommendation || ''
        } else if (stPlans.length > 0 && stPlans[0]) {
          action = stPlans[0]?.actionDescription || stPlans[0]?.recommendation || ''
        }
      }

      let cat = categoryFromRiskLevel(cause.riskLevel) || defaultCat
      if (!categoryFromRiskLevel(cause.riskLevel)) {
        const condLower = cond.toLowerCase()
        if (condLower.includes('kritis') || condLower.includes('overhaul') || condLower.includes('mfa') || condLower.includes('override') || condLower.includes('transisi')) {
          cat = 'Very Significant'
        }
      }

      findings.push({
        ...(cause.id ? { sourceCauseId: String(cause.id) } : {}),
        title: cond,
        category: cat,
        action,
        source: 'Digital Working Paper (KKA - AOI & RCA)',
        impact: cause.impact || '',
        criteria: cause.criteria || '',
        ...(cause.riskEvent ? { riskEvent: cause.riskEvent } : {}),
        ...(cause.cause ? { cause: cause.cause } : {}),
        ...(cause.riskLevel ? { riskLevel: cause.riskLevel } : {}),
        ...(cause.mitigationPlanOption ? { mitigationPlanOption: cause.mitigationPlanOption } : {}),
        ...(recommendations.length > 0 ? { recommendations } : {}),
        ...(cause.auditeeResponse ? { auditeeResponse: cause.auditeeResponse } : {}),
        ...(Array.isArray(cause.rootCause) && cause.rootCause.length > 0 ? { rootCause: cloneJson(cause.rootCause) } : {}),
        ...(actionPlans.length > 0 ? { actionPlans } : {})
      })
    })

    // 2. Audit Fieldwork Test Controls — loaded data only
    const testControlsList: any[] = fwStore.fieldworkData?.[targetLetter]?.testControls || []

    testControlsList.forEach((tc: any) => {
      const findingText = (tc.finding || '').trim()
      const resultUpper = (tc.testResult || '').toUpperCase()

      if (findingText || resultUpper === 'INEFFECTIVE' || resultUpper === 'PARTIALLY EFFECTIVE') {
        const title = findingText || `Kelemahan Kontrol: ${tc.controlName || 'Internal Control'}`
        const key = title.toLowerCase()
        if (existingTitles.has(key)) return
        existingTitles.add(key)

        const action = (tc.mitigationPlan || tc.recommendation || '').trim()
        let cat: 'Very Significant' | 'Significant' | 'Quite Significant' | 'Not Significant' = 'Significant'
        if (resultUpper === 'INEFFECTIVE') {
          cat = 'Very Significant'
        } else if (resultUpper === 'PARTIALLY EFFECTIVE') {
          cat = 'Significant'
        }

        findings.push({
          title,
          category: cat,
          action,
          source: 'Audit Fieldwork (Test Controls)'
        })
      }
    })

    // Fallback to pre-existing reports if still empty
    if (findings.length === 0) {
      const existingReport = reportList.value.find(r => r.assignmentLetterId === targetLetter)
      if (existingReport && existingReport.findings && existingReport.findings.length > 0) {
        // AOI-derived findings are left out: no AOI of this letter is currently usable.
        return existingReport.findings
          .filter(f => opts.includeUnapproved || !isAoiFinding(f))
          .map(f => ({
            ...f,
            source: f.source || 'Audit Record'
          }))
      }
    }

    return findings
  }

  // Fetch auto-findings from Backend with fallback to local stores
  const fetchAutoFindings = async (stNumber?: string): Promise<FindingItem[]> => {
    const targetLetter = stNumber || selectedAssignmentLetter.value || reportForm.assignmentLetterId
    if (!targetLetter) return []

    isAutoDetecting.value = true
    try {
      const baseUrl = getAuditServiceBaseUrl()
      const res: any = await $fetch(`${baseUrl}/audit-result-reports/auto-findings?assignmentLetterId=${encodeURIComponent(targetLetter)}`, {
        method: 'GET'
      })
      if (res && res.data && Array.isArray(res.data.findings) && res.data.findings.length > 0) {
        return res.data.findings.map((f: any) => ({
          ...(f.sourceCauseId ? { sourceCauseId: f.sourceCauseId } : {}),
          title: f.title,
          category: f.category || 'Significant',
          action: f.action || '',
          source: f.source || 'Audit Features',
          impact: f.impact || '',
          criteria: f.criteria || '',
          ...(f.riskEvent ? { riskEvent: f.riskEvent } : {}),
          ...(f.cause ? { cause: f.cause } : {}),
          ...(f.riskLevel ? { riskLevel: f.riskLevel } : {}),
          ...(f.mitigationPlanOption ? { mitigationPlanOption: f.mitigationPlanOption } : {}),
          ...(Array.isArray(f.recommendations) && f.recommendations.length > 0 ? { recommendations: f.recommendations } : {}),
          ...(f.auditeeResponse ? { auditeeResponse: f.auditeeResponse } : {}),
          ...(Array.isArray(f.rootCause) && f.rootCause.length > 0 ? { rootCause: f.rootCause } : {}),
          ...(Array.isArray(f.actionPlans) && f.actionPlans.length > 0 ? { actionPlans: f.actionPlans } : {})
        }))
      }
    } catch (err) {
      console.warn('Backend auto-findings API not reachable or returned empty, falling back to local audit stores:', err)
    } finally {
      isAutoDetecting.value = false
    }

    return getLocalAutoFindings(targetLetter)
  }

  const autoPopulateFindings = async (stNumber?: string) => {
    const targetLetter = stNumber || selectedAssignmentLetter.value || reportForm.assignmentLetterId
    if (!targetLetter) return
    const autoFindings = await fetchAutoFindings(targetLetter)
    if (autoFindings.length > 0) {
      reportForm.findings = JSON.parse(JSON.stringify(autoFindings))
      reportForm.findingsCount = autoFindings.length
    }
    const stData = assignmentLetterStore.assignmentLetterList.find(
      (st: any) => st.letterNumber === targetLetter
    )
    if (stData) {
      if (!reportForm.companyId && (stData as any).companyId) {
        reportForm.companyId = (stData as any).companyId
      }
      if (!reportForm.companyName && (stData as any).companyName) {
        reportForm.companyName = (stData as any).companyName
      }
    }
  }

  // An approved LHA is never updated from AOI changes: the saved status decides.
  const isEditingApprovedReport = () =>
    isEditing.value && !!editingId.value && isLhaApproved(reportList.value.find(r => r.id === editingId.value)?.status)

  const runAutoDetectFindings = async (mode: 'replace' | 'merge' = 'replace') => {
    if (isEditingApprovedReport()) {
      toast.showWarning(t('common.warning'), t('aoiApproval.finding.approvedLhaLocked'))
      return
    }
    const targetLetter = reportForm.assignmentLetterId || selectedAssignmentLetter.value
    if (!targetLetter) {
      toast.showWarning(t('common.warning'), t('auditFieldwork.messages.selectAssignmentLetter'))
      return
    }
    const detected = await fetchAutoFindings(targetLetter)
    if (detected.length === 0) {
      toast.showWarning(t('common.info'), t('toasts.auditResultReport.noNewFindings', { letter: targetLetter }))
      return
    }

    const current = cloneJson(reportForm.findings || [])
    const matched = new Map<number, FindingItem>()
    const used = new Set<number>()
    const added: FindingItem[] = []
    for (const d of cloneJson(detected)) {
      const i = findMatchingFinding(d, current, used)
      if (i < 0) {
        added.push(d)
        continue
      }
      used.add(i)
      matched.set(i, d)
    }

    // Keep the id and any user-entered rootCause/actionPlans of the finding being refreshed.
    const refresh = (old: FindingItem, d: FindingItem): FindingItem => {
      // Manually added findings are never rewritten.
      if (isManualFinding(old)) return old
      // merge only adds: just remember which AOI a legacy finding came from.
      if (mode === 'merge') return d.sourceCauseId && !old.sourceCauseId ? { ...old, sourceCauseId: d.sourceCauseId } : old
      const next: FindingItem = old.id ? { ...d, id: old.id } : { ...d }
      if ((old.rootCause || []).some(rootCauseHasContent)) next.rootCause = old.rootCause
      if ((old.actionPlans || []).some(actionPlanHasContent)) {
        next.actionPlans = old.actionPlans
        next.action = old.action ?? next.action
      }
      return next
    }

    let keptAoiCount = 0
    const result: FindingItem[] = []
    current.forEach((old, i) => {
      const d = matched.get(i)
      if (d) {
        result.push(refresh(old, d))
        return
      }
      // replace drops only stale fieldwork rows; manual, imported and AOI findings stay.
      if (mode === 'replace' && isFieldworkFinding(old)) return
      if (isAoiFinding(old) && !isManualFinding(old)) keptAoiCount++
      result.push(old)
    })
    reportForm.findings = [...result, ...added]
    reportForm.findingsCount = reportForm.findings.length
    // The toaster shows one toast at a time, so the notice about kept findings joins the success message.
    const filled = t('toasts.auditResultReport.findingsFilled', { count: detected.length })
    const kept = mode === 'replace' && keptAoiCount > 0 ? ` ${t('aoiApproval.finding.keptUnapproved', { count: keptAoiCount })}` : ''
    toast.showSuccess(t('toasts.auditResultReport.findingsFilledTitle'), `${filled}${kept}`)
  }

  // Actions
  const openModal = async () => {
    resetForm()
    isEditing.value = false
    editingId.value = null
    showModal.value = true

    if (selectedAssignmentLetter.value) {
      reportForm.assignmentLetterId = selectedAssignmentLetter.value
      const stData = assignmentLetterStore.assignmentLetterList.find(
        (st: any) => st.letterNumber === selectedAssignmentLetter.value
      )
      reportForm.reportNumber = generateReportNumber(reportForm.reportDate, stData?.auditTeam || 'SKAI')
      if (stData?.auditTitle) {
        reportForm.reportTitle = `Laporan Hasil Audit - ${stData.auditTitle}`
      } else {
        reportForm.reportTitle = `Laporan Hasil Audit - ${selectedAssignmentLetter.value}`
      }
      if (stData) {
        reportForm.companyId = (stData as any).companyId || ''
        reportForm.companyName = (stData as any).companyName || ''
      }
      await autoPopulateFindings(selectedAssignmentLetter.value)
    }
  }

  const closeModal = () => {
    showModal.value = false
  }

  const resetForm = () => {
    const defaultDate = new Date().toISOString().split('T')[0] as string
    formErrors.assignmentLetterId = ''
    Object.assign(reportForm, {
      reportNumber: generateReportNumber(defaultDate),
      // No default letter: without a selection the field stays empty and saveReport asks for one.
      assignmentLetterId: selectedAssignmentLetter.value || '',
      reportTitle: '',
      reportDate: defaultDate,
      status: 'Draft',
      findingsCount: 0,
      findings: [],
      companyId: '',
      companyName: '',
      signaturePlace: 'Jakarta',
      signatureDate: defaultDate,
      signatures: []
    })
  }

  const getTeamMembersForLetter = (targetLetter?: string): { name: string, role: string }[] => {
    const letter = targetLetter || reportForm.assignmentLetterId || selectedAssignmentLetter.value
    if (!letter) return []
    const st = assignmentLetterStore.assignmentLetterList.find(
      (s: any) => s.letterNumber === letter || s.id === letter
    )
    if (!st) return []
    const rawMembers = st.membersList || (st as any).members_list || []
    if (Array.isArray(rawMembers) && rawMembers.length > 0) {
      return rawMembers.map((m: any) => ({
        name: m.name || '',
        role: m.role || 'Member'
      })).filter((m: any) => m.name)
    }
    if (st.leader) {
      return [{ name: st.leader, role: 'Chairperson' }]
    }
    return []
  }

  const saveReport = async () => {
    // A report always belongs to an assignment letter. Editing keeps the report's
    // own letter (the field is disabled); creating may fall back to the page filter.
    const letter = String(reportForm.assignmentLetterId || (isEditing.value ? '' : selectedAssignmentLetter.value) || '').trim()
    if (!letter) {
      formErrors.assignmentLetterId = 'auditResultReport.form.assignmentLetterRequired'
      return
    }
    formErrors.assignmentLetterId = ''
    loading.value = true
    errorMsg.value = ''
    try {
      const baseUrl = getAuditServiceBaseUrl()
      if (!reportForm.reportNumber) {
        reportForm.reportNumber = generateReportNumber(reportForm.reportDate)
      }
      const payload: any = {
        assignmentLetterId: letter,
        reportTitle: reportForm.reportTitle,
        reportDate: reportForm.reportDate,
        report_date: reportForm.reportDate,
        reportNumber: reportForm.reportNumber,
        findingsCount: Number(reportForm.findings?.length || reportForm.findingsCount || 0),
        findings: (reportForm.findings || []).map(serializeFinding),
        status: reportForm.status
      }
      if (reportForm.companyId) {
        payload.companyId = reportForm.companyId
        payload.company_id = reportForm.companyId
      }
      if (reportForm.companyName) {
        payload.companyName = reportForm.companyName
        payload.company_name = reportForm.companyName
      }
      if (reportForm.signaturePlace) {
        payload.signaturePlace = reportForm.signaturePlace
        payload.signature_place = reportForm.signaturePlace
      }
      if (reportForm.signatureDate) {
        payload.signatureDate = reportForm.signatureDate
        payload.signature_date = reportForm.signatureDate
      }
      if (reportForm.signatures && reportForm.signatures.length > 0) {
        payload.signatures = reportForm.signatures.map(s => ({
          name: s.name,
          role: s.role || 'Member',
          signature: s.signature || '',
          signedAt: s.signedAt || new Date().toISOString()
        }))
      }
      // The backend creates one ATR per finding when the LHA becomes approved (Final).
      const previousStatus = isEditing.value && editingId.value
        ? reportList.value.find(r => r.id === editingId.value)?.status
        : undefined
      const becameApproved = isLhaApproved(reportForm.status) && !isLhaApproved(previousStatus)
      let savedId = isEditing.value ? editingId.value : null
      if (isEditing.value && editingId.value) {
        await $fetch(`${baseUrl}/audit-result-reports/${editingId.value}`, {
          method: 'PUT',
          body: payload
        })
      } else {
        const created: any = await $fetch(`${baseUrl}/audit-result-reports`, {
          method: 'POST',
          body: payload
        })
        savedId = created?.data?.id ?? created?.id ?? null
      }
      closeModal()
      await fetchReports()
      toast.showSuccess(t('toasts.auditResultReport.saved'))
      if (becameApproved && savedId) await notifyAtrsCreated(savedId)
    } catch (error: any) {
      console.error('Failed to save report:', error)
      const detail = extractErrorMessage(error, t('toasts.auditResultReport.saveFailed'))
      errorMsg.value = detail
      toast.showError(t('toasts.auditResultReport.saveFailed'), detail)
    } finally {
      loading.value = false
    }
  }

  /** After approval: tell the user how many ATRs were created, with a link to the ATR list filtered by this LHA. */
  const notifyAtrsCreated = async (reportId: string) => {
    const count = await useActionTakenReportStore().countForLha(reportId)
    if (count === null) {
      toast.showInfo(t('auditResultReport.followUp.createdUnknownTitle'), t('auditResultReport.followUp.createdUnknown'))
      return
    }
    if (count === 0) {
      toast.showWarning(t('auditResultReport.followUp.noneTitle'), t('auditResultReport.followUp.none'))
      return
    }
    toast.add({
      title: t('auditResultReport.followUp.createdTitle', { count }),
      description: t('auditResultReport.followUp.created'),
      color: 'success',
      icon: 'i-lucide-check-circle-2',
      actions: [{
        label: t('auditResultReport.followUp.view', { count }),
        color: 'neutral',
        variant: 'outline',
        onClick: () => { navigateTo(`/action-taken-report?lha=${encodeURIComponent(reportId)}`) }
      }]
    })
  }

  const editReport = (report: AuditResultReport) => {
    formErrors.assignmentLetterId = ''
    Object.assign(reportForm, {
      ...report,
      reportNumber: report.reportNumber || (report as any).report_number || generateReportNumber(report.reportDate),
      companyId: report.companyId || '',
      companyName: report.companyName || '',
      signaturePlace: report.signaturePlace || (report as any).signature_place || 'Jakarta',
      signatureDate: report.signatureDate || (report as any).signature_date || report.reportDate,
      signatures: report.signatures ? JSON.parse(JSON.stringify(report.signatures)) : [],
      findings: report.findings ? JSON.parse(JSON.stringify(report.findings)) : []
    })
    isEditing.value = true
    editingId.value = report.id
    showModal.value = true
  }

  const deleteReport = async (id: string) => {
    if (!await useGlobalModalStore().confirmDelete({ description: 'Are you sure you want to delete this report?' })) return
    loading.value = true
    errorMsg.value = ''
    try {
      const baseUrl = getAuditServiceBaseUrl()
      await $fetch(`${baseUrl}/audit-result-reports/${id}`, {
        method: 'DELETE'
      })
      await fetchReports()
      toast.showSuccess(t('toasts.auditResultReport.deleted'))
    } catch (error: any) {
      console.error('Failed to delete report:', error)
      const detail = extractErrorMessage(error, t('toasts.auditResultReport.deleteFailed'))
      errorMsg.value = detail
      toast.showError(t('toasts.auditResultReport.deleteFailed'), detail)
    } finally {
      loading.value = false
    }
  }

  const downloadDocx = async (id: string, reportNumber: string) => {
    try {
      const baseUrl = getAuditServiceBaseUrl()
      const blob = await $fetch<Blob>(`${baseUrl}/audit-result-reports/${id}/download-docx`, {
        method: 'GET',
        responseType: 'blob'
      })
      const url = window.URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      const cleanNum = (reportNumber || 'LHA').replace(/[\/\s]/g, '_')
      a.download = `LHA_${cleanNum}.docx`
      document.body.appendChild(a)
      a.click()
      document.body.removeChild(a)
      window.URL.revokeObjectURL(url)
    } catch (err: any) {
      console.error('Failed to download docx:', err)
      const detail = extractErrorMessage(err, t('toasts.auditResultReport.wordDownloadFailed'))
      toast.showError(t('toasts.auditResultReport.wordDownloadFailed'), detail)
    }
  }

  const syncExecutiveSummaryField = async (reportNumber: string, narrative: string, findingsCount?: number) => {
    const normTarget = normalizeReportNumber(reportNumber)
    const found = reportList.value.find((r) => {
      const num = r.reportNumber || (r as any).report_number
      return num === reportNumber || normalizeReportNumber(num) === normTarget
    })
    if (found) {
      found.executiveSummary = narrative
      if (typeof findingsCount === 'number' && findingsCount > 0) {
        found.findingsCount = findingsCount
      }
      try {
        const baseUrl = getAuditServiceBaseUrl()
        await $fetch(`${baseUrl}/audit-result-reports/${found.id}`, {
          method: 'PUT',
          body: {
            executive_summary: narrative,
            findingsCount: found.findingsCount
          }
        })
      } catch (e) {
        console.warn('Silent sync to backend failed:', e)
      }
    }
  }

  const clearExecutiveSummaryField = async (reportNumber: string) => {
    const normTarget = normalizeReportNumber(reportNumber)
    const found = reportList.value.find((r) => {
      const num = r.reportNumber || (r as any).report_number
      return num === reportNumber || normalizeReportNumber(num) === normTarget
    })
    if (found) {
      found.executiveSummary = ''
      try {
        const baseUrl = getAuditServiceBaseUrl()
        await $fetch(`${baseUrl}/audit-result-reports/${found.id}`, {
          method: 'PUT',
          body: {
            executive_summary: ''
          }
        })
      } catch (e) {
        console.warn('Silent clear executive summary failed:', e)
      }
    }
  }

  return {
    selectedAssignmentLetter,
    reportList,
    showModal,
    isEditing,
    editingId,
    reportForm,
    formErrors,
    publishedAssignmentLetters,
    filteredReports,
    hasSelectedAssignmentLetter,
    openModal,
    closeModal,
    saveReport,
    editReport,
    deleteReport,
    downloadDocx,
    syncExecutiveSummaryField,
    clearExecutiveSummaryField,
    notifyAtrsCreated,
    loading,
    errorMsg,
    fetchReports,
    recentFindings,
    recentFindingsLoading,
    recentFindingsError,
    fetchRecentFindings,
    isAutoDetecting,
    fetchAutoFindings,
    getLocalAutoFindings,
    runAutoDetectFindings,
    autoPopulateFindings,
    generateReportNumber,
    normalizeReportNumber,
    getTeamMembersForLetter,
    resetForm
  }
})
