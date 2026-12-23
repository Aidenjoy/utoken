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
import { useTranslation } from 'react-i18next'

import { getLobeIcon } from '@/lib/lobe-icon'
import { cn } from '@/lib/utils'

import { sanitizeDiscountRatio } from '../lib/effective-discount'
import {
  getModelOverviewPriceInfo,
  type ModelOverviewPriceInfo,
  type OverviewPriceField,
  type OverviewPriceRow,
} from '../lib/overview-price'
import type { PricingModel } from '../types'
import { DiscountBadge, DiscountedPrice } from './discounted-price'

export type PriceOverviewVariant = 'text' | 'image' | 'video'

type PriceOverviewTableProps = {
  models: PricingModel[]
  priceRate: number
  usdExchangeRate: number
  variant: PriceOverviewVariant
}

type VendorGroup = {
  vendorName: string
  vendorIcon?: string
  models: PricingModel[]
}

type VideoTier = {
  resolution: string | null
  withoutVideo?: OverviewPriceRow
  withVideo?: OverviewPriceRow
  /** Wan per-second price: spans both video-input columns as one cell */
  perSecond?: OverviewPriceRow
  /** HappyWan price for the input video duration */
  input?: OverviewPriceRow
  /** HappyWan price for the generated video duration */
  output?: OverviewPriceRow
}

type ColumnDef = { field: OverviewPriceField; labelKey: string }

/** One desktop <tr>: a video model emits one row per resolution tier. */
type BodyRow = {
  key: string
  group: VendorGroup
  model: PricingModel
  info: ModelOverviewPriceInfo
  modelRowSpan: number
  /** First row of the whole vendor group: renders the spanning vendor cell. */
  showVendor: boolean
  /** First row of this model: renders the (possibly spanning) model cell. */
  showModel: boolean
  tier?: VideoTier
}

const TEXT_COLUMNS: ColumnDef[] = [
  { field: 'input', labelKey: 'Input' },
  { field: 'output', labelKey: 'Output' },
  { field: 'cached', labelKey: 'Cached' },
  { field: 'cacheWrite', labelKey: 'Cache Write' },
]

const IMAGE_COLUMNS: ColumnDef[] = [
  { field: 'input', labelKey: 'Input image price' },
  { field: 'output', labelKey: 'Output image price' },
]

const VENDOR_CELL_CLASS =
  'border-border bg-violet-50/60 dark:bg-violet-950/25 border-b border-r px-4 py-3 align-middle'

function groupByVendor(models: PricingModel[]): VendorGroup[] {
  const groups: VendorGroup[] = []
  for (const model of models) {
    const vendorName = model.vendor_name || '—'
    const last = groups.at(-1)
    if (last && last.vendorName === vendorName) {
      last.models.push(model)
      continue
    }
    groups.push({
      vendorName,
      vendorIcon: model.vendor_icon,
      models: [model],
    })
  }
  return groups
}

/**
 * Pivot a model's video billing rows into one tier per resolution so the
 * desktop table can show resolution / input / output price columns.
 * Wan rows carry a single per-second price shown as one merged cell.
 * Rows without a resolution (e.g. per-request video models) collapse into a
 * single tier rendered as one merged price cell.
 */
function getVideoTiers(rows: OverviewPriceRow[]): VideoTier[] {
  const tiers: VideoTier[] = []
  for (const row of rows) {
    if (!row.labelPrefix) {
      tiers.push({ resolution: null, withoutVideo: row })
      continue
    }
    let tier = tiers.find((item) => item.resolution === row.labelPrefix)
    if (!tier) {
      tier = { resolution: row.labelPrefix }
      tiers.push(tier)
    }
    if (row.videoSlot === 'perSecond') tier.perSecond = row
    else if (row.videoSlot === 'withoutVideo') tier.withoutVideo = row
    else if (row.videoSlot === 'withVideo') tier.withVideo = row
    else if (row.videoSlot === 'input') tier.input = row
    else if (row.videoSlot === 'output') tier.output = row
    else tier.withoutVideo = row
  }
  return tiers.length > 0 ? tiers : [{ resolution: null }]
}

function PriceValue(props: {
  value: string | null
  unit?: string | null
  discountedValue?: string | null
  discount?: number
}) {
  if (!props.value) return <span className='text-muted-foreground/40'>—</span>
  const discounted =
    props.discountedValue != null &&
    props.discount !== undefined &&
    props.discount < 1
  return (
    <span className='inline-flex items-baseline gap-1 whitespace-nowrap'>
      {discounted ? (
        <DiscountedPrice
          ratio={props.discount ?? 1}
          original={props.value}
          discounted={props.discountedValue ?? props.value}
          className='font-semibold tabular-nums'
        />
      ) : (
        <span className='font-semibold text-violet-700 tabular-nums dark:text-violet-300'>
          {props.value}
        </span>
      )}
      {props.unit && (
        <span className='text-muted-foreground text-[11px] font-normal'>
          {props.unit}
        </span>
      )}
    </span>
  )
}

function VideoPriceCell(props: {
  className: string
  row?: OverviewPriceRow
  label?: string
}) {
  const { t } = useTranslation()
  return (
    <td className={cn(props.className, 'text-right')}>
      {props.label && (
        <div className='text-muted-foreground/60 text-[10px]'>
          {t(props.label)}
        </div>
      )}
      <PriceValue
        value={props.row?.value ?? null}
        unit={props.row?.sub}
        discountedValue={props.row?.discountedValue}
        discount={props.row?.discount}
      />
    </td>
  )
}

function BillingRows(props: { rows: OverviewPriceRow[] }) {
  const { t } = useTranslation()
  return (
    <div className='space-y-1.5'>
      {props.rows.map((row) => (
        <div
          key={`${row.labelPrefix ?? ''}-${row.labelKey}`}
          className='flex items-baseline justify-between gap-4'
        >
          <span className='text-foreground text-[13px] font-medium'>
            {row.labelPrefix ? `${row.labelPrefix} · ` : ''}
            {t(row.labelKey)}
          </span>
          <PriceValue
            value={row.value}
            unit={row.sub}
            discountedValue={row.discountedValue}
            discount={row.discount}
          />
        </div>
      ))}
    </div>
  )
}

function ModelName(props: { model: PricingModel; special: boolean }) {
  const { t } = useTranslation()
  const iconKey = props.model.icon || props.model.vendor_icon
  return (
    <div className='flex min-w-0 items-center gap-2.5'>
      {iconKey && getLobeIcon(iconKey, 18)}
      <div className='min-w-0'>
        <div className='flex items-start gap-1 font-mono text-[13px] font-semibold'>
          <span className='min-w-0 break-all'>{props.model.model_name}</span>
          <DiscountBadge
            ratio={sanitizeDiscountRatio(props.model.site_discount)}
            className='-mt-0.5 shrink-0'
          />
        </div>
        {props.special && (
          <div className='text-muted-foreground mt-0.5 text-xs'>
            {t('Dynamic Pricing')}
          </div>
        )}
      </div>
    </div>
  )
}

function VendorLabel(props: { group: VendorGroup }) {
  return (
    <span className='inline-flex items-center gap-2 text-sm'>
      {props.group.vendorIcon && getLobeIcon(props.group.vendorIcon, 16)}
      <span>{props.group.vendorName}</span>
    </span>
  )
}

export function PriceOverviewTable(props: PriceOverviewTableProps) {
  const { t } = useTranslation()

  if (props.models.length === 0) {
    return (
      <div className='bg-card rounded-xl border px-6 py-16 text-center'>
        <p className='font-medium'>{t('No Models Found')}</p>
        <p className='text-muted-foreground mt-1 text-sm'>
          {t('No models match your current filters.')}
        </p>
      </div>
    )
  }

  const groups = groupByVendor(props.models)
  // 网站折扣按模型取值，个人折扣仅在计费链路生效。
  const getInfo = (model: PricingModel) =>
    getModelOverviewPriceInfo(model, {
      priceRate: props.priceRate,
      usdExchangeRate: props.usdExchangeRate,
      translate: t,
      discount: sanitizeDiscountRatio(model.site_discount),
    })
  const rowValue = (rows: OverviewPriceRow[], field: OverviewPriceField) =>
    rows.find((row) => row.field === field)

  const bodyRows: BodyRow[] = []
  // Rowspan of the vendor cell = number of body rows in that vendor group.
  const vendorSpans = new Map<VendorGroup, number>()
  for (const group of groups) {
    const prepared = group.models.map((model) => {
      const info = getInfo(model)
      const tiers =
        props.variant === 'video' ? getVideoTiers(info.rows) : undefined
      return { model, info, tiers }
    })
    vendorSpans.set(
      group,
      prepared.reduce((total, entry) => total + (entry.tiers?.length ?? 1), 0)
    )
    prepared.forEach((entry, modelIndex) => {
      const modelRowSpan = entry.tiers?.length ?? 1
      const modelKey = String(entry.model.id ?? entry.model.model_name)
      if (entry.tiers) {
        entry.tiers.forEach((tier, tierIndex) => {
          bodyRows.push({
            key: `${modelKey}-${tier.resolution ?? tierIndex}`,
            group,
            model: entry.model,
            info: entry.info,
            modelRowSpan,
            showVendor: modelIndex === 0 && tierIndex === 0,
            showModel: tierIndex === 0,
            tier,
          })
        })
      } else {
        bodyRows.push({
          key: modelKey,
          group,
          model: entry.model,
          info: entry.info,
          modelRowSpan,
          showVendor: modelIndex === 0,
          showModel: true,
        })
      }
    })
  }

  const columns = props.variant === 'text' ? TEXT_COLUMNS : IMAGE_COLUMNS

  // HappyWan prices the input video and the generated video separately, so its
  // two price columns mean something else than the seedance pair.
  const videoTiers = bodyRows.flatMap((row) => (row.tier ? [row.tier] : []))
  const hasInputOutputPrices = videoTiers.some(
    (tier) => tier.input || tier.output
  )
  const hasVideoInputPrices = videoTiers.some(
    (tier) => tier.resolution !== null && (tier.withoutVideo || tier.withVideo)
  )
  const videoHeaderLabels =
    hasInputOutputPrices && !hasVideoInputPrices
      ? { first: 'Video input', second: 'Video generation' }
      : { first: 'Without video input', second: 'With video input' }
  // A table mixing both billing modes keeps the seedance headers, so HappyWan
  // cells carry their own label to stay readable.
  const showVideoCellLabel = hasInputOutputPrices && hasVideoInputPrices

  return (
    <div className='bg-card overflow-hidden rounded-xl border shadow-xs'>
      {/* Desktop: grouped table with a spanning vendor column */}
      <table
        className='hidden w-full border-collapse text-left md:table'
        aria-label={t('Model Price Overview')}
      >
        <thead className='bg-muted/45'>
          <tr className='text-muted-foreground border-border text-xs font-medium [&>th]:border-r [&>th]:border-b [&>th:last-child]:border-r-0'>
            <th className='w-44 px-4 py-3'>{t('Vendor')}</th>
            <th className='px-4 py-3'>{t('Model')}</th>
            {props.variant === 'video' ? (
              <>
                <th className='w-24 px-4 py-3'>{t('Resolution')}</th>
                <th className='w-52 px-4 py-3 text-right'>
                  {t(videoHeaderLabels.first)}
                </th>
                <th className='w-52 px-4 py-3 text-right'>
                  {t(videoHeaderLabels.second)}
                </th>
              </>
            ) : (
              columns.map((column) => (
                <th key={column.labelKey} className='w-48 px-4 py-3 text-right'>
                  {t(column.labelKey)}
                </th>
              ))
            )}
          </tr>
        </thead>
        <tbody>
          {bodyRows.map((row, rowIndex) => {
            // Zebra striping stays continuous across vendor groups; rowspan
            // cells ignore tr backgrounds, so the stripe goes on every td.
            const stripe = rowIndex % 2 === 1 ? 'bg-muted/60' : 'bg-card'
            const cellBorder =
              'border-border border-b border-r px-4 py-3 last:border-r-0'
            const cellClass = cn(cellBorder, stripe)
            // The spanning model cell must NOT inherit the per-row stripe: its
            // color would otherwise jump with whichever parity its first row
            // lands on (white for one model, grey for the next). Keep it on a
            // stable card background so the merged label column reads clean,
            // while the per-row data columns keep their odd/even zebra.
            const modelCellClass = cn(cellBorder, 'bg-card')
            const tier = row.tier
            const fallbackPrice =
              tier && tier.resolution === null && !tier.withVideo
                ? tier.withoutVideo
                : undefined
            return (
              <tr
                key={row.key}
                className='hover:[&>td]:bg-primary/5 transition-colors'
              >
                {row.showVendor && (
                  <td
                    rowSpan={vendorSpans.get(row.group)}
                    className={VENDOR_CELL_CLASS}
                  >
                    <VendorLabel group={row.group} />
                  </td>
                )}
                {row.showModel && (
                  <td
                    rowSpan={
                      row.modelRowSpan > 1 ? row.modelRowSpan : undefined
                    }
                    className={cn(modelCellClass, 'align-middle')}
                  >
                    <ModelName
                      model={row.model}
                      special={row.info.isSpecialExpression}
                    />
                  </td>
                )}
                {fallbackPrice && (
                  <td colSpan={3} className={cn(cellClass, 'text-right')}>
                    <PriceValue
                      value={fallbackPrice.value}
                      unit={fallbackPrice.sub}
                      discountedValue={fallbackPrice.discountedValue}
                      discount={fallbackPrice.discount}
                    />
                  </td>
                )}
                {tier && !fallbackPrice && (
                  <>
                    <td className={cellClass}>{tier.resolution ?? '—'}</td>
                    {tier.perSecond && (
                      <td colSpan={2} className={cn(cellClass, 'text-right')}>
                        <PriceValue
                          value={tier.perSecond.value}
                          unit={tier.perSecond.sub}
                          discountedValue={tier.perSecond.discountedValue}
                          discount={tier.perSecond.discount}
                        />
                      </td>
                    )}
                    {!tier.perSecond && (tier.input || tier.output) && (
                      <>
                        <VideoPriceCell
                          className={cellClass}
                          row={tier.input}
                          label={showVideoCellLabel ? 'Video input' : undefined}
                        />
                        <VideoPriceCell
                          className={cellClass}
                          row={tier.output}
                          label={
                            showVideoCellLabel ? 'Video generation' : undefined
                          }
                        />
                      </>
                    )}
                    {!tier.perSecond && !tier.input && !tier.output && (
                      <>
                        <VideoPriceCell
                          className={cellClass}
                          row={tier.withoutVideo}
                        />
                        <VideoPriceCell
                          className={cellClass}
                          row={tier.withVideo}
                        />
                      </>
                    )}
                  </>
                )}
                {!tier &&
                  columns.map((column) => {
                    const priceRow = rowValue(row.info.rows, column.field)
                    return (
                      <td
                        key={column.labelKey}
                        className={cn(cellClass, 'text-right')}
                      >
                        <PriceValue
                          value={priceRow?.value ?? null}
                          unit={priceRow?.sub}
                          discountedValue={priceRow?.discountedValue}
                          discount={priceRow?.discount}
                        />
                      </td>
                    )
                  })}
              </tr>
            )
          })}
        </tbody>
      </table>

      {/* Mobile: one card per model, vendor repeated as a caption line */}
      <div className='md:hidden' aria-label={t('Model Price Overview')}>
        {groups.map((group) =>
          group.models.map((model) => {
            const info = getInfo(model)
            return (
              <div
                key={model.id ?? model.model_name}
                className='border-border/60 border-b px-4 py-3.5 last:border-b-0'
              >
                <div className='text-muted-foreground mb-1.5'>
                  <VendorLabel group={group} />
                </div>
                <ModelName model={model} special={info.isSpecialExpression} />
                <div className='mt-3'>
                  {props.variant === 'video' ? (
                    <BillingRows rows={info.rows} />
                  ) : (
                    <div className='space-y-1.5'>
                      {columns.map((column) => {
                        const priceRow = rowValue(info.rows, column.field)
                        return (
                          <div
                            key={column.labelKey}
                            className='flex items-baseline justify-between gap-4'
                          >
                            <span className='text-muted-foreground text-xs'>
                              {t(column.labelKey)}
                            </span>
                            <PriceValue
                              value={priceRow?.value ?? null}
                              unit={priceRow?.sub}
                              discountedValue={priceRow?.discountedValue}
                              discount={priceRow?.discount}
                            />
                          </div>
                        )
                      })}
                    </div>
                  )}
                </div>
              </div>
            )
          })
        )}
      </div>
    </div>
  )
}
