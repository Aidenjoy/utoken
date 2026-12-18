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
  wanConfig: string
  happyWanConfig: string
  seedanceConfig: string
  seedreamConfig: string
}

export type ModelPricingSnapshot = {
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
  happyWanConfig?: string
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
  if (mode === 'per-request') return 'Per-request'
  if (mode === 'tiered_expr') return 'Expression'
  if (mode === 'wan') return 'Wan'
  if (mode === 'happywan') return 'HappyWan'
  if (mode === 'seedance') return 'Seedance'
  if (mode === 'seedream') return 'Seedream'
  return 'Per-token'
}

export const getModeVariant = (
  mode?: string
):
  | 'warning'
  | 'info'
  | 'success'
  | 'purple'
  | 'teal'
  | 'orange'
  | 'violet' => {
  if (mode === 'per-request') return 'warning'
  if (mode === 'tiered_expr') return 'info'
  if (mode === 'wan') return 'orange'
  if (mode === 'happywan') return 'violet'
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
  if (row.billingMode === 'happywan') {
    const cfg = safeJsonParse<
      Record<string, { input?: number; output?: number }>
    >(row.happyWanConfig, { fallback: {}, silent: true })
    const prices = Object.values(cfg ?? {})
      .map((tier) => tier?.output)
      .filter(
        (price): price is number =>
          typeof price === 'number' && Number.isFinite(price) && price > 0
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

  const extraCount = [
    row.completionRatio,
    row.cacheRatio,
    row.createCacheRatio,
    row.imageRatio,
    row.audioRatio,
    row.audioCompletionRatio,
  ].filter(hasPricingValue).length

  return extraCount > 0
    ? `${t('Input')} $${inputPrice} · ${extraCount} ${t('extras')}`
    : `${t('Input')} $${inputPrice}`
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
  if (row.billingMode === 'happywan') {
    const cfg = safeJsonParse<Record<string, unknown>>(row.happyWanConfig, {
      fallback: {},
      silent: true,
    })
    const count = cfg ? Object.keys(cfg).length : 0
    return count > 0
      ? `${count} ${t('resolutions')} · ${t('Per-second input/output pricing')}`
      : t('Per-second input/output pricing')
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
  wanConfig,
  happyWanConfig,
  seedanceConfig,
  seedreamConfig,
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
  const happyWanConfigMap = safeJsonParse<Record<string, string>>(
    happyWanConfig,
    { fallback: {}, context: 'happywan config' }
  )
  const seedanceConfigMap = safeJsonParse<Record<string, string>>(
    seedanceConfig,
    { fallback: {}, context: 'seedance config' }
  )
  const seedreamConfigMap = safeJsonParse<Record<string, string>>(
    seedreamConfig,
    { fallback: {}, context: 'seedream config' }
  )

  const modelNames = new Set([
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
    ...Object.keys(happyWanConfigMap),
    ...Object.keys(seedanceConfigMap),
    ...Object.keys(seedreamConfigMap),
  ])

  return Array.from(modelNames).map((name) => {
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

    if (modeForModel === 'happywan') {
      return {
        name,
        billingMode: 'happywan',
        happyWanConfig: happyWanConfigMap[name] || '',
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
    happyWanConfig: snapshot.happyWanConfig || '',
    seedanceConfig: snapshot.seedanceConfig || '',
    seedreamConfig: snapshot.seedreamConfig || '',
  })
}
