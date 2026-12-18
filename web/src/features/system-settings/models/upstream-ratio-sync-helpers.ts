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
import i18next from 'i18next'
import { createContext, useContext } from 'react'

import {
  formatPricingAmount,
  USD_PRICING_CURRENCY,
  type PricingCurrency,
} from '@/features/model-pricing/currency'
import {
  BILLING_PRICING_VARS,
  parseTiersFromExpr,
  splitBillingExprAndRequestRules,
} from '@/features/pricing/lib/billing-expr'
import { formatBillingCondition } from '@/features/pricing/lib/billing-expression/condition-display'
import { compileBillingExpression } from '@/features/pricing/lib/billing-expression/parser'
import { toIntlLocale } from '@/i18n/languages'

import type { PricingSyncValues } from '../types'
import {
  OFFICIAL_CHANNEL_ID,
  OFFICIAL_CHANNEL_NAME,
  MODELS_DEV_PRESET_ID,
  MODELS_DEV_PRESET_NAME,
} from './constants'
import { formatPricingNumber } from './pricing-format'
import type {
  PriceAdjustment,
  AdjustedSyncPrice,
} from './upstream-price-adjustment'
import {
  isSyncConfigField,
  parseSyncConfig,
  sameSyncConfigValue,
  sortSyncConfigTable,
  SYNC_CONFIG_FIELDS,
  type SyncConfigField,
  type SyncConfigTable,
} from './upstream-sync-config'

export type PricingSourceSelection = { model: string; source: string }
export type PricingSourceSelections = Record<string, string>

export function getUpstreamDisplayName(
  sourceName: string,
  t: (key: string) => string
): string {
  if (
    sourceName === OFFICIAL_CHANNEL_NAME ||
    sourceName === `${OFFICIAL_CHANNEL_NAME}(${OFFICIAL_CHANNEL_ID})`
  ) {
    return t('Official pricing preset')
  }
  if (
    sourceName === MODELS_DEV_PRESET_NAME ||
    sourceName === `${MODELS_DEV_PRESET_NAME}(${MODELS_DEV_PRESET_ID})`
  ) {
    return t('models.dev pricing preset')
  }
  return sourceName
}

export function getSyncPriceKind(
  values?: PricingSyncValues
): 'expression' | 'request' | 'token' | 'unset' {
  if (
    values?.billing_mode === 'tiered_expr' &&
    typeof values.billing_expr === 'string' &&
    values.billing_expr.trim()
  ) {
    return 'expression'
  }
  if (typeof values?.model_price === 'number') return 'request'
  if (typeof values?.model_ratio === 'number') return 'token'
  return 'unset'
}

export function sameSyncPrice(
  left: PricingSyncValues,
  right: PricingSyncValues
): boolean {
  const fields = new Set([...Object.keys(left), ...Object.keys(right)])
  for (const field of fields) {
    const a = left[field as keyof PricingSyncValues]
    const b = right[field as keyof PricingSyncValues]
    // Tier tables are JSON text: compare their meaning, not their formatting.
    if (isSyncConfigField(field)) {
      if (!sameSyncConfigValue(field, a, b)) return false
      continue
    }
    if (typeof a === 'number' && typeof b === 'number') {
      if (Math.abs(a - b) >= 1e-9) return false
    } else if (a !== b) return false
  }
  return true
}

function formatSyncPriceAmount(
  value: number,
  currency: PricingCurrency
): string {
  const formatted = formatPricingAmount(value, currency)
  const amount = value * currency.exchangeRate
  if (amount > 0 && formatted === `${currency.symbol}0`) {
    return `${currency.symbol}${amount}`
  }
  return formatted
}

// Prices are USD before group or recharge adjustments. Audio output uses
// the audio input price as its base, matching realtime quota calculation.
export function getSyncPriceLines(
  values: PricingSyncValues,
  t: (key: string) => string,
  currency = USD_PRICING_CURRENCY
): Array<{ label: string; value: string }> {
  if (getSyncPriceKind(values) === 'request') {
    return [
      {
        label: t('Per-request'),
        value: formatSyncPriceAmount(Number(values.model_price), currency),
      },
    ]
  }
  if (getSyncPriceKind(values) !== 'token') return []
  const input = Number(values.model_ratio) * 2
  const formattedInput = formatPricingNumber(input)
  const lines = [
    {
      label: t('Input'),
      value: formattedInput ? formatSyncPriceAmount(input, currency) : '—',
    },
  ]
  const multipliers = [
    ['completion_ratio', t('Output')],
    ['cache_ratio', t('Cache Read')],
    ['create_cache_ratio', t('Cache write')],
    ['image_ratio', t('Image input')],
    ['audio_ratio', t('Audio input')],
    ['audio_completion_ratio', t('Audio output')],
  ] as const
  for (const [field, label] of multipliers) {
    const ratio = values[field]
    if (typeof ratio !== 'number') continue
    let price = input * ratio
    if (field === 'audio_completion_ratio') {
      if (typeof values.audio_ratio !== 'number') {
        lines.push({ label, value: '—' })
        continue
      }
      price *= values.audio_ratio
    }
    const formatted = formatPricingNumber(price)
    lines.push({
      label,
      value: formatted ? formatSyncPriceAmount(price, currency) : '—',
    })
  }
  return lines
}

export function getSyncExpressionPricing(
  expression: string,
  t: (key: string) => string,
  currency = USD_PRICING_CURRENCY
) {
  if (compileBillingExpression(expression).status !== 'ready') return null
  const { billingExpr, requestRuleExpr } =
    splitBillingExprAndRequestRules(expression)
  const tiers = parseTiersFromExpr(billingExpr)
  // Sync metrics quote prices per million tokens, including the currency preview.
  if (
    tiers.length === 0 ||
    tiers.some((tier) => tier.billingUnit === 'request' || tier.imageCount)
  ) {
    return null
  }
  const conditionLabels = {
    p: t('Input tokens'),
    c: t('Output tokens'),
    len: t('Full input length'),
  }
  const locale = toIntlLocale(i18next.resolvedLanguage || i18next.language)
  return {
    requestRuleExpr,
    tiers: tiers.map((tier) => ({
      label: tier.label,
      condition: tier.conditionText
        ? (formatBillingCondition(tier.conditionText, t, locale) ??
          t(tier.conditionText))
        : tier.conditions
            .map(
              (condition) =>
                `${conditionLabels[condition.var]} ${condition.op} ${condition.value.toLocaleString(locale)}`
            )
            .join(' ∧ '),
      lines: BILLING_PRICING_VARS.flatMap((variable) => {
        const price = variable.field && tier[variable.field]
        if (typeof price !== 'number') return []
        return [
          {
            label: t(variable.shortLabel),
            value: formatSyncPriceAmount(price, currency),
          },
        ]
      }),
    })),
  }
}

export type SyncConfigSection = {
  field: SyncConfigField
  title: string
  unit: string
  raw: string
  tiers: Array<{
    label: string
    lines: Array<{ label: string; value: string }>
  }> | null
}

const SYNC_CONFIG_TITLES: Record<SyncConfigField, string> = {
  wan_config: 'Wan config',
  seedance_config: 'Seedance config',
  seedream_config: 'Seedream config',
}

function getSyncConfigUnit(
  field: SyncConfigField,
  t: (key: string) => string,
  currency: PricingCurrency
): string {
  if (field === 'wan_config') return `${currency.label} / ${t('second')}`
  if (field === 'seedance_config') {
    return `${currency.label} / ${t('1M token')}`
  }
  return `${currency.label} / ${t('image')}`
}

function getSyncConfigEntryLabel(
  field: SyncConfigField,
  name: string,
  t: (key: string) => string
): string {
  if (field === 'seedance_config') {
    if (name === 'with_video') return t('With video input')
    return t('Without video input')
  }
  if (name === 'input_image_price') return t('Input image price')
  return t('Output image price')
}

function toSyncConfigDisplayTiers(
  field: SyncConfigField,
  table: SyncConfigTable,
  t: (key: string) => string,
  currency: PricingCurrency
): Array<{ label: string; lines: Array<{ label: string; value: string }> }> {
  const ordered = sortSyncConfigTable(table)
  // wan quotes one price per resolution, so it reads best as a single list.
  if (field === 'wan_config') {
    return [
      {
        label: '',
        lines: ordered.map((tier) => ({
          label: tier.key.trim(),
          value: formatSyncPriceAmount(tier.entries[0]?.amount ?? 0, currency),
        })),
      },
    ]
  }
  return ordered.map((tier) => ({
    label: field === 'seedance_config' ? tier.key.trim() : '',
    lines: tier.entries.map((entry) => ({
      label: getSyncConfigEntryLabel(field, entry.name, t),
      value: formatSyncPriceAmount(entry.amount, currency),
    })),
  }))
}

/**
 * Describe the wan / seedance / seedream tier tables carried by one price
 * bundle. `tiers` is null when the stored JSON cannot be read, so callers can
 * fall back to the source text instead of inventing prices.
 */
export function getSyncConfigPricing(
  values: PricingSyncValues | undefined,
  t: (key: string) => string,
  currency = USD_PRICING_CURRENCY
): SyncConfigSection[] {
  const sections: SyncConfigSection[] = []
  for (const field of SYNC_CONFIG_FIELDS) {
    const raw = values?.[field]
    if (typeof raw !== 'string' || !raw.trim()) continue
    const table = parseSyncConfig(field, raw)
    sections.push({
      field,
      title: t(SYNC_CONFIG_TITLES[field]),
      unit: getSyncConfigUnit(field, t, currency),
      raw,
      tiers: table ? toSyncConfigDisplayTiers(field, table, t, currency) : null,
    })
  }
  return sections
}

function describeSyncBasePrice(
  values: PricingSyncValues,
  t: (key: string) => string,
  currency: PricingCurrency
): string {
  const kind = getSyncPriceKind(values)
  if (kind === 'expression') {
    const parsed = getSyncExpressionPricing(
      String(values.billing_expr),
      t,
      currency
    )
    if (parsed) {
      return [
        t('Expression pricing'),
        `${currency.label} / ${t('1M token')}`,
        ...parsed.tiers.flatMap((tier) => [
          ...(parsed.tiers.length > 1
            ? [tier.condition || tier.label || t('Default')]
            : []),
          ...tier.lines.map((line) => `${line.label}: ${line.value}`),
        ]),
        ...(parsed.requestRuleExpr
          ? [`${t('Includes request rules')}: ${parsed.requestRuleExpr}`]
          : []),
      ].join('\n')
    }
    return `${t('Expression pricing')}\n${values.billing_expr}`
  }
  if (kind === 'unset') return t('Unset price')
  const unit =
    kind === 'request'
      ? `${currency.label} / ${t('request')}`
      : `${currency.label} / ${t('1M token')}`
  return [
    unit,
    ...getSyncPriceLines(values, t, currency).map(
      (line) => `${line.label}: ${line.value}`
    ),
  ].join('\n')
}

export function describeSyncPrice(
  values: PricingSyncValues,
  t: (key: string) => string,
  currency = USD_PRICING_CURRENCY
): string {
  const base = describeSyncBasePrice(values, t, currency)
  const sections = getSyncConfigPricing(values, t, currency)
  if (!sections.length) return base
  return [
    base,
    ...sections.flatMap((section) => [
      section.title,
      section.unit,
      ...(section.tiers
        ? section.tiers.flatMap((tier) => [
            ...(tier.label ? [tier.label] : []),
            ...tier.lines.map((line) => `${line.label}: ${line.value}`),
          ])
        : [section.raw]),
    ]),
  ].join('\n')
}

export type SyncPriceSelectionContext = {
  bulkStates: Record<
    string,
    { selections: PricingSourceSelection[]; selectedModels: string[] }
  >
  selectedSources: PricingSourceSelections
  adjustments: Record<string, PriceAdjustment>
  adjustedPrices: Record<string, AdjustedSyncPrice>
  currency: PricingCurrency | null
  showUnchanged: boolean
  onAdjustPrices?: (models: string[], mode: PriceAdjustment) => void
  isDisabled: boolean
  onSelectPrices: (selections: PricingSourceSelection[]) => void
  onUnselectPrices: (models: string[]) => void
}
export const SyncPriceContext = createContext<SyncPriceSelectionContext | null>(
  null
)
export function useSyncPriceSelection() {
  const context = useContext(SyncPriceContext)
  if (!context) throw new Error('Sync price selection provider is required')
  return context
}
