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
import { CircleAlert, GitBranch, Info, Sparkles, KeyRound } from 'lucide-react'
import { useState, useMemo, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { StatusBadge, type StatusBadgeProps } from '@/components/status-badge'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { usePricingData } from '@/features/pricing/hooks/use-pricing-data'
import {
  normalizeTierLabel,
  parseTaskTiersFromExpr,
} from '@/features/pricing/lib/billing-expr'
import {
  formatTaskUsageUnitPrice,
  getTaskUsagePriceUnitLabelKey,
} from '@/features/pricing/lib/dynamic-price'
import { pluginUsageSchema } from '@/features/pricing/lib/plugin-pricing'
import { taskUsageUnitLabel } from '@/features/pricing/lib/task-price-display'
import type { BillingUsageSchema } from '@/features/pricing/types'
import { useIsSuperAdmin } from '@/hooks/use-admin'
import { toIntlLocale } from '@/i18n/languages'
import { getUserAvatarFallback, getUserAvatarStyle } from '@/lib/avatar'
import { formatBillingCurrencyFromUSD } from '@/lib/currency'
import { formatModelDiscount } from '@/lib/discount'
import {
  formatUseTime,
  formatLogQuota,
  formatTimestampToDate,
} from '@/lib/format'
import { cn } from '@/lib/utils'

import { LOG_TYPE_ALL_VALUE } from '../../constants'
import type { UsageLog } from '../../data/schema'
import {
  formatModelName,
  getLogCharges,
  formatSubscriptionPoints,
  getFirstResponseTimeColor,
  getResponseTimeColor,
  decodeBillingExprB64,
  getTieredBillingSummary,
  getUpstreamProfit,
  hasAnyCacheTokens,
  parseLogOther,
  isViolationFeeLog,
  renderAuditContent,
  renderLogContent,
} from '../../lib/format'
import { commonStatusMapper } from '../../lib/mappers'
import {
  isDisplayableLogType,
  isTimingLogType,
  getLogTypeConfig,
  isPerCallBilling,
  deriveCommonLogStatus,
} from '../../lib/utils'
import type { LogOtherData, LogsScope } from '../../types'
import { CommonLogDetailsDialog } from '../dialogs/common-log-details-dialog'
import { DetailsDialog } from '../dialogs/details-dialog'
import { LogCostDisplay } from '../log-cost-display'
import { ModelBadge } from '../model-badge'
import { RequestPluginLogMarker } from '../request-plugin-record'
import { useUsageLogsContext } from '../usage-logs-provider'
import { CacheTokensLine } from './cache-tokens-line'
import { createRequestIdColumn } from './column-helpers'

interface DetailSegment {
  text: string
  muted?: boolean
  danger?: boolean
}

function formatRatioCompact(ratio: number | undefined): string {
  if (ratio == null || !Number.isFinite(ratio)) return '-'
  return ratio % 1 === 0
    ? String(ratio)
    : ratio.toFixed(4).replace(/\.?0+$/, '')
}

function getGroupRatioText(other: LogOtherData | null): string | null {
  const userGroupRatio = other?.user_group_ratio
  if (
    userGroupRatio != null &&
    userGroupRatio !== -1 &&
    Number.isFinite(userGroupRatio)
  ) {
    return `${formatRatioCompact(userGroupRatio)}x`
  }

  const groupRatio = other?.group_ratio
  if (groupRatio != null && groupRatio !== 1 && Number.isFinite(groupRatio)) {
    return `${formatRatioCompact(groupRatio)}x`
  }

  return null
}

function buildDetailSegments(
  log: UsageLog,
  other: LogOtherData | null,
  t: (key: string, opts?: Record<string, unknown>) => string,
  isAdmin: boolean,
  language: string,
  usageSchema?: BillingUsageSchema
): DetailSegment[] {
  const segments = buildTypeDetailSegments(log, other, t, language, usageSchema)
  // Quota saturation is a rare, admin-only anomaly marker; surface it first
  // and in danger styling so it stands out on the related billing log. The
  // backend already strips admin_info for non-admins; gate on isAdmin too as
  // defense in depth so the marker never leaks if that changes.
  if (isAdmin && other?.admin_info?.quota_saturation) {
    return [{ text: t('Quota clamped'), danger: true }, ...segments]
  }
  return segments
}

function buildTypeDetailSegments(
  log: UsageLog,
  other: LogOtherData | null,
  t: (key: string, opts?: Record<string, unknown>) => string,
  language: string,
  usageSchema?: BillingUsageSchema
): DetailSegment[] {
  // Top-up (type=1), audit (type=3) and login (type=7) logs can all carry a
  // localized operation descriptor; fall back to the raw content rendering.
  if (log.type === 1 || log.type === 3 || log.type === 7) {
    const text = renderAuditContent(other, t) ?? renderLogContent(other, t)
    return text ? [{ text }] : []
  }

  if (log.type === 6) {
    return [{ text: t('Async task refund') }]
  }

  if (log.type !== 2) return []

  const isViolation = isViolationFeeLog(other)
  if (isViolation) {
    const segments: DetailSegment[] = []
    segments.push({ text: t('Violation Fee'), danger: true })
    if (other?.violation_fee_code) {
      segments.push({
        text: other.violation_fee_code,
        muted: true,
      })
    }
    segments.push({
      text: `${t('Fee')}: ${formatLogQuota(other?.fee_quota ?? log.quota)}`,
      muted: true,
    })
    return segments
  }

  if (!other) return []

  const segments: DetailSegment[] = []

  const priceOpts = { digitsLarge: 4, digitsSmall: 8, abbreviate: false }
  const formatPrice = (price: number) =>
    `${formatBillingCurrencyFromUSD(price, priceOpts)}/M`
  const formatPriceCompact = (price: number) =>
    formatBillingCurrencyFromUSD(price, priceOpts)
  const formatPriceList = (prices: string[], showUnit: boolean) => {
    const text = prices.join(' / ')
    return showUnit ? `${text}/M` : text
  }
  const isTieredExpr = other.billing_mode === 'tiered_expr'
  const tieredSummary = getTieredBillingSummary(other, log.model_name)
  if (isTieredExpr && other.is_task) {
    // Task billing is priced per usage unit, not per million tokens, so the
    // recorded tier is re-parsed against the executing provider's usage schema.
    const tiers = parseTaskTiersFromExpr(
      decodeBillingExprB64(other.expr_b64),
      usageSchema,
      true
    )
    const tier = tiers.find(
      (entry) =>
        Boolean(other.matched_tier) &&
        normalizeTierLabel(entry.label) ===
          normalizeTierLabel(other.matched_tier)
    )
    if (tier) {
      const prices = Object.entries(tier.unitPrices).map(([field, price]) => {
        const definition = usageSchema?.[field]
        const unitKey = getTaskUsagePriceUnitLabelKey(definition?.unit)
        const unitLabel = taskUsageUnitLabel(definition, language, t(unitKey))
        return `${field} ${formatTaskUsageUnitPrice(price, { tokenUnit: 'M' })}/${unitLabel}`
      })
      if (tier.constant > 0) {
        prices.push(
          `${t('Additional charge')} ${formatTaskUsageUnitPrice(tier.constant, { tokenUnit: 'M' })}/${t('request')}`
        )
      }
      segments.push({
        text: `${tier.label || t('Default')} · ${prices.join(' · ')}`,
      })
    } else {
      segments.push({
        text: `${t('Dynamic Pricing')} · ${other.matched_tier || t('Special billing expression')}`,
        muted: true,
      })
    }
  } else if (isTieredExpr) {
    if (tieredSummary) {
      const baseEntries = tieredSummary.priceEntries
        .filter((entry) => ['inputPrice', 'outputPrice'].includes(entry.field))
        .map((entry) => formatPriceCompact(entry.price))
      if (baseEntries.length > 0) {
        const tierLabel = tieredSummary.tier.label || t('Default')
        segments.push({
          text: `${tierLabel} · ${formatPriceList(baseEntries, true)}`,
        })
      }

      const cacheEntries = tieredSummary.priceEntries
        .filter((entry) =>
          [
            'cacheReadPrice',
            'cacheCreatePrice',
            'cacheCreate1hPrice',
            'cacheCreate12hPrice',
          ].includes(entry.field)
        )
        .map((entry) => {
          return `${t(entry.shortLabel)} ${formatPrice(entry.price)}`
        })
      if (cacheEntries.length > 0) {
        segments.push({
          text: cacheEntries.join(' · '),
          muted: true,
        })
      }

      const otherEntries = tieredSummary.priceEntries
        .filter(
          (entry) =>
            ![
              'inputPrice',
              'outputPrice',
              'cacheReadPrice',
              'cacheCreatePrice',
              'cacheCreate1hPrice',
              'cacheCreate12hPrice',
            ].includes(entry.field)
        )
        .map((entry) =>
          entry.unit
            ? `${tieredSummary.tier.label || t('Default')} · ${t(entry.shortLabel)} ${formatPriceCompact(entry.price)}/${t(entry.unit)}`
            : `${t(entry.shortLabel)} ${formatPrice(entry.price)}`
        )
      if (otherEntries.length > 0) {
        segments.push({
          text: otherEntries.join(' · '),
          muted: true,
        })
      }
    } else {
      segments.push({
        text: `${t('Dynamic Pricing')} · ${other.matched_tier || t('Special billing expression')}`,
        muted: true,
      })
    }
  } else {
    const modelPrice = other.model_price
    const isPerCall = isPerCallBilling(modelPrice)
    if (isPerCall && modelPrice != null) {
      segments.push({
        text: `${t('Per-call')} · ${formatBillingCurrencyFromUSD(modelPrice, priceOpts)}`,
      })
    } else if (other.model_ratio != null) {
      const inputPriceUSD = other.model_ratio * 2.0
      const baseEntries = [formatPriceCompact(inputPriceUSD)]
      if (other.completion_ratio != null) {
        baseEntries.push(
          formatPriceCompact(inputPriceUSD * other.completion_ratio)
        )
      }
      segments.push({
        text: `${t('Standard')} · ${formatPriceList(baseEntries, true)}`,
      })

      if (hasAnyCacheTokens(other)) {
        const cacheEntries = [
          other.cache_ratio != null && other.cache_ratio !== 1
            ? formatPriceCompact(inputPriceUSD * other.cache_ratio)
            : null,
          other.cache_creation_ratio != null && other.cache_creation_ratio !== 1
            ? formatPriceCompact(inputPriceUSD * other.cache_creation_ratio)
            : null,
          other.cache_creation_ratio_1h != null &&
          other.cache_creation_ratio_1h !== 0
            ? formatPriceCompact(inputPriceUSD * other.cache_creation_ratio_1h)
            : null,
          other.cache_creation_ratio_12h != null &&
          other.cache_creation_ratio_12h !== 0
            ? formatPriceCompact(inputPriceUSD * other.cache_creation_ratio_12h)
            : null,
        ].filter(Boolean) as string[]

        if (cacheEntries.length > 0) {
          segments.push({
            text: `${t('Cache')} ${formatPriceList(cacheEntries, false)}`,
            muted: true,
          })
        }
      }
    } else {
      const userGroupRatio = other.user_group_ratio
      const groupRatio = other.group_ratio
      const isUserGroup =
        userGroupRatio != null &&
        Number.isFinite(userGroupRatio) &&
        userGroupRatio !== -1
      const effectiveRatio = isUserGroup ? userGroupRatio : groupRatio
      const ratioLabel = isUserGroup
        ? t('User Exclusive Ratio')
        : t('Group Ratio')

      if (effectiveRatio != null && Number.isFinite(effectiveRatio)) {
        segments.push({
          text: `${ratioLabel} ${formatRatioCompact(effectiveRatio)}x`,
        })
      }
    }
  }

  if (other.is_system_prompt_overwritten) {
    segments.push({
      text: t('System Prompt Override'),
      danger: true,
    })
  }

  return segments
}

export function useCommonLogsColumns(
  scope: LogsScope,
  showBillingSource = false
): ColumnDef<UsageLog>[] {
  const isAdmin = scope === 'admin'
  const isAgent = scope === 'agent'
  // 详情弹窗的超管口径：root_info 只随管理端响应下发，因此 root 仅在 admin
  // 视角生效（与 main 的 viewAccess==='root' 等价，但不依赖页内视角切换器）。
  const isSuperAdmin = useIsSuperAdmin()
  const isRoot = isAdmin && isSuperAdmin
  const { t, i18n } = useTranslation()
  // Intl 只认 BCP-47，'zhCN' 直接传给 Intl.NumberFormat 会抛 RangeError。
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  // 列定义（包括 cell 组件函数）必须跨渲染保持稳定，否则父级刷新会让详情弹窗
  // 重新挂载而自动关闭；口径与 main 一致，仅影响列内容/文案的输入参与重建。
  return useMemo<ColumnDef<UsageLog>[]>(() => {
    // token 费率对账列（授权管理员可见）：seedance 任务 usage 被用户费率缩放后，日志的
    // upstream_* 列携带缩放前原始用量、admin_info.token_rate_scale 携带费率快照。
    // 两列恒填充：无缩放（费率 1.0）时原始 tokens 等于计费 tokens、费率显示 1.0×，
    // 与「原价 / 折扣 / 费用」同一对账思路；self/agent 视角看不到这两列。
    const tokenRateColumns: ColumnDef<UsageLog>[] = isAdmin
      ? [
          {
            id: 'original_tokens',
            header: t('Original Tokens'),
            meta: { mobileHidden: true },
            cell: ({ row }) => {
              const log = row.original
              if (!isDisplayableLogType(log.type)) return null
              if (
                (log.prompt_tokens || 0) === 0 &&
                (log.completion_tokens || 0) === 0
              ) {
                return <span className='text-muted-foreground text-xs'>-</span>
              }
              const scale = parseLogOther(log.other)?.admin_info
                ?.token_rate_scale
              // upstream_* 列权威；缺失时回退缩放快照，再回退计费 tokens（=未缩放）。
              const originalPrompt =
                log.upstream_prompt_tokens > 0
                  ? log.upstream_prompt_tokens
                  : log.prompt_tokens || 0
              const originalCompletion =
                log.upstream_completion_tokens > 0
                  ? log.upstream_completion_tokens
                  : (scale?.original_completion_tokens ??
                    log.completion_tokens ??
                    0)
              return (
                <div className='flex flex-col gap-0.5'>
                  <span className='text-muted-foreground font-mono text-xs tabular-nums'>
                    {originalPrompt.toLocaleString()} /{' '}
                    {originalCompletion.toLocaleString()}
                  </span>
                  <CacheTokensLine other={parseLogOther(log.other)} />
                </div>
              )
            },
            size: 140,
          },
          {
            id: 'token_rate',
            header: t('Token Rate'),
            meta: { mobileHidden: true },
            cell: ({ row }) => {
              const log = row.original
              if (!isDisplayableLogType(log.type)) return null
              if (
                (log.prompt_tokens || 0) === 0 &&
                (log.completion_tokens || 0) === 0
              ) {
                return <span className='text-muted-foreground text-xs'>-</span>
              }
              const rate =
                parseLogOther(log.other)?.admin_info?.token_rate_scale?.rate ??
                1
              return (
                <span className='font-mono text-xs tabular-nums'>{rate}×</span>
              )
            },
            size: 100,
          },
        ]
      : []
    const subscriptionAdminColumns: ColumnDef<UsageLog>[] = isAdmin
      ? [
          {
            id: 'subscription_base_quota',
            header: t('Charge Before Subscription Markup'),
            cell: ({ row }) => {
              const value = parseLogOther(row.original.other)?.admin_info
                ?.subscription_base_quota
              return value == null ? '—' : formatLogQuota(value)
            },
            size: 180,
          },
        ]
      : []

    // 渠道应收/实收/毛利（仅管理员日志页）：应收 = tokens × 官方价 × 快照因子
    // （未优惠窗口内 100% 官方价），历史行缺应收键时回退实收快照；
    // 实收 = 应收 − 优惠余额抵扣（upstream_paid_quota）；快照缺失显示 —；
    // 退款冲销行渠道金额为负；毛利对订阅/差额结算/非消费行不可比，显示 —
    // （见 getUpstreamProfit）。
    const upstreamAdminColumns: ColumnDef<UsageLog>[] = isAdmin
      ? [
          {
            id: 'channel_receivable',
            header: t('Channel Receivable'),
            meta: { mobileHidden: true },
            cell: ({ row }) => {
              const adminInfo = parseLogOther(row.original.other)?.admin_info
              const paid = adminInfo?.upstream_paid_quota
              const receivable = adminInfo?.channel_receivable_quota ?? paid
              if (receivable == null || !Number.isFinite(receivable)) {
                return (
                  <span className='text-muted-foreground/60 text-xs'>—</span>
                )
              }
              return (
                <span
                  className={cn(
                    'font-mono text-xs tabular-nums',
                    receivable < 0
                      ? 'text-red-600 dark:text-red-400'
                      : 'text-muted-foreground'
                  )}
                >
                  {formatLogQuota(receivable)}
                </span>
              )
            },
            size: 110,
          },
          {
            id: 'upstream_paid',
            header: t('Channel Received'),
            meta: { mobileHidden: true },
            cell: ({ row }) => {
              const adminInfo = parseLogOther(row.original.other)?.admin_info
              const paid = adminInfo?.upstream_paid_quota
              if (paid == null || !Number.isFinite(paid)) {
                return (
                  <span className='text-muted-foreground/60 text-xs'>—</span>
                )
              }
              return (
                <span
                  className={cn(
                    'font-mono text-xs tabular-nums',
                    paid < 0
                      ? 'text-red-600 dark:text-red-400'
                      : 'text-muted-foreground'
                  )}
                >
                  {formatLogQuota(paid)}
                </span>
              )
            },
            size: 110,
          },
          {
            id: 'profit',
            header: t('Profit'),
            meta: { mobileHidden: true },
            cell: ({ row }) => {
              const profit = getUpstreamProfit(row.original)
              if (profit == null) {
                return (
                  <span className='text-muted-foreground/60 text-xs'>—</span>
                )
              }
              return (
                <span
                  className={cn(
                    'font-mono text-xs font-medium tabular-nums',
                    profit < 0
                      ? 'text-red-600 dark:text-red-400'
                      : 'text-emerald-600 dark:text-emerald-400'
                  )}
                >
                  {formatLogQuota(profit)}
                </span>
              )
            },
            size: 110,
          },
        ]
      : []

    // 请求 ID / 上游请求 ID（仅管理员工作台）：置于时间列前，与导出列顺序一致；
    // 长 ID 中间省略，悬停显示完整值，复制按钮复制完整 ID。
    const idColumns: ColumnDef<UsageLog>[] = isAdmin
      ? [
          createRequestIdColumn<UsageLog>({
            accessorFn: (row) => row.request_id,
            headerLabel: t('Request ID'),
          }),
          createRequestIdColumn<UsageLog>({
            id: 'upstream_request_id',
            accessorFn: (row) => row.upstream_request_id ?? '',
            headerLabel: t('Upstream Request ID'),
          }),
        ]
      : []

    const columns: ColumnDef<UsageLog>[] = [
      ...idColumns,
      {
        accessorKey: 'created_at',
        header: t('Time'),
        cell: ({ row }) => {
          const log = row.original
          const timestamp = row.getValue('created_at') as number
          const config = getLogTypeConfig(log.type)

          return (
            <div className='flex min-w-0 flex-col gap-0.5'>
              <span className='truncate font-mono text-xs tabular-nums'>
                {formatTimestampToDate(timestamp)}
              </span>
              <StatusBadge
                label={t(config.label)}
                variant={config.color as StatusBadgeProps['variant']}
                size='sm'
                copyable={false}
                className='!text-xs [&_span]:!text-xs'
              />
            </div>
          )
        },
        filterFn: (row, _id, value) => {
          if (!Array.isArray(value) || value.length === 0) return true
          if (value.includes(LOG_TYPE_ALL_VALUE)) return true
          return value.includes(String(row.original.type))
        },
        enableHiding: false,
        size: 180,
      },
    ]

    if (isAdmin) {
      columns.push({
        id: 'channel',
        header: t('Channel'),
        accessorFn: (row) => row.channel,
        cell: function ChannelCell({ row }) {
          const { sensitiveVisible, setAffinityTarget, setAffinityDialogOpen } =
            useUsageLogsContext()
          const log = row.original

          if (!isDisplayableLogType(log.type)) return null

          const other = parseLogOther(log.other)
          const affinity = other?.admin_info?.channel_affinity
          const rawUseChannel = other?.admin_info?.use_channel ?? []
          const useChannel = Array.isArray(rawUseChannel)
            ? rawUseChannel.map(String).filter(Boolean)
            : []
          const hasRetryChain = useChannel.length > 1
          const channelChain = hasRetryChain
            ? useChannel.join(' → ')
            : undefined
          // 渠道信息（Channel.Info 展示描述）以括号后缀附在渠道名称后，便于区分同名渠道
          const channelInfoSuffix = log.channel_info
            ? ` (${log.channel_info})`
            : ''
          const channelDisplay = log.channel_name
            ? `${log.channel_name}${channelInfoSuffix} #${log.channel}`
            : `#${log.channel}`
          const channelIdDisplay = `#${log.channel}`
          const channelName = sensitiveVisible ? log.channel_name : '••••'
          const channelNameDisplay = sensitiveVisible
            ? `${channelName}${channelInfoSuffix}`
            : channelName
          const multiKeyIndex = other?.admin_info?.multi_key_index
          const showMultiKeyIndex =
            other?.admin_info?.is_multi_key === true &&
            typeof multiKeyIndex === 'number' &&
            Number.isFinite(multiKeyIndex)

          return (
            <TooltipProvider>
              <Tooltip>
                <TooltipTrigger
                  render={
                    <div className='flex max-w-[160px] flex-col gap-0.5' />
                  }
                >
                  <div className='relative inline-flex w-fit items-center gap-1'>
                    <StatusBadge
                      label={channelIdDisplay}
                      autoColor={String(log.channel)}
                      copyText={String(log.channel)}
                      size='sm'
                      showDot={false}
                      className='font-mono'
                    />
                    {showMultiKeyIndex && (
                      <StatusBadge
                        label={String(multiKeyIndex)}
                        size='sm'
                        showDot={false}
                        copyable={false}
                        variant='neutral'
                        className='h-5 min-w-5 justify-center rounded-full px-1 font-mono text-xs'
                        aria-label={`${t('Key')} ${multiKeyIndex}`}
                      />
                    )}
                    {hasRetryChain && (
                      <Popover>
                        <PopoverTrigger
                          render={
                            <button
                              type='button'
                              className='text-muted-foreground hover:text-foreground focus-visible:ring-ring inline-flex size-5 shrink-0 items-center justify-center rounded-full transition-colors focus-visible:ring-2 focus-visible:outline-none'
                              aria-label={t('Retry Chain')}
                              onClick={(e) => e.stopPropagation()}
                            />
                          }
                        >
                          <GitBranch
                            className='size-3.5 text-amber-500'
                            aria-hidden='true'
                          />
                        </PopoverTrigger>
                        <PopoverContent
                          side='top'
                          align='start'
                          className='w-64 text-xs'
                        >
                          <div className='flex flex-col gap-1'>
                            <p className='font-medium'>{t('Retry Chain')}</p>
                            <p className='text-muted-foreground font-mono break-all'>
                              {channelChain}
                            </p>
                          </div>
                        </PopoverContent>
                      </Popover>
                    )}
                    {affinity && (
                      <button
                        type='button'
                        className='absolute -top-1 -right-1 leading-none text-amber-500'
                        onClick={(e) => {
                          e.stopPropagation()
                          setAffinityTarget({
                            rule_name: affinity.rule_name || '',
                            using_group:
                              affinity.using_group ||
                              affinity.selected_group ||
                              '',
                            key_hint: affinity.key_hint || '',
                            key_fp: affinity.key_fp || '',
                          })
                          setAffinityDialogOpen(true)
                        }}
                      >
                        <Sparkles className='size-3 fill-current' />
                      </button>
                    )}
                  </div>
                  {log.channel_name && (
                    <span className='text-muted-foreground/70 truncate [font-family:var(--font-body)] !text-xs'>
                      {channelNameDisplay}
                    </span>
                  )}
                </TooltipTrigger>
                <TooltipContent>
                  <div className='space-y-1'>
                    <p>
                      {sensitiveVisible ? channelDisplay : channelIdDisplay}
                    </p>
                    {channelChain && (
                      <p className='text-muted-foreground text-xs'>
                        {t('Chain')}: {channelChain}
                      </p>
                    )}
                    {showMultiKeyIndex && (
                      <p className='text-muted-foreground text-xs'>
                        {t('Key')}: {multiKeyIndex}
                      </p>
                    )}
                    {affinity && (
                      <div className='border-t pt-1 text-xs'>
                        <p className='font-medium'>{t('Channel Affinity')}</p>
                        <p>
                          {t('Rule')}: {affinity.rule_name || '-'}
                        </p>
                        <p>
                          {t('Group')}:{' '}
                          {sensitiveVisible
                            ? affinity.using_group ||
                              affinity.selected_group ||
                              '-'
                            : '••••'}
                        </p>
                      </div>
                    )}
                  </div>
                </TooltipContent>
              </Tooltip>
            </TooltipProvider>
          )
        },
      })
    }

    // The member/user column is shown to admins (clickable, opens the user info
    // dialog) and to agents (plain text only). Agents must not reach the
    // admin-only /api/user/:id endpoint, so their cell is rendered inert.
    if (isAdmin || isAgent) {
      columns.push({
        id: 'user',
        header: t('User'),
        accessorFn: (row) => row.username,
        cell: function UserCell({ row }) {
          const { sensitiveVisible, setSelectedUserId, setUserInfoDialogOpen } =
            useUsageLogsContext()
          const log = row.original

          if (!log.username) return null

          if (isAgent) {
            return (
              <span className='text-muted-foreground max-w-[120px] truncate text-sm'>
                {log.username}
              </span>
            )
          }

          return (
            <button
              type='button'
              className='flex items-center gap-1.5 text-left'
              onClick={(e) => {
                e.stopPropagation()
                setSelectedUserId(log.user_id)
                setUserInfoDialogOpen(true)
              }}
            >
              <Avatar className='ring-border/60 size-6 ring-1 max-sm:hidden'>
                <AvatarFallback
                  className={cn(
                    'text-[11px] font-semibold',
                    !sensitiveVisible && 'bg-muted text-muted-foreground'
                  )}
                  style={
                    sensitiveVisible
                      ? getUserAvatarStyle(log.username)
                      : undefined
                  }
                >
                  {sensitiveVisible ? getUserAvatarFallback(log.username) : '•'}
                </AvatarFallback>
              </Avatar>
              <TooltipProvider delay={300}>
                <Tooltip>
                  <TooltipTrigger
                    render={
                      <span className='text-muted-foreground max-w-[100px] truncate text-sm hover:underline' />
                    }
                  >
                    {sensitiveVisible ? log.username : '••••'}
                  </TooltipTrigger>
                  {sensitiveVisible && log.username.length > 12 && (
                    <TooltipContent side='top'>{log.username}</TooltipContent>
                  )}
                </Tooltip>
              </TooltipProvider>
            </button>
          )
        },
      })
    }

    columns.push({
      accessorKey: 'token_name',
      header: t('Token'),
      cell: function TokenNameCell({ row }) {
        const { sensitiveVisible } = useUsageLogsContext()
        const log = row.original
        if (!isDisplayableLogType(log.type)) return null

        const tokenName = log.token_name
        if (!tokenName) return null

        const other = parseLogOther(log.other)
        const displayName = sensitiveVisible ? tokenName : '••••'
        let group = log.group
        if (!group) group = other?.group || ''

        const metaParts: string[] = []
        const groupRatioText = getGroupRatioText(other)
        if (group) {
          metaParts.push(sensitiveVisible ? group : '••••')
        }
        if (groupRatioText) metaParts.push(groupRatioText)

        return (
          <div className='flex max-w-[200px] flex-col gap-0.5'>
            <TooltipProvider delay={300}>
              <Tooltip>
                <TooltipTrigger render={<div className='max-w-full' />}>
                  <StatusBadge
                    label={displayName}
                    icon={KeyRound}
                    copyText={sensitiveVisible ? tokenName : undefined}
                    size='sm'
                    showDot={false}
                    className='border-border/60 bg-muted/30 text-foreground h-6 max-w-full gap-1.5 overflow-hidden rounded-md border px-2 py-0.5 [font-family:var(--font-body)]'
                  />
                </TooltipTrigger>
                {sensitiveVisible && tokenName.length > 16 && (
                  <TooltipContent side='top' className='max-w-xs break-all'>
                    {tokenName}
                  </TooltipContent>
                )}
              </Tooltip>
            </TooltipProvider>
            {metaParts.length > 0 && (
              <span className='text-muted-foreground/60 truncate [font-family:var(--font-body)] !text-xs'>
                {metaParts.join(' · ')}
              </span>
            )}
          </div>
        )
      },
      size: 160,
    })
    columns.push(
      {
        accessorKey: 'model_name',
        header: t('Model'),
        cell: function ModelCell({ row }) {
          const log = row.original
          if (!isDisplayableLogType(log.type)) return null

          const modelInfo = formatModelName(log)
          const requestPlugins = parseLogOther(log.other)?.request_plugins

          return (
            <div className='flex w-fit flex-col gap-0.5'>
              <ModelBadge
                modelName={modelInfo.name}
                actualModel={modelInfo.actualModel}
              />
              {requestPlugins?.length ? (
                <RequestPluginLogMarker items={requestPlugins} />
              ) : null}
            </div>
          )
        },
        meta: { mobileTitle: true },
      },
      {
        accessorKey: 'use_time',
        header: t('Timing'),
        cell: ({ row }) => {
          const log = row.original
          if (!isTimingLogType(log.type)) return null

          const useTime = row.getValue('use_time') as number
          const other = parseLogOther(log.other)
          const frt = other?.frt
          const tokensPerSecond =
            useTime > 0 && log.completion_tokens > 0
              ? log.completion_tokens / useTime
              : null
          const timeVariant = getResponseTimeColor(
            useTime,
            log.completion_tokens
          )
          const frtVariant = frt
            ? getFirstResponseTimeColor(frt / 1000)
            : 'neutral'

          const timingBgMap: Record<string, string> = {
            success:
              'border border-emerald-200/40 bg-emerald-50/35 !text-emerald-600 dark:border-emerald-900/40 dark:bg-emerald-950/15 dark:!text-emerald-400',
            warning:
              'border border-amber-200/45 bg-amber-50/35 !text-amber-600 dark:border-amber-900/40 dark:bg-amber-950/15 dark:!text-amber-400',
            danger:
              'border border-rose-200/50 bg-rose-50/35 !text-red-600 dark:border-rose-900/40 dark:bg-rose-950/15 dark:!text-red-400',
            neutral:
              'border border-border/60 bg-muted/30 dark:border-border/40 dark:bg-muted/20',
          }

          return (
            <div className='flex flex-col gap-1'>
              <div className='flex items-center gap-1.5'>
                <StatusBadge
                  label={formatUseTime(useTime)}
                  variant={timeVariant as StatusBadgeProps['variant']}
                  size='sm'
                  copyable={false}
                  className={cn(
                    'rounded-md font-mono',
                    timingBgMap[timeVariant]
                  )}
                />
                {log.is_stream &&
                  (frt != null && frt > 0 ? (
                    <StatusBadge
                      label={formatUseTime(frt / 1000)}
                      variant={frtVariant as StatusBadgeProps['variant']}
                      size='sm'
                      showDot={false}
                      copyable={false}
                      className={cn(
                        'rounded-md font-mono',
                        timingBgMap[frtVariant]
                      )}
                    />
                  ) : (
                    <StatusBadge
                      label='N/A'
                      variant='neutral'
                      size='sm'
                      showDot={false}
                      copyable={false}
                      className={cn(
                        'rounded-md font-mono',
                        timingBgMap.neutral
                      )}
                    />
                  ))}
              </div>
              <div className='flex items-center gap-1 [font-family:var(--font-body)] !text-xs leading-none'>
                <span className='text-muted-foreground/60 [font-family:var(--font-body)] !text-xs leading-none'>
                  {log.is_stream ? t('Stream') : t('Non-stream')}
                  {tokensPerSecond != null && (
                    <>
                      {' · '}
                      <span className='tabular-nums'>
                        {Math.round(tokensPerSecond)}
                      </span>
                      {' t/s'}
                    </>
                  )}
                </span>
                {log.is_stream &&
                  other?.stream_status &&
                  other.stream_status.status !== 'ok' && (
                    <TooltipProvider>
                      <Tooltip>
                        <TooltipTrigger
                          render={
                            <CircleAlert className='size-3 text-red-500' />
                          }
                        ></TooltipTrigger>
                        <TooltipContent>
                          <div className='space-y-0.5 text-xs'>
                            <p>
                              {t('Stream Status')}: {t('Error')}
                            </p>
                            <p>{other.stream_status.end_reason || 'unknown'}</p>
                            {(other.stream_status.error_count ?? 0) > 0 && (
                              <p>
                                {t('Soft Errors')}:{' '}
                                {other.stream_status.error_count}
                              </p>
                            )}
                          </div>
                        </TooltipContent>
                      </Tooltip>
                    </TooltipProvider>
                  )}
              </div>
            </div>
          )
        },
      },

      {
        id: 'status',
        header: t('Status'),
        cell: ({ row }) => {
          const log = row.original
          const status = deriveCommonLogStatus(log)
          return (
            <StatusBadge
              label={t(commonStatusMapper.getLabel(status))}
              variant={commonStatusMapper.getVariant(status)}
              size='sm'
              copyable={false}
              className='-ml-1.5'
            />
          )
        },
      },

      ...tokenRateColumns,

      {
        accessorKey: 'prompt_tokens',
        header: 'Tokens',
        cell: ({ row }) => {
          const log = row.original
          if (!isDisplayableLogType(log.type)) return null

          const other = parseLogOther(log.other)

          const promptTokens = log.prompt_tokens || 0
          const completionTokens = log.completion_tokens || 0
          if (promptTokens === 0 && completionTokens === 0) {
            return <span className='text-muted-foreground text-xs'>-</span>
          }

          return (
            <div className='flex flex-col gap-0.5'>
              <span className='font-mono text-xs font-medium tabular-nums'>
                {promptTokens.toLocaleString()} /{' '}
                {completionTokens.toLocaleString()}
              </span>
              <CacheTokensLine other={other} />
            </div>
          )
        },
      },

      {
        id: 'original_price',
        header: t('Original Price'),
        cell: ({ row }) => {
          const log = row.original
          if (!isDisplayableLogType(log.type)) return null

          const other = parseLogOther(log.other)
          // 订阅抵扣不走钱包折扣，原价/折扣两列对它没有意义。
          if (
            other?.billing_source === 'subscription' ||
            getLogCharges(log).subscriptionQuota > 0
          ) {
            return <span className='text-muted-foreground/60 text-xs'>-</span>
          }
          // 历史日志没有 original_quota：回退为当前费用，即“原价 = 费用”。
          const originalQuota = other?.original_quota ?? log.quota
          return (
            <span className='text-muted-foreground font-mono text-xs tabular-nums'>
              {formatLogQuota(originalQuota)}
            </span>
          )
        },
        size: 110,
      },

      {
        id: 'discount',
        header: t('Discount (%)'),
        cell: ({ row }) => {
          const log = row.original
          if (!isDisplayableLogType(log.type)) return null

          const other = parseLogOther(log.other)
          if (other?.billing_source === 'subscription') {
            return <span className='text-muted-foreground/60 text-xs'>-</span>
          }
          return (
            <span className='font-mono text-xs tabular-nums'>
              {formatModelDiscount(other?.discount, locale)}
            </span>
          )
        },
        size: 90,
      },

      ...subscriptionAdminColumns,
      {
        id: 'subscription_quota',
        accessorFn: (log) => getLogCharges(log).subscriptionQuota,
        header: t('Subscription Points'),
        cell: ({ row }) => {
          if (!isDisplayableLogType(row.original.type)) return null
          const { subscriptionQuota } = getLogCharges(row.original)
          if (subscriptionQuota === 0) {
            return <span className='text-muted-foreground'>—</span>
          }
          return (
            <span className='font-mono text-sm tabular-nums'>
              {t('{{value}} points', {
                value: formatSubscriptionPoints(subscriptionQuota),
              })}
            </span>
          )
        },
        size: 150,
      },

      {
        id: 'video_seconds',
        header: t('Seconds'),
        cell: ({ row }) => {
          const log = row.original
          if (!isDisplayableLogType(log.type)) return null
          // 上游返回的视频计费秒数（wan/seedance）；非视频行/历史行缺失时显示 '-'。
          const seconds = parseLogOther(log.other)?.video_seconds
          if (seconds == null || !Number.isFinite(seconds) || seconds <= 0) {
            return <span className='text-muted-foreground/60 text-xs'>-</span>
          }
          return (
            <span className='font-mono text-xs tabular-nums'>{seconds}s</span>
          )
        },
        size: 80,
      },

      {
        id: 'quota',
        accessorFn: (log) => {
          const { walletQuota, couponQuota } = getLogCharges(log)
          return walletQuota + couponQuota
        },
        header: t('Cost'),
        cell: ({ row }) => {
          const log = row.original
          if (!isDisplayableLogType(log.type)) return null

          const { walletQuota, couponQuota } = getLogCharges(log)
          const quota = walletQuota + couponQuota

          return (
            <div className='flex flex-col gap-0.5'>
              <LogCostDisplay
                quota={quota}
                other={parseLogOther(log.other)}
                showBillingSource={showBillingSource}
              />
              {couponQuota > 0 && (
                <span className='text-muted-foreground text-[10px]'>
                  {t('Coupon')}
                </span>
              )}
            </div>
          )
        },
      },

      ...upstreamAdminColumns,

      {
        accessorKey: 'content',
        header: t('Details'),
        cell: function DetailsCell({ row }) {
          const [dialogOpen, setDialogOpen] = useState(false)
          const log = row.original
          const other = parseLogOther(log.other)
          const pricingData = usePricingData(
            log.type === 2 &&
              other?.is_task === true &&
              other.billing_mode === 'tiered_expr'
          )
          const usageSchema = pluginUsageSchema(
            pricingData.models.find(
              (model) => model.model_name === log.model_name
            ),
            other?.admin_info?.task_plugin?.key
          )
          const segments = buildDetailSegments(
            log,
            other,
            t,
            isAdmin,
            i18n.language,
            usageSchema
          )
          const primary = segments[0]
          const hasMore = segments.length > 1
          let primaryClass = 'text-foreground'
          if (primary?.muted) {
            primaryClass = 'text-muted-foreground/60'
          } else if (primary?.danger) {
            primaryClass = 'text-red-600 dark:text-red-400'
          }
          let summary: ReactNode
          if (primary) {
            summary = (
              <span
                className={cn(
                  'truncate leading-snug group-hover:underline',
                  primaryClass
                )}
              >
                {primary.text}
                {hasMore && (
                  <span className='text-muted-foreground/40 ml-0.5'>
                    +{segments.length - 1}
                  </span>
                )}
              </span>
            )
          } else if (log.content) {
            summary = (
              <span className='text-muted-foreground truncate group-hover:underline'>
                {renderLogContent(other, t) ?? log.content}
              </span>
            )
          } else {
            summary = <span className='text-muted-foreground/40'>—</span>
          }

          return (
            <>
              <button
                type='button'
                className='group flex max-w-[200px] items-center gap-1 text-left text-xs'
                onClick={() => setDialogOpen(true)}
                title={t('Click to view full details')}
              >
                {summary}
              </button>
              <DetailsDialog
                log={log}
                isAdmin={isAdmin}
                isRoot={isRoot}
                open={dialogOpen}
                onOpenChange={setDialogOpen}
              />
            </>
          )
        },
        size: 180,
        maxSize: 200,
      }
    )

    columns.push({
      id: 'task_id',
      header: t('Task ID'),
      accessorFn: (row) => parseLogOther(row.other)?.task_id ?? '',
      cell: ({ row }) => {
        const taskId = row.getValue('task_id') as string
        if (!taskId) {
          return <span className='text-muted-foreground/60 text-xs'>-</span>
        }
        return (
          <StatusBadge
            label={taskId}
            copyText={taskId}
            variant='neutral'
            size='sm'
            className='border-border/60 bg-muted/30 !text-foreground max-w-[170px] truncate rounded-md border px-1.5 py-0.5 font-mono'
          />
        )
      },
    })

    // 行尾显式详情按钮：仅运营工作台（admin 视角）展示，对所有获准进入工作台的角色
    // 一致；常规个人页（self/agent）对所有人（含超管）都只保留摘要文本列入口。
    if (isAdmin) {
      columns.push({
        id: 'details_action',
        header: t('Actions'),
        cell: function DetailsActionCell({ row }) {
          const [open, setOpen] = useState(false)
          const log = row.original
          return (
            <>
              <button
                type='button'
                onClick={() => setOpen(true)}
                title={t('Click to view full details')}
                className='text-foreground flex items-center gap-1 text-xs hover:underline'
              >
                <Info className='size-3.5' />
                <span>{t('Protocol Details')}</span>
              </button>
              <CommonLogDetailsDialog
                log={log}
                scope={scope}
                open={open}
                onOpenChange={setOpen}
              />
            </>
          )
        },
        size: 90,
      })
    }

    return columns
  }, [
    scope,
    isAdmin,
    isAgent,
    isRoot,
    showBillingSource,
    t,
    locale,
    i18n.language,
  ])
}
