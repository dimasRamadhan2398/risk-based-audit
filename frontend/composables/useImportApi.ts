import { getMasterServiceBaseUrl, getRiskServiceBaseUrl } from '~/composables/useApiUrl'
import type {
  CommitResponse,
  ImportJob,
  ImportModuleInfo,
  ImportReport,
  ImportServiceKey,
  InspectResult,
  MappingProfile,
  MappingSpec,
  PreviewResponse,
  ProfileRequest,
} from '~/types/import'

export const ACTIVE_IMPORT_SERVICES: ImportServiceKey[] = ['master', 'risk']

export function serviceRoot(service: ImportServiceKey): string {
  switch (service) {
    case 'master':
      return `${getMasterServiceBaseUrl()}/master-imports`
    case 'risk':
      return `${getRiskServiceBaseUrl()}/risk-imports`
  }
}

const unwrap = <T>(response: unknown): T =>
  (response && typeof response === 'object' && 'data' in response
    ? (response as { data: unknown }).data
    : response) as T

function normalizeReport(report?: ImportReport | null): ImportReport {
  return {
    dry_run: Boolean(report?.dry_run),
    total: report?.total ?? 0,
    create: report?.create ?? 0,
    update: report?.update ?? 0,
    unchanged: report?.unchanged ?? 0,
    invalid: report?.invalid ?? 0,
    failed: report?.failed ?? 0,
    skipped: report?.skipped ?? 0,
    stopped: Boolean(report?.stopped),
    errors: Array.isArray(report?.errors) ? report!.errors : [],
    errors_truncated: Boolean(report?.errors_truncated),
    rows: Array.isArray(report?.rows) ? report!.rows : [],
    ignored_columns: Array.isArray(report?.ignored_columns) ? report!.ignored_columns : undefined,
  }
}

function normalizeInspectResult(res: InspectResult): InspectResult {
  return {
    ...res,
    sheets: Array.isArray(res?.sheets) ? res.sheets : [],
    headers: Array.isArray(res?.headers) ? res.headers : [],
    suggestions: Array.isArray(res?.suggestions) ? res.suggestions : [],
    value_suggestions: Array.isArray(res?.value_suggestions) ? res.value_suggestions : [],
    missing_required: Array.isArray(res?.missing_required) ? res.missing_required : [],
    sample_rows: Array.isArray(res?.sample_rows) ? res.sample_rows : [],
  }
}

function triggerBlobDownload(blob: Blob, filename: string) {
  if (typeof window === 'undefined' || typeof document === 'undefined') return
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export interface ImportApiErrorInfo {
  code?: string
  message: string
  details?: string[]
  report?: ImportReport
  jobId?: string
}

export function extractImportApiError(err: unknown, fallback = 'Request failed'): ImportApiErrorInfo {
  if (!err || typeof err !== 'object') {
    return { message: typeof err === 'string' && err ? err : fallback }
  }
  const e = err as Record<string, any>
  const data = (e.data && typeof e.data === 'object' ? e.data : {}) as Record<string, any>
  const nested = (data.error && typeof data.error === 'object' ? data.error : {}) as Record<string, any>
  const code = (data.code || nested.code) as string | undefined
  const message =
    (typeof nested.message === 'string' && nested.message) ||
    (typeof data.message === 'string' && data.message) ||
    (typeof e.statusMessage === 'string' && e.statusMessage) ||
    (typeof e.message === 'string' && e.message) ||
    fallback
  const details = Array.isArray(nested.details)
    ? nested.details.map(String)
    : Array.isArray(data.details)
      ? data.details.map(String)
      : undefined
  const payload = (data.data && typeof data.data === 'object' ? data.data : {}) as Record<string, any>
  return {
    code,
    message,
    details,
    report: payload.report as ImportReport | undefined,
    jobId: typeof payload.job_id === 'string' ? payload.job_id : undefined,
  }
}

export const useImportApi = () => {
  const fetchModules = async (service?: ImportServiceKey): Promise<ImportModuleInfo[]> => {
    const services = service ? [service] : ACTIVE_IMPORT_SERVICES
    const settled = await Promise.allSettled(
      services.map(async (svc) => {
        const res = await $fetch<unknown>(`${serviceRoot(svc)}/modules`, {
          method: 'GET',
        })
        const list = unwrap<Omit<ImportModuleInfo, 'service'>[]>(res)
        return (Array.isArray(list) ? list : []).map(m => ({ ...m, service: svc }))
      }),
    )
    const all: ImportModuleInfo[] = []
    let succeeded = 0
    let firstError: unknown
    for (const r of settled) {
      if (r.status === 'fulfilled') {
        succeeded++
        all.push(...r.value)
      } else if (firstError === undefined) {
        firstError = r.reason
      }
    }
    if (succeeded === 0 && firstError !== undefined) {
      throw firstError
    }
    all.sort((a, b) => (a.group !== b.group ? a.group.localeCompare(b.group) : a.title.localeCompare(b.title)))
    return all
  }

  const downloadTemplate = async (mod: ImportModuleInfo): Promise<void> => {
    const blob = await $fetch<Blob>(
      `${serviceRoot(mod.service)}/modules/${encodeURIComponent(mod.module)}/template`,
      {
        method: 'GET',
        responseType: 'blob',
      },
    )
    const fileSlug = mod.module.replace(/\./g, '-')
    triggerBlobDownload(blob, `template-${fileSlug}.xlsx`)
  }

  const inspectFile = async (
    mod: ImportModuleInfo,
    file: File,
    opts?: { sheet?: string; headerRow?: number; profileId?: string },
  ): Promise<InspectResult> => {
    const form = new FormData()
    form.append('file', file)
    if (opts?.sheet) form.append('sheet', opts.sheet)
    if (opts?.headerRow !== undefined && opts.headerRow > 0) {
      form.append('header_row', String(opts.headerRow))
    }
    if (opts?.profileId) form.append('profile_id', opts.profileId)

    const res = await $fetch<unknown>(
      `${serviceRoot(mod.service)}/modules/${encodeURIComponent(mod.module)}/inspect`,
      {
        method: 'POST',
        body: form,
      },
    )
    return normalizeInspectResult(unwrap<InspectResult>(res))
  }

  const previewFile = async (
    mod: ImportModuleInfo,
    file: File,
    opts?: { mapping?: MappingSpec; profileId?: string },
  ): Promise<PreviewResponse> => {
    const form = new FormData()
    form.append('file', file)
    if (opts?.mapping) {
      form.append('mapping', JSON.stringify(opts.mapping))
    } else if (opts?.profileId) {
      form.append('profile_id', opts.profileId)
    }

    const res = await $fetch<unknown>(
      `${serviceRoot(mod.service)}/modules/${encodeURIComponent(mod.module)}/preview`,
      {
        method: 'POST',
        body: form,
      },
    )
    const parsed = unwrap<PreviewResponse>(res)
    return {
      ...parsed,
      report: normalizeReport(parsed?.report),
    }
  }

  const commitJob = async (
    service: ImportServiceKey,
    jobId: string,
    skipInvalid = false,
  ): Promise<CommitResponse> => {
    const res = await $fetch<unknown>(
      `${serviceRoot(service)}/jobs/${encodeURIComponent(jobId)}/commit`,
      {
        method: 'POST',
        body: { skip_invalid: skipInvalid },
      },
    )
    const parsed = unwrap<CommitResponse>(res)
    return {
      ...parsed,
      report: normalizeReport(parsed?.report),
    }
  }

  const fetchJobs = async (opts?: {
    service?: ImportServiceKey
    module?: string
    limit?: number
  }): Promise<ImportJob[]> => {
    const services = opts?.service ? [opts.service] : ACTIVE_IMPORT_SERVICES
    const settled = await Promise.allSettled(
      services.map(async (service) => {
        const res = await $fetch<unknown>(`${serviceRoot(service)}/jobs`, {
          method: 'GET',
          query: {
            module: opts?.module || undefined,
            limit: opts?.limit || undefined,
          },
        })
        const list = unwrap<ImportJob[]>(res)
        return (Array.isArray(list) ? list : []).map(j => ({ ...j, service }))
      }),
    )
    const all: ImportJob[] = []
    let succeeded = 0
    let firstError: unknown
    for (const r of settled) {
      if (r.status === 'fulfilled') {
        succeeded++
        all.push(...r.value)
      } else if (firstError === undefined) {
        firstError = r.reason
      }
    }
    if (succeeded === 0 && firstError !== undefined) {
      throw firstError
    }
    all.sort((a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime())
    return all
  }

  const fetchJobDetail = async (service: ImportServiceKey, jobId: string): Promise<ImportJob> => {
    const res = await $fetch<unknown>(
      `${serviceRoot(service)}/jobs/${encodeURIComponent(jobId)}`,
      { method: 'GET' },
    )
    const job = unwrap<ImportJob>(res)
    return {
      ...job,
      report: job?.report ? normalizeReport(job.report) : job?.report,
      service,
    }
  }

  const downloadJobErrors = async (service: ImportServiceKey, jobId: string): Promise<void> => {
    const blob = await $fetch<Blob>(
      `${serviceRoot(service)}/jobs/${encodeURIComponent(jobId)}/errors.xlsx`,
      {
        method: 'GET',
        responseType: 'blob',
      },
    )
    triggerBlobDownload(blob, `import-errors-${jobId.slice(0, 8)}.xlsx`)
  }

  const fetchProfiles = async (mod: ImportModuleInfo): Promise<MappingProfile[]> => {
    const res = await $fetch<unknown>(
      `${serviceRoot(mod.service)}/modules/${encodeURIComponent(mod.module)}/mappings`,
      { method: 'GET' },
    )
    const list = unwrap<MappingProfile[]>(res)
    return Array.isArray(list) ? list : []
  }

  const createProfile = async (
    mod: ImportModuleInfo,
    body: ProfileRequest,
  ): Promise<MappingProfile> => {
    const res = await $fetch<unknown>(
      `${serviceRoot(mod.service)}/modules/${encodeURIComponent(mod.module)}/mappings`,
      {
        method: 'POST',
        body,
      },
    )
    return unwrap<MappingProfile>(res)
  }

  const updateProfile = async (
    service: ImportServiceKey,
    profileId: string,
    body: ProfileRequest,
  ): Promise<MappingProfile> => {
    const res = await $fetch<unknown>(
      `${serviceRoot(service)}/mappings/${encodeURIComponent(profileId)}`,
      {
        method: 'PUT',
        body,
      },
    )
    return unwrap<MappingProfile>(res)
  }

  const deleteProfile = async (service: ImportServiceKey, profileId: string): Promise<void> => {
    await $fetch(`${serviceRoot(service)}/mappings/${encodeURIComponent(profileId)}`, {
      method: 'DELETE',
    })
  }

  return {
    fetchModules,
    downloadTemplate,
    inspectFile,
    previewFile,
    commitJob,
    fetchJobs,
    fetchJobDetail,
    downloadJobErrors,
    fetchProfiles,
    createProfile,
    updateProfile,
    deleteProfile,
  }
}
