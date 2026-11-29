// Branch / location form helpers: coordinate parsing and the region picker.
// Pure functions so stores/location.ts stays testable.
import type { Location, Region } from '~/types/master'

/** Valid ranges for latitude / longitude in degrees. */
const COORDINATE_LIMITS = { latitude: 90, longitude: 180 } as const

/**
 * Parse a coordinate typed in the form. Empty = null (no coordinate),
 * undefined = not a number or out of range. Accepts a comma as decimal
 * separator, as Indonesian users often type it.
 */
export const parseCoordinate = (
  text: string | number | null | undefined,
  kind: keyof typeof COORDINATE_LIMITS
): number | null | undefined => {
  if (text === null || text === undefined) return null
  const trimmed = String(text).trim().replace(',', '.')
  if (!trimmed) return null
  if (!/^-?\d+(\.\d+)?$/.test(trimmed)) return undefined
  const value = Number(trimmed)
  if (!Number.isFinite(value) || Math.abs(value) > COORDINATE_LIMITS[kind]) return undefined
  return value
}

/** Stored coordinate as form text ('' when missing). */
export const coordinateToText = (value: number | null | undefined): string =>
  value === null || value === undefined || Number.isNaN(value) ? '' : String(value)

export interface RegionOption {
  label: string
  value: string
}

/**
 * Picker items: active regions, plus the location's current region even when
 * it is inactive (so an existing value still renders and is not dropped).
 * inactiveSuffix is appended to inactive labels, e.g. " (inactive)".
 */
export const buildRegionOptions = (
  regions: Region[],
  currentRegionId?: string | null,
  inactiveSuffix = ''
): RegionOption[] =>
  regions
    .filter(r => r.is_active !== false || (!!currentRegionId && r.id === currentRegionId))
    .map(r => ({
      label: `${r.name}${r.code ? ` (${r.code})` : ''}${r.is_active === false ? inactiveSuffix : ''}`,
      value: r.id
    }))

/** Region name for a location row: the server-provided name, else a lookup. */
export const regionNameForLocation = (location: Location, regions: Region[]): string => {
  if (location.region_name) return location.region_name
  if (!location.region_id) return ''
  return regions.find(r => r.id === location.region_id)?.name || ''
}
