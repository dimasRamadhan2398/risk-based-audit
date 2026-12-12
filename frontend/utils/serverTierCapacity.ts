export type ServerTierId = 'starter' | 'demo' | 'standard' | 'prod'

export type CapacitySeverity = 'optimal' | 'warning' | 'critical'

export interface ServerTierSpec {
  tierId: ServerTierId
  tierLabel: string
  ramSpec: string
  cpuSpec: string
  storageSpec: string
  description: string
  chunkSize: number
  maxParallelTables: number
  maxConnectionsPerSource: number
  sampleSizeAi: number
  recommendedMaxRowsPerTable: number
  safeMaxRowsPerTable: number
  recommendedTotalRowsPerSync: number
  safeMaxTotalRowsPerSync: number
  recommendedPreviewLimit: number
  maxPreviewLimit: number
  detectedRamGb?: number | null
  detectedCpuCores?: number | null
  autoDetected?: boolean
}

export interface ServerCapacityState {
  activeTier: ServerTierSpec
  tiers: ServerTierSpec[]
  source: 'data_hub' | 'fallback' | 'manual'
  dataHubAvailable: boolean
}

export interface RowLimitPreset {
  label: string
  value: number
  badge?: string
  isRecommended?: boolean
  isUnlimited?: boolean
}

export interface RowLimitEvaluation {
  severity: CapacitySeverity
  effectiveLimit: number
  estimatedRowsToPull: number
  utilizationPct: number
  exceedsRecommended: boolean
  exceedsSafeCapacity: boolean
  isUnlimited: boolean
  recommendedLimit: number
  safeMaxLimit: number
  title: string
  message: string
  shortBadge: string
}

export interface ExceedingTableSummary {
  tableName: string
  requestedLimit: number
  tableRowCount: number
  estimatedRows: number
  severity: CapacitySeverity
  reason: string
}

export interface AggregateSyncCapacityEvaluation {
  severity: CapacitySeverity
  tier: ServerTierSpec
  tableCount: number
  totalEstimatedRows: number
  unlimitedTableCount: number
  exceedingTables: ExceedingTableSummary[]
  utilizationPct: number
  exceedsRecommended: boolean
  exceedsSafeCapacity: boolean
  title: string
  message: string
}

export const DEFAULT_SERVER_TIERS: ServerTierSpec[] = [
  {
    tierId: 'starter',
    tierLabel: 'Tier 1',
    ramSpec: '≤ 4 GB RAM',
    cpuSpec: '1–2 vCPU',
    storageSpec: '40–80 GB SSD',
    description: 'Cocok untuk pengembangan lokal, pengujian awal, atau dataset skala kecil.',
    chunkSize: 10000,
    maxParallelTables: 1,
    maxConnectionsPerSource: 1,
    sampleSizeAi: 50000,
    recommendedMaxRowsPerTable: 5000,
    safeMaxRowsPerTable: 20000,
    recommendedTotalRowsPerSync: 25000,
    safeMaxTotalRowsPerSync: 50000,
    recommendedPreviewLimit: 100,
    maxPreviewLimit: 500,
  },
  {
    tierId: 'demo',
    tierLabel: 'Tier 2',
    ramSpec: '8 GB RAM',
    cpuSpec: '2–4 vCPU',
    storageSpec: '100 GB NVMe SSD',
    description: 'Standar VPS demo/evaluasi dengan keseimbangan performa UI, Data Hub, dan AI.',
    chunkSize: 50000,
    maxParallelTables: 1,
    maxConnectionsPerSource: 2,
    sampleSizeAi: 200000,
    recommendedMaxRowsPerTable: 25000,
    safeMaxRowsPerTable: 100000,
    recommendedTotalRowsPerSync: 100000,
    safeMaxTotalRowsPerSync: 250000,
    recommendedPreviewLimit: 250,
    maxPreviewLimit: 1000,
  },
  {
    tierId: 'standard',
    tierLabel: 'Tier 3',
    ramSpec: '16–32 GB RAM',
    cpuSpec: '4–8 vCPU',
    storageSpec: '250–500 GB NVMe SSD',
    description: 'Untuk lingkungan staging atau produksi skala menengah dengan multi-database.',
    chunkSize: 75000,
    maxParallelTables: 2,
    maxConnectionsPerSource: 3,
    sampleSizeAi: 500000,
    recommendedMaxRowsPerTable: 100000,
    safeMaxRowsPerTable: 500000,
    recommendedTotalRowsPerSync: 500000,
    safeMaxTotalRowsPerSync: 1500000,
    recommendedPreviewLimit: 500,
    maxPreviewLimit: 2500,
  },
  {
    tierId: 'prod',
    tierLabel: 'Tier 4',
    ramSpec: '64–128 GB RAM',
    cpuSpec: '16–32 vCPU',
    storageSpec: '1–2 TB Enterprise NVMe',
    description: 'Server produksi klien skala besar (1 TB+, 50+ pengguna bersamaan, multi-database).',
    chunkSize: 100000,
    maxParallelTables: 3,
    maxConnectionsPerSource: 4,
    sampleSizeAi: 1000000,
    recommendedMaxRowsPerTable: 500000,
    safeMaxRowsPerTable: 2000000,
    recommendedTotalRowsPerSync: 2000000,
    safeMaxTotalRowsPerSync: 5000000,
    recommendedPreviewLimit: 1000,
    maxPreviewLimit: 5000,
  },
]

export function getServerTierById(
  tierId?: string | null,
  tiers: ServerTierSpec[] = DEFAULT_SERVER_TIERS
): ServerTierSpec {
  const norm = String(tierId || '').trim().toLowerCase()
  const found = tiers.find(t => t.tierId === norm)
  return found || tiers.find(t => t.tierId === 'demo') || DEFAULT_SERVER_TIERS[1]!
}

export function normalizeServerTierSpec(raw: any): ServerTierSpec {
  const rawId = String(raw?.tierId || raw?.tier_id || raw?.profile || 'demo').trim().toLowerCase()
  const base = getServerTierById(rawId)
  const num = (val: unknown, fallback: number): number => {
    const parsed = Number(val)
    return Number.isFinite(parsed) && parsed > 0 ? Math.floor(parsed) : fallback
  }

  return {
    tierId: base.tierId,
    tierLabel: String(raw?.tierLabel || raw?.tier_label || base.tierLabel),
    ramSpec: String(raw?.ramSpec || raw?.ram_spec || base.ramSpec),
    cpuSpec: String(raw?.cpuSpec || raw?.cpu_spec || base.cpuSpec),
    storageSpec: String(raw?.storageSpec || raw?.storage_spec || base.storageSpec),
    description: String(raw?.description || base.description),
    chunkSize: num(raw?.chunkSize ?? raw?.chunk_size, base.chunkSize),
    maxParallelTables: num(raw?.maxParallelTables ?? raw?.max_parallel_tables, base.maxParallelTables),
    maxConnectionsPerSource: num(raw?.maxConnectionsPerSource ?? raw?.max_connections_per_source, base.maxConnectionsPerSource),
    sampleSizeAi: num(raw?.sampleSizeAi ?? raw?.sample_size_ai, base.sampleSizeAi),
    recommendedMaxRowsPerTable: num(
      raw?.recommendedMaxRowsPerTable ?? raw?.recommended_max_rows_per_table,
      base.recommendedMaxRowsPerTable
    ),
    safeMaxRowsPerTable: num(
      raw?.safeMaxRowsPerTable ?? raw?.safe_max_rows_per_table,
      base.safeMaxRowsPerTable
    ),
    recommendedTotalRowsPerSync: num(
      raw?.recommendedTotalRowsPerSync ?? raw?.recommended_total_rows_per_sync,
      base.recommendedTotalRowsPerSync
    ),
    safeMaxTotalRowsPerSync: num(
      raw?.safeMaxTotalRowsPerSync ?? raw?.safe_max_total_rows_per_sync,
      base.safeMaxTotalRowsPerSync
    ),
    recommendedPreviewLimit: num(
      raw?.recommendedPreviewLimit ?? raw?.recommended_preview_limit,
      base.recommendedPreviewLimit
    ),
    maxPreviewLimit: num(
      raw?.maxPreviewLimit ?? raw?.max_preview_limit,
      base.maxPreviewLimit
    ),
    detectedRamGb: raw?.detectedRamGb ?? raw?.detected_ram_gb ?? null,
    detectedCpuCores: raw?.detectedCpuCores ?? raw?.detected_cpu_cores ?? null,
    autoDetected: Boolean(raw?.autoDetected ?? raw?.auto_detected ?? false),
  }
}

export function normalizeCustomRowLimit(value: unknown): number {
  if (value === null || value === undefined || value === '') return 0
  const parsed = Number(value)
  if (!Number.isFinite(parsed) || parsed <= 0) return 0
  return Math.floor(parsed)
}

export function formatRowCountId(value: number): string {
  return Math.max(0, Math.floor(Number(value) || 0)).toLocaleString('id-ID')
}

export function getQuickLimitPresetsForTier(tier: ServerTierSpec): RowLimitPreset[] {
  const lightLimit = Math.max(500, Math.round(tier.recommendedMaxRowsPerTable / 5))
  return [
    {
      label: `${formatRowCountId(lightLimit)} (Ringan)`,
      value: lightLimit,
    },
    {
      label: `${formatRowCountId(tier.recommendedMaxRowsPerTable)} (Rekomendasi)`,
      value: tier.recommendedMaxRowsPerTable,
      badge: 'Optimal',
      isRecommended: true,
    },
    {
      label: `${formatRowCountId(tier.safeMaxRowsPerTable)} (Maks. Aman)`,
      value: tier.safeMaxRowsPerTable,
    },
    {
      label: 'Tanpa Batas (Full)',
      value: 0,
      isUnlimited: true,
    },
  ]
}

export function evaluateTablePullCapacity(params: {
  rowLimit?: number | null
  connectionDefaultLimit?: number | null
  tableRowCount?: number | null
  tier: ServerTierSpec
  tableName?: string
}): RowLimitEvaluation {
  const { tier, tableName } = params
  const perTable = normalizeCustomRowLimit(params.rowLimit)
  const connDefault = normalizeCustomRowLimit(params.connectionDefaultLimit)
  const effectiveLimit = perTable > 0 ? perTable : connDefault
  const isUnlimited = effectiveLimit === 0
  const knownRowCount =
    params.tableRowCount !== undefined && params.tableRowCount !== null && Number(params.tableRowCount) > 0
      ? Math.floor(Number(params.tableRowCount))
      : 0

  const estimatedRowsToPull =
    knownRowCount > 0
      ? isUnlimited
        ? knownRowCount
        : Math.min(knownRowCount, effectiveLimit)
      : effectiveLimit

  const rec = tier.recommendedMaxRowsPerTable
  const safeMax = tier.safeMaxRowsPerTable
  const tableLabel = tableName ? `tabel '${tableName}'` : 'setiap tabel'

  if (!isUnlimited) {
    const utilizationPct = Math.round((effectiveLimit / Math.max(1, safeMax)) * 100)
    if (effectiveLimit > safeMax) {
      return {
        severity: 'critical',
        effectiveLimit,
        estimatedRowsToPull,
        utilizationPct,
        exceedsRecommended: true,
        exceedsSafeCapacity: true,
        isUnlimited: false,
        recommendedLimit: rec,
        safeMaxLimit: safeMax,
        title: 'Melebihi Kapasitas Tier Server',
        message: `Batas penarikan ${formatRowCountId(effectiveLimit)} baris pada ${tableLabel} melebihi kapasitas aman ${tier.tierLabel} (maks. aman ${formatRowCountId(safeMax)} baris/tabel, rekomendasi ${formatRowCountId(rec)} baris/tabel). Risiko RAM tinggi, query timeout, atau performa AuditSphere melambat.`,
        shortBadge: `Melebihi Kapasitas (${utilizationPct}%)`,
      }
    }

    if (effectiveLimit > rec) {
      return {
        severity: 'warning',
        effectiveLimit,
        estimatedRowsToPull,
        utilizationPct,
        exceedsRecommended: true,
        exceedsSafeCapacity: false,
        isUnlimited: false,
        recommendedLimit: rec,
        safeMaxLimit: safeMax,
        title: 'Di Atas Rekomendasi Optimal',
        message: `Batas penarikan ${formatRowCountId(effectiveLimit)} baris pada ${tableLabel} berada di atas rekomendasi optimal ${tier.tierLabel} (${formatRowCountId(rec)} baris/tabel). Masih dalam batas aman (${formatRowCountId(safeMax)} baris), namun waktu sync & beban memori akan meningkat.`,
        shortBadge: `Di Atas Rekomendasi (${utilizationPct}%)`,
      }
    }

    return {
      severity: 'optimal',
      effectiveLimit,
      estimatedRowsToPull,
      utilizationPct,
      exceedsRecommended: false,
      exceedsSafeCapacity: false,
      isUnlimited: false,
      recommendedLimit: rec,
      safeMaxLimit: safeMax,
      title: 'Optimal untuk Tier Server',
      message: `Batas penarikan ${formatRowCountId(effectiveLimit)} baris sesuai rekomendasi ${tier.tierLabel} (≤ ${formatRowCountId(rec)} baris/tabel). Performa AuditSphere tetap mulus.`,
      shortBadge: 'Optimal',
    }
  }

  // Unlimited (effectiveLimit === 0)
  if (knownRowCount > 0) {
    const utilizationPct = Math.round((knownRowCount / Math.max(1, safeMax)) * 100)
    if (knownRowCount > safeMax) {
      return {
        severity: 'critical',
        effectiveLimit: 0,
        estimatedRowsToPull: knownRowCount,
        utilizationPct,
        exceedsRecommended: true,
        exceedsSafeCapacity: true,
        isUnlimited: true,
        recommendedLimit: rec,
        safeMaxLimit: safeMax,
        title: 'Penarikan Full Melebihi Kapasitas Tier',
        message: `Penarikan Tanpa Batas pada ${tableLabel} (${formatRowCountId(knownRowCount)} baris) melebihi kapasitas aman ${tier.tierLabel} (${formatRowCountId(safeMax)} baris/tabel). Sangat disarankan menetapkan batas maksimal ${formatRowCountId(rec)} baris agar aplikasi tetap stabil.`,
        shortBadge: `Melebihi Kapasitas (${utilizationPct}%)`,
      }
    }
    if (knownRowCount > rec) {
      return {
        severity: 'warning',
        effectiveLimit: 0,
        estimatedRowsToPull: knownRowCount,
        utilizationPct,
        exceedsRecommended: true,
        exceedsSafeCapacity: false,
        isUnlimited: true,
        recommendedLimit: rec,
        safeMaxLimit: safeMax,
        title: 'Penarikan Full Di Atas Rekomendasi',
        message: `Penarikan Tanpa Batas pada ${tableLabel} (${formatRowCountId(knownRowCount)} baris) melebihi rekomendasi optimal ${tier.tierLabel} (${formatRowCountId(rec)} baris/tabel).`,
        shortBadge: `Di Atas Rekomendasi (${utilizationPct}%)`,
      }
    }
    return {
      severity: 'optimal',
      effectiveLimit: 0,
      estimatedRowsToPull: knownRowCount,
      utilizationPct,
      exceedsRecommended: false,
      exceedsSafeCapacity: false,
      isUnlimited: true,
      recommendedLimit: rec,
      safeMaxLimit: safeMax,
      title: 'Penarikan Full Aman',
      message: `Total populasi ${tableLabel} (${formatRowCountId(knownRowCount)} baris) masih berada di bawah batas optimal ${tier.tierLabel} (${formatRowCountId(rec)} baris/tabel).`,
      shortBadge: 'Optimal (Full)',
    }
  }

  // Unlimited with unknown table row count (connection-level setting)
  return {
    severity: 'warning',
    effectiveLimit: 0,
    estimatedRowsToPull: 0,
    utilizationPct: 0,
    exceedsRecommended: true,
    exceedsSafeCapacity: false,
    isUnlimited: true,
    recommendedLimit: rec,
    safeMaxLimit: safeMax,
    title: 'Mode Tanpa Batas (Full Sync)',
    message: `Penarikan data tidak dibatasi (Full). Pada ${tier.tierLabel}, disarankan membatasi penarikan maksimal ${formatRowCountId(rec)} baris/tabel (maks. aman ${formatRowCountId(safeMax)} baris) untuk mencegah beban berlebih pada tabel berukuran besar.`,
    shortBadge: 'Tanpa Batas',
  }
}

export function evaluateConnectionSyncCapacity(params: {
  tables: Array<{ tableName: string; rowCount?: number | null; rowLimit?: number | null }>
  connectionDefaultLimit?: number | null
  tier: ServerTierSpec
}): AggregateSyncCapacityEvaluation {
  const { tier } = params
  const connDefault = normalizeCustomRowLimit(params.connectionDefaultLimit)

  // Deduplicate by unique table name; keep highest positive explicit rowLimit (matches worker.py)
  const uniqueMap = new Map<string, { tableName: string; rowCount: number; rowLimit: number }>()
  for (const item of params.tables || []) {
    if (!item?.tableName) continue
    const key = item.tableName.trim().toLowerCase()
    const lim = normalizeCustomRowLimit(item.rowLimit)
    const rc = Math.max(0, Math.floor(Number(item.rowCount) || 0))
    const prev = uniqueMap.get(key)
    if (!prev) {
      uniqueMap.set(key, { tableName: item.tableName, rowCount: rc, rowLimit: lim })
    } else {
      uniqueMap.set(key, {
        tableName: prev.tableName,
        rowCount: Math.max(prev.rowCount, rc),
        rowLimit: lim > 0 && prev.rowLimit > 0 ? Math.max(prev.rowLimit, lim) : (lim || prev.rowLimit),
      })
    }
  }

  let totalEstimatedRows = 0
  let unlimitedTableCount = 0
  const exceedingTables: ExceedingTableSummary[] = []
  let hasTableCritical = false
  let hasTableWarning = false

  for (const t of uniqueMap.values()) {
    const ev = evaluateTablePullCapacity({
      tableName: t.tableName,
      tableRowCount: t.rowCount,
      rowLimit: t.rowLimit,
      connectionDefaultLimit: connDefault,
      tier,
    })
    if (ev.isUnlimited) unlimitedTableCount++
    totalEstimatedRows += ev.estimatedRowsToPull

    if (ev.severity === 'critical') {
      hasTableCritical = true
      exceedingTables.push({
        tableName: t.tableName,
        requestedLimit: ev.effectiveLimit,
        tableRowCount: t.rowCount,
        estimatedRows: ev.estimatedRowsToPull,
        severity: 'critical',
        reason: ev.message,
      })
    } else if (ev.severity === 'warning') {
      hasTableWarning = true
      exceedingTables.push({
        tableName: t.tableName,
        requestedLimit: ev.effectiveLimit,
        tableRowCount: t.rowCount,
        estimatedRows: ev.estimatedRowsToPull,
        severity: 'warning',
        reason: ev.message,
      })
    }
  }

  const totalUtilizationPct = Math.round(
    (totalEstimatedRows / Math.max(1, tier.safeMaxTotalRowsPerSync)) * 100
  )
  const totalExceedsSafe = totalEstimatedRows > tier.safeMaxTotalRowsPerSync
  const totalExceedsRecommended = totalEstimatedRows > tier.recommendedTotalRowsPerSync

  let severity: CapacitySeverity = 'optimal'
  if (totalExceedsSafe || hasTableCritical) {
    severity = 'critical'
  } else if (totalExceedsRecommended || hasTableWarning) {
    severity = 'warning'
  }

  let title = `Kapasitas Optimal — ${tier.tierLabel}`
  let message = `Estimasi total penarikan ${formatRowCountId(totalEstimatedRows)} baris (${uniqueMap.size} tabel) sesuai dengan kapasitas optimal ${tier.tierLabel} (rekomendasi ≤ ${formatRowCountId(tier.recommendedTotalRowsPerSync)} baris/sync).`

  if (severity === 'critical') {
    title = `Peringatan: Melebihi Kapasitas ${tier.tierLabel}!`
    if (totalExceedsSafe) {
      message = `Estimasi total penarikan ${formatRowCountId(totalEstimatedRows)} baris dari ${uniqueMap.size} tabel melampaui batas aman server (${formatRowCountId(tier.safeMaxTotalRowsPerSync)} baris/sync). Kurangi batas baris atau klik "Terapkan Batas Rekomendasi" agar AuditSphere tetap lancar.`
    } else {
      const names = exceedingTables
        .filter(e => e.severity === 'critical')
        .map(e => e.tableName)
        .slice(0, 3)
        .join(', ')
      message = `Terdapat tabel (${names}) yang konfigurasi batas penarikannya melebihi kapasitas aman ${tier.tierLabel} (${formatRowCountId(tier.safeMaxRowsPerTable)} baris/tabel). Disarankan menurunkan batas penarikan ke ${formatRowCountId(tier.recommendedMaxRowsPerTable)} baris/tabel.`
    }
  } else if (severity === 'warning') {
    title = `Perhatian: Di Atas Rekomendasi Optimal ${tier.tierLabel}`
    message = `Estimasi penarikan ${formatRowCountId(totalEstimatedRows)} baris masih di bawah batas maksimal aman (${formatRowCountId(tier.safeMaxTotalRowsPerSync)} baris/sync), namun melebihi rekomendasi optimal (${formatRowCountId(tier.recommendedTotalRowsPerSync)} baris/sync). Pertimbangkan pembatasan agar performa tetap responsif.`
  }

  return {
    severity,
    tier,
    tableCount: uniqueMap.size,
    totalEstimatedRows,
    unlimitedTableCount,
    exceedingTables,
    utilizationPct: totalUtilizationPct,
    exceedsRecommended: totalExceedsRecommended || hasTableWarning || hasTableCritical,
    exceedsSafeCapacity: totalExceedsSafe || hasTableCritical,
    title,
    message,
  }
}
