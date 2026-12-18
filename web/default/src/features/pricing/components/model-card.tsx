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
import { Copy } from 'lucide-react'
import { memo, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'
import { useCopyToClipboard } from '@/hooks/use-copy-to-clipboard'
import { getLobeIcon } from '@/lib/lobe-icon'
import { cn } from '@/lib/utils'

import { DEFAULT_TOKEN_UNIT } from '../constants'
import {
  formatDynamicUnitPrice,
  getDynamicDisplayGroupRatio,
  getDynamicPricingSummary,
} from '../lib/dynamic-price'
import { parseTags } from '../lib/filters'
import { getDisplayGroupRatio, isTokenBasedModel } from '../lib/model-helpers'
import { formatPrice, formatRequestPrice, formatUnitPrice } from '../lib/price'
import {
  getHappyWanTiers,
  getSeedanceTiers,
  getSeedreamPrices,
  getWanTiers,
  seedanceTierEnteredPricePer1M,
} from '../lib/seed-price'
import type { PricingModel, TokenUnit } from '../types'
import { DiscountBadge, DiscountedPrice } from './discounted-price'
import { ModelPerfBadge, type ModelPerfBadgeData } from './model-perf-badge'

export interface ModelCardProps {
  model: PricingModel
  onClick: () => void
  priceRate?: number
  usdExchangeRate?: number
  tokenUnit?: TokenUnit
  showRechargePrice?: boolean
  selectedGroup?: string
  perf?: ModelPerfBadgeData
  discount?: number
}

export const ModelCard = memo(function ModelCard(props: ModelCardProps) {
  const { t } = useTranslation()
  const { copyToClipboard } = useCopyToClipboard()
  const tokenUnit = props.tokenUnit ?? DEFAULT_TOKEN_UNIT
  const priceRate = props.priceRate ?? 1
  const usdExchangeRate = props.usdExchangeRate ?? 1
  const showRechargePrice = props.showRechargePrice ?? false
  const discount = props.discount ?? 1
  const isTokenBased = isTokenBasedModel(props.model)
  const tokenUnitLabel = tokenUnit === 'K' ? '1K' : '1M'
  const tags = parseTags(props.model.tags)
  const endpoints = props.model.supported_endpoint_types || []
  const modelIconKey = props.model.icon || props.model.vendor_icon
  const modelIcon = modelIconKey ? getLobeIcon(modelIconKey, 28) : null
  const initial = props.model.model_name?.charAt(0).toUpperCase() || '?'
  const isDynamicPricing =
    props.model.billing_mode === 'tiered_expr' &&
    Boolean(props.model.billing_expr)
  const hasCachedPrice = isTokenBased && props.model.cache_ratio != null
  const hasCacheWritePrice =
    isTokenBased && props.model.create_cache_ratio != null
  const seedreamPrices = getSeedreamPrices(props.model)
  const seedanceTiers = getSeedanceTiers(props.model)
  const wanTiers = getWanTiers(props.model)
  const happyWanTiers = getHappyWanTiers(props.model)
  const seedanceEntries = seedanceTiers
    ? seedanceTiers
        .map((tier) => ({
          tier,
          withoutVideo: seedanceTierEnteredPricePer1M(tier, 'withoutVideo'),
          withVideo: seedanceTierEnteredPricePer1M(tier, 'withVideo'),
        }))
        .filter(
          (entry) => entry.withoutVideo !== null || entry.withVideo !== null
        )
    : []
  const formatSeedanceUnit = (unit: number, unitDiscount = 1) =>
    formatDynamicUnitPrice(unit, {
      tokenUnit,
      showRechargePrice,
      priceRate,
      usdExchangeRate,
      groupRatioMultiplier: getDisplayGroupRatio(
        props.model,
        props.selectedGroup
      ),
      discount: unitDiscount,
    })
  let seedModeLabel: string | null = null
  if (seedreamPrices) seedModeLabel = t('Seedream')
  else if (seedanceTiers) seedModeLabel = t('Seedance')
  const dynamicSummary = isDynamicPricing
    ? getDynamicPricingSummary(props.model, {
        tokenUnit,
        showRechargePrice,
        priceRate,
        usdExchangeRate,
        groupRatioMultiplier: getDynamicDisplayGroupRatio(
          props.model,
          props.selectedGroup
        ),
        discount,
      })
    : null

  const bottomTags = [...endpoints.slice(0, 2), ...tags.slice(0, 2)]
  const hiddenCount =
    Math.max(endpoints.length - 2, 0) + Math.max(tags.length - 2, 0)

  let billingModeLabel = t('Per Request')
  if (happyWanTiers) billingModeLabel = t('Per-second input/output pricing')
  else if (wanTiers) billingModeLabel = t('Per-second pricing')
  else if (seedreamPrices) billingModeLabel = t('Per-image pricing')
  else if (isTokenBased) billingModeLabel = t('Token-based')

  const handleCopy = (e: React.MouseEvent) => {
    e.stopPropagation()
    copyToClipboard(props.model.model_name || '')
  }

  let priceSummary: ReactNode
  if (dynamicSummary) {
    if (dynamicSummary.isSpecialExpression) {
      priceSummary = (
        <span className='min-w-0'>
          <span className='text-amber-700 dark:text-amber-300'>
            {t('Special billing expression')}
          </span>
          <code className='text-muted-foreground/70 mt-0.5 line-clamp-1 block font-mono text-[11px] break-all'>
            {dynamicSummary.rawExpression}
          </code>
        </span>
      )
    } else if (dynamicSummary.primaryEntries.length > 0) {
      priceSummary = (
        <>
          {dynamicSummary.primaryEntries.map((entry) => (
            <span
              key={entry.key}
              className='text-muted-foreground whitespace-nowrap'
            >
              {t(entry.shortLabel)}{' '}
              <span className='text-foreground font-mono font-semibold'>
                <DiscountedPrice
                  ratio={discount}
                  original={entry.originalFormatted}
                  discounted={entry.formatted}
                />
              </span>
              /{tokenUnitLabel}
            </span>
          ))}
        </>
      )
    } else {
      priceSummary = (
        <span className='text-muted-foreground text-xs'>
          {t('Dynamic Pricing')}
        </span>
      )
    }
  } else if (happyWanTiers) {
    priceSummary = (
      <>
        {happyWanTiers.map((tier) => (
          <span
            key={tier.resolution}
            className='text-muted-foreground whitespace-nowrap'
          >
            {tier.resolution} {t('Input price')}{' '}
            <span className='text-foreground font-mono font-semibold'>
              <DiscountedPrice
                ratio={discount}
                original={formatUnitPrice(
                  props.model,
                  tier.inputPerSecond,
                  showRechargePrice,
                  priceRate,
                  usdExchangeRate,
                  props.selectedGroup
                )}
                discounted={formatUnitPrice(
                  props.model,
                  tier.inputPerSecond,
                  showRechargePrice,
                  priceRate,
                  usdExchangeRate,
                  props.selectedGroup,
                  discount
                )}
              />
            </span>
            <span className='text-muted-foreground/40 mx-1'>·</span>
            {t('Output price')}{' '}
            <span className='text-foreground font-mono font-semibold'>
              <DiscountedPrice
                ratio={discount}
                original={formatUnitPrice(
                  props.model,
                  tier.outputPerSecond,
                  showRechargePrice,
                  priceRate,
                  usdExchangeRate,
                  props.selectedGroup
                )}
                discounted={formatUnitPrice(
                  props.model,
                  tier.outputPerSecond,
                  showRechargePrice,
                  priceRate,
                  usdExchangeRate,
                  props.selectedGroup,
                  discount
                )}
              />
            </span>
            / {t('second')}
          </span>
        ))}
      </>
    )
  } else if (wanTiers) {
    priceSummary = (
      <>
        {wanTiers.map((tier) => (
          <span
            key={tier.resolution}
            className='text-muted-foreground whitespace-nowrap'
          >
            {tier.resolution}{' '}
            <span className='text-foreground font-mono font-semibold'>
              <DiscountedPrice
                ratio={discount}
                original={formatUnitPrice(
                  props.model,
                  tier.pricePerSecond,
                  showRechargePrice,
                  priceRate,
                  usdExchangeRate,
                  props.selectedGroup
                )}
                discounted={formatUnitPrice(
                  props.model,
                  tier.pricePerSecond,
                  showRechargePrice,
                  priceRate,
                  usdExchangeRate,
                  props.selectedGroup,
                  discount
                )}
              />
            </span>
            / {t('second')}
          </span>
        ))}
      </>
    )
  } else if (seedreamPrices) {
    priceSummary = (
      <>
        <span className='text-muted-foreground whitespace-nowrap'>
          {t('Input image price')}{' '}
          <span className='text-foreground font-mono font-semibold'>
            <DiscountedPrice
              ratio={discount}
              original={formatUnitPrice(
                props.model,
                seedreamPrices.inputImage,
                showRechargePrice,
                priceRate,
                usdExchangeRate,
                props.selectedGroup
              )}
              discounted={formatUnitPrice(
                props.model,
                seedreamPrices.inputImage,
                showRechargePrice,
                priceRate,
                usdExchangeRate,
                props.selectedGroup,
                discount
              )}
            />
          </span>
          / {t('Image')}
        </span>
        <span className='text-muted-foreground whitespace-nowrap'>
          {t('Output image price')}{' '}
          <span className='text-foreground font-mono font-semibold'>
            <DiscountedPrice
              ratio={discount}
              original={formatUnitPrice(
                props.model,
                seedreamPrices.outputImage,
                showRechargePrice,
                priceRate,
                usdExchangeRate,
                props.selectedGroup
              )}
              discounted={formatUnitPrice(
                props.model,
                seedreamPrices.outputImage,
                showRechargePrice,
                priceRate,
                usdExchangeRate,
                props.selectedGroup,
                discount
              )}
            />
          </span>
          / {t('Image')}
        </span>
      </>
    )
  } else if (seedanceEntries.length > 0) {
    priceSummary = (
      <>
        {seedanceEntries.map(({ tier, withoutVideo, withVideo }) => (
          <span
            key={tier.resolution}
            className='text-muted-foreground whitespace-nowrap'
          >
            {tier.resolution}{' '}
            {withoutVideo !== null && (
              <>
                {t('Without video input')}{' '}
                <span className='text-foreground font-mono font-semibold'>
                  <DiscountedPrice
                    ratio={discount}
                    original={formatSeedanceUnit(withoutVideo)}
                    discounted={formatSeedanceUnit(withoutVideo, discount)}
                  />
                </span>
              </>
            )}
            {withoutVideo !== null && withVideo !== null && (
              <span className='text-muted-foreground/40 mx-1'>·</span>
            )}
            {withVideo !== null && (
              <>
                {t('With video input')}{' '}
                <span className='text-foreground font-mono font-semibold'>
                  <DiscountedPrice
                    ratio={discount}
                    original={formatSeedanceUnit(withVideo)}
                    discounted={formatSeedanceUnit(withVideo, discount)}
                  />
                </span>
              </>
            )}
            /{tokenUnitLabel}
          </span>
        ))}
      </>
    )
  } else if (isTokenBased) {
    priceSummary = (
      <>
        <span className='text-muted-foreground whitespace-nowrap'>
          {t('Input')}{' '}
          <span className='text-foreground font-mono font-semibold'>
            <DiscountedPrice
              ratio={discount}
              original={formatPrice(
                props.model,
                'input',
                tokenUnit,
                showRechargePrice,
                priceRate,
                usdExchangeRate,
                props.selectedGroup
              )}
              discounted={formatPrice(
                props.model,
                'input',
                tokenUnit,
                showRechargePrice,
                priceRate,
                usdExchangeRate,
                props.selectedGroup,
                discount
              )}
            />
          </span>
          /{tokenUnitLabel}
        </span>
        <span className='text-muted-foreground whitespace-nowrap'>
          {t('Output')}{' '}
          <span className='text-foreground font-mono font-semibold'>
            <DiscountedPrice
              ratio={discount}
              original={formatPrice(
                props.model,
                'output',
                tokenUnit,
                showRechargePrice,
                priceRate,
                usdExchangeRate,
                props.selectedGroup
              )}
              discounted={formatPrice(
                props.model,
                'output',
                tokenUnit,
                showRechargePrice,
                priceRate,
                usdExchangeRate,
                props.selectedGroup,
                discount
              )}
            />
          </span>
          /{tokenUnitLabel}
        </span>
        {hasCachedPrice && (
          <span className='text-muted-foreground/60 whitespace-nowrap'>
            {t('Cached')}{' '}
            <span className='font-mono'>
              <DiscountedPrice
                ratio={discount}
                original={formatPrice(
                  props.model,
                  'cache',
                  tokenUnit,
                  showRechargePrice,
                  priceRate,
                  usdExchangeRate,
                  props.selectedGroup
                )}
                discounted={formatPrice(
                  props.model,
                  'cache',
                  tokenUnit,
                  showRechargePrice,
                  priceRate,
                  usdExchangeRate,
                  props.selectedGroup,
                  discount
                )}
              />
            </span>
            /{tokenUnitLabel}
          </span>
        )}
        {hasCacheWritePrice && (
          <span className='text-muted-foreground/60 whitespace-nowrap'>
            {t('Cache Write')}{' '}
            <span className='font-mono'>
              <DiscountedPrice
                ratio={discount}
                original={formatPrice(
                  props.model,
                  'create_cache',
                  tokenUnit,
                  showRechargePrice,
                  priceRate,
                  usdExchangeRate,
                  props.selectedGroup
                )}
                discounted={formatPrice(
                  props.model,
                  'create_cache',
                  tokenUnit,
                  showRechargePrice,
                  priceRate,
                  usdExchangeRate,
                  props.selectedGroup,
                  discount
                )}
              />
            </span>
            /{tokenUnitLabel}
          </span>
        )}
      </>
    )
  } else {
    priceSummary = (
      <span className='text-muted-foreground whitespace-nowrap'>
        <span className='text-foreground font-mono font-semibold'>
          <DiscountedPrice
            ratio={discount}
            original={formatRequestPrice(
              props.model,
              showRechargePrice,
              priceRate,
              usdExchangeRate,
              props.selectedGroup
            )}
            discounted={formatRequestPrice(
              props.model,
              showRechargePrice,
              priceRate,
              usdExchangeRate,
              props.selectedGroup,
              discount
            )}
          />
        </span>{' '}
        / {t('request')}
      </span>
    )
  }

  return (
    <div
      className={cn(
        'group relative flex flex-col rounded-xl border p-3 transition-colors sm:p-5',
        'hover:bg-muted/20'
      )}
    >
      {/* Header: icon + name + price + actions */}
      <div className='flex items-start justify-between gap-2.5 sm:gap-3'>
        <div className='flex min-w-0 items-start gap-2.5 sm:gap-3'>
          <div className='bg-muted/40 flex size-9 shrink-0 items-center justify-center rounded-lg sm:size-10 sm:rounded-xl'>
            {modelIcon || (
              <span className='text-muted-foreground text-sm font-bold'>
                {initial}
              </span>
            )}
          </div>
          <div className='min-w-0'>
            <h3 className='text-foreground flex min-w-0 items-center gap-1 font-mono text-[15px] leading-tight font-bold'>
              <span className='truncate'>{props.model.model_name}</span>
              <DiscountBadge
                ratio={discount}
                className='-mt-0.5 shrink-0 self-start'
              />
            </h3>
            <div className='mt-0.5 flex flex-wrap items-baseline gap-x-2 gap-y-0.5 text-xs sm:mt-1 sm:gap-x-3'>
              {priceSummary}
            </div>
          </div>
        </div>

        <div className='flex shrink-0 items-center gap-1.5'>
          <button
            type='button'
            onClick={handleCopy}
            className='text-muted-foreground hover:text-foreground hover:bg-muted rounded-md border p-1.5 transition-colors'
            title={t('Copy')}
          >
            <Copy className='size-3.5' />
          </button>
        </div>
      </div>

      {/* Description */}
      {props.model.description && (
        <p className='text-muted-foreground mt-2 line-clamp-1 flex-1 text-[13px] leading-relaxed sm:mt-4 sm:line-clamp-2 sm:min-h-[2.5rem]'>
          {props.model.description}
        </p>
      )}

      {/* Footer: left metadata and right performance summary share row alignment */}
      <div className='mt-2 grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-2 gap-y-1 sm:mt-4'>
        <div className='flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1'>
          <span className='text-muted-foreground text-xs font-medium'>
            {billingModeLabel}
          </span>
          {wanTiers && (
            <StatusBadge
              label={t('Wan')}
              variant='orange'
              copyable={false}
              size='sm'
            />
          )}
          {seedModeLabel && (
            <StatusBadge
              label={seedModeLabel}
              variant='info'
              copyable={false}
              size='sm'
            />
          )}
          {isDynamicPricing && (
            <StatusBadge
              label={t('Dynamic Pricing')}
              variant='warning'
              copyable={false}
              size='sm'
            />
          )}
        </div>
        <ModelPerfBadge perf={props.perf} className='row-span-2 self-start' />

        <div className='flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-0.5 sm:gap-x-3 sm:gap-y-1'>
          {bottomTags.map((item) => (
            <span key={item} className='text-muted-foreground/70 text-xs'>
              {item}
            </span>
          ))}
          {!seedreamPrices && !wanTiers && (
            <span className='text-muted-foreground/50 text-xs'>
              {tokenUnitLabel}
            </span>
          )}
          {hiddenCount > 0 && (
            <span className='text-muted-foreground/40 text-xs'>
              +{hiddenCount}
            </span>
          )}
        </div>
      </div>
    </div>
  )
})
