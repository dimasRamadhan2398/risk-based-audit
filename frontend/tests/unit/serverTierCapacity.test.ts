// @ts-nocheck
import { describe, it, expect } from 'vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import {
  DEFAULT_SERVER_TIERS,
  evaluateConnectionSyncCapacity,
  evaluateTablePullCapacity,
  formatRowCountId,
  getQuickLimitPresetsForTier,
  getServerTierById,
  normalizeCustomRowLimit,
  normalizeServerTierSpec,
} from '~/utils/serverTierCapacity'

describe('Server Tier Capacity & Custom Data Pull Row Limits', () => {
  it('defines 4 server tiers with strictly increasing optimal and safe row capacities', () => {
    expect(DEFAULT_SERVER_TIERS.map(t => t.tierId)).toEqual(['starter', 'demo', 'standard', 'prod'])
    expect(DEFAULT_SERVER_TIERS.map(t => t.tierLabel)).toEqual(['Tier 1', 'Tier 2', 'Tier 3', 'Tier 4'])

    let prevRec = 0
    let prevSafe = 0
    for (const tier of DEFAULT_SERVER_TIERS) {
      expect(tier.recommendedMaxRowsPerTable).toBeGreaterThan(prevRec)
      expect(tier.safeMaxRowsPerTable).toBeGreaterThan(prevSafe)
      expect(tier.recommendedMaxRowsPerTable).toBeLessThan(tier.safeMaxRowsPerTable)
      expect(tier.recommendedTotalRowsPerSync).toBeLessThan(tier.safeMaxTotalRowsPerSync)
      expect(tier.recommendedPreviewLimit).toBeLessThanOrEqual(tier.maxPreviewLimit)
      prevRec = tier.recommendedMaxRowsPerTable
      prevSafe = tier.safeMaxRowsPerTable
    }
  })

  it('normalizes snake_case API payloads and custom row limits safely', () => {
    const normalized = normalizeServerTierSpec({
      tier_id: 'standard',
      recommended_max_rows_per_table: 120000,
      safe_max_rows_per_table: 450000,
      detected_ram_gb: 24,
      detected_cpu_cores: 8,
      auto_detected: true,
    })

    expect(normalized.tierId).toBe('standard')
    expect(normalized.recommendedMaxRowsPerTable).toBe(120000)
    expect(normalized.safeMaxRowsPerTable).toBe(450000)
    expect(normalized.detectedRamGb).toBe(24)
    expect(normalized.detectedCpuCores).toBe(8)
    expect(normalized.autoDetected).toBe(true)

    expect(normalizeCustomRowLimit(undefined)).toBe(0)
    expect(normalizeCustomRowLimit('')).toBe(0)
    expect(normalizeCustomRowLimit(-500)).toBe(0)
    expect(normalizeCustomRowLimit('25000.9')).toBe(25000)
    expect(formatRowCountId(25000)).toContain('25')
  })

  it('generates tier-specific quick limit presets including recommended and unlimited options', () => {
    const demo = getServerTierById('demo')
    const presets = getQuickLimitPresetsForTier(demo)
    expect(presets).toHaveLength(4)
    expect(presets.find(p => p.isRecommended)?.value).toBe(demo.recommendedMaxRowsPerTable)
    expect(presets.find(p => p.isUnlimited)?.value).toBe(0)
  })

  it('evaluates per-table pull limits across optimal, warning, critical, and unlimited modes', () => {
    const demo = getServerTierById('demo') // rec: 25,000 | safe: 100,000

    // Optimal custom limit
    const optimal = evaluateTablePullCapacity({
      tableName: 'corporate_transactions',
      tableRowCount: 50000,
      rowLimit: 25000,
      tier: demo,
    })
    expect(optimal.severity).toBe('optimal')
    expect(optimal.exceedsRecommended).toBe(false)
    expect(optimal.exceedsSafeCapacity).toBe(false)
    expect(optimal.estimatedRowsToPull).toBe(25000)

    // Between recommended and safe -> warning
    const warn = evaluateTablePullCapacity({
      tableName: 'corporate_transactions',
      tableRowCount: 150000,
      rowLimit: 60000,
      tier: demo,
    })
    expect(warn.severity).toBe('warning')
    expect(warn.exceedsRecommended).toBe(true)
    expect(warn.exceedsSafeCapacity).toBe(false)

    // Above safe max -> critical warning!
    const crit = evaluateTablePullCapacity({
      tableName: 'gl_transactions',
      tableRowCount: 500000,
      rowLimit: 200000,
      tier: demo,
    })
    expect(crit.severity).toBe('critical')
    expect(crit.exceedsSafeCapacity).toBe(true)
    expect(crit.message).toContain('melebihi kapasitas aman')

    // Unlimited (0) on small table -> optimal
    const smallFull = evaluateTablePullCapacity({
      tableName: 'branches',
      tableRowCount: 25,
      rowLimit: 0,
      connectionDefaultLimit: 0,
      tier: demo,
    })
    expect(smallFull.severity).toBe('optimal')
    expect(smallFull.estimatedRowsToPull).toBe(25)

    // Unlimited (0) on huge table -> critical warning!
    const hugeFull = evaluateTablePullCapacity({
      tableName: 'user_access_audit_logs',
      tableRowCount: 894200,
      rowLimit: 0,
      connectionDefaultLimit: 0,
      tier: demo,
    })
    expect(hugeFull.severity).toBe('critical')
    expect(hugeFull.exceedsSafeCapacity).toBe(true)
    expect(hugeFull.estimatedRowsToPull).toBe(894200)

    // Connection default fallback when per-table rowLimit is 0
    const inherited = evaluateTablePullCapacity({
      tableName: 'loan_accounts',
      tableRowCount: 28490,
      rowLimit: 0,
      connectionDefaultLimit: 10000,
      tier: demo,
    })
    expect(inherited.effectiveLimit).toBe(10000)
    expect(inherited.estimatedRowsToPull).toBe(10000)
    expect(inherited.severity).toBe('optimal')
  })

  it('evaluates aggregate connection sync capacity with multi-mapping deduplication', () => {
    const starter = getServerTierById('starter') // rec/table: 5k, safe/table: 20k, rec/sync: 25k, safe/sync: 50k

    // Same table mapped twice should only be counted once using the highest positive limit
    const deduped = evaluateConnectionSyncCapacity({
      tier: starter,
      connectionDefaultLimit: 5000,
      tables: [
        { tableName: 'corporate_transactions', rowCount: 30000, rowLimit: 4000 },
        { tableName: 'corporate_transactions', rowCount: 30000, rowLimit: 5000 },
        { tableName: 'loan_accounts', rowCount: 15000, rowLimit: 0 },
      ],
    })
    expect(deduped.tableCount).toBe(2)
    expect(deduped.totalEstimatedRows).toBe(10000)
    expect(deduped.severity).toBe('optimal')
    expect(deduped.exceedsSafeCapacity).toBe(false)

    // Aggregate across multiple tables exceeding safeMaxTotalRowsPerSync (50,000) -> critical
    const aggregateOverload = evaluateConnectionSyncCapacity({
      tier: starter,
      connectionDefaultLimit: 18000,
      tables: [
        { tableName: 'tbl_1', rowCount: 40000, rowLimit: 0 },
        { tableName: 'tbl_2', rowCount: 40000, rowLimit: 0 },
        { tableName: 'tbl_3', rowCount: 40000, rowLimit: 0 },
      ],
    })
    expect(aggregateOverload.totalEstimatedRows).toBe(54000)
    expect(aggregateOverload.severity).toBe('critical')
    expect(aggregateOverload.exceedsSafeCapacity).toBe(true)
    expect(aggregateOverload.message).toContain('melampaui batas aman server')
  })

  it('wires strictly per-table row limit controls, server tier recommendations, over-capacity modal, and banner pull verification without Reka empty values or native dialogs', () => {
    const dsSrc = readFileSync(
      resolve(__dirname, '../../components/settings/data-source.vue'),
      'utf8'
    )
    expect(dsSrc).toContain('/data-sources/server-capacity')
    expect(dsSrc).toContain('getTableRowLimit')
    expect(dsSrc).toContain('setTableRowLimit')
    expect(dsSrc).toContain('getConnectionRowLimitSummary')
    expect(dsSrc).toContain('schemaCapacityEval')
    expect(dsSrc).toContain('applyRecommendedLimitsToSchema')
    expect(dsSrc).toContain('isCapacityWarningModalOpen')
    expect(dsSrc).toContain('Peringatan: Penarikan Melebihi Kapasitas Tier Server')
    expect(dsSrc).not.toContain('v-model.number="form.maxRowsPerSync"')
    expect(dsSrc).not.toContain('schemaMaxRowsPerSync')
    expect(dsSrc).not.toContain("value: ''")

    const bannerSrc = readFileSync(
      resolve(__dirname, '../../components/common/MappedSourceDataBanner.vue'),
      'utf8'
    )
    expect(bannerSrc).toContain('Data Ditarik dari Database')
    expect(bannerSrc).toContain('Tersinkron di Data Hub')
    expect(bannerSrc).toContain('Siap Diproses di Fitur Ini')
    expect(bannerSrc).toContain('Verifikasi Penarikan:')
    expect(bannerSrc).toContain('getRecordPulledCount')
    expect(bannerSrc).toContain('getRecordSourceTotalCount')
    expect(bannerSrc).toContain('getRecordSyncedCount')
    expect(bannerSrc).not.toContain("value: ''")
  })
})
