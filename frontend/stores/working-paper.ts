import { defineStore } from 'pinia'
import { reactive, ref, computed, watch } from 'vue'
import type {
  WorkingPaperHeaderForm, WorkingPaperRiskForm, WorkingPaperSampleForm,
  WorkingPaperCauseForm, WorkingPaperPlanForm, SampleItem, WorkingPaperHeader,
  WorkingPaperRisk,
  WorkingPaperSample,
  WorkingPaperCause,
  WorkingPaperPlan,
  AssignmentLetter,
  AoiEvidence,
  AoiEvidenceKind
} from '~/types/audit'
import { ROOT_CAUSE_METHOD_OPTIONS, TEST_RESULT_OPTIONS } from '~/types/audit'
import type { Employee, JobRole } from '~/types/master'
import { useEmployeeApi } from '~/composables/useEmployeeApi'
import { useJobRoleApi } from '~/composables/useJobRoleApi'
import {
  APPROVER_POSITION_TYPES, PIC_POSITION_TYPES, aoiUrl, canSubmitAoi, deleteAoiEvidence,
  employeeOptionsByPosition, isAoiApproved, isAoiLocked, matchEmployeeCode, uploadAoiEvidence
} from '~/utils/aoiApproval'
import { useAuditFieldworkStore } from './audit-fieldwork'
import { useGlobalModalStore } from './global-modal'
import { useAssignmentLetterStore } from './assignment-letter'
import { useLocationStore } from './location'
import { useRiskProfileStore, riskLevelConfig } from './risk-profile'
import { useToastNotification } from '~/components/shared/ToastNotification.vue'
import { RiskLevel, RiskTaxonomy } from '../types/risk'
import { extractErrorMessage } from '~/utils/error'
import { resolveAuditPurposeText } from '~/utils/workingPaperAuditPurpose'
import { getAuditServiceBaseUrl } from '~/composables/useApiUrl'
import { toTestResult, toTestResultBoolean } from '~/utils/sampleTestResult'
import type { StepperItem } from '@nuxt/ui'
import { useI18n } from '~/composables/useI18n'

import { z } from 'zod'

export const headerSchema = z.object({
  assignmentLetterId: z.string().min(1, 'Required'),
  businessProcess: z.string().min(1, 'Required'),
  periodStart: z.string().min(1, 'Required'),
  periodEnd: z.string().min(1, 'Required'),
  location: z.string().min(1, 'Required')
})

export const riskSchema = z.object({
  risk: z.string().min(1, 'Required'),
  taxonomy: z.string().min(1, 'Required'),
  riskLevel: z.string().min(1, 'Required'),
  controlDescription: z.string().min(1, 'Required')
})

export const sampleSchema = z.object({
  population: z.union([z.string().min(1, 'Required'), z.number().min(1, 'Required')]),
  sampleSize: z.coerce.number().min(1, 'Required'),
  conclusion: z.string().min(1, 'Required')
})

export const causeSchema = z.object({
  condition: z.string().min(1, 'Required').max(200, 'Maximum 200 characters'),
  criteria: z.string().min(1, 'Required'),
  impact: z.string().min(1, 'Required')
})

export const planSchema = z.object({
  recommendation: z.string().min(1, 'Required'),
  response: z.string().min(1, 'Required'),
  actionDescription: z.string().min(1, 'Required'),
  pic: z.string().min(1, 'Required'),
  periodAction: z.string().min(1, 'Required')
})

export const useWorkingPaperStore = defineStore('working-paper', () => {
  const { t } = useI18n()
  const fieldworkStore = useAuditFieldworkStore()
  const assignmentLetterStore = useAssignmentLetterStore()
  const locationStore = useLocationStore()
  const riskProfileStore = useRiskProfileStore()
  const toast = useToastNotification()

  // Fungsi untuk mendapatkan daftar anggota yang tersedia untuk baris tertentu
  const getAvailableMembers = (currentIndex: number) => {
    // 1. Ambil semua nama yang sudah dipilih di baris-baris LAIN
    const selectedNames = headerForm.teamMembers
      .filter((_, index) => index !== currentIndex) // Kecualikan baris yang sedang aktif
      .map(member => member.name)
      .filter(name => !!name) // Hanya ambil yang sudah ada isinya

    // 2. Filter master list PIC agar tidak menyertakan nama yang sudah dipilih di baris lain
    return options.pic.filter(pic => !selectedNames.includes(pic))
  }

  const isDateError = computed(() => {
    // Jika salah satu tanggal belum diisi, jangan anggap error dulu
    if (!headerForm.periodStart || !headerForm.periodEnd) return false

    const start = new Date(headerForm.periodStart)
    const end = new Date(headerForm.periodEnd)

    // Return true jika tanggal akhir LEBIH KECIL dari tanggal mulai
    return end < start
  })

  // Opsional: Pesan error dinamis
  const dateErrorMessage = computed(() => {
    return isDateError.value ? t('workingPaper.common.dateError') : false
  })

  // Tabs Configuration
  const tabs = computed(() => [
    { label: t('workingPaper.index.steps.header.title'), slot: 'f01', icon: 'i-heroicons-document-text' },
    { label: t('workingPaper.index.steps.riskProfile.title'), slot: 'f02', icon: 'i-heroicons-shield-exclamation' },
    { label: t('workingPaper.index.steps.testSample.title'), slot: 'f03', icon: 'i-heroicons-table-cells' },
    { label: t('workingPaper.index.steps.aoiRca.title'), slot: 'f04', icon: 'i-heroicons-magnifying-glass-circle' }
  ])

  const workingItems = computed(() => [
    {
      slot: 'f01' as const,
      title: t('workingPaper.index.steps.header.title'),
      description: t('workingPaper.index.steps.header.description'),
      icon: 'i-lucide-house'
    }, {
      slot: 'f02' as const,
      title: t('workingPaper.index.steps.riskProfile.title'),
      description: t('workingPaper.index.steps.riskProfile.description'),
      icon: 'i-lucide-shield'
    }, {
      slot: 'f03' as const,
      title: t('workingPaper.index.steps.testSample.title'),
      description: t('workingPaper.index.steps.testSample.description'),
      icon: 'i-lucide-table'
    }, {
      slot: 'f04' as const,
      title: t('workingPaper.index.steps.aoiRca.title'),
      description: t('workingPaper.index.steps.aoiRca.description'),
      icon: 'i-lucide-file-search'
    }
  ] satisfies StepperItem[])

  const columnsF01 = computed(() => [
    {
      key: 'businessProcess',
      accessorKey: 'businessProcess',
      header: t('workingPaper.columns.businessProcess'),
      class: 'w-80 min-w-[240px] max-w-sm !whitespace-normal break-words',
      tdClass: '!whitespace-normal break-words'
    },
    { key: 'period', accessorKey: 'period', header: t('workingPaper.columns.period'), class: 'w-40 min-w-[130px] whitespace-nowrap' },
    { key: 'location', accessorKey: 'location', header: t('workingPaper.columns.location'), class: 'w-44 min-w-[140px]' },
    { key: 'teamMembers', accessorKey: 'teamMembers', header: t('workingPaper.columns.team'), class: 'w-48 min-w-[160px]' },
    { key: 'actions', accessorKey: 'actions', header: t('workingPaper.columns.actions'), class: 'w-24 min-w-[90px] whitespace-nowrap text-center' }
  ])

  const columnsF02 = computed(() => [
    {
      key: 'risk',
      accessorKey: 'risk',
      header: t('workingPaper.columns.risk'),
      class: 'w-80 min-w-[240px] max-w-sm !whitespace-normal break-words',
      tdClass: '!whitespace-normal break-words'
    },
    { key: 'taxonomy', accessorKey: 'taxonomy', header: t('workingPaper.columns.riskCategory'), class: 'w-44 min-w-[140px]' },
    { key: 'riskLevel', accessorKey: 'riskLevel', header: t('workingPaper.columns.riskLevel'), class: 'w-36 min-w-[120px]' },
    {
      key: 'controlDescription',
      accessorKey: 'controlDescription',
      header: t('workingPaper.columns.controlDescription'),
      class: 'w-80 min-w-[240px] max-w-sm !whitespace-normal break-words',
      tdClass: '!whitespace-normal break-words'
    },
    { key: 'actions', accessorKey: 'actions', header: t('workingPaper.columns.actions'), class: 'w-24 min-w-[90px] whitespace-nowrap text-center' }
  ])

  const columnsF03 = computed(() => [
    { key: 'population', accessorKey: 'population', header: t('workingPaper.columns.population'), class: 'w-48 min-w-[140px] whitespace-normal break-words', tdClass: '!whitespace-normal break-words' },
    { key: 'sampleSize', accessorKey: 'sampleSize', header: t('workingPaper.columns.sampleSize'), class: 'w-36 min-w-[120px]' },
    { key: 'samples', accessorKey: 'samples', header: t('workingPaper.columns.sampleList'), class: 'min-w-[260px]' },
    {
      key: 'conclusion',
      accessorKey: 'conclusion',
      header: t('workingPaper.columns.conclusion'),
      class: 'w-80 min-w-[240px] max-w-sm !whitespace-normal break-words',
      tdClass: '!whitespace-normal break-words'
    },
    { key: 'actions', accessorKey: 'actions', header: t('workingPaper.columns.actions'), class: 'w-24 min-w-[90px] whitespace-nowrap text-center' }
  ])

  const columnsF04 = computed(() => [
    {
      key: 'condition',
      accessorKey: 'condition',
      header: t('workingPaper.columns.condition'),
      class: 'w-72 min-w-[220px] max-w-sm !whitespace-normal break-words',
      tdClass: '!whitespace-normal break-words'
    },
    { key: 'riskLevel', accessorKey: 'riskLevel', header: t('workingPaper.causeForm.riskLevel'), class: 'w-32 min-w-[110px]' },
    {
      key: 'criteria',
      accessorKey: 'criteria',
      header: t('workingPaper.columns.criteria'),
      class: 'w-64 min-w-[200px] max-w-sm !whitespace-normal break-words',
      tdClass: '!whitespace-normal break-words'
    },
    { key: 'impact', accessorKey: 'impact', header: t('workingPaper.columns.impact'), class: 'w-52 min-w-[160px]' },
    { key: 'rootCause', accessorKey: 'rootCause', header: t('workingPaper.columns.rootCause'), class: 'min-w-[200px]' },
    { key: 'recommendations', accessorKey: 'recommendations', header: t('workingPaper.causeForm.recommendations'), class: 'min-w-[200px]' },
    { key: 'actionPlan', accessorKey: 'actionPlan', header: t('workingPaper.causeForm.actionPlan'), class: 'min-w-[200px]' },
    { key: 'pic', accessorKey: 'pic', header: t('workingPaper.columns.pic'), class: 'w-44 min-w-[140px]' },
    { key: 'evidenceFile', accessorKey: 'evidenceFile', header: t('workingPaper.columns.evidenceDocument'), class: 'w-48 min-w-[160px]' },
    { key: 'approvalStatus', accessorKey: 'approvalStatus', header: t('aoiApproval.columns.status'), class: 'w-48 min-w-[160px]' },
    { key: 'actions', accessorKey: 'actions', header: t('workingPaper.columns.actions'), class: 'w-24 min-w-[90px] whitespace-nowrap text-center' }
  ])

  const columnsF05 = computed(() => [
    {
      key: 'recommendation',
      accessorKey: 'recommendation',
      header: t('workingPaper.columns.recommendation'),
      class: 'w-80 min-w-[240px] max-w-sm !whitespace-normal break-words',
      tdClass: '!whitespace-normal break-words'
    },
    {
      key: 'response',
      accessorKey: 'response',
      header: t('workingPaper.columns.auditeeResponse'),
      class: 'w-80 min-w-[240px] max-w-sm !whitespace-normal break-words',
      tdClass: '!whitespace-normal break-words'
    },
    { key: 'actionDescription', accessorKey: 'actionDescription', header: t('workingPaper.columns.description'), class: 'w-56 min-w-[180px]' },
    { key: 'pic', accessorKey: 'pic', header: t('workingPaper.columns.pic'), class: 'w-40 min-w-[130px]' },
    { key: 'periodAction', accessorKey: 'periodAction', header: t('workingPaper.columns.completionTarget'), class: 'w-40 min-w-[130px] whitespace-nowrap' },
    { key: 'actions', accessorKey: 'actions', header: t('workingPaper.columns.actions'), class: 'w-24 min-w-[90px] whitespace-nowrap text-center' }
  ])
  // --- STATE ---
  const headerForm = reactive<WorkingPaperHeaderForm>({
    assignmentLetterId: '',
    auditPurpose: '',
    businessProcess: '',
    periodStart: '',
    periodEnd: '',
    location: '',
    teamMembers: [],
    activities: [
      { id: Date.now(), name: '' }
    ]
  })

  const findAssignmentLetter = (letterNumberOrId: string) => {
    const trimmed = String(letterNumberOrId || '').trim()
    if (!trimmed) return undefined
    return assignmentLetterStore.assignmentLetterList.find(
      l => l.letterNumber === trimmed || l.id === trimmed
    )
  }

  // The Assignment Letter form edits its "Audit Purpose" as `purposeList`;
  // only seeded letters carry the single `auditPurpose` string, so letters
  // created in the UI need the list as a fallback. One purpose per line.
  const resolveAuditPurpose = (letter: AssignmentLetter): string =>
    resolveAuditPurposeText(letter)

  const toTeamMembers = (letter: AssignmentLetter) =>
    Array.isArray(letter.membersList)
      ? letter.membersList.map((m, idx) => ({
        id: Date.now() + idx,
        name: m.name || '',
        role: m.role || 'Member'
      }))
      : []

  const syncFromAssignmentLetter = (letterNumberOrId: string) => {
    if (!letterNumberOrId) {
      headerForm.auditPurpose = ''
      headerForm.teamMembers = []
      return
    }

    const letter = findAssignmentLetter(letterNumberOrId)
    if (letter) {
      headerForm.auditPurpose = resolveAuditPurpose(letter)
      headerForm.teamMembers = toTeamMembers(letter)
    }
  }

  // Used when editing a saved working paper: its own values win, the letter
  // only fills what was saved empty.
  const fillBlanksFromAssignmentLetter = () => {
    const letter = findAssignmentLetter(headerForm.assignmentLetterId)
    if (!letter) return
    if (!headerForm.auditPurpose) {
      headerForm.auditPurpose = resolveAuditPurpose(letter)
    }
    if (!headerForm.teamMembers?.length) {
      headerForm.teamMembers = toTeamMembers(letter)
    }
  }

  // Synchronous so it runs at the moment the letter changes. A deferred run
  // would fire after handleEditF01 has loaded the saved values and overwrite them.
  watch(
    () => headerForm.assignmentLetterId,
    (newVal) => {
      if (newVal) {
        syncFromAssignmentLetter(newVal)
      }
    },
    { flush: 'sync' }
  )

  const selectedAssignmentLetter = computed({
    get: () => headerForm.assignmentLetterId,
    set: (val: string) => {
      headerForm.assignmentLetterId = val
    }
  })

  const riskForm = reactive<WorkingPaperRiskForm>({
    risk: '',
    taxonomy: '' as any,
    riskLevel: '' as any,
    controlDescription: ''
  })

  const sampleForm = reactive<WorkingPaperSampleForm>({
    population: '',
    sampleSize: undefined,
    samples: [
      {
        id: Date.now(),
        fieldworkDocument: '',
        document: '',
        step1: '',
        l1: undefined,
        step2: '',
        l2: undefined,
        step3: '',
        l3: undefined
      }
    ],
    conclusion: ''
  })

  const causeForm = reactive<WorkingPaperCauseForm>({
    condition: '',
    riskEvent: '',
    cause: '',
    riskLevel: '',
    mitigationPlanOption: '',
    criteria: '',
    impact: '',
    rootCause: [
      { id: Date.now(), method: 'People', w1: '', w2: '', w3: '' }
    ],
    recommendations: [],
    auditeeResponse: '',
    actionPlan: '',
    targetDate: '',
    actionEvidence: '',
    pic: '',
    finalApprover: '',
    picEmployeeCode: '',
    finalApproverEmployeeCode: ''
  })

  // F-04 evidence: files chosen but not uploaded yet (uploaded after the AOI is saved),
  // files already on the server, and the legacy file name of old rows.
  const pendingConditionFiles = ref<File[]>([])
  const pendingActionFiles = ref<File[]>([])
  const causeEvidences = ref<AoiEvidence[]>([])
  const legacyEvidenceFile = ref('')
  const savingF04 = ref(false)

  const resetCauseEvidence = () => {
    pendingConditionFiles.value = []
    pendingActionFiles.value = []
    causeEvidences.value = []
    legacyEvidenceFile.value = ''
  }

  const planForm = reactive<WorkingPaperPlanForm>({
    recommendation: '',
    response: '',
    actionDescription: '',
    pic: '',
    periodAction: ''
  })

  const dataF01 = ref<WorkingPaperHeader[]>([])
  const dataF02 = ref<WorkingPaperRisk[]>([])
  const dataF03 = ref<WorkingPaperSample[]>([])
  const dataF04 = ref<WorkingPaperCause[]>([])
  const dataF05 = ref<WorkingPaperPlan[]>([])

  // Master Data Karyawan (Employee Management Sync for Action Plan PIC)
  const employees = ref<Employee[]>([])
  const employeesLoading = ref(false)
  const employeesLoaded = ref(false)
  const employeesError = ref('')

  const resolveEmployeeOption = (val?: string): string => {
    if (!val) return ''
    const match = employees.value.find(
      e => e.id === val || e.employee_code === val || e.full_name === val || `${e.full_name} (${e.employee_code})` === val
    )
    if (match) {
      return match.employee_code ? `${match.full_name} (${match.employee_code})` : match.full_name
    }
    return val
  }

  const formatEmployeeName = (value?: string): string => {
    if (!value) return '-'
    const found = employees.value.find(
      e => e.id === value || e.employee_code === value || e.full_name === value
    )
    if (found) {
      return found.employee_code ? `${found.full_name} (${found.employee_code})` : found.full_name
    }
    return value
  }

  const fetchEmployees = async (force = false) => {
    if (employeesLoaded.value && !force) return
    if (employeesLoading.value) return
    employeesLoading.value = true
    employeesError.value = ''
    try {
      const api = useEmployeeApi()
      const list = await api.getAllEmployees()
      employees.value = (Array.isArray(list) ? list : [])
        .filter(e => e?.full_name && e.is_active !== false)
        .sort((a, b) => a.full_name.localeCompare(b.full_name, 'id', { sensitivity: 'base' }))
      employeesLoaded.value = true

      if (planForm.pic) {
        planForm.pic = resolveEmployeeOption(planForm.pic)
      }
      resolveCauseAssignees()
    } catch (error: any) {
      console.error('Failed to fetch employees for working paper action plan:', error)
      employeesError.value = extractErrorMessage(error, 'Gagal memuat data karyawan.')
      if (!employeesLoaded.value) {
        employees.value = []
      }
    } finally {
      employeesLoading.value = false
    }
  }

  const picOptions = computed(() => {
    const list = employees.value.map(e => e.employee_code ? `${e.full_name} (${e.employee_code})` : e.full_name)
    if (planForm.pic && !list.includes(planForm.pic)) {
      list.unshift(planForm.pic)
    }
    return list
  })

  // F-04 PIC / Final Approver: chosen from the position-filtered list only (no typed names).
  const jobRoles = ref<JobRole[]>([])
  const jobRolesLoading = ref(false)

  const causePicOptions = computed(() => employeeOptionsByPosition(employees.value, jobRoles.value, PIC_POSITION_TYPES))
  const finalApproverOptions = computed(() => employeeOptionsByPosition(employees.value, jobRoles.value, APPROVER_POSITION_TYPES))

  // Old rows hold only a typed name: select it when it names exactly one eligible person.
  // Otherwise the text stays as it is and the form asks for a new selection.
  const resolveCauseAssignees = () => {
    if (!causeForm.picEmployeeCode) {
      causeForm.picEmployeeCode = matchEmployeeCode(causeForm.pic, causePicOptions.value)
    }
    if (!causeForm.finalApproverEmployeeCode) {
      causeForm.finalApproverEmployeeCode = matchEmployeeCode(causeForm.finalApprover, finalApproverOptions.value)
    }
  }

  const fetchJobRoles = async () => {
    if (jobRoles.value.length || jobRolesLoading.value) return
    jobRolesLoading.value = true
    try {
      jobRoles.value = await useJobRoleApi().getAllJobRoles()
      resolveCauseAssignees()
    } finally {
      jobRolesLoading.value = false
    }
  }

  const selectCausePic = (code: string) => {
    causeForm.picEmployeeCode = code || ''
    causeForm.pic = causePicOptions.value.find(o => o.value === code)?.label || ''
  }

  const selectFinalApprover = (code: string) => {
    causeForm.finalApproverEmployeeCode = code || ''
    causeForm.finalApprover = finalApproverOptions.value.find(o => o.value === code)?.label || ''
  }

  const loading = ref(false)
  const errorMsg = ref('')

  const extractItems = (res: any) => {
    if (res?.items && Array.isArray(res.items)) return res.items
    if (res?.data?.items && Array.isArray(res.data.items)) return res.data.items
    if (Array.isArray(res?.data)) return res.data
    if (Array.isArray(res)) return res
    return []
  }

  const fetchAllData = async () => {
    loading.value = true
    errorMsg.value = ''
    try {
      if (assignmentLetterStore.assignmentLetterList.length <= 3) {
        assignmentLetterStore.fetchAssignmentLetters().catch(() => { })
      }
      if (locationStore.locations.length === 0) {
        locationStore.fetchLocations().catch(() => { })
      }
      if (riskProfileStore.rawRisks.length === 0) {
        riskProfileStore.fetchRisks().catch(() => { })
        riskProfileStore.fetchBranches().catch(() => { })
      }
      const baseUrl = getAuditServiceBaseUrl()

      const resF01: any = await $fetch(`${baseUrl}/working-papers/headers`, { method: 'GET' })
      dataF01.value = extractItems(resF01)

      const resF02: any = await $fetch(`${baseUrl}/working-papers/risks`, { method: 'GET' })
      dataF02.value = extractItems(resF02)

      const resF03: any = await $fetch(`${baseUrl}/working-papers/samples`, { method: 'GET' })
      dataF03.value = extractItems(resF03)

      const resF04: any = await $fetch(`${baseUrl}/working-papers/causes`, { method: 'GET' })
      dataF04.value = extractItems(resF04)

      const resF05: any = await $fetch(`${baseUrl}/working-papers/plans`, { method: 'GET' })
      dataF05.value = extractItems(resF05)
      fetchEmployees().catch(() => { })
    } catch (error) {
      console.error('Failed to fetch working papers:', error)
      errorMsg.value = extractErrorMessage(error, t('workingPaper.messages.loadFailed'))
    } finally {
      loading.value = false
    }
  }

  // Every table is scoped to the assignment letter selected in Audit Fieldwork,
  // and stays empty until one is selected. The tables carry no assignment
  // letter column, so an unscoped list would mix rows from different letters
  // with no way to tell them apart.
  const byLetter = <T>(list: T[], letterOf: (row: T) => string | undefined): T[] => {
    const letter = fieldworkStore.selectedAssignmentLetter
    if (!letter) return []
    return list.filter(row => letterOf(row) === letter)
  }
  const childLetter = (row: any) => row.workingPaperId || row.assignmentLetterId
  const hasAssignmentLetter = computed(() => !!fieldworkStore.selectedAssignmentLetter)

  const filteredDataF01 = computed(() => byLetter(dataF01.value, wp => wp.assignmentLetterId))
  const filteredDataF02 = computed(() => byLetter(dataF02.value, childLetter))
  const filteredDataF03 = computed(() => byLetter(dataF03.value, childLetter))
  const filteredDataF04 = computed(() => byLetter(dataF04.value, childLetter))
  const filteredDataF05 = computed(() => byLetter(dataF05.value, childLetter))

  const isEditingF01 = ref(false)
  const isEditingF02 = ref(false)
  const isEditingF03 = ref(false)
  const isEditingF04 = ref(false)
  const isEditingF05 = ref(false)
  const editingIdF01 = ref<string | null>(null)
  const editingIdF02 = ref<string | null>(null)
  const editingIdF03 = ref<string | null>(null)
  const editingIdF04 = ref<string | null>(null)
  const editingIdF05 = ref<string | null>(null)
  const showModalF01 = ref(false)
  const showModalF02 = ref(false)
  const showModalF03 = ref(false)
  const showModalF04 = ref(false)
  const showModalF05 = ref(false)
  const activeHeaderLocation = computed(() => {
    const selectedLetter = fieldworkStore.selectedAssignmentLetter
    if (selectedLetter) {
      const saved = filteredDataF01.value.find((h: any) => h.location?.trim())
      if (saved?.location?.trim()) {
        return saved.location.trim()
      }
    }
    if (headerForm.location?.trim()) {
      return headerForm.location.trim()
    }
    return ''
  })

  const crpRisksPool = computed(() => {
    const raw = riskProfileStore.rawRisks || []
    const assessed = riskProfileStore.risks || []
    if (raw.length === 0) return assessed
    return raw.map((r: any) => {
      const found = assessed.find((a: any) => String(a.id) === String(r.id))
      return found || r
    })
  })

  const isRiskMatchingLocation = (risk: any, locationStr: string): boolean => {
    if (!locationStr) return true
    const targetLoc = locationStr.trim().toLowerCase()

    // 1. Direct branch string match
    if (risk.branch && risk.branch.trim().toLowerCase() === targetLoc) {
      return true
    }

    // 2. Location ID matching via locationStore or riskProfileStore
    const locId = risk.location_id || ((riskProfileStore as any).riskLocationId && (riskProfileStore as any).riskLocationId(risk))
    if (locId) {
      const locObj = locationStore.locations.find((l: any) => String(l.id) === String(locId))
        || (riskProfileStore as any).masterLocations?.find((l: any) => String(l.id) === String(locId))
      if (locObj && locObj.name?.trim().toLowerCase() === targetLoc) {
        return true
      }
    }

    // 3. Check if targetLoc corresponds to a master location ID
    const targetMasterLoc = locationStore.locations.find((l: any) => l.name?.trim().toLowerCase() === targetLoc)
      || (riskProfileStore as any).masterLocations?.find((l: any) => l.name?.trim().toLowerCase() === targetLoc)
    if (targetMasterLoc && locId && String(targetMasterLoc.id) === String(locId)) {
      return true
    }

    return false
  }

  const resolveRiskLevel = (r: any): string => {
    if (!r) return 'Low'
    if (r.likelihood && r.impact) {
      const lvl = riskProfileStore.getRiskLevel(Number(r.likelihood), Number(r.impact))
      return riskLevelConfig[lvl]?.label || 'Low'
    }
    if (r.riskLevel) {
      const raw = String(r.riskLevel).toLowerCase()
      for (const [key, cfg] of Object.entries(riskLevelConfig)) {
        if (key.toLowerCase() === raw || cfg.label.toLowerCase() === raw) {
          return cfg.label
        }
      }
      return r.riskLevel
    }
    return 'Low'
  }

  const onRiskSelect = (riskName?: string) => {
    const name = (riskName || riskForm.risk || '').trim()
    if (!name) return

    const pool = crpRisksPool.value
    let matched = pool.find((r: any) => r.name === name)
    if (!matched) {
      matched = pool.find((r: any) => r.name?.toLowerCase().trim() === name.toLowerCase())
    }

    if (matched) {
      if (matched.category) {
        riskForm.taxonomy = matched.category
      }
      riskForm.riskLevel = resolveRiskLevel(matched) as RiskLevel
    }
  }

  watch(
    () => riskForm.risk,
    (newVal) => {
      if (newVal) {
        onRiskSelect(newVal)
      }
    }
  )

  const closeModalF01 = () => showModalF01.value = false

  // The page opens the header modal on mount (?action=create / edit) while the
  // assignment letters may still be loading; fill the blanks once they arrive.
  watch(
    () => assignmentLetterStore.assignmentLetterList,
    () => {
      if (showModalF01.value) fillBlanksFromAssignmentLetter()
    }
  )
  const closeModalF02 = () => showModalF02.value = false
  const closeModalF03 = () => showModalF03.value = false
  const closeModalF04 = () => showModalF04.value = false
  const closeModalF05 = () => showModalF05.value = false

  const addF01 = async (headerForm: WorkingPaperHeaderForm) => {
    const auditPeriod = `${headerForm.periodStart} s/d ${headerForm.periodEnd}`
    const newHeader = {
      assignmentLetterId: headerForm.assignmentLetterId,
      auditPurpose: headerForm.auditPurpose,
      businessProcess: headerForm.businessProcess,
      period: auditPeriod,
      location: headerForm.location,
      teamMembers: headerForm.teamMembers,
      activities: headerForm.activities
    }
    const baseUrl = getAuditServiceBaseUrl()
    await $fetch(`${baseUrl}/working-papers/headers`, {
      method: 'POST',
      body: newHeader
    })
    await fetchAllData()
  }

  const updateF01 = async (id: string, updatedHeaderData: WorkingPaperHeaderForm) => {
    const auditPeriod = `${updatedHeaderData.periodStart} s/d ${updatedHeaderData.periodEnd}`
    const payload = {
      assignmentLetterId: updatedHeaderData.assignmentLetterId,
      auditPurpose: updatedHeaderData.auditPurpose,
      businessProcess: updatedHeaderData.businessProcess,
      period: auditPeriod,
      location: updatedHeaderData.location,
      teamMembers: updatedHeaderData.teamMembers,
      activities: updatedHeaderData.activities
    }
    const baseUrl = getAuditServiceBaseUrl()
    await $fetch(`${baseUrl}/working-papers/headers/${id}`, {
      method: 'PUT',
      body: payload
    })
    await fetchAllData()
  }

  const deleteF01 = async (id: string) => {
    if (await useGlobalModalStore().confirmDelete({ description: t('workingPaper.messages.deleteConfirm') })) {
      try {
        const baseUrl = getAuditServiceBaseUrl()
        await $fetch(`${baseUrl}/working-papers/headers/${id}`, {
          method: 'DELETE'
        })
        await fetchAllData()
        toast.showSuccess(t('workingPaper.messages.headerDeleted'))
      } catch (error: any) {
        const detail = extractErrorMessage(error, t('workingPaper.messages.deleteFailed'))
        toast.showError(t('workingPaper.messages.deleteFailed'), detail)
      }
    }
  }

  const openModalF01 = () => {
    isEditingF01.value = false
    editingIdF01.value = null

    if (locationStore.locations.length === 0) {
      locationStore.fetchLocations().catch(() => { })
    }

    // The form has no assignment letter field: a new working paper always
    // belongs to the letter selected in Audit Fieldwork. Without one there is
    // nothing to attach it to, so refuse rather than guess.
    const initialLetter = fieldworkStore.selectedAssignmentLetter
    if (!initialLetter) {
      toast.showWarning(t('workingPaper.index.noAssignmentLetter'), t('workingPaper.index.selectLetterFirst'))
      return
    }

    // Reset Form
    Object.assign(headerForm, {
      assignmentLetterId: initialLetter,
      auditPurpose: '',
      businessProcess: '',
      periodStart: '',
      periodEnd: '',
      location: '',
      teamMembers: [],
      activities: [
        { id: Date.now(), name: '' }
      ]
    })

    syncFromAssignmentLetter(initialLetter)

    showModalF01.value = true
  }

  const handleSubmitF01 = async () => {
    try {
      if (isEditingF01.value && editingIdF01.value) {
        await updateF01(editingIdF01.value, { ...headerForm })
        toast.success(t('workingPaper.messages.headerUpdated'))
      } else {
        await addF01({ ...headerForm })
        toast.showSuccess(t('workingPaper.messages.headerSaved'))
      }
      closeModalF01()
    } catch (error: any) {
      const detail = extractErrorMessage(error, t('workingPaper.messages.saveFailed'))
      toast.showError(t('workingPaper.messages.saveFailed'), detail)
    }
  }

  const handleEditF01 = (header: any) => {
    isEditingF01.value = true
    editingIdF01.value = header.id

    if (locationStore.locations.length === 0) {
      locationStore.fetchLocations().catch(() => { })
    }

    let start = ''
    let end = ''
    if (header.period && header.period.includes(' s/d ')) {
      const parts = header.period.split(' s/d ')
      start = parts[0] || ''
      end = parts[1] || ''
    }

    headerForm.assignmentLetterId = header.assignmentLetterId
    headerForm.auditPurpose = header.auditPurpose || ''
    headerForm.businessProcess = header.businessProcess
    headerForm.periodStart = start
    headerForm.periodEnd = end
    headerForm.location = header.location
    headerForm.teamMembers = header.teamMembers ? header.teamMembers.map((m: any) => ({ ...m })) : []
    headerForm.activities = header.activities?.length ? header.activities.map((a: any) => ({ ...a })) : [{ id: Date.now(), name: '' }]

    fillBlanksFromAssignmentLetter()

    showModalF01.value = true
  }

  const handleDeleteF01 = async (id: string | undefined) => {
    if (!id) return
    try {
      await deleteF01(id)
    } catch (error: any) {
      toast.showError(t('workingPaper.messages.deleteFailed'), error?.message || String(error))
    }
  }

  const addActivity = () => {
    headerForm.activities.push({ id: Date.now(), name: '' })
  }

  const removeActivity = (index: number) => {
    headerForm.activities.splice(index, 1)
  }

  const addF02 = async (riskForm: WorkingPaperRiskForm) => {
    const newRisk = {
      workingPaperId: fieldworkStore.selectedAssignmentLetter,
      risk: riskForm.risk,
      taxonomy: riskForm.taxonomy || 'Operational',
      riskLevel: riskForm.riskLevel || 'High',
      controlDescription: riskForm.controlDescription
    }
    const baseUrl = getAuditServiceBaseUrl()
    await $fetch(`${baseUrl}/working-papers/risks`, {
      method: 'POST',
      body: newRisk
    })
    await fetchAllData()
  }

  const updateF02 = async (id: string, updatedRiskData: WorkingPaperRiskForm) => {
    const payload = {
      workingPaperId: fieldworkStore.selectedAssignmentLetter,
      risk: updatedRiskData.risk,
      taxonomy: updatedRiskData.taxonomy || 'Operational',
      riskLevel: updatedRiskData.riskLevel || 'High',
      controlDescription: updatedRiskData.controlDescription
    }
    const baseUrl = getAuditServiceBaseUrl()
    await $fetch(`${baseUrl}/working-papers/risks/${id}`, {
      method: 'PUT',
      body: payload
    })
    await fetchAllData()
  }

  const deleteF02 = async (id: string) => {
    if (await useGlobalModalStore().confirmDelete({ description: t('workingPaper.messages.deleteConfirm') })) {
      try {
        const baseUrl = getAuditServiceBaseUrl()
        await $fetch(`${baseUrl}/working-papers/risks/${id}`, {
          method: 'DELETE'
        })
        await fetchAllData()
        toast.showSuccess(t('workingPaper.messages.riskDeleted'))
      } catch (error: any) {
        const detail = extractErrorMessage(error, t('workingPaper.messages.deleteFailed'))
        toast.showError(t('workingPaper.messages.deleteFailed'), detail)
      }
    }
  }

  const openModalF02 = () => {
    isEditingF02.value = false
    editingIdF02.value = null

    if (riskProfileStore.rawRisks.length === 0) {
      riskProfileStore.fetchRisks().catch(() => { })
      riskProfileStore.fetchBranches().catch(() => { })
    }

    // Reset Form
    Object.assign(riskForm, {
      risk: '',
      taxonomy: '',
      riskLevel: '',
      controlDescription: ''
    })
    showModalF02.value = true
  }

  const handleSubmitF02 = async () => {
    try {
      if (isEditingF02.value && editingIdF02.value) {
        await updateF02(editingIdF02.value, { ...riskForm })
        toast.success(t('workingPaper.messages.riskUpdated'))
      } else {
        await addF02({ ...riskForm })
        toast.showSuccess(t('workingPaper.messages.riskSaved'))
      }
      closeModalF02()
    } catch (error: any) {
      const detail = extractErrorMessage(error, t('workingPaper.messages.saveFailed'))
      toast.showError(t('workingPaper.messages.saveFailed'), detail)
    }
  }

  const handleEditF02 = (risk: any) => {
    isEditingF02.value = true
    editingIdF02.value = risk.id

    if (riskProfileStore.rawRisks.length === 0) {
      riskProfileStore.fetchRisks().catch(() => { })
      riskProfileStore.fetchBranches().catch(() => { })
    }

    riskForm.risk = risk.risk
    riskForm.taxonomy = risk.taxonomy
    riskForm.riskLevel = risk.riskLevel
    riskForm.controlDescription = risk.controlDescription

    if (!riskForm.taxonomy || !riskForm.riskLevel) {
      onRiskSelect(risk.risk)
    }

    showModalF02.value = true
  }

  const handleDeleteF02 = async (id: string | undefined) => {
    if (!id) return
    try {
      await deleteF02(id)
    } catch (error: any) {
      toast.showError(t('workingPaper.messages.deleteFailed'), error?.message || String(error))
    }
  }

  // The API stores l1/l2/l3 as booleans (true = Pass, false = Fail, null = not tested).
  const convertSampleTestResults = (samples: SampleItem[]) => {
    return samples.map(sample => ({
      ...sample,
      l1: toTestResultBoolean(sample.l1),
      l2: toTestResultBoolean(sample.l2),
      l3: toTestResultBoolean(sample.l3)
    }))
  }

  // Back to the form's 'Pass' / 'Fail' / 'N/A' strings; accepts API booleans and older string values.
  const convertBooleanToTestResult = (samples: any[]): SampleItem[] => {
    return samples.map(sample => ({
      ...sample,
      l1: toTestResult(sample.l1),
      l2: toTestResult(sample.l2),
      l3: toTestResult(sample.l3)
    }))
  }

  const addF03 = async (sampleForm: WorkingPaperSampleForm) => {
    const newSample = {
      workingPaperId: fieldworkStore.selectedAssignmentLetter,
      population: sampleForm.population != null ? String(sampleForm.population) : '',
      sampleSize: sampleForm.sampleSize,
      samples: convertSampleTestResults(sampleForm.samples),
      conclusion: sampleForm.conclusion
    }
    const baseUrl = getAuditServiceBaseUrl()
    await $fetch(`${baseUrl}/working-papers/samples`, {
      method: 'POST',
      body: newSample
    })
    await fetchAllData()
  }

  const updateF03 = async (id: string, updatedData: WorkingPaperSampleForm) => {
    const payload = {
      workingPaperId: fieldworkStore.selectedAssignmentLetter,
      population: updatedData.population != null ? String(updatedData.population) : '',
      sampleSize: updatedData.sampleSize,
      samples: convertSampleTestResults(updatedData.samples),
      conclusion: updatedData.conclusion
    }
    const baseUrl = getAuditServiceBaseUrl()
    await $fetch(`${baseUrl}/working-papers/samples/${id}`, {
      method: 'PUT',
      body: payload
    })
    await fetchAllData()
  }

  const deleteF03 = async (id: string) => {
    if (await useGlobalModalStore().confirmDelete({ description: t('workingPaper.messages.deleteConfirm') })) {
      try {
        const baseUrl = getAuditServiceBaseUrl()
        await $fetch(`${baseUrl}/working-papers/samples/${id}`, {
          method: 'DELETE'
        })
        await fetchAllData()
        toast.showSuccess(t('workingPaper.messages.sampleDeleted'))
      } catch (error: any) {
        const detail = extractErrorMessage(error, t('workingPaper.messages.deleteFailed'))
        toast.showError(t('workingPaper.messages.deleteFailed'), detail)
      }
    }
  }

  const openModalF03 = () => {
    isEditingF03.value = false
    editingIdF03.value = null

    // Reset Form
    Object.assign(sampleForm, {
      population: '',
      sampleSize: undefined,
      samples: [
        {
          id: Date.now(),
          fieldworkDocument: '',
          document: '',
          step1: '',
          l1: undefined,
          step2: '',
          l2: undefined,
          step3: '',
          l3: undefined
        }
      ],
      conclusion: ''
    })

    const letter = headerForm.assignmentLetterId || fieldworkStore.selectedAssignmentLetter
    if (letter && typeof (fieldworkStore as any).fetchSamples === 'function') {
      (fieldworkStore as any).fetchSamples(letter).catch(() => { })
    } else if (letter && typeof fieldworkStore.fetchAllFieldworkData === 'function') {
      fieldworkStore.fetchAllFieldworkData(letter).catch(() => { })
    }

    showModalF03.value = true
  }

  const handleSubmitF03 = async () => {
    try {
      if (isEditingF03.value && editingIdF03.value) {
        await updateF03(editingIdF03.value, { ...sampleForm })
        toast.success(t('workingPaper.messages.sampleUpdated'))
      } else {
        await addF03({ ...sampleForm })
        toast.showSuccess(t('workingPaper.messages.sampleSaved'))
      }
      closeModalF03()
    } catch (error: any) {
      const detail = extractErrorMessage(error, t('workingPaper.messages.saveFailed'))
      toast.showError(t('workingPaper.messages.saveFailed'), detail)
    }
  }

  const handleEditF03 = (sample: any) => {
    isEditingF03.value = true
    editingIdF03.value = sample.id

    sampleForm.population = sample.population != null ? String(sample.population) : ''
    sampleForm.sampleSize = sample.sampleSize

    // Convert boolean values from backend back to string for form editing
    let parsedSamples: any[] = []
    if (Array.isArray(sample.samples)) {
      parsedSamples = sample.samples
    } else if (typeof sample.samples === 'string') {
      try {
        parsedSamples = JSON.parse(sample.samples)
      } catch {
        parsedSamples = []
      }
    }

    sampleForm.samples = parsedSamples.length > 0
      ? convertBooleanToTestResult(parsedSamples)
      : [{
        id: Date.now(),
        fieldworkDocument: '',
        document: '',
        step1: '',
        l1: undefined,
        step2: '',
        l2: undefined,
        step3: '',
        l3: undefined
      }]
    sampleForm.conclusion = sample.conclusion

    const letter = headerForm.assignmentLetterId || fieldworkStore.selectedAssignmentLetter
    if (letter && typeof (fieldworkStore as any).fetchSamples === 'function') {
      (fieldworkStore as any).fetchSamples(letter).catch(() => { })
    } else if (letter && typeof fieldworkStore.fetchAllFieldworkData === 'function') {
      fieldworkStore.fetchAllFieldworkData(letter).catch(() => { })
    }

    showModalF03.value = true
  }

  const handleDeleteF03 = async (id: string | undefined) => {
    if (!id) return
    try {
      await deleteF03(id)
    } catch (error: any) {
      toast.showError(t('workingPaper.messages.deleteFailed'), error?.message || String(error))
    }
  }

  // The legacy evidenceFile / actionEvidence texts are not sent, so old values stay as stored.
  const causePayload = (form: WorkingPaperCauseForm) => ({
    workingPaperId: fieldworkStore.selectedAssignmentLetter,
    condition: form.condition,
    riskEvent: form.riskEvent,
    cause: form.cause,
    riskLevel: form.riskLevel,
    mitigationPlanOption: form.mitigationPlanOption,
    criteria: form.criteria,
    impact: form.impact,
    rootCause: form.rootCause,
    recommendations: (form.recommendations || []).filter(r => r.recommendation?.trim()),
    auditeeResponse: form.auditeeResponse,
    actionPlan: form.actionPlan,
    targetDate: form.targetDate,
    pic: form.pic,
    finalApprover: form.finalApprover,
    picEmployeeCode: form.picEmployeeCode,
    finalApproverEmployeeCode: form.finalApproverEmployeeCode
  })

  const addF04 = async (form: WorkingPaperCauseForm): Promise<string> => {
    const res: any = await $fetch(aoiUrl(), { method: 'POST', body: causePayload(form) })
    return String(res?.data?.id ?? res?.id ?? '')
  }

  const updateF04 = async (id: string, form: WorkingPaperCauseForm) => {
    await $fetch(aoiUrl(`/${id}`), { method: 'PUT', body: causePayload(form) })
  }

  /** Uploads the chosen files one by one; files that fail stay pending. */
  const uploadPendingEvidence = async (causeId: string): Promise<string[]> => {
    const failures: string[] = []
    const queues: [AoiEvidenceKind, typeof pendingConditionFiles][] = [
      ['condition', pendingConditionFiles],
      ['action', pendingActionFiles]
    ]
    for (const [kind, queue] of queues) {
      const failed: File[] = []
      for (const file of queue.value) {
        try {
          if (!causeId) throw new Error(t('aoiApproval.evidence.missingId'))
          await uploadAoiEvidence(causeId, file, kind)
        } catch (error) {
          failed.push(file)
          failures.push(`${file.name}: ${extractErrorMessage(error, t('aoiApproval.evidence.uploadFailed'))}`)
        }
      }
      queue.value = failed
    }
    return failures
  }

  const removeCauseEvidence = async (evidence: AoiEvidence) => {
    const causeId = editingIdF04.value
    if (!causeId) return
    if (!await useGlobalModalStore().confirmDelete({ description: t('aoiApproval.evidence.deleteConfirm', { name: evidence.fileName }) })) return
    try {
      await deleteAoiEvidence(causeId, evidence.id)
      causeEvidences.value = causeEvidences.value.filter(e => e.id !== evidence.id)
      await fetchAllData()
    } catch (error) {
      toast.showError(t('aoiApproval.evidence.deleteFailed'), extractErrorMessage(error, t('aoiApproval.evidence.deleteFailed')))
    }
  }

  const deleteF04 = async (id: string) => {
    if (await useGlobalModalStore().confirmDelete({ description: t('workingPaper.messages.deleteConfirm') })) {
      try {
        const baseUrl = getAuditServiceBaseUrl()
        await $fetch(`${baseUrl}/working-papers/causes/${id}`, {
          method: 'DELETE'
        })
        await fetchAllData()
        toast.showSuccess(t('workingPaper.messages.causeDeleted'))
      } catch (error: any) {
        const detail = extractErrorMessage(error, t('workingPaper.messages.deleteFailed'))
        toast.showError(t('workingPaper.messages.deleteFailed'), detail)
      }
    }
  }

  // F-04 criteria options: the SOPs registered under Audit Charter
  const sopOptions = ref<{ label: string, value: string, description?: string }[]>([])
  const loadingSopOptions = ref(false)

  const fetchSopOptions = async () => {
    loadingSopOptions.value = true
    try {
      const authStore = useAuthStore()
      const response: any = await $fetch(`${getAuditServiceBaseUrl()}/audit-sops`, {
        method: 'GET',
        headers: { Authorization: `Bearer ${authStore.token}` },
        query: { page_size: 100, order: 'name ASC' }
      })
      const items = response?.data?.items ?? []
      sopOptions.value = items.map((sop: any) => ({
        label: sop.name,
        value: sop.name,
        description: [sop.guideline?.name, sop.status].filter(Boolean).join(' · ')
      }))
    } catch (error) {
      console.error('Failed to fetch SOP options:', error)
      sopOptions.value = []
    } finally {
      loadingSopOptions.value = false
    }
  }

  // Keeps an existing criteria that is not (or no longer) an SOP selectable when editing
  const criteriaOptions = computed(() => {
    const current = causeForm.criteria
    if (current && !sopOptions.value.some(o => o.value === current)) {
      return [{ label: current, value: current }, ...sopOptions.value]
    }
    return sopOptions.value
  })

  const openModalF04 = () => {
    isEditingF04.value = false
    editingIdF04.value = null

    // Reset Form
    Object.assign(causeForm, {
      condition: '',
      riskEvent: '',
      cause: '',
      riskLevel: '',
      mitigationPlanOption: '',
      criteria: '',
      impact: '',
      rootCause: [],
      recommendations: [],
      auditeeResponse: '',
      actionPlan: '',
      targetDate: '',
      actionEvidence: '',
      pic: '',
      finalApprover: '',
      picEmployeeCode: '',
      finalApproverEmployeeCode: ''
    })
    resetCauseEvidence()
    fetchSopOptions()
    fetchEmployees()
    fetchJobRoles()
    showModalF04.value = true
  }

  const handleSubmitF04 = async () => {
    if (savingF04.value) return
    savingF04.value = true
    try {
      const wasEditing = isEditingF04.value && !!editingIdF04.value
      let causeId = editingIdF04.value || ''
      if (wasEditing) {
        await updateF04(causeId, { ...causeForm })
      } else {
        causeId = await addF04({ ...causeForm })
      }
      const failures = await uploadPendingEvidence(causeId)
      await fetchAllData()

      if (failures.length) {
        // The AOI itself is saved. Stay on it in edit mode so a retry does not create a second one.
        if (causeId) {
          isEditingF04.value = true
          editingIdF04.value = causeId
          const saved: any = dataF04.value.find(c => c.id === causeId)
          causeEvidences.value = saved?.evidences || []
        } else {
          closeModalF04()
        }
        toast.showError(t('aoiApproval.evidence.partialTitle', { count: failures.length }), failures.join('; '))
        return
      }

      toast.showSuccess(t(wasEditing ? 'workingPaper.messages.causeUpdated' : 'workingPaper.messages.causeSaved'))
      closeModalF04()
    } catch (error: any) {
      const detail = extractErrorMessage(error, t('workingPaper.messages.saveFailed'))
      toast.showError(t('workingPaper.messages.saveFailed'), detail)
    } finally {
      savingF04.value = false
    }
  }

  const handleEditF04 = (cause: any) => {
    isEditingF04.value = true
    editingIdF04.value = cause.id

    causeForm.condition = cause.condition || ''
    causeForm.riskEvent = cause.riskEvent || ''
    causeForm.cause = cause.cause || ''
    causeForm.riskLevel = cause.riskLevel || ''
    causeForm.mitigationPlanOption = cause.mitigationPlanOption || ''
    causeForm.criteria = cause.criteria || ''
    causeForm.impact = cause.impact || ''
    causeForm.rootCause = cause.rootCause ? cause.rootCause.map((rca: any) => ({ ...rca })) : []
    causeForm.recommendations = Array.isArray(cause.recommendations)
      ? cause.recommendations.map((rec: any, idx: number) => (
        typeof rec === 'string'
          ? { id: Date.now() + idx, recommendation: rec }
          : { id: rec.id || Date.now() + idx, recommendation: rec.recommendation || '' }
      ))
      : []
    causeForm.auditeeResponse = cause.auditeeResponse || ''
    causeForm.actionPlan = cause.actionPlan || ''
    causeForm.targetDate = cause.targetDate || ''
    causeForm.actionEvidence = cause.actionEvidence || ''
    causeForm.pic = cause.pic || ''
    causeForm.finalApprover = cause.finalApprover || ''
    causeForm.picEmployeeCode = cause.picEmployeeCode || ''
    causeForm.finalApproverEmployeeCode = cause.finalApproverEmployeeCode || ''

    resetCauseEvidence()
    causeEvidences.value = Array.isArray(cause.evidences) ? [...cause.evidences] : []
    legacyEvidenceFile.value = cause.evidenceFile || ''

    resolveCauseAssignees()
    fetchSopOptions()
    fetchEmployees()
    fetchJobRoles()
    showModalF04.value = true
  }

  /** Edit from the table: pending AOIs are locked, approved ones need re-approval afterwards. */
  const requestEditF04 = async (cause: WorkingPaperCause) => {
    if (isAoiLocked(cause)) {
      toast.showWarning(t('aoiApproval.locked'))
      return
    }
    if (isAoiApproved(cause)) {
      const confirmed = await useGlobalModalStore().confirmSubmit({
        title: t('aoiApproval.confirm.editApprovedTitle'),
        description: cause.condition,
        body: [t('aoiApproval.confirm.editApprovedBody')],
        confirmLabel: t('aoiApproval.confirm.editApprovedLabel')
      })
      if (!confirmed) return
    }
    handleEditF04(cause)
  }

  const submitF04ForApproval = async (cause: WorkingPaperCause) => {
    if (!cause.id || !canSubmitAoi(cause)) return
    if (!cause.finalApproverEmployeeCode) {
      toast.showWarning(t('aoiApproval.submit.approverRequiredTitle'), t('aoiApproval.submit.approverRequired'))
      return
    }
    const confirmed = await useGlobalModalStore().confirmSubmit({
      title: t('aoiApproval.submit.confirmTitle'),
      description: cause.condition,
      body: [t('aoiApproval.submit.confirmBody', { name: cause.finalApprover || cause.finalApproverEmployeeCode })],
      confirmLabel: t('aoiApproval.submit.action')
    })
    if (!confirmed) return
    try {
      await $fetch(aoiUrl(`/${cause.id}/submit`), { method: 'POST' })
      await fetchAllData()
      toast.showSuccess(t('aoiApproval.submit.done'))
    } catch (error) {
      toast.showError(t('aoiApproval.submit.failed'), extractErrorMessage(error, t('aoiApproval.submit.failed')))
    }
  }

  const handleDeleteF04 = async (id: string | undefined) => {
    if (!id) return
    try {
      await deleteF04(id)
    } catch (error: any) {
      const detail = extractErrorMessage(error, t('workingPaper.messages.deleteFailed'))
      toast.showError(t('workingPaper.messages.deleteFailed'), detail)
    }
  }

  const addF05 = async (planForm: WorkingPaperPlanForm) => {
    const newPlan = {
      workingPaperId: fieldworkStore.selectedAssignmentLetter,
      recommendation: planForm.recommendation,
      response: planForm.response,
      actionDescription: planForm.actionDescription,
      pic: planForm.pic,
      periodAction: planForm.periodAction
    }
    const baseUrl = getAuditServiceBaseUrl()
    await $fetch(`${baseUrl}/working-papers/plans`, {
      method: 'POST',
      body: newPlan
    })
    await fetchAllData()
  }

  const updateF05 = async (id: string, updatedData: WorkingPaperPlanForm) => {
    const payload = {
      workingPaperId: fieldworkStore.selectedAssignmentLetter,
      recommendation: updatedData.recommendation,
      response: updatedData.response,
      actionDescription: updatedData.actionDescription,
      pic: updatedData.pic,
      periodAction: updatedData.periodAction
    }
    const baseUrl = getAuditServiceBaseUrl()
    await $fetch(`${baseUrl}/working-papers/plans/${id}`, {
      method: 'PUT',
      body: payload
    })
    await fetchAllData()
  }

  const deleteF05 = async (id: string) => {
    if (await useGlobalModalStore().confirmDelete({ description: t('workingPaper.messages.deleteConfirm') })) {
      try {
        const baseUrl = getAuditServiceBaseUrl()
        await $fetch(`${baseUrl}/working-papers/plans/${id}`, {
          method: 'DELETE'
        })
        await fetchAllData()
        toast.showSuccess(t('workingPaper.messages.planDeleted'))
      } catch (error: any) {
        const detail = extractErrorMessage(error, t('workingPaper.messages.deleteFailed'))
        toast.showError(t('workingPaper.messages.deleteFailed'), detail)
      }
    }
  }

  const openModalF05 = () => {
    isEditingF05.value = false
    editingIdF05.value = null

    // Reset Form
    Object.assign(planForm, {
      recommendation: '',
      response: '',
      actionDescription: '',
      pic: '',
      periodAction: ''
    })
    showModalF05.value = true
    fetchEmployees()
  }

  const handleSubmitF05 = async () => {
    try {
      if (isEditingF05.value && editingIdF05.value) {
        await updateF05(editingIdF05.value, { ...planForm })
        toast.success(t('workingPaper.messages.planUpdated'))
      } else {
        await addF05({ ...planForm })
        toast.showSuccess(t('workingPaper.messages.planSaved'))
      }
      closeModalF05()
    } catch (error: any) {
      const detail = extractErrorMessage(error, t('workingPaper.messages.saveFailed'))
      toast.showError(t('workingPaper.messages.saveFailed'), detail)
    }
  }

  const handleEditF05 = (plan: any) => {
    isEditingF05.value = true
    editingIdF05.value = plan.id

    planForm.recommendation = plan.recommendation
    planForm.response = plan.response || plan.tanggapanresponse || ''
    planForm.actionDescription = plan.actionDescription
    planForm.pic = resolveEmployeeOption(plan.pic)
    planForm.periodAction = plan.periodAction

    showModalF05.value = true
    fetchEmployees()
  }

  const handleDeleteF05 = async (id: string | undefined) => {
    if (!id) return
    try {
      await deleteF05(id)
    } catch (error: any) {
      toast.showError(t('workingPaper.messages.deleteFailed'), error?.message || String(error))
    }
  }

  // --- ACTIONS: Uji Sampel (F-03) ---
  const addSample = () => {
    sampleForm.samples.push({
      id: Date.now(),
      fieldworkDocument: '',
      document: '',
      step1: '',
      l1: undefined,
      step2: '',
      l2: undefined,
      step3: '',
      l3: undefined
    })
  }

  const removeSample = (index: number) => {
    sampleForm.samples.splice(index, 1)
  }

  // --- GETTERS: Cek Efektivitas Sampel ---
  // Return true = Efektif, Return false = Tidak Efektif
  // Handles both string values (from form) and boolean values (from backend API)
  const checkSampleStatus = (sampel?: Partial<SampleItem>): boolean => {
    if (!sampel) return false
    const isFail = (val: unknown) => toTestResult(val) === 'Fail'
    if (isFail(sampel.l1) || isFail(sampel.l2) || isFail(sampel.l3)) {
      return false
    }
    return true
  }

  // --- ACTIONS: Root Cause & Recommendations (F-04) ---
  const addRootCause = () => {
    causeForm.rootCause.push({
      id: Date.now(),
      method: 'People',
      w1: '',
      w2: '',
      w3: ''
    })
  }

  const removeRootCause = (index: number) => {
    causeForm.rootCause.splice(index, 1)
  }

  const addRecommendation = () => {
    causeForm.recommendations.push({
      id: Date.now() + Math.floor(Math.random() * 1000),
      recommendation: ''
    })
  }

  const removeRecommendation = (index: number) => {
    causeForm.recommendations.splice(index, 1)
  }

  const addTeamMember = () => {
    headerForm.teamMembers.push({
      id: Date.now(),
      name: '',
      role: ''
    })
  }

  const removeTeamMember = (index: number) => {
    if (headerForm.teamMembers.length > 1) {
      headerForm.teamMembers.splice(index, 1)
    }
  }

  const options = {
    get assignmentLetter() {
      return fieldworkStore.publishedAssignmentLetters
    },
    businessProcess: ['Procurement', 'Finance', 'HR', 'IT Operations'],
    get location() {
      const names = locationStore.branchNames || []
      if (headerForm.location && !names.includes(headerForm.location)) {
        return [headerForm.location, ...names]
      }
      return names
    },
    get risk() {
      const loc = activeHeaderLocation.value
      const pool = crpRisksPool.value
      const filtered = pool.filter((r: any) => isRiskMatchingLocation(r, loc))
      const names = filtered.map((r: any) => r.name).filter(Boolean)
      const uniqueNames = Array.from(new Set(names))

      if (riskForm.risk && !uniqueNames.includes(riskForm.risk)) {
        return [riskForm.risk, ...uniqueNames]
      }
      return uniqueNames
    },
    get pic() {
      return picOptions.value
    },
    testResult: [...TEST_RESULT_OPTIONS],
    rootCauseMethod: [...ROOT_CAUSE_METHOD_OPTIONS]
  }

  const fieldworkSampleOptions = computed(() => {
    const list: { label: string; value: string; documentName: string; documentNumber: string }[] = []
    const seen = new Set<string>()

    const addOption = (docName?: string, docNum?: string) => {
      const name = (docName || '').trim()
      const num = (docNum || '').trim()
      if (!name && !num) return

      const label = name && num ? `${name} (${num})` : (name || num)
      if (!seen.has(label)) {
        seen.add(label)
        list.push({
          label,
          value: label,
          documentName: name,
          documentNumber: num
        })
      }
    }

    // 1. Current selected letter in fieldwork or working paper
    const currentLetter = headerForm.assignmentLetterId || fieldworkStore.selectedAssignmentLetter
    const activeSamples = fieldworkStore.fieldworkData?.[currentLetter]?.samples || fieldworkStore.samples || []
    if (Array.isArray(activeSamples)) {
      activeSamples.forEach((item: any) => addOption(item.documentName, item.documentNumber))
    }

    // 2. All samples from loaded fieldworkData
    if (fieldworkStore.fieldworkData) {
      Object.values(fieldworkStore.fieldworkData).forEach((data: any) => {
        if (Array.isArray(data?.samples)) {
          data.samples.forEach((item: any) => addOption(item.documentName, item.documentNumber))
        }
      })
    }

    // 3. Existing documents in sampleForm if editing
    if (sampleForm?.samples) {
      sampleForm.samples.forEach((s: any) => {
        if (s.fieldworkDocument) {
          addOption(s.fieldworkDocument)
        }
      })
    }

    // Only real fieldwork samples: with none loaded the list is empty (no placeholder documents).
    return list
  })

  return {
    headerForm, riskForm, sampleForm, causeForm, planForm,
    options, dateErrorMessage, isDateError, tabs, workingItems,
    columnsF01, columnsF02, columnsF03, columnsF04, columnsF05,
    showModalF01, showModalF02, showModalF03, showModalF04, showModalF05,
    isEditingF01, isEditingF02, isEditingF03, isEditingF04, isEditingF05,
    dataF01, dataF02, dataF03, dataF04, dataF05,
    filteredDataF01, filteredDataF02, filteredDataF03, filteredDataF04, filteredDataF05,
    hasAssignmentLetter,
    selectedAssignmentLetter,
    addF03,
    updateF01, updateF02, updateF03, updateF04, updateF05,
    deleteF01, deleteF02, deleteF03, deleteF04, deleteF05,
    openModalF01, openModalF02, openModalF03, openModalF04, openModalF05,
    closeModalF01, closeModalF02, closeModalF03, closeModalF04, closeModalF05,
    handleSubmitF01, handleSubmitF02, handleSubmitF03, handleSubmitF04, handleSubmitF05,
    handleEditF01, handleEditF02, handleEditF03, handleEditF04, handleEditF05,
    handleDeleteF01, handleDeleteF02, handleDeleteF03, handleDeleteF04, handleDeleteF05,
    addSample, removeSample, addRootCause, removeRootCause, addRecommendation, removeRecommendation,
    pendingConditionFiles, pendingActionFiles, causeEvidences, legacyEvidenceFile, savingF04, removeCauseEvidence,
    causePicOptions, selectCausePic, selectFinalApprover, jobRoles, jobRolesLoading, fetchJobRoles,
    requestEditF04, submitF04ForApproval, editingIdF04,
    checkSampleStatus, addTeamMember, removeTeamMember, getAvailableMembers,
    addActivity, removeActivity,
    syncFromAssignmentLetter,
    activeHeaderLocation,
    onRiskSelect,
    criteriaOptions, loadingSopOptions,
    fieldworkSampleOptions,
    fetchLocations: () => locationStore.fetchLocations(),
    employees,
    employeesLoading,
    employeesLoaded,
    employeesError,
    fetchEmployees,
    resolveEmployeeOption,
    formatEmployeeName,
    picOptions,
    finalApproverOptions,
    loading, errorMsg, fetchAllData
  }
})
