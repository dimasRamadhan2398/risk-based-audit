// @ts-nocheck
import { describe, it, expect, beforeEach, vi } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { useAuditResultReportStore } from '~/stores/audit-result-report'
import { useWorkingPaperStore } from '~/stores/working-paper'
import { useAuditFieldworkStore } from '~/stores/audit-fieldwork'
import { useAssignmentLetterStore } from '~/stores/assignment-letter'

vi.mock('#app', () => ({
  useRuntimeConfig: () => ({
    public: {
      auditServiceBaseUrl: 'http://localhost:8002/api/v1'
    }
  })
}))

vi.mock('#imports', () => ({
  useToast: () => ({
    add: vi.fn()
  })
}))

vi.mock('~/composables/useAppToast', () => ({
  useAppToast: () => ({
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
    warning: vi.fn()
  })
}))

vi.mock('~/components/shared/ToastNotification.vue', () => ({
  useToastNotification: () => ({
    showSuccess: vi.fn(),
    showError: vi.fn(),
    showWarning: vi.fn(),
    showInfo: vi.fn()
  })
}))

global.$fetch = vi.fn()

// Real-shaped KKA / fieldwork records for one assignment letter, seeded into the
// working-paper and fieldwork stores as if they had been loaded from the API.
const LETTER = 'ST-001/SKAI/2026'

function seedAuditStores() {
  const al = useAssignmentLetterStore()
  al.assignmentLetterList = [
    {
      id: 'al-1',
      letterNumber: LETTER,
      auditTeam: 'SKAI',
      status: 'Published',
      leader: 'Zeta Ramadhani',
      membersList: [
        { name: 'Zeta Ramadhani', role: 'Chairperson' },
        { name: 'Budi Santoso', role: 'Supervisor' }
      ]
    }
  ]
  const wp = useWorkingPaperStore()
  wp.dataF02 = [{ id: 'R1', workingPaperId: LETTER, risk: 'Selisih kas', riskLevel: 'HIGH' }]
  wp.dataF04 = [{ id: 'C1', workingPaperId: LETTER, condition: 'Rekonsiliasi kas harian terlambat', criteria: 'SOP Kas', impact: 'Selisih kas', approvalStatus: 'APPROVED' }]
  wp.dataF05 = [{ id: 'P1', workingPaperId: LETTER, recommendation: 'Rekonsiliasi harian', actionDescription: 'Otomatisasi rekonsiliasi' }]
  const fw = useAuditFieldworkStore()
  fw.fieldworkData = {
    [LETTER]: {
      interviews: [],
      observations: [],
      documents: [],
      samples: [],
      testControls: [
        { controlName: 'Otorisasi transaksi', testResult: 'Ineffective', finding: '', mitigationPlan: 'Dual approval' },
        { controlName: 'Backup harian', testResult: 'Effective', finding: '' }
      ]
    }
  }
}

describe('Audit Result Report Store - Automated Findings Detection', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    // Default: backend unreachable, so fetchAutoFindings aggregates from the loaded stores.
    vi.mocked($fetch).mockRejectedValue(new Error('Network error / fallback test'))
  })

  it('should auto-detect findings from loaded Digital Working Paper (KKA) and Fieldwork data', async () => {
    seedAuditStores()
    const store = useAuditResultReportStore()
    const findings = await store.fetchAutoFindings(LETTER)

    expect(findings.map(f => f.title)).toEqual([
      'Rekonsiliasi kas harian terlambat',
      'Kelemahan Kontrol: Otorisasi transaksi'
    ])
    expect(findings[0]).toMatchObject({ source: 'Digital Working Paper (KKA - AOI & RCA)', category: 'Very Significant', action: 'Otomatisasi rekonsiliasi' })
    expect(findings[1]).toMatchObject({ source: 'Audit Fieldwork (Test Controls)', category: 'Very Significant', action: 'Dual approval' })

    findings.forEach((f) => {
      expect(['Very Significant', 'Significant', 'Quite Significant', 'Not Significant']).toContain(f.category)
      expect(f.title).toBeTruthy()
    })
  })

  it('should not fall back to mock KKA / fieldwork data when nothing is loaded', async () => {
    const store = useAuditResultReportStore()
    const findings = await store.fetchAutoFindings(LETTER)
    expect(findings).toEqual([])
    // Auto-detection must not seed the fieldwork store with its mock records either.
    expect(useAuditFieldworkStore().fieldworkData).toEqual({})
  })

  it('should auto-populate findings and count when opening modal with a selected assignment letter', async () => {
    seedAuditStores()
    const store = useAuditResultReportStore()
    store.selectedAssignmentLetter = LETTER

    await store.openModal()

    expect(store.showModal).toBe(true)
    expect(store.reportForm.assignmentLetterId).toBe(LETTER)
    expect(store.reportForm.reportTitle).toContain('Laporan Hasil Audit')
    expect(store.reportForm.findings.length).toBe(2)
    expect(store.reportForm.findingsCount).toBe(store.reportForm.findings.length)
  })

  it('should support runAutoDetectFindings in replace and merge mode', async () => {
    seedAuditStores()
    const store = useAuditResultReportStore()
    store.reportForm.assignmentLetterId = LETTER
    store.reportForm.findings = [
      { title: 'Manual Custom Finding', category: 'Significant', action: 'Custom Action', source: 'Manual' }
    ]

    // Test merge mode
    await store.runAutoDetectFindings('merge')
    expect(store.reportForm.findings.length).toBe(3)
    expect(store.reportForm.findings.some(f => f.title === 'Manual Custom Finding')).toBe(true)

    // Replace mode refreshes detected findings but never drops a manually added one
    await store.runAutoDetectFindings('replace')
    expect(store.reportForm.findings.length).toBe(3)
    expect(store.reportForm.findings[0]).toMatchObject({ title: 'Manual Custom Finding', action: 'Custom Action', source: 'Manual' })
  })

  it('should query backend auto-findings API when available', async () => {
    const store = useAuditResultReportStore()
    const mockBackendData = {
      success: true,
      data: {
        assignmentLetterId: 'ST-999',
        total: 1,
        findings: [
          {
            title: 'API Detected Ineffective Backup Control',
            category: 'Very Significant',
            action: 'Configure SMTP and Alerting',
            source: 'API Working Paper'
          }
        ]
      }
    }

    vi.mocked($fetch).mockResolvedValueOnce(mockBackendData)

    const findings = await store.fetchAutoFindings('ST-999')
    expect(findings.length).toBe(1)
    expect(findings[0].title).toBe('API Detected Ineffective Backup Control')
    expect(findings[0].category).toBe('Very Significant')
  })

  it('should dynamically generate Report Number (LHA ID) with auto-increment and dynamic month/year', async () => {
    const store = useAuditResultReportStore()

    // When no reports exist, the first generated number should start at LHA-001
    store.reportList = []
    const dynamicNum = store.generateReportNumber('2026-10-15')
    expect(dynamicNum).toBe('LHA-001/SKAI/2026')

    // Test with different year and month: 2027-02-01
    const futureNum = store.generateReportNumber('2027-02-01')
    expect(futureNum).toBe('LHA-001/SKAI/2027')

    // If an existing report has LHA-001, next should be LHA-002
    store.reportList = [{ reportNumber: 'LHA-001/SKAI/2026' } as any]
    const secondNum = store.generateReportNumber('2026-10-15')
    expect(secondNum).toBe('LHA-002/SKAI/2026')

    // Check that resetForm initializes reportForm.reportNumber dynamically
    store.reportList = []
    store.resetForm()
    expect(store.reportForm.reportNumber).toBe('LHA-001/SKAI/2026')
  })

  it('should dynamically generate Assignment Letter number with sanitized year and highest sequence', async () => {
    const { useAssignmentLetterStore } = await import('~/stores/assignment-letter')
    const alStore = useAssignmentLetterStore()

    // Test clean year
    const st1 = alStore.generateNomorSurat('SKAI', '2026')
    expect(st1).toMatch(/^ST-\d{3}\/SKAI\/2026$/)

    // Test full date format like 2026-05-20 from datepicker
    const st2 = alStore.generateNomorSurat('SKAI', '2026-05-20')
    expect(st2).toMatch(/^ST-\d{3}\/SKAI\/2026$/)

    // Test fallback to default SKAI and current year when empty (starts at ST-001)
    const currentYear = new Date().getFullYear().toString()
    const stDefault = alStore.generateNomorSurat('', '')
    expect(stDefault).toBe(`ST-001/SKAI/${currentYear}`)
  })
})

describe('Audit Result Report Store - saveReport requires an assignment letter', () => {
  const REQUIRED_KEY = 'auditResultReport.form.assignmentLetterRequired'

  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    vi.mocked($fetch).mockResolvedValue({ success: true, data: { items: [] } })
  })

  it('blocks the save with a validation error and makes no API call when no letter is selected', async () => {
    const store = useAuditResultReportStore()
    await Promise.resolve()
    vi.mocked($fetch).mockClear() // ignore the fetchReports() fired on store creation

    store.selectedAssignmentLetter = ''
    store.reportForm.assignmentLetterId = ''
    store.reportForm.reportTitle = 'Laporan tanpa surat tugas'
    await store.saveReport()

    expect($fetch).not.toHaveBeenCalled()
    expect(store.formErrors.assignmentLetterId).toBe(REQUIRED_KEY)
  })

  it('a new report opened with no letter selected gets no default letter and cannot be saved', async () => {
    const store = useAuditResultReportStore()
    await Promise.resolve()
    store.selectedAssignmentLetter = ''
    await store.openModal()
    expect(store.reportForm.assignmentLetterId).toBe('')
    vi.mocked($fetch).mockClear()

    store.reportForm.reportTitle = 'Laporan tanpa surat tugas'
    await store.saveReport()

    expect($fetch).not.toHaveBeenCalled()
    expect(store.formErrors.assignmentLetterId).toBe(REQUIRED_KEY)
  })

  it('has the validation message in both locales', async () => {
    const fs = await import('node:fs')
    for (const lang of ['en', 'id']) {
      const json = JSON.parse(fs.readFileSync(`locales/${lang}/common.json`, 'utf8'))
      expect(json.auditResultReport.form.assignmentLetterRequired).toBeTruthy()
    }
  })

  it('creates the report under the selected letter and clears the error', async () => {
    const store = useAuditResultReportStore()
    store.formErrors.assignmentLetterId = REQUIRED_KEY
    store.reportForm.assignmentLetterId = 'ST-010/SKAI/2026'
    await store.saveReport()

    const post = vi.mocked($fetch).mock.calls.find(c => c[1]?.method === 'POST')
    expect(post[1].body.assignmentLetterId).toBe('ST-010/SKAI/2026')
    expect(store.formErrors.assignmentLetterId).toBe('')
  })

  it('editing an existing report keeps its own letter, whatever the page filter is', async () => {
    const store = useAuditResultReportStore()
    store.selectedAssignmentLetter = 'ST-OTHER/SKAI/2026'
    store.editReport({
      id: 'r1',
      reportNumber: '',
      assignmentLetterId: 'ST-777/SKAI/2026',
      reportTitle: 'Existing',
      executiveSummary: '',
      reportDate: '2026-09-01',
      status: 'Draft',
      findingsCount: 0,
      findings: []
    })
    await store.saveReport()

    const put = vi.mocked($fetch).mock.calls.find(c => c[1]?.method === 'PUT')
    expect(String(put[0])).toContain('/audit-result-reports/r1')
    expect(put[1].body.assignmentLetterId).toBe('ST-777/SKAI/2026')
  })

  it('normalizes legacy report numbers to LHA-[NoUrut]/[Audit Team]/[Tahun]', () => {
    const store = useAuditResultReportStore()
    expect(store.normalizeReportNumber('021/LHA/01/KS IAD/2026')).toBe('LHA-021/SKAI/2026')
    expect(store.normalizeReportNumber('024/LHA/01/KS IAD/2026')).toBe('LHA-024/SKAI/2026')
    expect(store.normalizeReportNumber('020/LHA/01/KS IAD/2023')).toBe('LHA-020/SKAI/2023')
    expect(store.normalizeReportNumber('LHA-025/SKAI/2026')).toBe('LHA-025/SKAI/2026')
  })

  it('retrieves team members from the selected assignment letter', () => {
    seedAuditStores()
    const store = useAuditResultReportStore()
    const members = store.getTeamMembersForLetter('ST-001/SKAI/2026')
    expect(members.length).toBeGreaterThan(0)
    expect(members[0]).toHaveProperty('name')
    expect(members[0]).toHaveProperty('role')
  })

  it('saves report including signatures, signaturePlace, and signatureDate', async () => {
    const store = useAuditResultReportStore()
    store.reportForm.assignmentLetterId = 'ST-001/SKAI/2026'
    store.reportForm.reportTitle = 'Report With Signatures'
    store.reportForm.signaturePlace = 'Bandung'
    store.reportForm.signatureDate = '2026-10-09'
    store.reportForm.signatures = [
      { name: 'Zeta Ramadhani', role: 'Chairperson', signature: 'data:image/png;base64,mockSig1' },
      { name: 'Budi Santoso', role: 'Supervisor', signature: 'data:image/png;base64,mockSig2' }
    ]
    await store.saveReport()

    const post = vi.mocked($fetch).mock.calls.find(c => c[1]?.method === 'POST')
    expect(post[1].body.signaturePlace).toBe('Bandung')
    expect(post[1].body.signatureDate).toBe('2026-10-09')
    expect(post[1].body.signatures).toHaveLength(2)
    expect(post[1].body.signatures[0].name).toBe('Zeta Ramadhani')
  })

  it('editing a report restores signaturePlace, signatureDate, and signatures', () => {
    const store = useAuditResultReportStore()
    store.editReport({
      id: 'r-sig',
      reportNumber: 'LHA-099/SKAI/2026',
      assignmentLetterId: 'ST-001/SKAI/2026',
      reportTitle: 'Report With Saved Signatures',
      executiveSummary: '',
      reportDate: '2026-10-09',
      status: 'Final',
      findingsCount: 0,
      findings: [],
      signaturePlace: 'Surabaya',
      signatureDate: '2026-10-09',
      signatures: [
        { name: 'Rina Wulandari', role: 'Member', signature: 'data:image/png;base64,mock' }
      ]
    })

    expect(store.reportForm.signaturePlace).toBe('Surabaya')
    expect(store.reportForm.signatures).toHaveLength(1)
    expect(store.reportForm.signatures[0].name).toBe('Rina Wulandari')
  })
})

describe('Audit Result Report Store - rootCause and actionPlans', () => {
  const rootCause = [{ id: 1, method: 'People', w1: 'Kurang pelatihan', w2: '', w3: '' }]
  const actionPlans = [{ action: 'Perbarui SOP', targetDate: '2026-12-31', pic: 'Kepala Kas', finalApprover: 'Direktur', evidence: 'SOP v2' }]

  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    vi.mocked($fetch).mockResolvedValue({ data: { id: 'r-new' } })
  })

  it('sends id, rootCause and actionPlans and mirrors plan actions into legacy action', async () => {
    const store = useAuditResultReportStore()
    store.reportForm.assignmentLetterId = LETTER
    store.reportForm.findings = [{
      id: 'f-1', title: 'T', category: 'Significant', action: 'old', source: 'Manual',
      rootCause: [...rootCause, { id: 2, method: 'Process', w1: '', w2: '', w3: '' }],
      actionPlans: [...actionPlans, { action: 'Latih staf', targetDate: '', pic: '', finalApprover: '', evidence: '' }, { action: '', targetDate: '', pic: '', finalApprover: '', evidence: '' }]
    }]
    await store.saveReport()
    const f = vi.mocked($fetch).mock.calls.find(c => c[1]?.method === 'POST')[1].body.findings[0]
    expect(f.id).toBe('f-1')
    expect(f.rootCause).toEqual(rootCause)
    expect(f.actionPlans).toHaveLength(2)
    expect(f.actionPlans[0]).toEqual(actionPlans[0])
    expect(f.action).toBe('Perbarui SOP\nLatih staf')
  })

  it('still saves a legacy finding without the new keys in the old shape', async () => {
    const store = useAuditResultReportStore()
    store.reportForm.assignmentLetterId = LETTER
    store.reportForm.findings = [{ title: 'Legacy', category: 'Significant', action: 'Do it', source: 'Manual' }]
    await store.saveReport()
    const f = vi.mocked($fetch).mock.calls.find(c => c[1]?.method === 'POST')[1].body.findings[0]
    expect(f).not.toHaveProperty('rootCause')
    expect(f).not.toHaveProperty('actionPlans')
    expect(f).not.toHaveProperty('id')
    expect(f.action).toBe('Do it')
  })

  it('copies cause.rootCause into auto-populated findings', async () => {
    vi.mocked($fetch).mockRejectedValue(new Error('offline'))
    seedAuditStores()
    useWorkingPaperStore().dataF04[0].rootCause = rootCause
    const findings = await useAuditResultReportStore().fetchAutoFindings(LETTER)
    expect(findings[0].rootCause).toEqual(rootCause)
    expect(findings[1].rootCause).toBeUndefined()
  })

  it('keeps user-entered rootCause/actionPlans and id when replacing on auto-detect', async () => {
    vi.mocked($fetch).mockRejectedValue(new Error('offline'))
    seedAuditStores()
    const store = useAuditResultReportStore()
    store.reportForm.assignmentLetterId = LETTER
    store.reportForm.findings = [{
      id: 'f-9', title: 'Rekonsiliasi kas harian terlambat', category: 'Significant', action: 'Perbarui SOP', source: 'Manual', rootCause, actionPlans
    }]
    await store.runAutoDetectFindings('replace')
    const f = store.reportForm.findings.find(x => x.title === 'Rekonsiliasi kas harian terlambat')
    expect(f.id).toBe('f-9')
    expect(f.actionPlans).toEqual(actionPlans)
    expect(f.rootCause).toEqual(rootCause)
    expect(f.action).toBe('Perbarui SOP')
  })

  it('editReport round-trips rootCause and actionPlans', () => {
    const store = useAuditResultReportStore()
    store.editReport({ id: 'r1', reportNumber: 'LHA-001/SKAI/2026', assignmentLetterId: LETTER, reportTitle: 'x', executiveSummary: '', reportDate: '2026-01-01', status: 'Draft', findingsCount: 1, findings: [{ id: 'f', title: 'T', category: 'Significant', rootCause, actionPlans }] })
    expect(store.reportForm.findings[0].rootCause).toEqual(rootCause)
    expect(store.reportForm.findings[0].actionPlans).toEqual(actionPlans)
  })
})
