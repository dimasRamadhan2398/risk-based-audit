// @ts-nocheck
import { describe, it, expect, beforeEach, vi } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import {
  APPROVER_POSITION_TYPES, PIC_POSITION_TYPES, aoiStatus, canSubmitAoi, employeeOptionsByPosition,
  isAoiLocked, matchEmployeeCode
} from '~/utils/aoiApproval'
import { isViewerBlockedPath } from '~/utils/viewerPolicy'
import { useWorkingPaperStore } from '~/stores/working-paper'
import { useAoiApprovalStore } from '~/stores/aoi-approval'
import { useGlobalModalStore } from '~/stores/global-modal'
import { useAuditResultReportStore, serializeFinding } from '~/stores/audit-result-report'

const toast = vi.hoisted(() => ({
  success: vi.fn(), showSuccess: vi.fn(), error: vi.fn(), showError: vi.fn(),
  showWarning: vi.fn(), showInfo: vi.fn(), add: vi.fn()
}))
vi.mock('~/components/shared/ToastNotification.vue', () => ({ useToastNotification: () => toast }))
vi.mock('#app', () => ({
  useRuntimeConfig: () => ({ public: { auditServiceBaseUrl: 'http://localhost:8002/api/v1' } })
}))

const LETTER = 'ST-001/SKAI/2026'
const read = (p: string) => readFileSync(resolve(__dirname, '../..', p), 'utf8')

const employee = (code: string, name: string, roleId: string) =>
  ({ id: code, employee_code: code, full_name: name, job_role_id: roleId, is_active: true })

const employees = [
  employee('EMP-1', 'Staff Satu', 'staff'),
  employee('EMP-2', 'Sari Supervisor', 'spv'),
  employee('EMP-3', 'Maya Manager', 'mgr'),
  employee('EMP-4', 'Dodi Direktur', 'dir'),
  employee('EMP-5', 'Komang Komisaris', 'com')
]
const jobRoles = [
  { id: 'staff', job_position_type: 'STAFF' },
  { id: 'spv', job_position_type: 'SUPERVISOR' },
  { id: 'mgr', job_position_type: 'MANAGER' },
  { id: 'dir', job_position_type: 'DIRECTOR' },
  { id: 'com', job_position_type: 'COMMISSIONER' }
]

const file = (name: string) => new File(['x'], name)

beforeEach(() => {
  setActivePinia(createPinia())
  vi.clearAllMocks()
  global.$fetch = vi.fn().mockResolvedValue({ success: true, data: [] })
})

describe('AOI approval rules', () => {
  it('treats rows without a status as drafts and locks only pending ones', () => {
    expect(aoiStatus({})).toBe('DRAFT')
    expect(canSubmitAoi({ approvalStatus: 'REJECTED' })).toBe(true)
    expect(canSubmitAoi({ approvalStatus: 'APPROVED' })).toBe(false)
    expect(isAoiLocked({ approvalStatus: 'PENDING_APPROVAL' })).toBe(true)
    expect(isAoiLocked({ approvalStatus: 'APPROVED' })).toBe(false)
  })

  it('filters PIC and Final Approver by job position type', () => {
    expect(employeeOptionsByPosition(employees, jobRoles, PIC_POSITION_TYPES).map(o => o.value)).toEqual(['EMP-2', 'EMP-3'])
    expect(employeeOptionsByPosition(employees, jobRoles, APPROVER_POSITION_TYPES).map(o => o.value)).toEqual(['EMP-3', 'EMP-4'])
  })

  it('matches a legacy typed name only when it names exactly one person', () => {
    const options = [{ label: 'Maya Manager (EMP-3)', value: 'EMP-3' }, { label: 'Budi (EMP-8)', value: 'EMP-8' }, { label: 'Budi (EMP-9)', value: 'EMP-9' }]
    expect(matchEmployeeCode('maya manager', options)).toBe('EMP-3')
    expect(matchEmployeeCode('Maya Manager (EMP-3)', options)).toBe('EMP-3')
    expect(matchEmployeeCode('Budi', options)).toBe('')
    expect(matchEmployeeCode('Pak Anton', options)).toBe('')
  })

  it('keeps the inbox inside the working paper, open to VIEWER, with no menu of its own', () => {
    expect(isViewerBlockedPath('/working-paper')).toBe(false)
    expect(read('layouts/default.vue')).not.toContain('/aoi-approvals')
    expect(read('pages/working-paper/index.vue')).toContain('<AoiApprovalInbox />')
    expect(read('pages/aoi-approvals/index.vue')).toContain('redirect: \'/working-paper?step=f04\'')
  })

  it('offers no free-typed PIC or Final Approver', () => {
    expect(read('components/working-paper/WorkingPaperCauseForm.vue')).not.toContain('create-item')
  })

  it('has the same aoiApproval keys in both locales', () => {
    const keys = (o: any, p = ''): string[] => Object.entries(o).flatMap(([k, v]) =>
      typeof v === 'object' ? keys(v, `${p}${k}.`) : [`${p}${k}`])
    const en = JSON.parse(read('locales/en/common.json'))
    const id = JSON.parse(read('locales/id/common.json'))
    expect(keys(id.aoiApproval)).toEqual(keys(en.aoiApproval))
    expect(en.aoiApproval.inbox.pendingBanner && id.aoiApproval.inbox.pendingBanner).toBeTruthy()
  })
})

describe('Working paper store: AOI save, submit and edit', () => {
  const setup = () => {
    const store = useWorkingPaperStore()
    store.employees = employees
    store.jobRoles = jobRoles
    return store
  }
  const calls = () => vi.mocked(global.$fetch).mock.calls
  const call = (method: string, suffix: string) =>
    calls().filter(([url, o]) => url.endsWith(suffix) && o?.method === method)

  it('keeps an unmatched legacy name and sends it unchanged with an empty code', async () => {
    const store = setup()
    store.handleEditF04({ id: 'c1', condition: 'x', pic: 'Pak Anton', finalApprover: 'maya manager', actionEvidence: 'old text', evidenceFile: 'old.pdf', approvalStatus: 'DRAFT' })
    expect(store.causeForm.pic).toBe('Pak Anton')
    expect(store.causeForm.picEmployeeCode).toBe('')
    expect(store.causeForm.finalApproverEmployeeCode).toBe('EMP-3')
    expect(store.legacyEvidenceFile).toBe('old.pdf')

    await store.handleSubmitF04()
    const body = call('PUT', '/causes/c1')[0][1].body
    expect(body).toMatchObject({ pic: 'Pak Anton', picEmployeeCode: '', finalApproverEmployeeCode: 'EMP-3' })
    for (const key of ['evidenceFile', 'actionEvidence', 'approvalStatus', 'evidences']) {
      expect(body).not.toHaveProperty(key)
    }
  })

  it('sends the employee code when a person is selected', () => {
    const store = setup()
    store.openModalF04()
    store.selectCausePic('EMP-2')
    expect(store.causeForm.pic).toBe('Sari Supervisor (EMP-2)')
    expect(store.causeForm.picEmployeeCode).toBe('EMP-2')
  })

  it('uploads both kinds after creating, as multipart without a Content-Type', async () => {
    global.$fetch = vi.fn(async (url, o) => (o?.method === 'POST' && url.endsWith('/causes') ? { data: { id: 'new-1' } } : { data: [] }))
    const store = setup()
    store.openModalF04()
    store.pendingConditionFiles = [file('a.png')]
    store.pendingActionFiles = [file('b.pdf')]
    await store.handleSubmitF04()

    const uploads = call('POST', '/causes/new-1/evidence')
    expect(uploads.map(([, o]) => [o.body.get('kind'), o.body.get('file').name])).toEqual([['condition', 'a.png'], ['action', 'b.pdf']])
    expect(uploads[0][1].headers).toBeUndefined()
    expect(store.showModalF04).toBe(false)
  })

  it('on a partial upload failure keeps the form on the saved AOI and does not create it twice', async () => {
    let fail = true
    global.$fetch = vi.fn(async (url, o) => {
      if (o?.method === 'POST' && url.endsWith('/causes')) return { data: { id: 'new-1' } }
      if (url.endsWith('/evidence') && o.body.get('kind') === 'action' && fail) throw { data: { error: 'virus found' } }
      return { data: [] }
    })
    const store = setup()
    store.openModalF04()
    store.pendingConditionFiles = [file('a.png')]
    store.pendingActionFiles = [file('b.pdf')]
    await store.handleSubmitF04()

    expect(store.showModalF04).toBe(true)
    expect(store.editingIdF04).toBe('new-1')
    expect(store.pendingConditionFiles).toEqual([])
    expect(store.pendingActionFiles.map(f => f.name)).toEqual(['b.pdf'])
    expect(toast.showError.mock.calls[0][1]).toContain('b.pdf: virus found')

    fail = false
    await store.handleSubmitF04()
    expect(call('POST', '/causes')).toHaveLength(1)
    expect(call('PUT', '/causes/new-1')).toHaveLength(1)
    expect(store.showModalF04).toBe(false)
  })

  it('does not submit without a selected Final Approver', async () => {
    await setup().submitF04ForApproval({ id: 'c1', condition: 'x', finalApprover: 'typed name' })
    expect(call('POST', '/submit')).toHaveLength(0)
    expect(toast.showWarning).toHaveBeenCalled()
  })

  it('submits after confirmation', async () => {
    const pending = setup().submitF04ForApproval({ id: 'c1', condition: 'x', finalApproverEmployeeCode: 'EMP-3' })
    useGlobalModalStore().resolve(true)
    await pending
    expect(call('POST', '/causes/c1/submit')).toHaveLength(1)
  })

  it('refuses to edit a pending AOI and warns before editing an approved one', async () => {
    const store = setup()
    await store.requestEditF04({ id: 'c1', condition: 'x', approvalStatus: 'PENDING_APPROVAL' })
    expect(store.showModalF04).toBe(false)

    const modal = useGlobalModalStore()
    const declined = store.requestEditF04({ id: 'c2', condition: 'x', approvalStatus: 'APPROVED' })
    expect(modal.isOpen).toBe(true)
    modal.resolve(false)
    await declined
    expect(store.showModalF04).toBe(false)

    const accepted = store.requestEditF04({ id: 'c2', condition: 'x', approvalStatus: 'APPROVED' })
    modal.resolve(true)
    await accepted
    expect(store.showModalF04).toBe(true)
  })
})

describe('AOI approval inbox store', () => {
  it('lists pending AOIs and requires a note to reject', async () => {
    global.$fetch = vi.fn().mockResolvedValue({ success: true, data: [{ id: 'c1', canApprove: true }] })
    const store = useAoiApprovalStore()
    await store.fetchPending()
    expect(store.items).toHaveLength(1)
    expect(vi.mocked(global.$fetch).mock.calls[0][0]).toContain('/working-papers/causes/pending-approval')

    vi.mocked(global.$fetch).mockClear()
    expect(await store.decide('c1', 'reject', '   ')).toBe(false)
    expect(global.$fetch).not.toHaveBeenCalled()

    expect(await store.decide('c1', 'reject', ' kurang bukti ')).toBe(true)
    const [url, options] = vi.mocked(global.$fetch).mock.calls[0]
    expect(url).toContain('/causes/c1/reject')
    expect(options.body).toEqual({ note: 'kurang bukti' })
  })
})

describe('LHA findings from AOIs', () => {
  const cause = (id: string, status: string, extra = {}) =>
    ({ id, workingPaperId: LETTER, condition: `Kondisi ${id}`, approvalStatus: status, ...extra })

  it('uses only approved AOIs in the local fallback, with sourceCauseId and evidence file names', () => {
    const wp = useWorkingPaperStore()
    wp.dataF04 = [
      cause('d', 'DRAFT'), cause('p', 'PENDING_APPROVAL'), cause('r', 'REJECTED'),
      cause('a', 'APPROVED', { actionEvidence: 'old', evidences: [{ kind: 'action', fileName: 'sop.pdf' }, { kind: 'condition', fileName: 'foto.png' }] })
    ]
    const store = useAuditResultReportStore()
    const findings = store.getLocalAutoFindings(LETTER)
    expect(findings.map(f => f.sourceCauseId)).toEqual(['a'])
    expect(findings[0].actionPlans[0].evidence).toBe('sop.pdf')
    // The dashboard view may still show every AOI; it never writes into an LHA.
    expect(store.getLocalAutoFindings(LETTER, { includeUnapproved: true })).toHaveLength(4)
  })

  it('does not copy AOI findings of another report back when no AOI is approved', () => {
    const store = useAuditResultReportStore()
    store.reportList = [{ id: 'r', assignmentLetterId: LETTER, findings: [
      { title: 'dari AOI', category: 'Significant', sourceCauseId: 'x' },
      { title: 'manual', category: 'Significant', source: 'Manual' }
    ] }]
    expect(store.getLocalAutoFindings(LETTER).map(f => f.title)).toEqual(['manual'])
  })

  it('keeps sourceCauseId on save', () => {
    expect(serializeFinding({ title: 't', category: 'Significant', sourceCauseId: 'a' }).sourceCauseId).toBe('a')
  })

  it('matches by sourceCauseId before title and keeps manual, imported and unapproved findings', async () => {
    global.$fetch = vi.fn().mockResolvedValue({ data: { findings: [
      { sourceCauseId: 'a', title: 'Judul baru', category: 'Significant', source: 'Digital Working Paper (KKA - AOI & RCA)' }
    ] } })
    const store = useAuditResultReportStore()
    store.reportForm.assignmentLetterId = LETTER
    store.reportForm.findings = [
      { title: 'Judul baru', category: 'Significant', source: 'Manual' },
      { id: 'f-a', sourceCauseId: 'a', title: 'Judul lama', category: 'Significant', source: 'Digital Working Paper (KKA - AOI & RCA)' },
      { title: 'Impor', category: 'Significant', source: 'Audit Features' },
      { title: 'AOI draf', category: 'Significant', source: 'Digital Working Paper (KKA - AOI & RCA)' },
      { title: 'Kontrol lama', category: 'Significant', source: 'Audit Fieldwork (Test Controls)' }
    ]
    await store.runAutoDetectFindings('replace')
    expect(store.reportForm.findings.map(f => [f.title, f.id])).toEqual([
      ['Judul baru', undefined],
      ['Judul baru', 'f-a'],
      ['Impor', undefined],
      ['AOI draf', undefined]
    ])
  })
})
