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
import { DEFAULT_TOKEN_UNIT } from '../constants'
import type { PricingModel, TokenUnit } from '../types'
import {
  formatDynamicUnitPrice,
  getDynamicDisplayGroupRatio,
  getDynamicPricingSummary,
} from './dynamic-price'
import { sanitizeDiscountRatio } from './effective-discount'
import { isTokenBasedModel } from './model-helpers'
import {
  formatPrice,
  formatRequestPrice,
  formatUnitPrice,
  stripTrailingZeros,
} from './price'
import {
  getHappyWanTiers,
  getSeedanceTiers,
  getSeedreamPrices,
  getWanTiers,
  isSeedreamBillingModel,
  seedanceTierEnteredPricePer1M,
  type SeedanceTierVariant,
} from './seed-price'

/**
 * Which column / slot a billing row feeds: `input`, `output`, `cached` and
 * `cacheWrite` map onto the language-model table columns, `item` stays a
 * stacked billing row.
 */
export type OverviewPriceField =
  | 'input'
  | 'output'
  | 'cached'
  | 'cacheWrite'
  | 'item'

export type OverviewPriceRow = {
  field: OverviewPriceField
  /** i18n key of the billing item label */
  labelKey: string
  /** Raw text shown before the translated label (e.g. a resolution) */
  labelPrefix?: string
  /**
   * Video overview column this row feeds. Set explicitly by the video billing
   * modes so the table never has to guess a column from the label text.
   */
  videoSlot?: 'perSecond' | 'withoutVideo' | 'withVideo' | 'input' | 'output'
  /** Already localized unit suffix, e.g. "/ 1M tokens" */
  sub: string | null
  value: string | null
  /** Discounted price string; present only when an effective discount < 1 applies */
  discountedValue?: string | null
  /** Effective discount ratio behind discountedValue */
  discount?: number
}

export type ModelOverviewPriceInfo = {
  rows: OverviewPriceRow[]
  isSpecialExpression: boolean
}

type OverviewPriceOptions = {
  tokenUnit?: TokenUnit
  priceRate?: number
  usdExchangeRate?: number
  translate?: (key: string) => string
  discount?: number
}

const SEEDANCE_VARIANT_LABELS: {
  variant: SeedanceTierVariant
  labelKey: string
}[] = [
  { variant: 'withoutVideo', labelKey: 'Without video input' },
  { variant: 'withVideo', labelKey: 'With video input' },
]

function fieldForDynamicEntry(field: string): OverviewPriceField {
  if (field === 'inputPrice') return 'input'
  if (field === 'outputPrice') return 'output'
  if (field === 'cacheReadPrice') return 'cached'
  if (field === 'cacheCreatePrice') return 'cacheWrite'
  return 'item'
}

/**
 * Convert every billing mode exposed by /api/pricing into billing rows.
 * All currency and group-ratio calculations stay in the existing pricing
 * helpers so this overview cannot drift from the model square.
 */
export function getModelOverviewPriceInfo(
  model: PricingModel,
  options: OverviewPriceOptions = {}
): ModelOverviewPriceInfo {
  const tokenUnit = options.tokenUnit ?? DEFAULT_TOKEN_UNIT
  const priceRate = options.priceRate ?? 1
  const usdExchangeRate = options.usdExchangeRate ?? 1
  const translate = options.translate ?? ((key: string) => key)
  const discount = sanitizeDiscountRatio(options.discount)
  const hasDiscount = discount < 1
  const tokenUnitLabel = tokenUnit === 'K' ? '1K' : '1M'
  const tokenSub = `/ ${tokenUnitLabel} tokens`
  const rows: OverviewPriceRow[] = []
  let isSpecialExpression = false

  const pushRow = (row: OverviewPriceRow, discountedValue: string | null) => {
    rows.push(
      hasDiscount && discountedValue !== null
        ? { ...row, discountedValue, discount }
        : row
    )
  }

  const dynamicOptions = {
    tokenUnit,
    priceRate,
    usdExchangeRate,
    groupRatioMultiplier: getDynamicDisplayGroupRatio(model),
    discount,
  }

  const happyWanTiers = getHappyWanTiers(model)
  if (happyWanTiers) {
    const secondSub = `/ ${translate('second')}`
    for (const tier of happyWanTiers) {
      for (const [labelKey, videoSlot, price] of [
        ['Video input', 'input', tier.inputPerSecond],
        ['Video generation', 'output', tier.outputPerSecond],
      ] as const) {
        pushRow(
          {
            field: 'item',
            labelKey,
            labelPrefix: tier.resolution,
            videoSlot,
            sub: secondSub,
            value: stripTrailingZeros(
              formatUnitPrice(model, price, false, priceRate, usdExchangeRate)
            ),
          },
          hasDiscount
            ? stripTrailingZeros(
                formatUnitPrice(
                  model,
                  price,
                  false,
                  priceRate,
                  usdExchangeRate,
                  undefined,
                  discount
                )
              )
            : null
        )
      }
    }
    return { rows, isSpecialExpression }
  }

  const wanTiers = getWanTiers(model)
  if (wanTiers) {
    for (const tier of wanTiers) {
      pushRow(
        {
          field: 'item',
          labelKey: 'Video generation',
          labelPrefix: tier.resolution,
          videoSlot: 'perSecond',
          sub: `/ ${translate('second')}`,
          value: stripTrailingZeros(
            formatUnitPrice(
              model,
              tier.pricePerSecond,
              false,
              priceRate,
              usdExchangeRate
            )
          ),
        },
        hasDiscount
          ? stripTrailingZeros(
              formatUnitPrice(
                model,
                tier.pricePerSecond,
                false,
                priceRate,
                usdExchangeRate,
                undefined,
                discount
              )
            )
          : null
      )
    }
    return { rows, isSpecialExpression }
  }

  const seedanceTiers = getSeedanceTiers(model)
  if (seedanceTiers) {
    for (const tier of seedanceTiers) {
      for (const { variant, labelKey } of SEEDANCE_VARIANT_LABELS) {
        const unit = seedanceTierEnteredPricePer1M(tier, variant)
        if (unit === null) continue
        pushRow(
          {
            field: 'item',
            labelKey,
            labelPrefix: tier.resolution,
            videoSlot: variant,
            sub: tokenSub,
            value: stripTrailingZeros(
              formatDynamicUnitPrice(unit, { ...dynamicOptions, discount: 1 })
            ),
          },
          hasDiscount
            ? stripTrailingZeros(formatDynamicUnitPrice(unit, dynamicOptions))
            : null
        )
      }
    }
    if (rows.length > 0) return { rows, isSpecialExpression }
  }

  const dynamicSummary = getDynamicPricingSummary(model, dynamicOptions)
  if (dynamicSummary) {
    isSpecialExpression = dynamicSummary.isSpecialExpression
    for (const entry of dynamicSummary.entries) {
      pushRow(
        {
          field: fieldForDynamicEntry(entry.field),
          labelKey: entry.label,
          sub: tokenSub,
          value: stripTrailingZeros(entry.originalFormatted),
        },
        hasDiscount ? stripTrailingZeros(entry.formatted) : null
      )
    }
    return { rows, isSpecialExpression }
  }

  if (isSeedreamBillingModel(model)) {
    const seedreamPrices = getSeedreamPrices(model)
    if (seedreamPrices) {
      const imageSub = `/ ${translate('per image')}`
      pushRow(
        {
          field: 'input',
          labelKey: 'Input image price',
          sub: imageSub,
          value: stripTrailingZeros(
            formatUnitPrice(
              model,
              seedreamPrices.inputImage,
              false,
              priceRate,
              usdExchangeRate
            )
          ),
        },
        hasDiscount
          ? stripTrailingZeros(
              formatUnitPrice(
                model,
                seedreamPrices.inputImage,
                false,
                priceRate,
                usdExchangeRate,
                undefined,
                discount
              )
            )
          : null
      )
      pushRow(
        {
          field: 'output',
          labelKey: 'Output image price',
          sub: imageSub,
          value: stripTrailingZeros(
            formatUnitPrice(
              model,
              seedreamPrices.outputImage,
              false,
              priceRate,
              usdExchangeRate
            )
          ),
        },
        hasDiscount
          ? stripTrailingZeros(
              formatUnitPrice(
                model,
                seedreamPrices.outputImage,
                false,
                priceRate,
                usdExchangeRate,
                undefined,
                discount
              )
            )
          : null
      )
      return { rows, isSpecialExpression }
    }
  }

  if (isTokenBasedModel(model)) {
    pushRow(
      {
        field: 'input',
        labelKey: 'Input',
        sub: tokenSub,
        value: stripTrailingZeros(
          formatPrice(
            model,
            'input',
            tokenUnit,
            false,
            priceRate,
            usdExchangeRate
          )
        ),
      },
      hasDiscount
        ? stripTrailingZeros(
            formatPrice(
              model,
              'input',
              tokenUnit,
              false,
              priceRate,
              usdExchangeRate,
              undefined,
              discount
            )
          )
        : null
    )
    pushRow(
      {
        field: 'output',
        labelKey: 'Output',
        sub: tokenSub,
        value: stripTrailingZeros(
          formatPrice(
            model,
            'output',
            tokenUnit,
            false,
            priceRate,
            usdExchangeRate
          )
        ),
      },
      hasDiscount
        ? stripTrailingZeros(
            formatPrice(
              model,
              'output',
              tokenUnit,
              false,
              priceRate,
              usdExchangeRate,
              undefined,
              discount
            )
          )
        : null
    )
    if (model.cache_ratio != null) {
      pushRow(
        {
          field: 'cached',
          labelKey: 'Cached',
          sub: tokenSub,
          value: stripTrailingZeros(
            formatPrice(
              model,
              'cache',
              tokenUnit,
              false,
              priceRate,
              usdExchangeRate
            )
          ),
        },
        hasDiscount
          ? stripTrailingZeros(
              formatPrice(
                model,
                'cache',
                tokenUnit,
                false,
                priceRate,
                usdExchangeRate,
                undefined,
                discount
              )
            )
          : null
      )
    }
    if (model.create_cache_ratio != null) {
      pushRow(
        {
          field: 'cacheWrite',
          labelKey: 'Cache Write',
          sub: tokenSub,
          value: stripTrailingZeros(
            formatPrice(
              model,
              'create_cache',
              tokenUnit,
              false,
              priceRate,
              usdExchangeRate
            )
          ),
        },
        hasDiscount
          ? stripTrailingZeros(
              formatPrice(
                model,
                'create_cache',
                tokenUnit,
                false,
                priceRate,
                usdExchangeRate,
                undefined,
                discount
              )
            )
          : null
      )
    }
    return { rows, isSpecialExpression }
  }

  pushRow(
    {
      field: 'item',
      labelKey: 'Per Request',
      sub: `/ ${translate('request')}`,
      value: stripTrailingZeros(
        formatRequestPrice(model, false, priceRate, usdExchangeRate)
      ),
    },
    hasDiscount
      ? stripTrailingZeros(
          formatRequestPrice(
            model,
            false,
            priceRate,
            usdExchangeRate,
            undefined,
            discount
          )
        )
      : null
  )
  return { rows, isSpecialExpression }
}
