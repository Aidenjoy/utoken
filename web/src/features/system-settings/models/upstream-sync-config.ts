/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import type { PricingSyncValues } from '../types'

// wan_config / seedance_config / seedream_config are not model-pricing fields:
// each one is a system option holding a model -> JSON tier table map
// (`setting/billing_setting/tiered_billing.go`), so the upstream sync page has
// to parse, compare, convert and store them outside the model-pricing payload.
// This module is the single place that knows those shapes; the display helpers,
// the exchange-rate conversion and the save path all reuse it. It deliberately
// imports nothing from the sync modules so no import cycle can form.

export const SYNC_CONFIG_FIELDS = [
  'wan_config',
  'seedance_config',
  'seedream_config',
] as const

export type SyncConfigField = (typeof SYNC_CONFIG_FIELDS)[number]

export const SYNC_CONFIG_OPTION_KEYS: Record<SyncConfigField, string> = {
  wan_config: 'billing_setting.wan_config',
  seedance_config: 'billing_setting.seedance_config',
  seedream_config: 'billing_setting.seedream_config',
}

// Mirrors the editor and the pricing page ordering; unknown tiers keep their
// own order after the known ones.
export const SYNC_CONFIG_RESOLUTION_ORDER = [
  '480p',
  '720p',
  '1080p',
  '4k',
] as const

// The single entry name of a wan tier: its value is a bare price, not an object.
export const WAN_PRICE_ENTRY = 'price'

const SEEDANCE_ENTRY_NAMES = ['with_video', 'without_video'] as const
const SEEDREAM_ENTRY_NAMES = [
  'input_image_price',
  'output_image_price',
] as const

// Reused locale keys; a malformed table must never be scaled or stored.
export type SyncConfigError =
  | 'Pricing must be a JSON object'
  | 'The adjusted price is outside the supported range.'

export type SyncConfigEntry = { name: string; amount: number }
export type SyncConfigTier = { key: string; entries: SyncConfigEntry[] }
export type SyncConfigTable = SyncConfigTier[]

const PRICE_EPSILON = 1e-9

export function isSyncConfigField(field: string): field is SyncConfigField {
  return (SYNC_CONFIG_FIELDS as readonly string[]).includes(field)
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function toAmount(value: unknown): number | null {
  return typeof value === 'number' && Number.isFinite(value) && value >= 0
    ? value
    : null
}

function isKnownEntryName(field: SyncConfigField, name: string): boolean {
  if (field === 'wan_config') return name === WAN_PRICE_ENTRY
  if (field === 'seedance_config') {
    return (SEEDANCE_ENTRY_NAMES as readonly string[]).includes(name)
  }
  return (SEEDREAM_ENTRY_NAMES as readonly string[]).includes(name)
}

/**
 * Strictly parse one model's tier table. Anything the backend cannot read back
 * (unknown keys, non-numeric or negative amounts, empty tables) returns null so
 * callers keep the source text and refuse to convert it.
 */
export function parseSyncConfig(
  field: SyncConfigField,
  raw: unknown
): SyncConfigTable | null {
  if (typeof raw !== 'string' || !raw.trim()) return null
  let parsed: unknown
  try {
    parsed = JSON.parse(raw)
  } catch {
    return null
  }
  if (!isPlainObject(parsed)) return null
  // seedream has no tiers: the whole document is one flat price pair.
  if (field === 'seedream_config') {
    const entries = toEntries(field, parsed)
    return entries ? [{ key: '', entries }] : null
  }

  const tiers: SyncConfigTable = []
  for (const [key, value] of Object.entries(parsed)) {
    if (!key.trim()) return null
    if (field === 'wan_config') {
      const amount = toAmount(value)
      if (amount === null) return null
      tiers.push({ key, entries: [{ name: WAN_PRICE_ENTRY, amount }] })
      continue
    }
    if (!isPlainObject(value)) return null
    const entries = toEntries(field, value)
    if (!entries) return null
    tiers.push({ key, entries })
  }
  return tiers.length ? tiers : null
}

function toEntries(
  field: SyncConfigField,
  source: Record<string, unknown>
): SyncConfigEntry[] | null {
  const entries: SyncConfigEntry[] = []
  for (const [name, value] of Object.entries(source)) {
    if (!isKnownEntryName(field, name)) return null
    const amount = toAmount(value)
    if (amount === null) return null
    entries.push({ name, amount })
  }
  return entries.length ? entries : null
}

export function serializeSyncConfig(
  field: SyncConfigField,
  table: SyncConfigTable
): string {
  if (field === 'wan_config') {
    return JSON.stringify(
      Object.fromEntries(
        table.map((tier) => [tier.key, tier.entries[0]?.amount ?? 0])
      )
    )
  }
  if (field === 'seedance_config') {
    return JSON.stringify(
      Object.fromEntries(
        table.map((tier) => [
          tier.key,
          Object.fromEntries(tier.entries.map((e) => [e.name, e.amount])),
        ])
      )
    )
  }
  return JSON.stringify(
    Object.fromEntries((table[0]?.entries ?? []).map((e) => [e.name, e.amount]))
  )
}

/** Order tiers the way the pricing page shows them. */
export function sortSyncConfigTable(table: SyncConfigTable): SyncConfigTable {
  const known = SYNC_CONFIG_RESOLUTION_ORDER.flatMap((resolution) =>
    table.filter((tier) => tier.key.trim().toLowerCase() === resolution)
  )
  const extra = table
    .filter(
      (tier) =>
        !(SYNC_CONFIG_RESOLUTION_ORDER as readonly string[]).includes(
          tier.key.trim().toLowerCase()
        )
    )
    .sort((a, b) => a.key.localeCompare(b.key))
  return [...known, ...extra]
}

function toComparable(
  table: SyncConfigTable
): Map<string, Map<string, number>> | null {
  const tiers = new Map<string, Map<string, number>>()
  for (const tier of table) {
    const key = tier.key.trim().toLowerCase()
    if (tiers.has(key)) return null
    const entries = new Map<string, number>()
    for (const entry of tier.entries) {
      if (entries.has(entry.name)) return null
      entries.set(entry.name, entry.amount)
    }
    tiers.set(key, entries)
  }
  return tiers
}

/**
 * Compare two tier tables semantically so reordered keys or extra whitespace do
 * not show up as a price difference. Unparsable input falls back to exact text
 * comparison, which keeps a broken source selectable and storable as-is.
 */
export function sameSyncConfigValue(
  field: SyncConfigField,
  left: unknown,
  right: unknown
): boolean {
  const leftRaw = typeof left === 'string' ? left.trim() : ''
  const rightRaw = typeof right === 'string' ? right.trim() : ''
  if (!leftRaw || !rightRaw) return leftRaw === rightRaw
  const leftTable = parseSyncConfig(field, leftRaw)
  const rightTable = parseSyncConfig(field, rightRaw)
  if (!leftTable || !rightTable) return leftRaw === rightRaw
  const a = toComparable(leftTable)
  const b = toComparable(rightTable)
  if (!a || !b || a.size !== b.size) return false
  for (const [key, entries] of a) {
    const other = b.get(key)
    if (!other || other.size !== entries.size) return false
    for (const [name, amount] of entries) {
      const candidate = other.get(name)
      if (candidate === undefined) return false
      if (Math.abs(candidate - amount) >= PRICE_EPSILON) return false
    }
  }
  return true
}

/**
 * Convert every amount of a parsed table. Returns null as soon as one amount
 * leaves the supported range so the whole table stays untouched.
 */
export function scaleSyncConfigTable(
  table: SyncConfigTable,
  adjust: (amount: number) => number | null
): SyncConfigTable | null {
  const scaled: SyncConfigTable = []
  for (const tier of table) {
    const entries: SyncConfigEntry[] = []
    for (const entry of tier.entries) {
      const amount = adjust(entry.amount)
      if (amount === null) return null
      entries.push({ name: entry.name, amount })
    }
    scaled.push({ key: tier.key, entries })
  }
  return scaled
}

/** Convert every tier table carried by one sync price bundle. */
export function scaleSyncConfigValues(
  values: PricingSyncValues,
  adjust: (amount: number) => number | null
): { values: PricingSyncValues } | { error: SyncConfigError } {
  const next = { ...values }
  for (const field of SYNC_CONFIG_FIELDS) {
    const raw = values[field]
    if (typeof raw !== 'string' || !raw.trim()) continue
    const table = parseSyncConfig(field, raw)
    if (!table) return { error: 'Pricing must be a JSON object' }
    const scaled = scaleSyncConfigTable(table, adjust)
    if (!scaled) {
      return { error: 'The adjusted price is outside the supported range.' }
    }
    next[field] = serializeSyncConfig(field, scaled)
  }
  return { values: next }
}

export function hasSyncConfigValue(values: PricingSyncValues): boolean {
  return SYNC_CONFIG_FIELDS.some((field) => {
    const raw = values[field]
    return typeof raw === 'string' && raw.trim().length > 0
  })
}

/**
 * Read one stored option map (`{ model: tier table JSON }`). Returns null when
 * the option cannot be read, so a save never replaces an unreadable map.
 */
export function parseSyncConfigOptionMap(
  raw: string | undefined
): Record<string, string> | null {
  if (!raw || !raw.trim()) return {}
  let parsed: unknown
  try {
    parsed = JSON.parse(raw)
  } catch {
    return null
  }
  if (!isPlainObject(parsed)) return null
  const map: Record<string, string> = {}
  for (const [model, value] of Object.entries(parsed)) {
    if (typeof value !== 'string') return null
    map[model] = value
  }
  return map
}
