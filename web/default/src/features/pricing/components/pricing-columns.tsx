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
import type { ColumnDef } from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'

import {
  BadgeCell,
  BadgeListCell,
  DataTableColumnHeader,
} from '@/components/data-table'
import { StatusBadge } from '@/components/status-badge'
import { getLobeIcon } from '@/lib/lobe-icon'

import { DEFAULT_TOKEN_UNIT, QUOTA_TYPE_VALUES } from '../constants'
import {
  getDynamicDisplayGroupRatio,
  getDynamicPricingSummary,
} from '../lib/dynamic-price'
import { sanitizeDiscountRatio } from '../lib/effective-discount'
import { parseTags } from '../lib/filters'
import { isTokenBasedModel } from '../lib/model-helpers'
import {
  formatPrice,
  formatRequestPrice,
  formatUnitPrice,
  stripTrailingZeros,
} from '../lib/price'
import {
  getHappyWanTiers,
  getSeedanceTiers,
  getSeedreamPrices,
  getWanTiers,
  isHappyWanBillingModel,
  isSeedanceBillingModel,
  isSeedreamBillingModel,
  isWanBillingModel,
} from '../lib/seed-price'
import type { PricingModel, PriceType, TokenUnit } from '../types'
import { DiscountBadge, DiscountedPrice } from './discounted-price'

// ----------------------------------------------------------------------------
// Pricing Table Columns
// ----------------------------------------------------------------------------

export interface PricingColumnsOptions {
  tokenUnit?: TokenUnit
  priceRate?: number
  usdExchangeRate?: number
  showRechargePrice?: boolean
  selectedGroup?: string
}

export function usePricingColumns(
  options: PricingColumnsOptions = {}
): ColumnDef<PricingModel>[] {
  const { t } = useTranslation()
  const {
    tokenUnit = DEFAULT_TOKEN_UNIT,
    priceRate = 1,
    usdExchangeRate = 1,
    showRechargePrice = false,
    selectedGroup,
  } = options

  const tokenUnitLabel = tokenUnit === 'K' ? '1K' : '1M'

  const cachePriceCell = (
    model: PricingModel,
    dynamicField: string,
    priceType: PriceType,
    ratio: number | null | undefined
  ) => {
    const discount = sanitizeDiscountRatio(model.site_discount)
    const dynamicSummary = getDynamicPricingSummary(model, {
      tokenUnit,
      showRechargePrice,
      priceRate,
      usdExchangeRate,
      groupRatioMultiplier: getDynamicDisplayGroupRatio(model, selectedGroup),
      discount,
    })

    if (dynamicSummary) {
      if (dynamicSummary.isSpecialExpression) {
        return (
          <span className='text-muted-foreground/50 text-xs'>
            {t('Special billing expression')}
          </span>
        )
      }

      const entry = dynamicSummary.entries.find(
        (item) => item.field === dynamicField
      )
      if (!entry) {
        return <span className='text-muted-foreground/30 text-xs'>—</span>
      }

      return (
        <div className='max-w-full min-w-0'>
          <span className='font-mono text-sm tabular-nums'>
            <DiscountedPrice
              ratio={discount}
              original={stripTrailingZeros(entry.originalFormatted)}
              discounted={stripTrailingZeros(entry.formatted)}
            />
          </span>
          <div className='text-muted-foreground/50 text-[10px]'>
            / {tokenUnitLabel}
          </div>
        </div>
      )
    }

    if (
      !isTokenBasedModel(model) ||
      ratio == null ||
      isSeedreamBillingModel(model) ||
      isWanBillingModel(model) ||
      isHappyWanBillingModel(model)
    ) {
      return <span className='text-muted-foreground/30 text-xs'>—</span>
    }

    return (
      <div className='max-w-full min-w-0'>
        <span className='font-mono text-sm tabular-nums'>
          <DiscountedPrice
            ratio={discount}
            original={stripTrailingZeros(
              formatPrice(
                model,
                priceType,
                tokenUnit,
                showRechargePrice,
                priceRate,
                usdExchangeRate,
                selectedGroup
              )
            )}
            discounted={stripTrailingZeros(
              formatPrice(
                model,
                priceType,
                tokenUnit,
                showRechargePrice,
                priceRate,
                usdExchangeRate,
                selectedGroup,
                discount
              )
            )}
          />
        </span>
        <div className='text-muted-foreground/50 text-[10px]'>
          / {tokenUnitLabel}
        </div>
      </div>
    )
  }

  return [
    // Model column
    {
      accessorKey: 'model_name',
      meta: { label: t('Model') },
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Model')} />
      ),
      cell: ({ row }) => {
        const model = row.original
        // 网站折扣按模型取值，个人折扣仅在计费链路生效。
        const discount = sanitizeDiscountRatio(model.site_discount)
        const modelIconKey = model.icon || model.vendor_icon
        const modelIcon = modelIconKey ? getLobeIcon(modelIconKey, 14) : null

        return (
          <div className='flex max-w-full min-w-0 items-center gap-2'>
            {modelIcon}
            <span className='flex min-w-0 items-center gap-1'>
              <span className='truncate font-mono text-sm font-medium'>
                {model.model_name}
              </span>
              <DiscountBadge
                ratio={discount}
                className='-mt-0.5 shrink-0 self-start'
              />
            </span>
          </div>
        )
      },
      minSize: 200,
    },

    // Type column
    {
      accessorKey: 'quota_type',
      header: t('Type'),
      cell: ({ row }) => {
        const isTokenBased = row.original.quota_type === QUOTA_TYPE_VALUES.TOKEN
        const isWan = isWanBillingModel(row.original)
        const isHappyWan = isHappyWanBillingModel(row.original)
        let seedMode: string | null = null
        if (isSeedreamBillingModel(row.original)) seedMode = t('Seedream')
        else if (isSeedanceBillingModel(row.original)) seedMode = t('Seedance')
        let variant: 'orange' | 'info' | 'neutral' = 'neutral'
        if (isWan || isHappyWan) variant = 'orange'
        else if (isTokenBased || seedMode) variant = 'info'
        return (
          <StatusBadge
            label={
              isHappyWan
                ? t('HappyWan')
                : isWan
                  ? t('Wan')
                  : seedMode || (isTokenBased ? t('Token') : t('Request'))
            }
            variant={variant}
            copyable={false}
            className='-ml-1.5'
          />
        )
      },
      size: 80,
      enableSorting: false,
    },

    // Price column
    {
      accessorKey: 'price',
      meta: { label: t('Price') },
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('Price')} />
      ),
      cell: ({ row }) => {
        const model = row.original
        const discount = sanitizeDiscountRatio(model.site_discount)
        const dynamicSummary = getDynamicPricingSummary(model, {
          tokenUnit,
          showRechargePrice,
          priceRate,
          usdExchangeRate,
          groupRatioMultiplier: getDynamicDisplayGroupRatio(
            model,
            selectedGroup
          ),
          discount,
        })

        if (dynamicSummary) {
          if (dynamicSummary.isSpecialExpression) {
            return (
              <div className='max-w-full min-w-0'>
                <div className='text-xs font-medium text-amber-700 dark:text-amber-300'>
                  {t('Special billing expression')}
                </div>
                <div className='text-muted-foreground text-[11px]'>
                  {t('Unable to parse structured pricing')}
                </div>
                <code className='text-muted-foreground/70 mt-1 line-clamp-2 block font-mono text-[10px] leading-relaxed break-all'>
                  {dynamicSummary.rawExpression}
                </code>
              </div>
            )
          }

          const primaryEntries = dynamicSummary.primaryEntries.slice(0, 2)
          if (primaryEntries.length === 0) {
            return (
              <span className='text-muted-foreground text-xs'>
                {t('Dynamic Pricing')}
              </span>
            )
          }

          return (
            <div className='max-w-full min-w-0'>
              <span className='font-mono text-sm tabular-nums'>
                {primaryEntries.map((entry, index) => (
                  <span key={entry.key}>
                    {index > 0 && (
                      <span className='text-muted-foreground/40 mx-1'>/</span>
                    )}
                    <DiscountedPrice
                      ratio={discount}
                      original={stripTrailingZeros(entry.originalFormatted)}
                      discounted={stripTrailingZeros(entry.formatted)}
                    />
                  </span>
                ))}
              </span>
              <div className='text-muted-foreground/50 text-[10px]'>
                / {tokenUnitLabel} tokens
                {dynamicSummary.tierCount > 1 &&
                  ` · ${t('{{count}} tiers', {
                    count: dynamicSummary.tierCount,
                  })}`}
              </div>
            </div>
          )
        }

        const isTokenBased = isTokenBasedModel(model)
        const seedreamPrices = getSeedreamPrices(model)
        const wanTiers = getWanTiers(model)
        const happyWanTiers = getHappyWanTiers(model)

        if (happyWanTiers) {
          const formatHappyWanPrice = (price: number, wanDiscount = 1) =>
            stripTrailingZeros(
              formatUnitPrice(
                model,
                price,
                showRechargePrice,
                priceRate,
                usdExchangeRate,
                selectedGroup,
                wanDiscount
              )
            )
          const renderRange = (prices: number[]) => {
            const min = Math.min(...prices)
            const max = Math.max(...prices)
            return (
              <>
                <DiscountedPrice
                  ratio={discount}
                  original={formatHappyWanPrice(min)}
                  discounted={formatHappyWanPrice(min, discount)}
                />
                {max !== min && (
                  <>
                    <span className='text-muted-foreground/40 mx-1'>–</span>
                    <DiscountedPrice
                      ratio={discount}
                      original={formatHappyWanPrice(max)}
                      discounted={formatHappyWanPrice(max, discount)}
                    />
                  </>
                )}
              </>
            )
          }

          return (
            <div className='max-w-full min-w-0'>
              <div className='font-mono text-sm tabular-nums'>
                {t('Input price')}{' '}
                {renderRange(happyWanTiers.map((tier) => tier.inputPerSecond))}
              </div>
              <div className='font-mono text-sm tabular-nums'>
                {t('Output price')}{' '}
                {renderRange(happyWanTiers.map((tier) => tier.outputPerSecond))}
              </div>
              <div className='text-muted-foreground/50 text-[10px]'>
                / {t('second')}
                {` · ${t('{{count}} tiers', { count: happyWanTiers.length })}`}
              </div>
            </div>
          )
        }

        if (wanTiers) {
          const tierPrices = wanTiers.map((tier) => tier.pricePerSecond)
          const formatWanPrice = (price: number, wanDiscount = 1) =>
            stripTrailingZeros(
              formatUnitPrice(
                model,
                price,
                showRechargePrice,
                priceRate,
                usdExchangeRate,
                selectedGroup,
                wanDiscount
              )
            )
          const minPrice = formatWanPrice(Math.min(...tierPrices))
          const maxPrice = formatWanPrice(Math.max(...tierPrices))

          return (
            <div className='max-w-full min-w-0'>
              <span className='font-mono text-sm tabular-nums'>
                <DiscountedPrice
                  ratio={discount}
                  original={minPrice}
                  discounted={formatWanPrice(Math.min(...tierPrices), discount)}
                />
                {maxPrice !== minPrice && (
                  <>
                    <span className='text-muted-foreground/40 mx-1'>–</span>
                    <DiscountedPrice
                      ratio={discount}
                      original={maxPrice}
                      discounted={formatWanPrice(
                        Math.max(...tierPrices),
                        discount
                      )}
                    />
                  </>
                )}
              </span>
              <div className='text-muted-foreground/50 text-[10px]'>
                / {t('second')}
                {` · ${t('{{count}} tiers', { count: wanTiers.length })}`}
              </div>
            </div>
          )
        }

        if (seedreamPrices) {
          const formatSeedreamPrice = (price: number, seedDiscount = 1) =>
            stripTrailingZeros(
              formatUnitPrice(
                model,
                price,
                showRechargePrice,
                priceRate,
                usdExchangeRate,
                selectedGroup,
                seedDiscount
              )
            )
          const inputImage = formatSeedreamPrice(seedreamPrices.inputImage)
          const outputImage = formatSeedreamPrice(seedreamPrices.outputImage)

          return (
            <div className='max-w-full min-w-0'>
              <span className='font-mono text-sm tabular-nums'>
                <DiscountedPrice
                  ratio={discount}
                  original={inputImage}
                  discounted={formatSeedreamPrice(
                    seedreamPrices.inputImage,
                    discount
                  )}
                />
                <span className='text-muted-foreground/40 mx-1'>/</span>
                <DiscountedPrice
                  ratio={discount}
                  original={outputImage}
                  discounted={formatSeedreamPrice(
                    seedreamPrices.outputImage,
                    discount
                  )}
                />
              </span>
              <div className='text-muted-foreground/50 text-[10px]'>
                / {t('Image')}
              </div>
            </div>
          )
        }

        if (isTokenBased) {
          const formatTokenPrice = (type: 'input' | 'output', d = 1) =>
            stripTrailingZeros(
              formatPrice(
                model,
                type,
                tokenUnit,
                showRechargePrice,
                priceRate,
                usdExchangeRate,
                selectedGroup,
                d
              )
            )
          const inputPrice = formatTokenPrice('input')
          const outputPrice = formatTokenPrice('output')
          const tierCount = getSeedanceTiers(model)?.length ?? 0

          return (
            <div className='max-w-full min-w-0'>
              <span className='font-mono text-sm tabular-nums'>
                <DiscountedPrice
                  ratio={discount}
                  original={inputPrice}
                  discounted={formatTokenPrice('input', discount)}
                />
                <span className='text-muted-foreground/40 mx-1'>/</span>
                <DiscountedPrice
                  ratio={discount}
                  original={outputPrice}
                  discounted={formatTokenPrice('output', discount)}
                />
              </span>
              <div className='text-muted-foreground/50 text-[10px]'>
                / {tokenUnitLabel} tokens
                {tierCount > 0 &&
                  ` · ${t('{{count}} tiers', { count: tierCount })}`}
              </div>
            </div>
          )
        }

        const price = stripTrailingZeros(
          formatRequestPrice(
            model,
            showRechargePrice,
            priceRate,
            usdExchangeRate,
            selectedGroup
          )
        )

        return (
          <div className='max-w-full min-w-0'>
            <span className='font-mono text-sm tabular-nums'>
              <DiscountedPrice
                ratio={discount}
                original={price}
                discounted={stripTrailingZeros(
                  formatRequestPrice(
                    model,
                    showRechargePrice,
                    priceRate,
                    usdExchangeRate,
                    selectedGroup,
                    discount
                  )
                )}
              />
            </span>
            <div className='text-muted-foreground/50 text-[10px]'>
              / {t('request')}
            </div>
          </div>
        )
      },
      size: 180,
      enableSorting: false,
    },

    // Cached price column (Vercel AI Gateway style)
    {
      id: 'cached_price',
      header: t('Cached'),
      cell: ({ row }) =>
        cachePriceCell(
          row.original,
          'cacheReadPrice',
          'cache',
          row.original.cache_ratio
        ),
      size: 110,
      enableSorting: false,
    },

    // Cache write price column
    {
      id: 'cache_write_price',
      header: t('Cache Write'),
      cell: ({ row }) =>
        cachePriceCell(
          row.original,
          'cacheCreatePrice',
          'create_cache',
          row.original.create_cache_ratio
        ),
      size: 110,
      enableSorting: false,
    },

    // Vendor column
    {
      accessorKey: 'vendor_name',
      header: t('Vendor'),
      cell: ({ row }) => {
        const model = row.original
        if (!model.vendor_name) {
          return <span className='text-muted-foreground/50 text-xs'>—</span>
        }
        const vendorIcon = model.vendor_icon
          ? getLobeIcon(model.vendor_icon, 12)
          : null
        return (
          <BadgeCell className='gap-1.5'>
            {vendorIcon}
            <StatusBadge
              label={model.vendor_name}
              autoColor={model.vendor_name}
              size='sm'
              copyable={false}
            />
          </BadgeCell>
        )
      },
      size: 130,
      enableSorting: false,
    },

    // Tags column
    {
      accessorKey: 'tags',
      header: t('Tags'),
      cell: ({ row }) => {
        const tags = parseTags(row.original.tags)
        return (
          <BadgeListCell
            items={tags.map((tag) => (
              <StatusBadge
                key={tag}
                label={tag}
                autoColor={tag}
                size='sm'
                copyable={false}
              />
            ))}
          />
        )
      },
      size: 140,
      enableSorting: false,
    },

    // Endpoints column
    {
      accessorKey: 'supported_endpoint_types',
      header: t('Endpoints'),
      cell: ({ row }) => {
        const endpoints = row.original.supported_endpoint_types || []
        return (
          <BadgeListCell
            items={endpoints.map((ep) => (
              <StatusBadge
                key={ep}
                label={ep}
                autoColor={ep}
                size='sm'
                copyable={false}
              />
            ))}
          />
        )
      },
      size: 130,
      enableSorting: false,
    },
  ]
}
