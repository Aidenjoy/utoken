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
import { ChevronRight } from 'lucide-react'
import { memo, useMemo, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardFooter, CardHeader } from '@/components/ui/card'
import { getLobeIcon } from '@/lib/lobe-icon'
import { cn } from '@/lib/utils'
import { useSystemConfigStore } from '@/stores/system-config-store'

import { DEFAULT_TOKEN_UNIT } from '../constants'
import { useBillingTime } from '../hooks/use-billing-time'
import {
  formatDynamicUnitPrice,
  getCardExamplePrice,
  getDynamicDisplayGroupRatio,
  getDynamicPriceUnitLabelKey,
  getDynamicPricingSummary,
  isUnconfiguredTaskUsageModel,
} from '../lib/dynamic-price'
import { parseTags } from '../lib/filters'
import { getDisplayGroupRatio, isTokenBasedModel } from '../lib/model-helpers'
import { withBasePricing } from '../lib/plugin-pricing'
import { formatPrice, formatRequestPrice, formatUnitPrice } from '../lib/price'
import {
  getSeedanceTiers,
  getSeedreamPrices,
  getWanTiers,
  seedanceTierEnteredPricePer1M,
} from '../lib/seed-price'
import { taskPriceLabel, taskUsageUnitLabel } from '../lib/task-price-display'
import type { PricingModel, PriceType, TokenUnit } from '../types'
import { DiscountBadge, DiscountedPrice } from './discounted-price'
import { ModelBillingModeBadge } from './model-billing-mode-badge'
import { ModelPerfBadge, type ModelPerfBadgeData } from './model-perf-badge'

export interface ModelCardProps {
  model: PricingModel
  onClick: (modelName: string) => void
  priceRate?: number
  usdExchangeRate?: number
  tokenUnit?: TokenUnit
  showRechargePrice?: boolean
  selectedGroup?: string
  perf?: ModelPerfBadgeData
  /** 站点折扣比例，1 表示无折扣 */
  discount?: number
}

export const ModelCard = memo(function ModelCard(props: ModelCardProps) {
  const { t, i18n } = useTranslation()
  const tokenUnit = props.tokenUnit ?? DEFAULT_TOKEN_UNIT
  const priceRate = props.priceRate ?? 1
  const usdExchangeRate = props.usdExchangeRate ?? 1
  const showRechargePrice = props.showRechargePrice ?? false
  const discount = props.discount ?? 1
  // Prices summarise the model-level price when ordinary requests pay it.
  const model = useMemo(() => withBasePricing(props.model), [props.model])
  const isTokenBased = isTokenBasedModel(model)
  const tokenUnitLabel = tokenUnit === 'K' ? '1K' : '1M'
  const tags = parseTags(props.model.tags)
  const groups = props.model.enable_groups || []
  const endpoints = props.model.supported_endpoint_types || []
  const modelIconKey = props.model.icon || props.model.vendor_icon
  const modelIcon = modelIconKey ? getLobeIcon(modelIconKey, 28) : null
  const initial = props.model.model_name?.charAt(0).toUpperCase() || '?'
  const isUnconfiguredTaskUsage = isUnconfiguredTaskUsageModel(model)
  const billingTime = useBillingTime(model.billing_expr)
  const currency = useSystemConfigStore((state) => state.config.currency)
  const dynamicPriceOptions = useMemo(
    () => ({
      now: billingTime === undefined ? undefined : new Date(billingTime),
      tokenUnit,
      showRechargePrice,
      priceRate,
      usdExchangeRate,
      groupRatioMultiplier: getDynamicDisplayGroupRatio(
        model,
        props.selectedGroup
      ),
      discount,
    }),
    [
      model,
      props.selectedGroup,
      billingTime,
      tokenUnit,
      showRechargePrice,
      priceRate,
      usdExchangeRate,
      discount,
    ]
  )
  const dynamicSummary = useMemo(
    () => getDynamicPricingSummary(model, dynamicPriceOptions),
    // Currency is read indirectly by the price formatter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [model, dynamicPriceOptions, currency]
  )
  const cardExamplePrice = useMemo(
    () => getCardExamplePrice(model, dynamicPriceOptions),
    // Currency is read indirectly by the price formatter.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [model, dynamicPriceOptions, currency]
  )

  // 站点自定义的按秒 / 按张计价（wan / seedream / seedance）
  const seedreamPrices = getSeedreamPrices(model)
  const seedanceTiers = getSeedanceTiers(model)
  const wanTiers = getWanTiers(model)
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
      ...dynamicPriceOptions,
      groupRatioMultiplier: getDisplayGroupRatio(model, props.selectedGroup),
      discount: unitDiscount,
    })
  let seedModeLabel: string | null = null
  if (seedreamPrices) seedModeLabel = t('Seedream')
  else if (seedanceTiers) seedModeLabel = t('Seedance')

  let priceSummary: ReactNode
  if (dynamicSummary) {
    const cacheReadEntries = dynamicSummary.secondaryEntries.filter(
      (entry) => entry.field === 'cacheReadPrice' && entry.unit === 'token'
    )
    if (dynamicSummary.isSpecialExpression) {
      priceSummary = (
        <div className='col-span-full min-w-0'>
          <span className='text-warning'>
            {t('Special billing expression')}
          </span>
          <code className='text-muted-foreground mt-1 line-clamp-2 block font-mono text-xs break-all'>
            {dynamicSummary.rawExpression}
          </code>
        </div>
      )
    } else if (
      dynamicSummary.primaryEntries.length > 0 ||
      cacheReadEntries.length > 0
    ) {
      priceSummary = (
        <>
          {[
            dynamicSummary.primaryEntries.slice(
              0,
              dynamicSummary.providerCount ? 2 : undefined
            ),
            cacheReadEntries,
          ]
            .flat()
            .map((entry) => {
              const unitLabelKey = getDynamicPriceUnitLabelKey(entry)
              const unitLabel = taskUsageUnitLabel(
                entry,
                i18n.language,
                unitLabelKey ? t(unitLabelKey) : tokenUnitLabel
              )
              let label: ReactNode = null
              if (entry.labelKind !== 'schema') {
                label = t(entry.shortLabel)
              } else {
                label = taskPriceLabel(
                  entry.description,
                  entry.shortLabel,
                  i18n.language
                )
              }
              return (
                <div
                  key={entry.key}
                  className={cn(
                    'flex min-w-0 flex-col gap-1',
                    dynamicSummary.isTaskUsage && 'col-span-full'
                  )}
                >
                  {label && (
                    <span className='text-muted-foreground text-xs break-words whitespace-normal'>
                      {label}
                    </span>
                  )}
                  <span className='flex flex-wrap items-baseline gap-x-1 font-mono text-sm font-semibold tabular-nums'>
                    <span>
                      <DiscountedPrice
                        ratio={discount}
                        original={
                          entry.originalFormattedRange ??
                          entry.originalFormatted
                        }
                        discounted={entry.formattedRange ?? entry.formatted}
                      />
                    </span>
                    <span className='text-muted-foreground text-xs font-normal whitespace-nowrap'>
                      {' '}
                      / {unitLabel}
                    </span>
                  </span>
                </div>
              )
            })}
          {dynamicSummary.isTimePricing && (
            <span className='text-muted-foreground col-span-full text-xs'>
              {t('Current period price')}
            </span>
          )}
          {dynamicSummary.isMixedBilling && (
            <span className='text-muted-foreground col-span-full text-xs'>
              {t('Token or per-call pricing')}
            </span>
          )}
          {cardExamplePrice && (
            <span className='text-muted-foreground col-span-full text-xs break-words'>
              {cardExamplePrice.label} ≈ {cardExamplePrice.formatted}
            </span>
          )}
          {dynamicSummary.isTaskUsage &&
            dynamicSummary.tierCount > 1 &&
            dynamicSummary.tier?.label &&
            !dynamicSummary.primaryEntries.some(
              (entry) => entry.formattedRange
            ) && (
              <span className='text-muted-foreground col-span-full text-xs break-words'>
                ({dynamicSummary.tier.label})
              </span>
            )}
        </>
      )
    } else {
      priceSummary = (
        <span className='text-muted-foreground col-span-full'>
          {dynamicSummary.hasUnconfiguredProviders
            ? t('Usage-based billing · price not configured')
            : t('Dynamic Pricing')}
        </span>
      )
    }
  } else if (isUnconfiguredTaskUsage) {
    priceSummary = (
      <span className='text-muted-foreground col-span-full'>
        {t('Usage-based billing · price not configured')}
      </span>
    )
  } else if (wanTiers) {
    priceSummary = wanTiers.map((tier) => (
      <div key={tier.resolution} className='flex min-w-0 flex-col gap-1'>
        <span className='text-muted-foreground text-xs'>
          {tier.resolution}
        </span>
        <span className='font-mono text-sm font-semibold tabular-nums'>
          <DiscountedPrice
            ratio={discount}
            original={formatUnitPrice(
              model,
              tier.pricePerSecond,
              showRechargePrice,
              priceRate,
              usdExchangeRate,
              props.selectedGroup
            )}
            discounted={formatUnitPrice(
              model,
              tier.pricePerSecond,
              showRechargePrice,
              priceRate,
              usdExchangeRate,
              props.selectedGroup,
              discount
            )}
          />
          <span className='text-muted-foreground text-xs font-normal'>
            {' '}
            / {t('second')}
          </span>
        </span>
      </div>
    ))
  } else if (seedreamPrices) {
    const imagePrices: { label: string; value: number }[] = [
      { label: t('Input image price'), value: seedreamPrices.inputImage },
      { label: t('Output image price'), value: seedreamPrices.outputImage },
    ]
    priceSummary = imagePrices.map((price) => (
      <div key={price.label} className='flex min-w-0 flex-col gap-1'>
        <span className='text-muted-foreground text-xs'>{price.label}</span>
        <span className='font-mono text-sm font-semibold tabular-nums'>
          <DiscountedPrice
            ratio={discount}
            original={formatUnitPrice(
              model,
              price.value,
              showRechargePrice,
              priceRate,
              usdExchangeRate,
              props.selectedGroup
            )}
            discounted={formatUnitPrice(
              model,
              price.value,
              showRechargePrice,
              priceRate,
              usdExchangeRate,
              props.selectedGroup,
              discount
            )}
          />
          <span className='text-muted-foreground text-xs font-normal'>
            {' '}
            / {t('Image')}
          </span>
        </span>
      </div>
    ))
  } else if (seedanceEntries.length > 0) {
    priceSummary = seedanceEntries.map(({ tier, withoutVideo, withVideo }) => (
      <div
        key={tier.resolution}
        className='col-span-full flex min-w-0 flex-col gap-1'
      >
        <span className='text-muted-foreground text-xs'>
          {tier.resolution}
        </span>
        <span className='flex flex-wrap items-baseline gap-x-1 font-mono text-sm font-semibold tabular-nums'>
          {withoutVideo !== null && (
            <>
              <span className='text-muted-foreground text-xs font-normal'>
                {t('Without video input')}
              </span>
              <DiscountedPrice
                ratio={discount}
                original={formatSeedanceUnit(withoutVideo)}
                discounted={formatSeedanceUnit(withoutVideo, discount)}
              />
            </>
          )}
          {withoutVideo !== null && withVideo !== null && (
            <span className='text-muted-foreground/40 mx-1'>·</span>
          )}
          {withVideo !== null && (
            <>
              <span className='text-muted-foreground text-xs font-normal'>
                {t('With video input')}
              </span>
              <DiscountedPrice
                ratio={discount}
                original={formatSeedanceUnit(withVideo)}
                discounted={formatSeedanceUnit(withVideo, discount)}
              />
            </>
          )}
          <span className='text-muted-foreground text-xs font-normal'>
            {' '}
            / {tokenUnitLabel}
          </span>
        </span>
      </div>
    ))
  } else if (isTokenBased) {
    const prices: { type: PriceType; label: string }[] = [
      { type: 'input', label: t('Input') },
      { type: 'output', label: t('Output') },
      ...(model.cache_ratio != null
        ? [{ type: 'cache' as const, label: t('Cached') }]
        : []),
      ...(model.create_cache_ratio != null
        ? [{ type: 'create_cache' as const, label: t('Cache Write') }]
        : []),
    ]
    priceSummary = prices.map((price) => (
      <div key={price.type} className='flex min-w-0 flex-col gap-1'>
        <span className='text-muted-foreground text-xs'>{price.label}</span>
        <span className='font-mono text-sm font-semibold tabular-nums'>
          <DiscountedPrice
            ratio={discount}
            original={formatPrice(
              model,
              price.type,
              tokenUnit,
              showRechargePrice,
              priceRate,
              usdExchangeRate,
              props.selectedGroup
            )}
            discounted={formatPrice(
              model,
              price.type,
              tokenUnit,
              showRechargePrice,
              priceRate,
              usdExchangeRate,
              props.selectedGroup,
              discount
            )}
          />
          <span className='text-muted-foreground text-xs font-normal'>
            {' '}
            / {tokenUnitLabel}
          </span>
        </span>
      </div>
    ))
  } else {
    priceSummary = (
      <div className='col-span-full flex min-w-0 flex-col gap-1'>
        <span className='font-mono text-sm font-semibold tabular-nums'>
          <DiscountedPrice
            ratio={discount}
            original={formatRequestPrice(
              model,
              showRechargePrice,
              priceRate,
              usdExchangeRate,
              props.selectedGroup
            )}
            discounted={formatRequestPrice(
              model,
              showRechargePrice,
              priceRate,
              usdExchangeRate,
              props.selectedGroup,
              discount
            )}
          />
          <span className='text-muted-foreground text-xs font-normal'>
            {' '}
            / {t('request')}
          </span>
        </span>
      </div>
    )
  }

  return (
    <Card className='hover:ring-foreground/20 h-full min-w-0 gap-3 transition-colors'>
      <CardHeader className='flex flex-row items-start gap-3'>
        <div
          aria-hidden
          className='bg-muted/50 flex size-10 shrink-0 items-center justify-center rounded-lg'
        >
          {modelIcon || (
            <span className='text-muted-foreground text-sm font-bold'>
              {initial}
            </span>
          )}
        </div>
        <div className='min-w-0 flex-1'>
          <h3
            className='flex min-w-0 items-start gap-1 font-mono text-[15px] leading-snug font-semibold'
            title={props.model.model_name}
          >
            <span className='line-clamp-2 min-w-0 [overflow-wrap:anywhere]'>
              {props.model.model_name}
            </span>
            <DiscountBadge ratio={discount} className='mt-0.5 shrink-0' />
          </h3>
          {props.model.vendor_name && (
            <p
              className='text-muted-foreground mt-1 truncate text-xs'
              title={props.model.vendor_name}
            >
              {props.model.vendor_name}
            </p>
          )}
        </div>
        <CopyButton
          value={props.model.model_name}
          tooltip={t('Copy model name')}
          className='size-7'
          iconClassName='size-3.5'
        />
      </CardHeader>
      <CardContent className='flex flex-1 flex-col gap-3'>
        <div className='flex min-w-0 flex-col gap-1.5'>
          <p className='text-muted-foreground line-clamp-2 text-[13px] leading-5 break-words'>
            {props.model.description || t('No description available.')}
          </p>
          {tags.length > 0 && (
            <div
              role='group'
              aria-label={t('Tags')}
              className='text-muted-foreground flex min-w-0 items-baseline gap-1.5 text-xs'
            >
              <span className='shrink-0'>{t('Tags')}</span>
              <span className='truncate' title={tags.join(', ')}>
                {tags.slice(0, 2).join(', ')}
              </span>
              {tags.length > 2 && (
                <span className='shrink-0' title={tags.slice(2).join(', ')}>
                  +{tags.length - 2}
                </span>
              )}
            </div>
          )}
        </div>
        <div
          role='group'
          aria-label={t('Pricing')}
          className='mt-auto flex min-w-0 flex-col gap-1.5'
        >
          <div className='flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1'>
            {wanTiers || seedreamPrices ? (
              <StatusBadge
                label={
                  wanTiers ? t('Per-second pricing') : t('Per-image pricing')
                }
                variant='info'
                type='text'
                copyable={false}
                size='sm'
                className='text-xs font-normal'
              />
            ) : (
              <ModelBillingModeBadge model={props.model} appearance='caption' />
            )}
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
          </div>
          {dynamicSummary?.providerCount && (
            <span className='text-muted-foreground text-xs break-words'>
              {t('{{count}} providers', {
                count: dynamicSummary.providerCount,
              })}
              {dynamicSummary.hasUnconfiguredProviders &&
                ` · ${t('Not configured for some providers')}`}
            </span>
          )}
          <div className='grid grid-cols-[repeat(auto-fit,minmax(88px,1fr))] gap-x-3 gap-y-2'>
            {priceSummary}
          </div>
        </div>
        {(groups.length > 0 || endpoints.length > 0) && (
          <dl
            className={cn(
              'grid min-w-0 grid-cols-2 gap-3 text-xs',
              (groups.length === 0 || endpoints.length === 0) && 'grid-cols-1'
            )}
          >
            {groups.length > 0 && (
              <div className='flex min-w-0 items-baseline gap-1.5'>
                <dt className='text-muted-foreground shrink-0'>
                  {t('Groups')}
                </dt>
                <dd className='flex min-w-0 items-baseline gap-1'>
                  <span className='truncate' title={groups.join(', ')}>
                    {groups[0]}
                  </span>
                  {groups.length > 1 && (
                    <span
                      className='text-muted-foreground shrink-0'
                      title={groups.slice(1).join(', ')}
                    >
                      +{groups.length - 1}
                    </span>
                  )}
                </dd>
              </div>
            )}
            {endpoints.length > 0 && (
              <div className='flex min-w-0 items-baseline gap-1.5'>
                <dt className='text-muted-foreground shrink-0'>
                  {t('Endpoints')}
                </dt>
                <dd className='flex min-w-0 items-baseline gap-1'>
                  <span className='truncate' title={endpoints.join(', ')}>
                    {endpoints.slice(0, 2).join(', ')}
                  </span>
                  {endpoints.length > 2 && (
                    <span
                      className='text-muted-foreground shrink-0'
                      title={endpoints.slice(2).join(', ')}
                    >
                      +{endpoints.length - 2}
                    </span>
                  )}
                </dd>
              </div>
            )}
          </dl>
        )}
      </CardContent>
      <CardFooter className='mt-auto border-0 bg-transparent pt-0'>
        <ModelPerfBadge
          perf={props.perf}
          className='border-border/60 border-t pt-2'
        >
          <Button
            variant='ghost'
            size='sm'
            onClick={() => props.onClick(props.model.model_name || '')}
          >
            {t('Details')}
            <ChevronRight aria-hidden className='size-3.5' />
          </Button>
        </ModelPerfBadge>
      </CardFooter>
    </Card>
  )
})