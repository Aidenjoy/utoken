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
import { splitBillingExprAndRequestRules } from '@/features/pricing/lib/billing-expr'
import { splitPluginBillingExprKey } from '@/features/pricing/lib/plugin-pricing'

import { safeJsonParse } from '../utils/json-parser'
import { formatPricingNumber } from './pricing-format'

export type ModelPricingSnapshotInput = {
  modelPrice: string
  modelRatio: string
  cacheRatio: string
  createCacheRatio: string
  completionRatio: string
  imageRatio: string
  audioRatio: string
  audioCompletionRatio: string
  billingMode: string
  billingExpr: string
  pluginBillingExpr?: string
  // fork 的 wan/seedance/seedream 每模型配置；上游定价面板不传，按空处理。
  wanConfig?: string
  seedanceConfig?: string
  seedreamConfig?: string
}

export type ModelPricingSnapshot = {
  pluginBillingExpr?: Record<string, string>
  name: string
  price?: string
  ratio?: string
  cacheRatio?: string
  createCacheRatio?: string
  completionRatio?: string
  imageRatio?: string
  audioRatio?: string
  audioCompletionRatio?: string
  billingMode?: string
  billingExpr?: string
  requestRuleExpr?: string
  wanConfig?: string
  seedanceConfig?: string
  seedreamConfig?: string
  hasConflict: boolean
}

export type ModelRow = ModelPricingSnapshot & {
  saved?: ModelPricingSnapshot
  draft?: ModelPricingSnapshot
  isDraftChanged: boolean
  isDraftDeleted: boolean
  isDraftNew: boolean
}

export const hasPricingValue = (value?: string) =>
  value !== undefined && value !== ''

export const isBasePricingUnset = (snapshot?: ModelPricingSnapshot) => {
  if (!snapshot) return true
  if (snapshot.billingMode === 'tiered_expr') return false
  // fork 的按分辨率/按图档价模式：档价配置非空即视为已定价。
  if (snapshot.billingMode === 'wan') return !hasPricingValue(snapshot.wanConfig)
  if (snapshot.billingMode === 'seedance')
    return !hasPricingValue(snapshot.seedanceConfig)
  if (snapshot.billingMode === 'seedream')
    return !hasPricingValue(snapshot.seedreamConfig)
  return !hasPricingValue(snapshot.price) && !hasPricingValue(snapshot.ratio)
}

const toNumberOrNull = (value?: string) => {
  if (!hasPricingValue(value)) return null
  const num = Number(value)
  return Number.isFinite(num) ? num : null
}

const ratioToPrice = (ratio?: string, denominator?: string) => {
  const ratioNumber = toNumberOrNull(ratio)
  const denominatorNumber = denominator ? toNumberOrNull(denominator) : 2
  if (ratioNumber === null || denominatorNumber === null) return ''
  return formatPricingNumber(ratioNumber * denominatorNumber)
}

export const getModeLabel = (mode?: string) => {
  if (mode === 'per-request') return 'Per-request (deprecated)'
  if (mode === 'tiered_expr') return 'Expression'
  if (mode === 'wan') return 'Wan'
  if (mode === 'seedance') return 'Seedance'
  if (mode === 'seedream') return 'Seedream'
  return 'Per-token'
}

export const getModeVariant = (
  mode?: string
): 'warning' | 'info' | 'success' | 'purple' | 'teal' | 'orange' => {
  if (mode === 'per-request') return 'warning'
  if (mode === 'tiered_expr') return 'info'
  if (mode === 'wan') return 'orange'
  if (mode === 'seedance') return 'purple'
  if (mode === 'seedream') return 'teal'
  return 'success'
}

const getExpressionSummary = (
  row: ModelPricingSnapshot,
  t: (key: string) => string
) => {
  const tierCount = (row.billingExpr?.match(/tier\(/g) || []).length
  if (tierCount > 0) {
    return `${t('Tiered pricing')} · ${tierCount} ${t('tiers')}`
  }
  return t('Expression pricing')
}

export const getPriceSummary = (
  row: ModelPricingSnapshot,
  t: (key: string) => string
) => {
  if (row.billingMode === 'tiered_expr') {
    return getExpressionSummary(row, t)
  }
  if (row.billingMode === 'per-request') {
    return row.price ? `$${row.price} / ${t('request')}` : t('Unset price')
  }
  if (row.billingMode === 'wan') {
    const cfg = safeJsonParse<Record<string, number>>(row.wanConfig, {
      fallback: {},
      silent: true,
    })
    const prices = Object.values(cfg ?? {}).filter(
      (price) => Number.isFinite(price) && price > 0
    )
    if (prices.length === 0) return t('Unset price')
    const min = Math.min(...prices)
    const max = Math.max(...prices)
    const range = min === max ? `$${min}` : `$${min}–$${max}`
    return `${range} / ${t('second')}`
  }
  if (row.billingMode === 'seedream') {
    const cfg = safeJsonParse<{
      input_image_price?: number
      output_image_price?: number
    }>(row.seedreamConfig, { fallback: {}, silent: true })
    const input = cfg?.input_image_price
    const output = cfg?.output_image_price
    if (input === undefined && output === undefined) return t('Unset price')
    return `${t('Input')} $${input ?? 0} · ${t('Output')} $${output ?? 0}`
  }
  if (row.billingMode === 'seedance') {
    const basePrice = ratioToPrice(row.ratio)
    return basePrice ? `${t('Input')} $${basePrice}` : t('Unset price')
  }

  const inputPrice = ratioToPrice(row.ratio)
  if (!inputPrice) return t('Unset price')

  return `${t('Input')} $${inputPrice}`
}

export const getPriceDetail = (
  row: ModelPricingSnapshot,
  t: (key: string) => string
) => {
  if (row.billingMode === 'tiered_expr') {
    return row.requestRuleExpr
      ? t('Includes request rules')
      : t('Expression based')
  }
  if (row.billingMode === 'per-request') {
    return t('Fixed request price')
  }
  if (row.billingMode === 'wan') {
    const cfg = safeJsonParse<Record<string, unknown>>(row.wanConfig, {
      fallback: {},
      silent: true,
    })
    const count = cfg ? Object.keys(cfg).length : 0
    return count > 0
      ? `${count} ${t('resolutions')} · ${t('Per-second pricing')}`
      : t('Per-second pricing')
  }
  if (row.billingMode === 'seedream') {
    return t('Per-image pricing')
  }
  if (row.billingMode === 'seedance') {
    const cfg = safeJsonParse<Record<string, unknown>>(row.seedanceConfig, {
      fallback: {},
      silent: true,
    })
    const count = cfg ? Object.keys(cfg).length : 0
    return count > 0
      ? `${count} ${t('resolutions')}`
      : t('Per-resolution pricing')
  }

  const inputPrice = ratioToPrice(row.ratio)
  if (!inputPrice) return t('No base input price')

  const details = [
    row.completionRatio &&
      `${t('Output')} $${ratioToPrice(row.completionRatio, inputPrice)}`,
    row.cacheRatio &&
      `${t('Cache')} $${ratioToPrice(row.cacheRatio, inputPrice)}`,
    row.createCacheRatio &&
      `${t('Cache write')} $${ratioToPrice(row.createCacheRatio, inputPrice)}`,
  ]
    .filter(Boolean)
    .slice(0, 2)

  return details.length > 0 ? details.join(' · ') : t('Base input price only')
}

export const buildModelSnapshots = ({
  modelPrice,
  modelRatio,
  cacheRatio,
  createCacheRatio,
  completionRatio,
  imageRatio,
  audioRatio,
  audioCompletionRatio,
  billingMode,
  billingExpr,
  pluginBillingExpr = '{}',
  wanConfig = '{}',
  seedanceConfig = '{}',
  seedreamConfig = '{}',
}: ModelPricingSnapshotInput): ModelPricingSnapshot[] => {
  const priceMap = safeJsonParse<Record<string, number>>(modelPrice, {
    fallback: {},
    context: 'model prices',
  })
  const ratioMap = safeJsonParse<Record<string, number>>(modelRatio, {
    fallback: {},
    context: 'model ratios',
  })
  const cacheMap = safeJsonParse<Record<string, number>>(cacheRatio, {
    fallback: {},
    context: 'cache ratios',
  })
  const createCacheMap = safeJsonParse<Record<string, number>>(
    createCacheRatio,
    { fallback: {}, context: 'create cache ratios' }
  )
  const completionMap = safeJsonParse<Record<string, number>>(completionRatio, {
    fallback: {},
    context: 'completion ratios',
  })
  const imageMap = safeJsonParse<Record<string, number>>(imageRatio, {
    fallback: {},
    context: 'image ratios',
  })
  const audioMap = safeJsonParse<Record<string, number>>(audioRatio, {
    fallback: {},
    context: 'audio ratios',
  })
  const audioCompletionMap = safeJsonParse<Record<string, number>>(
    audioCompletionRatio,
    { fallback: {}, context: 'audio completion ratios' }
  )
  const billingModeMap = safeJsonParse<Record<string, string>>(billingMode, {
    fallback: {},
    context: 'billing mode',
  })
  const billingExprMap = safeJsonParse<Record<string, string>>(billingExpr, {
    fallback: {},
    context: 'billing expression',
  })
  const wanConfigMap = safeJsonParse<Record<string, string>>(wanConfig, {
    fallback: {},
    context: 'wan config',
  })
  const seedanceConfigMap = safeJsonParse<Record<string, string>>(
    seedanceConfig,
    { fallback: {}, context: 'seedance config' }
  )
  const seedreamConfigMap = safeJsonParse<Record<string, string>>(
    seedreamConfig,
    { fallback: {}, context: 'seedream config' }
  )

  const pluginExprMap = safeJsonParse<Record<string, string>>(
    pluginBillingExpr,
    { fallback: {}, context: 'plugin billing expressions' }
  )
  const pluginExpressionsByModel = new Map<string, Record<string, string>>()
  for (const [key, expression] of Object.entries(pluginExprMap)) {
    const parts = splitPluginBillingExprKey(key)
    if (!parts) continue
    const [plugin, model] = parts
    pluginExpressionsByModel.set(model, {
      ...pluginExpressionsByModel.get(model),
      [plugin]: expression,
    })
  }
  const modelNames = new Set([
    ...pluginExpressionsByModel.keys(),
    ...Object.keys(priceMap),
    ...Object.keys(ratioMap),
    ...Object.keys(cacheMap),
    ...Object.keys(createCacheMap),
    ...Object.keys(completionMap),
    ...Object.keys(imageMap),
    ...Object.keys(audioMap),
    ...Object.keys(audioCompletionMap),
    ...Object.keys(billingModeMap),
    ...Object.keys(billingExprMap),
    ...Object.keys(wanConfigMap),
    ...Object.keys(seedanceConfigMap),
    ...Object.keys(seedreamConfigMap),
  ])

  return [...modelNames].map((name) => {
    const price = priceMap[name]?.toString() || ''
    const ratio = ratioMap[name]?.toString() || ''
    const cache = cacheMap[name]?.toString() || ''
    const createCache = createCacheMap[name]?.toString() || ''
    const completion = completionMap[name]?.toString() || ''
    const image = imageMap[name]?.toString() || ''
    const audio = audioMap[name]?.toString() || ''
    const audioCompletion = audioCompletionMap[name]?.toString() || ''

    const modeForModel = billingModeMap[name]
    if (modeForModel === 'tiered_expr') {
      const fullExpr = billingExprMap[name] || ''
      const { billingExpr: pureExpr, requestRuleExpr } =
        splitBillingExprAndRequestRules(fullExpr)
      return {
        name,
        pluginBillingExpr: pluginExpressionsByModel.get(name),
        billingMode: 'tiered_expr',
        billingExpr: pureExpr,
        requestRuleExpr,
        price,
        ratio,
        cacheRatio: cache,
        createCacheRatio: createCache,
        completionRatio: completion,
        imageRatio: image,
        audioRatio: audio,
        audioCompletionRatio: audioCompletion,
        hasConflict: false,
      }
    }

    if (modeForModel === 'wan') {
      return {
        name,
        billingMode: 'wan',
        wanConfig: wanConfigMap[name] || '',
        price,
        ratio,
        cacheRatio: cache,
        createCacheRatio: createCache,
        completionRatio: completion,
        imageRatio: image,
        audioRatio: audio,
        audioCompletionRatio: audioCompletion,
        hasConflict: false,
      }
    }

    if (modeForModel === 'seedance') {
      return {
        name,
        billingMode: 'seedance',
        seedanceConfig: seedanceConfigMap[name] || '',
        price,
        ratio,
        cacheRatio: cache,
        createCacheRatio: createCache,
        completionRatio: completion,
        imageRatio: image,
        audioRatio: audio,
        audioCompletionRatio: audioCompletion,
        hasConflict: false,
      }
    }

    if (modeForModel === 'seedream') {
      return {
        name,
        billingMode: 'seedream',
        seedreamConfig: seedreamConfigMap[name] || '',
        price,
        ratio,
        cacheRatio: cache,
        createCacheRatio: createCache,
        completionRatio: completion,
        imageRatio: image,
        audioRatio: audio,
        audioCompletionRatio: audioCompletion,
        hasConflict: false,
      }
    }

    return {
      name,
      pluginBillingExpr: pluginExpressionsByModel.get(name),
      price,
      ratio,
      cacheRatio: cache,
      createCacheRatio: createCache,
      completionRatio: completion,
      imageRatio: image,
      audioRatio: audio,
      audioCompletionRatio: audioCompletion,
      billingMode: price !== '' ? 'per-request' : 'per-token',
      hasConflict:
        price !== '' &&
        (ratio !== '' ||
          completion !== '' ||
          cache !== '' ||
          createCache !== '' ||
          image !== '' ||
          audio !== '' ||
          audioCompletion !== ''),
    }
  })
}

export const getSnapshotSignature = (snapshot?: ModelPricingSnapshot) => {
  if (!snapshot) return ''
  return JSON.stringify({
    price: snapshot.price || '',
    ratio: snapshot.ratio || '',
    cacheRatio: snapshot.cacheRatio || '',
    createCacheRatio: snapshot.createCacheRatio || '',
    completionRatio: snapshot.completionRatio || '',
    imageRatio: snapshot.imageRatio || '',
    audioRatio: snapshot.audioRatio || '',
    audioCompletionRatio: snapshot.audioCompletionRatio || '',
    billingMode: snapshot.billingMode || 'per-token',
    billingExpr: snapshot.billingExpr || '',
    requestRuleExpr: snapshot.requestRuleExpr || '',
    wanConfig: snapshot.wanConfig || '',
    seedanceConfig: snapshot.seedanceConfig || '',
    seedreamConfig: snapshot.seedreamConfig || '',
  })
}

/** One model's saved price next to its draft; the saved price is shown first. */
export const buildModelRow = (
  name: string,
  saved?: ModelPricingSnapshot,
  draft?: ModelPricingSnapshot
): ModelRow => ({
  ...(saved ?? draft ?? { name, billingMode: 'per-token', hasConflict: false }),
  saved,
  draft,
  isDraftChanged: getSnapshotSignature(saved) !== getSnapshotSignature(draft),
  isDraftDeleted: Boolean(saved && !draft),
  isDraftNew: Boolean(!saved && draft),
})

export type PriceChangeKind = 'added' | 'modified' | 'deleted'

export const getPriceChangeKind = (row: ModelRow): PriceChangeKind | null => {
  if (row.isDraftDeleted) return 'deleted'
  if (row.isDraftNew) return 'added'
  if (row.isDraftChanged) return 'modified'
  return null
}
