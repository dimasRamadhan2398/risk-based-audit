import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import { setActivePinia, createPinia } from 'pinia'
import fs from 'node:fs'
import path from 'node:path'
import { useAuthStore } from '../../stores/auth'
import { useRbac } from '../../composables/useRbac'
import { useImportApi, extractImportApiError } from '../../composables/useImportApi'
import { isImportCenterPath, isViewerBlockedPath } from '../../utils/viewerPolicy'
import {
  DEFAULT_MAX_IMPORT_BYTES,
  buildInitialColumnMap,
  buildInitialValueMaps,
  buildMappingSpecFromInspect,
  buildProvisionedAccountsCsv,
  confidenceBadgeMeta,
  formatFileSize,
  getMissingRequiredColumns,
  groupImportModules,
  jobStatusBadgeColor,
  mapImportErrorCode,
  mappingReasonKey,
  validateImportFile,
} from '../../utils/importCenter'
import type { ImportModuleInfo, InspectResult } from '../../types/import'

const read = (rel: string) => fs.readFileSync(path.resolve(__dirname, '../../', rel), 'utf8')

const sampleModule: ImportModuleInfo = {
  module: 'master.region',
  title: 'Region',
  group: 'Master Data',
  version: 1,
  key_columns: ['code'],
  service: 'master',
  limits: { max_file_bytes: DEFAULT_MAX_IMPORT_BYTES, max_rows: 5000 },
  columns: [
    { key: 'code', header: 'Kode Region', type: 'string', required: true, max_len: 30 },
    { key: 'name', header: 'Nama Region', type: 'string', required: true, max_len: 100 },
    { key: 'scope', header: 'Cakupan', type: 'enum', required: true, enum: ['DOMESTIC', 'INTERNATIONAL'] },
    { key: 'description', header: 'Deskripsi', type: 'string', required: false },
  ],
}

const sampleInspect: InspectResult = {
  sheets: ['Daftar Wilayah'],
  selected_sheet: 'Daftar Wilayah',
  header_row: 3,
  is_template: false,
  headers: [
    { index: 0, letter: 'A', name: 'Kode Regoin', inferred_type: 'string', non_empty_count: 2 },
    { index: 1, letter: 'B', name: 'Nama Wilayah', inferred_type: 'string', non_empty_count: 2 },
    { index: 2, letter: 'C', name: 'Lingkup', inferred_type: 'string', non_empty_count: 2 },
  ],
  suggestions: [
    {
      column_key: 'code', column_header: 'Kode Region', column_type: 'string', required: true,
      source_index: 0, source_header: 'Kode Regoin', confidence: 0.72, tier: 'medium', needs_review: true, reason: 'fuzzy_header',
    },
    {
      column_key: 'name', column_header: 'Nama Region', column_type: 'string', required: true,
      source_index: 1, source_header: 'Nama Wilayah', confidence: 0.9, tier: 'high', needs_review: false, reason: 'alias',
    },
    {
      column_key: 'scope', column_header: 'Cakupan', column_type: 'enum', required: true,
      enum: ['DOMESTIC', 'INTERNATIONAL'],
      source_index: 2, source_header: 'Lingkup', confidence: 1.0, tier: 'high', needs_review: false, reason: 'alias',
    },
    {
      column_key: 'description', column_header: 'Deskripsi', column_type: 'string', required: false,
      source_index: null, confidence: 0, tier: 'low', needs_review: true,
    },
  ],
  value_suggestions: [
    { column_key: 'scope', raw_value: 'Domestik', suggested_value: 'DOMESTIC', confidence: 0.9, count: 2 },
  ],
  suggested_value_maps: {
    scope: { Domestik: 'DOMESTIC' },
  },
}

describe('importCenter utilities', () => {
  it('validates file extension, non-empty size, and max byte limit', () => {
    expect(validateImportFile({ name: 'regions.xlsx', size: 1024 })).toEqual({ ok: true })
    expect(validateImportFile({ name: 'regions.csv', size: 1024 })).toEqual({ ok: false, code: 'NOT_XLSX' })
    expect(validateImportFile({ name: 'regions.xlsx', size: 0 })).toEqual({ ok: false, code: 'EMPTY' })
    expect(validateImportFile({ name: 'big.xlsx', size: DEFAULT_MAX_IMPORT_BYTES + 1 })).toEqual({ ok: false, code: 'TOO_LARGE' })
  })

  it('formats file sizes cleanly', () => {
    expect(formatFileSize(0)).toBe('0 B')
    expect(formatFileSize(500)).toBe('500 B')
    expect(formatFileSize(1536)).toBe('1.5 KB')
    expect(formatFileSize(2 * 1024 * 1024)).toBe('2.0 MB')
  })

  it('groups modules and builds mapping specs from inspection', () => {
    const grouped = groupImportModules([sampleModule])
    expect(grouped).toHaveLength(1)
    expect(grouped[0]!.group).toBe('Master Data')

    const colMap = buildInitialColumnMap(sampleInspect)
    expect(colMap).toEqual({ code: 0, name: 1, scope: 2, description: null })
    expect(getMissingRequiredColumns(sampleModule, colMap)).toHaveLength(0)

    const valMaps = buildInitialValueMaps(sampleInspect)
    expect(valMaps).toEqual({ scope: { Domestik: 'DOMESTIC' } })

    const spec = buildMappingSpecFromInspect(sampleInspect, colMap, valMaps)
    expect(spec.sheet).toBe('Daftar Wilayah')
    expect(spec.header_row).toBe(3)
    expect(spec.columns).toEqual([
      { column_key: 'code', source_header: 'Kode Regoin', source_index: 0 },
      { column_key: 'name', source_header: 'Nama Wilayah', source_index: 1 },
      { column_key: 'scope', source_header: 'Lingkup', source_index: 2 },
    ])
    expect(spec.value_maps).toEqual({ scope: { Domestik: 'DOMESTIC' } })

    const incomplete = { ...colMap, scope: null }
    expect(getMissingRequiredColumns(sampleModule, incomplete).map(c => c.key)).toEqual(['scope'])
  })

  it('maps confidence tiers, reasons, statuses, and error codes', () => {
    expect(confidenceBadgeMeta('high')).toEqual({ color: 'success', labelKey: 'importCenter.mapping.confidenceHigh' })
    expect(confidenceBadgeMeta('medium')).toEqual({ color: 'warning', labelKey: 'importCenter.mapping.confidenceMedium' })
    expect(confidenceBadgeMeta('low')).toEqual({ color: 'neutral', labelKey: 'importCenter.mapping.confidenceLow' })
    expect(mappingReasonKey('saved_profile')).toBe('importCenter.mapping.reasons.saved_profile')
    expect(jobStatusBadgeColor('completed')).toBe('success')
    expect(jobStatusBadgeColor('partial')).toBe('warning')
    expect(jobStatusBadgeColor('failed')).toBe('error')
    expect(mapImportErrorCode('REFERENCE_NOT_FOUND')).toBe('importCenter.errorCodes.REFERENCE_NOT_FOUND')
    for (const code of [
      'SELF_REFERENCE',
      'PARENT_ORDER',
      'CIRCULAR_REFERENCE',
      'ALREADY_EXISTS',
      'DUPLICATE_VALUE',
      'INVALID_FORMAT',
      'INVALID_OPTION',
      'REFERENCE_MISMATCH',
      'AMBIGUOUS_CITY',
      'LEVEL_HIERARCHY',
      'DEPTH_EXCEEDED',
      'ADMIN_REQUIRED',
      'INACTIVE_LOGIN_ACCOUNT',
      'LOGIN_EMAIL_TOO_LONG',
      'LOGIN_ACCOUNT_NOT_CONFIGURED',
      'LOCATION_MASTER_UNAVAILABLE',
      'DEPARTMENT_MASTER_UNAVAILABLE',
      'WEIGHT_SUM_INVALID',
      'COSO_COMPONENT_MISMATCH',
      'UNIVERSE_DEPTH_EXCEEDED',
      'FACTOR_WEIGHT_SUM_INVALID',
      'EMPLOYEE_MASTER_UNAVAILABLE',
      'INVALID_DATE_RANGE',
    ]) {
      expect(mapImportErrorCode(code)).toBe(`importCenter.errorCodes.${code}`)
    }
    expect(mapImportErrorCode('UNKNOWN_CUSTOM')).toBe('')
  })

  it('builds CSV for provisioned login accounts safely', () => {
    const csv = buildProvisionedAccountsCsv([
      {
        row: 2,
        employee_code: 'EMP-0001',
        full_name: '=Formula, Name',
        email: 'budi@aifl.co.id',
        status: 'created',
        username: 'budi@aifl.co.id',
        temporary_password: 'Tmp"Pass!1',
        seat_downgraded: true,
        assigned_roles: ['VIEWER'],
      },
      {
        row: 3,
        employee_code: 'EMP-0002',
        full_name: 'Siti Aminah',
        email: 'siti@aifl.co.id',
        status: 'linked',
        username: 'siti@aifl.co.id',
      },
    ])
    const lines = csv.split('\r\n')
    expect(lines).toHaveLength(3)
    expect(lines[1]).toContain('"\'=Formula, Name"')
    expect(lines[1]).toContain('"Tmp""Pass!1"')
    expect(lines[1]).toContain(',Yes,VIEWER')
    expect(lines[2]).toContain(',No,')
  })
})

describe('Import Center RBAC & route policy', () => {
  beforeEach(() => setActivePinia(createPinia()))

  const setRoles = (roles: string[]) => {
    const auth = useAuthStore()
    auth.user = { id: '1', username: 'u', email: 'u@test.com', fullName: 'U', roles } as never
  }

  it('allows ADMIN, AUDITOR, ADMIN+VIEWER, AUDITOR+VIEWER and blocks VIEWER, AUDITEE, DEPARTMENT_HEAD, EXECUTIVE', () => {
    for (const roles of [['ADMIN'], ['AUDITOR'], ['ADMIN', 'VIEWER'], ['AUDITOR', 'VIEWER']]) {
      setRoles(roles)
      expect(useRbac().canImportData.value, roles.join('+')).toBe(true)
    }
    for (const roles of [['VIEWER'], ['AUDITEE'], ['DEPARTMENT_HEAD'], ['EXECUTIVE']]) {
      setRoles(roles)
      expect(useRbac().canImportData.value, roles.join('+')).toBe(false)
    }
  })

  it('blocks /import-center for VIEWER in viewerPolicy', () => {
    expect(isImportCenterPath('/import-center')).toBe(true)
    expect(isImportCenterPath('/import-center?module=master.region')).toBe(true)
    expect(isViewerBlockedPath('/import-center')).toBe(true)
    expect(isImportCenterPath('/dashboard')).toBe(false)
  })
})

describe('useImportApi', () => {
  const originalFetch = globalThis.$fetch

  afterEach(() => {
    globalThis.$fetch = originalFetch
  })

  it('calls /master-imports endpoints without manual Authorization headers', async () => {
    const calls: Array<{ url: string; options: any }> = []
    globalThis.$fetch = vi.fn(async (url: string, options: any) => {
      calls.push({ url, options })
      if (url.endsWith('/modules')) return { success: true, data: [sampleModule] }
      if (url.endsWith('/template')) return new Blob(['PK\x03\x04'])
      if (url.endsWith('/inspect')) return { success: true, data: sampleInspect }
      if (url.endsWith('/preview')) return { success: true, data: { job_id: 'j1', status: 'previewed', report: { total: 1 } } }
      if (url.endsWith('/commit')) return { success: true, data: { job_id: 'j1', status: 'completed', report: { create: 1 } } }
      return { success: true, data: [] }
    }) as any

    const api = useImportApi()
    const mods = await api.fetchModules()
    expect(mods).toHaveLength(2)
    expect(mods.map(m => m.service).sort()).toEqual(['master', 'risk'])

    const file = new File(['PK\x03\x04'], 'test.xlsx', { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' })
    await api.inspectFile(sampleModule, file, { sheet: 'Daftar Wilayah', headerRow: 3 })
    await api.previewFile(sampleModule, file, { mapping: { columns: [{ column_key: 'code', source_header: 'Kode' }] } })
    await api.commitJob('master', 'j1', true)

    const riskMod: ImportModuleInfo = { ...sampleModule, module: 'risk.corporate_risk_profile', title: 'Corporate Risk Profile', group: 'Risk Profile & Audit Universe', service: 'risk' }
    await api.downloadTemplate(riskMod)
    const riskOnly = await api.fetchModules('risk')
    expect(riskOnly.every(m => m.service === 'risk')).toBe(true)

    expect(calls.map(c => c.url)).toEqual([
      '/api/v1/master-imports/modules',
      '/api/v1/risk-imports/modules',
      '/api/v1/master-imports/modules/master.region/inspect',
      '/api/v1/master-imports/modules/master.region/preview',
      '/api/v1/master-imports/jobs/j1/commit',
      '/api/v1/risk-imports/modules/risk.corporate_risk_profile/template',
      '/api/v1/risk-imports/modules',
    ])
    for (const c of calls) {
      expect(c.options?.headers?.Authorization).toBeUndefined()
    }
    expect(calls[2]!.options.body).toBeInstanceOf(FormData)
    expect(calls[3]!.options.body).toBeInstanceOf(FormData)
    expect(calls[4]!.options.body).toEqual({ skip_invalid: true })
  })

  it('keeps working modules when another service fails in fetchModules', async () => {
    globalThis.$fetch = vi.fn(async (url: string) => {
      if (url.includes('/risk-imports/')) throw new Error('risk-service unavailable')
      return { success: true, data: [sampleModule] }
    }) as any

    const mods = await useImportApi().fetchModules()
    expect(mods).toHaveLength(1)
    expect(mods[0]!.service).toBe('master')
  })

  it('normalizes Go nil slices (JSON null) into empty arrays across inspect, preview, commit, and job detail', async () => {
    globalThis.$fetch = vi.fn(async (url: string) => {
      if (url.endsWith('/inspect')) {
        return {
          success: true,
          data: {
            sheets: null,
            selected_sheet: 'Data',
            header_row: 1,
            is_template: true,
            headers: null,
            suggestions: null,
            value_suggestions: null,
            missing_required: null,
            sample_rows: null,
          },
        }
      }
      if (url.endsWith('/preview')) {
        return {
          success: true,
          data: {
            job_id: 'j-null',
            module: 'risk.corporate_risk_profile',
            file_name: 'template.xlsx',
            status: 'previewed',
            expires_at: '2026-12-16T06:00:00Z',
            report: { dry_run: true, total: 1, create: 1, errors: null, rows: null },
          },
        }
      }
      if (url.endsWith('/commit')) {
        return {
          success: true,
          data: {
            job_id: 'j-null',
            module: 'risk.corporate_risk_profile',
            status: 'completed',
            report: { dry_run: false, total: 1, create: 1, errors: null, rows: null },
          },
        }
      }
      return {
        success: true,
        data: {
          id: 'j-null',
          module: 'risk.corporate_risk_profile',
          status: 'previewed',
          report: { dry_run: true, total: 1, create: 1, errors: null, rows: null },
        },
      }
    }) as any

    const api = useImportApi()
    const file = new File(['PK\x03\x04'], 'template.xlsx', { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' })

    const insp = await api.inspectFile(sampleModule, file)
    expect(insp.headers).toEqual([])
    expect(insp.suggestions).toEqual([])
    expect(insp.sheets).toEqual([])
    expect(buildInitialColumnMap(insp)).toEqual({})

    const prev = await api.previewFile(sampleModule, file)
    expect(prev.report.errors).toEqual([])
    expect(prev.report.rows).toEqual([])

    const comm = await api.commitJob('risk', 'j-null', false)
    expect(comm.report.errors).toEqual([])
    expect(comm.report.rows).toEqual([])

    const detail = await api.fetchJobDetail('risk', 'j-null')
    expect(detail.report?.errors).toEqual([])
    expect(detail.report?.rows).toEqual([])
  })

  it('extracts structured backend errors cleanly', () => {
    const info = extractImportApiError({
      data: {
        code: 'HAS_ERRORS',
        error: { code: 'HAS_ERRORS', message: 'Rows invalid', details: ['Row 2'] },
        data: { job_id: 'j99' },
      },
    })
    expect(info.code).toBe('HAS_ERRORS')
    expect(info.message).toBe('Rows invalid')
    expect(info.details).toEqual(['Row 2'])
    expect(info.jobId).toBe('j99')
  })
})

describe('i18n and static integration wiring', () => {
  it('defines navigation.importCenter and matching importCenter trees in EN and ID', () => {
    const en = JSON.parse(read('locales/en/common.json'))
    const id = JSON.parse(read('locales/id/common.json'))
    const flat = (o: Record<string, any>, p = '', out: string[] = []) => {
      for (const [k, v] of Object.entries(o)) {
        const key = p ? `${p}.${k}` : k
        if (v && typeof v === 'object') flat(v, key, out)
        else {
          expect(typeof v).toBe('string')
          expect(String(v).trim().length, key).toBeGreaterThan(0)
          out.push(key)
        }
      }
      return out
    }
    expect(en.navigation.importCenter).toBeTruthy()
    expect(id.navigation.importCenter).toBeTruthy()
    expect(flat(id.importCenter).sort()).toEqual(flat(en.importCenter).sort())
  })

  it('wires sidebar, middleware, and contextual Region button', () => {
    const layout = read('layouts/default.vue')
    expect(layout).toContain("to: '/import-center'")
    expect(layout).toContain('canImportData')
    expect(layout).toContain('isImportCenterPath')

    const mw = read('middleware/02-viewer-readonly.global.ts')
    expect(mw).toContain('isImportCenterPath')
    expect(mw).toContain('canImportData')

    const regionPage = read('pages/master/region/index.vue')
    expect(regionPage).toContain('ImportWizardModal')
    expect(regionPage).toContain('module-id="master.region"')

    const companyPage = read('pages/master/company/index.vue')
    expect(companyPage).toContain('ImportWizardModal')
    expect(companyPage).toContain('module-id="master.company"')

    const locationPage = read('pages/master/location/index.vue')
    expect(locationPage).toContain('ImportWizardModal')
    expect(locationPage).toContain('module-id="master.location"')

    const jobRolePage = read('pages/master/job-role/index.vue')
    expect(jobRolePage).toContain('ImportWizardModal')
    expect(jobRolePage).toContain('module-id="master.job_role"')

    const departmentPage = read('pages/master/department/index.vue')
    expect(departmentPage).toContain('ImportWizardModal')
    expect(departmentPage).toContain('module-id="master.department"')

    const employeePage = read('pages/master/employee/index.vue')
    expect(employeePage).toContain('ImportWizardModal')
    expect(employeePage).toContain('module-id="master.employee"')

    const crpHeatmap = read('components/risk-profile/RiskHeatMap.vue')
    expect(crpHeatmap).toContain('ImportWizardModal')
    expect(crpHeatmap).toContain('module-id="risk.corporate_risk_profile"')

    const riskAppetitePage = read('pages/risk-appetite/index.vue')
    expect(riskAppetitePage).toContain('ImportWizardModal')
    expect(riskAppetitePage).toContain('module-id="risk.risk_appetite"')
    expect(riskAppetitePage).toContain('handleStatementsImported')

    const rcmPage = read('pages/risk-profile/risk-control-matrix/index.vue')
    expect(rcmPage).toContain('ImportWizardModal')
    expect(rcmPage).toContain('module-id="risk.rcm"')
    expect(rcmPage).toContain('handleRcmImported')

    const auPage = read('pages/risk-profile/audit-universe/index.vue')
    expect(auPage).toContain('ImportWizardModal')
    expect(auPage).toContain('module-id="risk.audit_universe"')
    expect(auPage).toContain('handleUniverseImported')

    const rfPage = read('pages/risk-profile/risk-factors/index.vue')
    expect(rfPage).toContain('ImportWizardModal')
    expect(rfPage).toContain('~/components/import-center/ImportWizardModal.vue')
    expect(rfPage).toContain('module-id="risk.risk_factor"')
    expect(rfPage).toContain('handleRiskFactorsImported')

    const mitTable = read('components/risk-mitigation/MitigationTable.vue')
    expect(mitTable).toContain('ImportWizardModal')
    expect(mitTable).toContain('~/components/import-center/ImportWizardModal.vue')
    expect(mitTable).toContain('module-id="risk.mitigation"')
    expect(mitTable).toContain('handleMitigationsImported')

    const apiComposable = read('composables/useImportApi.ts')
    expect(apiComposable).not.toMatch(/Authorization['"]?\s*[\]:]/)

    const wizard = read('components/import-center/ImportWizard.vue')
    expect(wizard).not.toMatch(/previewResult\.report\.(errors|rows)\.length/)
    expect(wizard).not.toContain('commitResult.report.errors.length')

    const apiAuth = read('plugins/api-auth.client.ts')
    expect(apiAuth).toContain('runWithContext')
    expect(apiAuth).toContain('isOnPublicAuthPage')
    expect(apiAuth).not.toMatch(/response\.status\s*===\s*401\s*&&\s*authStore\.isAuthenticated/)

    const wizardModal = read('components/import-center/ImportWizardModal.vue')
    expect(wizardModal).toContain('!authStore.token')
    expect(wizardModal).toContain('UNAUTHORIZED')

    for (const pagePath of [
      'pages/master/company/index.vue',
      'pages/master/department/index.vue',
      'pages/master/employee/index.vue',
      'pages/master/job-role/index.vue',
      'pages/risk-profile/risk-factors/index.vue',
      'pages/risk-profile/audit-universe/index.vue',
      'pages/risk-profile/index.vue',
      'pages/mitigation/index.vue',
    ]) {
      expect(read(pagePath)).toMatch(/middleware:\s*['"]auth['"]/)
    }
  })
})
