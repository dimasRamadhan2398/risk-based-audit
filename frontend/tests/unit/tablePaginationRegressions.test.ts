import { describe, it, expect, beforeEach, afterEach, vi, type Mock } from 'vitest'
import { readFileSync } from 'fs'
import { resolve } from 'path'
import { createApp, defineComponent, h, nextTick, ref, type App } from 'vue'
import { setActivePinia, createPinia } from 'pinia'
import TableEntities from '~/components/shared/TableEntities.vue'
import ReadMoreText from '~/components/shared/ReadMoreText.vue'
import { useCompanyApi } from '~/composables/useCompanyApi'
import { useEmployeeApi } from '~/composables/useEmployeeApi'
import { useAuditeeSurveyStore } from '~/stores/auditee-survey'
import { useAuditFieldworkStore } from '~/stores/audit-fieldwork'
import { fetchAllCrudPages } from '~/utils/clientPagination'

vi.mock('~/components/shared/ToastNotification.vue', () => ({
  useToastNotification: () => ({
    showSuccess: vi.fn(),
    showError: vi.fn(),
    showWarning: vi.fn(),
    showInfo: vi.fn()
  })
}))

vi.mock('~/stores/global-modal', () => ({
  useGlobalModalStore: () => ({
    confirmDelete: vi.fn(async () => true)
  })
}))

const read = (rel: string) => readFileSync(resolve(__dirname, '../..', rel), 'utf8')

type FetchFn = (url: string, opts?: Record<string, any>) => Promise<any>
const g = globalThis as unknown as { $fetch: Mock<FetchFn>, [k: string]: unknown }

const stub = (name: string) => defineComponent({
  name,
  inheritAttrs: false,
  setup: (_p, { slots }) => () => h('div', { 'data-stub': name }, slots.default?.())
})

const UTableSpy = defineComponent({
  props: {
    data: { type: Array, default: () => [] },
    getRowId: { type: Function, default: undefined }
  },
  setup: props => () => {
    const rows = props.data as Array<{ id: string, code: string }>
    const ids = rows.map((row, idx) => (props.getRowId ? props.getRowId(row, idx) : String(idx)))
    return h('div', {
      'data-stub': 'UTable',
      'data-codes': JSON.stringify(rows.map(r => r.code)),
      'data-row-ids': JSON.stringify(ids)
    })
  }
})

const UPaginationSpy = defineComponent({
  props: {
    page: { type: Number, default: 1 },
    itemsPerPage: { type: Number, default: 10 },
    total: { type: Number, default: 0 }
  },
  emits: ['update:page'],
  setup: (props, { emit }) => () => {
    const pages = Math.max(1, Math.ceil(props.total / Math.max(1, props.itemsPerPage)))
    return h('div', { 'data-stub': 'UPagination', 'data-page': props.page, 'data-total': props.total }, [
      ...Array.from({ length: pages }, (_, idx) =>
        h('button', {
          'data-page-btn': idx + 1,
          'onClick': () => emit('update:page', idx + 1)
        }, String(idx + 1))
      )
    ])
  }
})

describe('TableEntities pagination reactivity and prop-sync safety', () => {
  let app: App | undefined
  let container: HTMLElement

  afterEach(() => {
    app?.unmount()
    container?.remove()
  })

  const makeRows = (n: number) =>
    Array.from({ length: n }, (_, i) => ({ id: `id-${i + 1}`, code: `CODE-${i + 1}` }))

  it('pages through distinct slices with page-aware row IDs and clamps when data shrinks', async () => {
    const rows = ref(makeRows(25))
    const pageUpdates: number[] = []
    container = document.createElement('div')
    document.body.appendChild(container)

    app = createApp(defineComponent({
      setup: () => () => h(TableEntities, {
        data: rows.value,
        columns: [{ accessorKey: 'code', header: 'Code' }],
        itemsPerPage: 10,
        'onUpdate:page': (p: number) => pageUpdates.push(p)
      })
    }))
    app.component('UTable', UTableSpy)
    app.component('UPagination', UPaginationSpy)
    app.component('UIcon', stub('UIcon'))
    app.component('TeamMembersBadge', stub('TeamMembersBadge'))
    app.mount(container)
    await nextTick()

    const codes = () => JSON.parse(container.querySelector('[data-stub="UTable"]')!.getAttribute('data-codes')!)
    const rowIds = () => JSON.parse(container.querySelector('[data-stub="UTable"]')!.getAttribute('data-row-ids')!)

    expect(codes()).toEqual(['CODE-1', 'CODE-2', 'CODE-3', 'CODE-4', 'CODE-5', 'CODE-6', 'CODE-7', 'CODE-8', 'CODE-9', 'CODE-10'])
    const page1Ids = rowIds()

    ;(container.querySelector('[data-page-btn="2"]') as HTMLButtonElement).click()
    await nextTick()
    expect(codes()).toEqual(['CODE-11', 'CODE-12', 'CODE-13', 'CODE-14', 'CODE-15', 'CODE-16', 'CODE-17', 'CODE-18', 'CODE-19', 'CODE-20'])
    const page2Ids = rowIds()
    expect(page2Ids[0]).not.toBe(page1Ids[0])

    ;(container.querySelector('[data-page-btn="3"]') as HTMLButtonElement).click()
    await nextTick()
    expect(codes()).toEqual(['CODE-21', 'CODE-22', 'CODE-23', 'CODE-24', 'CODE-25'])
    expect(pageUpdates).toEqual([2, 3])

    // Shrink dataset to 4 rows while on page 3: must clamp to page 1 instead of rendering empty table
    rows.value = makeRows(4)
    await nextTick()
    await nextTick()
    expect(codes()).toEqual(['CODE-1', 'CODE-2', 'CODE-3', 'CODE-4'])
    expect(container.querySelector('[data-stub="UPagination"]')!.getAttribute('data-page')).toBe('1')
    expect(pageUpdates).toEqual([2, 3, 1])
  })

  it('does not echo update:page or update:itemsPerPage when parent syncs props down (server-side)', async () => {
    const page = ref(1)
    const itemsPerPage = ref(10)
    const pageData = ref(makeRows(10))
    const pageEvents: number[] = []
    const sizeEvents: number[] = []

    container = document.createElement('div')
    document.body.appendChild(container)

    app = createApp(defineComponent({
      setup: () => () => h(TableEntities, {
        data: pageData.value,
        columns: [{ accessorKey: 'code', header: 'Code' }],
        serverSide: true,
        total: 30,
        page: page.value,
        itemsPerPage: itemsPerPage.value,
        'onUpdate:page': (p: number) => pageEvents.push(p),
        'onUpdate:itemsPerPage': (s: number) => sizeEvents.push(s)
      })
    }))
    app.component('UTable', UTableSpy)
    app.component('UPagination', UPaginationSpy)
    app.component('UIcon', stub('UIcon'))
    app.component('TeamMembersBadge', stub('TeamMembersBadge'))
    app.mount(container)
    await nextTick()

    // Parent updates page (e.g. via mobile UPagination) and itemsPerPage (from API response)
    page.value = 2
    itemsPerPage.value = 20
    await nextTick()
    await nextTick()

    expect(pageEvents).toEqual([])
    expect(sizeEvents).toEqual([])
    expect(container.querySelector('[data-stub="UPagination"]')!.getAttribute('data-page')).toBe('2')

    // User clicks page 3 directly -> emits exactly once
    ;(container.querySelector('[data-page-btn="3"]') as HTMLButtonElement)?.click()
    await nextTick()
    // With total=30 and itemsPerPage=20 there are 2 pages; click page 1 instead
    ;(container.querySelector('[data-page-btn="1"]') as HTMLButtonElement).click()
    await nextTick()
    expect(pageEvents).toEqual([1])
  })
})

describe('ReadMoreText resets expanded state when text changes across pages', () => {
  let app: App | undefined
  let container: HTMLElement

  afterEach(() => {
    app?.unmount()
    container?.remove()
  })

  it('collapses again when text prop updates', async () => {
    const text = ref('A'.repeat(120))
    container = document.createElement('div')
    document.body.appendChild(container)

    app = createApp(defineComponent({
      setup: () => () => h(ReadMoreText, { text: text.value, maxLength: 20 })
    }))
    app.component('UIcon', stub('UIcon'))
    app.mount(container)
    await nextTick()

    const btn = container.querySelector('button') as HTMLButtonElement
    expect(btn.getAttribute('aria-expanded')).toBe('false')
    btn.click()
    await nextTick()
    expect(btn.getAttribute('aria-expanded')).toBe('true')

    text.value = 'B'.repeat(120)
    await nextTick()
    expect((container.querySelector('button') as HTMLButtonElement).getAttribute('aria-expanded')).toBe('false')
  })
})

describe('useCompanyApi and useEmployeeApi pagination contracts', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    g.useRuntimeConfig = () => ({ public: { masterServiceBaseUrl: '/api/v1' } })
    g.useAuthStore = () => ({ token: 'tok' })
  })

  it('useCompanyApi slices fallback unpaginated arrays per page instead of repeating page 1 on every page', async () => {
    const allCompanies = Array.from({ length: 15 }, (_, i) => ({
      id: `c-${i + 1}`,
      company_code: `CMP-${String(i + 1).padStart(2, '0')}`,
      company_name: `Company ${i + 1}`
    }))
    g.$fetch = vi.fn(async () => ({ success: true, data: allCompanies }))

    const api = useCompanyApi()
    const p1 = await api.getCompanies({ page: 1, page_size: 5 })
    const p2 = await api.getCompanies({ page: 2, page_size: 5 })
    const p3 = await api.getCompanies({ page: 3, page_size: 5 })

    expect(p1.companies.map(c => c.company_code)).toEqual(['CMP-01', 'CMP-02', 'CMP-03', 'CMP-04', 'CMP-05'])
    expect(p2.companies.map(c => c.company_code)).toEqual(['CMP-06', 'CMP-07', 'CMP-08', 'CMP-09', 'CMP-10'])
    expect(p3.companies.map(c => c.company_code)).toEqual(['CMP-11', 'CMP-12', 'CMP-13', 'CMP-14', 'CMP-15'])
    expect(p2.pagination).toEqual({ page: 2, page_size: 5, total: 15, total_pages: 3 })
  })

  it('useCompanyApi returns server-paginated companies verbatim', async () => {
    g.$fetch = vi.fn(async (_url, opts) => {
      const page = Number(opts?.query?.page ?? 1)
      return {
        success: true,
        data: {
          companies: [{ id: `c-${page}`, company_code: `CMP-P${page}`, company_name: `Page ${page}` }],
          pagination: { page, page_size: 1, total: 3, total_pages: 3 }
        }
      }
    })

    const api = useCompanyApi()
    const p2 = await api.getCompanies({ page: 2, page_size: 1 })
    expect(p2.companies.map(c => c.company_code)).toEqual(['CMP-P2'])
    expect(p2.pagination).toEqual({ page: 2, page_size: 1, total: 3, total_pages: 3 })
  })

  it('useEmployeeApi does not drop server-matched rows with client-side re-filtering', async () => {
    g.$fetch = vi.fn(async () => ({
      success: true,
      data: {
        employees: [{ id: 'e1', employee_code: 'EMP-01', full_name: 'Alice', email: 'a@x.com', phone: '08123456' }],
        pagination: { page: 2, page_size: 10, total: 11, total_pages: 2 }
      }
    }))

    const api = useEmployeeApi()
    const res = await api.getEmployees({ page: 2, page_size: 10, search: 'server-matched' })
    expect(res.employees).toHaveLength(1)
    expect(res.pagination.total).toBe(11)
  })
})

describe('fetchAllCrudPages, auditee-survey store, and audit-fieldwork delete-by-row', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    g.useRuntimeConfig = () => ({ public: { auditServiceBaseUrl: '/api/v1' } })
    g.useGlobalModalStore = () => ({ confirmDelete: vi.fn(async () => true) })
  })

  it('fetchAllCrudPages fetches all pages when total_pages > 1', async () => {
    g.$fetch = vi.fn(async (_url, opts) => {
      const page = Number(opts?.params?.page ?? 1)
      return {
        success: true,
        data: {
          items: [{ id: `row-p${page}-1` }, { id: `row-p${page}-2` }],
          pagination: { page, page_size: 2, total: 6, total_pages: 3 }
        }
      }
    })

    const items = await fetchAllCrudPages('/api/v1/demo', { pageSize: 2 })
    expect(items.map(i => i.id)).toEqual([
      'row-p1-1', 'row-p1-2', 'row-p2-1', 'row-p2-2', 'row-p3-1', 'row-p3-2'
    ])
  })

  it('useAuditeeSurveyStore unwraps response.data.items across all pages', async () => {
    g.$fetch = vi.fn(async (_url, opts) => {
      const page = Number(opts?.params?.page ?? 1)
      return {
        success: true,
        data: {
          items: [{ id: `s-${page}`, auditee_name: `Auditee ${page}`, department: 'Ops', year: 2026, month: 1, rating_clarity: 5, rating_professionalism: 5, rating_timeliness: 5, comments: '' }],
          pagination: { page, page_size: 1, total: 2, total_pages: 2 }
        }
      }
    })

    const store = useAuditeeSurveyStore()
    await store.fetchSurveys()
    expect(store.surveys.map(s => s.id)).toEqual(['s-1', 's-2'])
  })

  it('audit-fieldwork deletes the clicked page-2 row instead of page-1 row 0', async () => {
    const deletedUrls: string[] = []
    const rows = Array.from({ length: 15 }, (_, i) => ({
      id: `doc-${i + 1}`,
      assignmentLetterId: 'ST-001',
      documentName: `Doc ${i + 1}`,
      description: '',
      requiredDate: '2026-01-01',
      file: null
    }))

    g.$fetch = vi.fn(async (url, opts) => {
      if (opts?.method === 'DELETE') {
        deletedUrls.push(String(url))
        const id = String(url).split('/').pop()
        const idx = rows.findIndex(r => r.id === id)
        if (idx >= 0) rows.splice(idx, 1)
        return { success: true }
      }
      return { success: true, data: { items: [...rows], pagination: { page: 1, page_size: 100, total: rows.length, total_pages: 1 } } }
    })

    const store = useAuditFieldworkStore()
    store.selectedAssignmentLetter = 'ST-001'
    await store.fetchAllFieldworkData('ST-001')

    // Click delete on the 1st row of page 2 (overall index 10 -> doc-11)
    await store.deleteDocument(store.documents[10]!)
    expect(deletedUrls).toEqual(['/api/v1/fieldwork/documents/doc-11'])
    expect(store.documents.some(d => d.id === 'doc-1')).toBe(true)
    expect(store.documents.some(d => d.id === 'doc-11')).toBe(false)
  })
})

describe('Template regression guards for fixed pagination components', () => {
  it('AuditCharterCard mobile UPagination uses Nuxt UI v4 :page and @update:page', () => {
    const src = read('components/audit-charter/AuditCharterCard.vue')
    expect(src).not.toMatch(/:model-value="store\.historyPage"/)
    expect(src).not.toMatch(/@update:model-value=/)
    expect(src).toMatch(/:page="store\.historyPage"[\s\S]*@update:page=/)
  })

  it('CAATT Data Quality mobile UPagination uses Nuxt UI v4 v-model:page and :items-per-page', () => {
    const src = read('pages/analytics/caatt/data-quality.vue')
    expect(src).not.toMatch(/v-model="mobilePage"/)
    expect(src).not.toMatch(/:page-count="mobilePageSize"/)
    expect(src).toMatch(/v-model:page="mobilePage"/)
    expect(src).toMatch(/:items-per-page="mobilePageSize"/)
  })

  it('RiskHeatMap Quarterly Progress mobile cards render progressPage.items instead of filteredRisks', () => {
    const src = read('components/risk-profile/RiskHeatMap.vue')
    expect(src).not.toMatch(/v-for="\(risk, index\) in filteredRisks"/)
    expect(src).toMatch(/v-for="\(risk, index\) in progressPage\.items"/)
  })

  it('AnnualAuditTable binds v-model:page and drops ignored :pagination prop', () => {
    const src = read('components/annual-audit/AnnualAuditTable.vue')
    expect(src).not.toMatch(/:pagination="store\.pagination"/)
    expect(src).toMatch(/v-model:page="currentPage"/)
  })

  it('Settings devices page uses Nuxt UI v4 UTable :data, #*-cell slots, and UModal v-model:open', () => {
    const src = read('pages/settings/devices.vue')
    expect(src).not.toMatch(/<UTable\s+:rows=/)
    expect(src).not.toMatch(/#created_at-data|#actions-data/)
    expect(src).not.toMatch(/<UModal\s+v-model=/)
    expect(src).toMatch(/<UTable\s+:data="devices"/)
    expect(src).toMatch(/#created_at-cell/)
    expect(src).toMatch(/#actions-cell/)
    expect(src).toMatch(/<UModal\s+v-model:open="showQRModal"/)
  })

  it('all 5 AuditFieldwork tables delete by row.original instead of page-relative row.index', () => {
    for (const file of [
      'components/audit-fieldwork/AuditFieldworkDocument.vue',
      'components/audit-fieldwork/AuditFieldworkInterview.vue',
      'components/audit-fieldwork/AuditFieldworkObservation.vue',
      'components/audit-fieldwork/AuditFieldworkSample.vue',
      'components/audit-fieldwork/AuditFieldworkTestControls.vue'
    ]) {
      const src = read(file)
      expect(src, file).not.toMatch(/store\.delete\w+\(row\.index\)/)
      expect(src, file).toMatch(/store\.delete\w+\(row\.original\)/)
    }
  })
})
