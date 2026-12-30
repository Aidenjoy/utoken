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
import { useQuery } from '@tanstack/react-query'
import { getRouteApi } from '@tanstack/react-router'
import type { ColumnDef } from '@tanstack/react-table'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { DataTablePage, useDataTable } from '@/components/data-table'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { getChannels, searchChannels } from '@/features/channels/api'
import {
  getChannelModelKinds,
  type ChannelModelKind,
} from '@/features/channels/lib'
import type { Channel } from '@/features/channels/types'
import { useMediaQuery } from '@/hooks'
import { useTableUrlState } from '@/hooks/use-table-url-state'
import { formatQuotaWithCurrency } from '@/lib/currency'

import { getChannelTopupSummary, getUpstreamDiscountsStatus } from '../api'
import { TOPUP_AMOUNT_FORMAT } from '../lib'
import type { ChannelTopupSummary } from '../types'
import { ChannelTopupsDialog } from './channel-topups-dialog'
import { UpstreamDiscountHoverCard } from './upstream-discount-hover-card'

const route = getRouteApi('/_authenticated/upstream-discounts/')
// 与渠道页一致：快捷类别/禁用开关生效时拉全量（服务端 page_size 上限 100），
// 客户端过滤后再分页，保证计数与翻页一致。
const CLIENT_FILTER_FETCH_SIZE = 100

// 渠道资金列表：复用渠道列表接口（MaskedJSON 掩码保证折扣列不外泄），
// 配置状态走专用 status 接口打「已配置/未配置」标签，
// 行内「配置」进入单渠道页（渠道优惠 + 模型折扣编辑，重算入口在页内），
// 行内「充值记录」打开该渠道的上游充值档案（仅记录，不参与计费）。
export function UpstreamDiscountsTable() {
  const { t } = useTranslation()
  const navigate = route.useNavigate()
  const isMobile = useMediaQuery('(max-width: 640px)')
  const [topupChannel, setTopupChannel] = useState<Channel | null>(null)

  const {
    globalFilter,
    onGlobalFilterChange,
    pagination,
    onPaginationChange,
    ensurePageInRange,
  } = useTableUrlState({
    search: route.useSearch(),
    navigate: route.useNavigate(),
    pagination: { defaultPage: 1, defaultPageSize: isMobile ? 10 : 20 },
    globalFilter: { enabled: true, key: 'filter' },
  })
  const keyword = (globalFilter ?? '').trim()

  // 排序口径与渠道页完全一致：跟随渠道页的 id 排序开关，
  // 默认走服务端「语言→图片→视频 + 优先级降序 + id 降序」的类别分组排序。
  const [idSort] = useState(
    () => localStorage.getItem('channels-id-sort') === 'true'
  )

  // 快捷类别 / 隐藏禁用开关（与渠道页同款，客户端后置过滤）
  const [kindFilters, setKindFilters] = useState<ChannelModelKind[]>([])
  const [hideDisabled, setHideDisabled] = useState(false)
  const clientFilterActive = kindFilters.length > 0 || hideDisabled

  const toggleKind = (kind: ChannelModelKind, on: boolean) => {
    setKindFilters((prev) =>
      on ? [...prev, kind] : prev.filter((k) => k !== kind)
    )
  }

  const effectivePage = clientFilterActive ? 1 : pagination.pageIndex + 1
  const effectivePageSize = clientFilterActive
    ? CLIENT_FILTER_FETCH_SIZE
    : pagination.pageSize

  const { data, isLoading, isFetching } = useQuery({
    queryKey: [
      'upstream-discount-channels',
      effectivePage,
      effectivePageSize,
      keyword,
      idSort,
    ],
    queryFn: async () => {
      const fetchPage = (p: number, pageSize: number) =>
        keyword
          ? searchChannels({
              keyword,
              id_sort: idSort,
              p,
              page_size: pageSize,
            })
          : getChannels({
              id_sort: idSort,
              p,
              page_size: pageSize,
            })

      const first = await fetchPage(effectivePage, effectivePageSize)
      if (!first.success) {
        toast.error(first.message || t('Failed to load channels'))
        return { items: [] as Channel[], total: 0 }
      }
      const total = first.data?.total || 0
      const items = [...(first.data?.items || [])]
      if (clientFilterActive) {
        // 快捷开关在客户端过滤，需要拉全量渠道（服务端 page_size 上限 100）。
        const pageCount = Math.ceil(total / CLIENT_FILTER_FETCH_SIZE)
        if (pageCount > 1) {
          const rest = await Promise.all(
            Array.from({ length: pageCount - 1 }, (_, i) =>
              fetchPage(i + 2, CLIENT_FILTER_FETCH_SIZE)
            )
          )
          for (const page of rest) items.push(...(page?.data?.items || []))
        }
      }
      return { items, total }
    },
    placeholderData: (previousData) => previousData,
  })

  // 配置状态集合：渠道列表接口拿不到折扣列（MaskedJSON 掩码），
  // 走专用 status 接口只取「已配置渠道 id」与「测试渠道 id」，不携带折扣值。
  const { data: discountStatus } = useQuery({
    queryKey: ['upstream-discounts-status'],
    queryFn: async () => {
      const result = await getUpstreamDiscountsStatus()
      if (!result.success) {
        throw new Error(result.message || t('Failed to load channel discounts'))
      }
      return {
        configured: result.data?.configured_channel_ids || [],
        trial: result.data?.trial_channel_ids || [],
      }
    },
  })
  const configuredIdSet = useMemo(
    () => (discountStatus ? new Set(discountStatus.configured) : null),
    [discountStatus]
  )
  const trialIdSet = useMemo(
    () => (discountStatus ? new Set(discountStatus.trial) : null),
    [discountStatus]
  )

  // 上游充值累计：仅渠道 id → 金额合计 / 笔数，不含任何计费口径。
  const { data: topupSummary } = useQuery({
    queryKey: ['channel-topups-summary'],
    queryFn: async () => {
      const result = await getChannelTopupSummary()
      if (!result.success) {
        throw new Error(result.message || t('Failed to load top-up records'))
      }
      return result.data ?? []
    },
  })
  const topupSummaryMap = useMemo(() => {
    const map = new Map<number, ChannelTopupSummary>()
    for (const summary of topupSummary ?? []) {
      map.set(summary.channel_id, summary)
    }
    return map
  }, [topupSummary])

  // 客户端应用类别 / 隐藏禁用过滤，再按当前页切片。
  const filteredItems = useMemo(() => {
    const rawItems = data?.items || []
    if (!clientFilterActive) return rawItems
    return rawItems.filter((channel) => {
      if (hideDisabled && channel.status !== 1) return false
      if (kindFilters.length > 0) {
        const kinds = getChannelModelKinds(channel)
        if (!kindFilters.some((k) => kinds.includes(k))) return false
      }
      return true
    })
  }, [data, clientFilterActive, hideDisabled, kindFilters])

  const pageItems = useMemo(() => {
    if (!clientFilterActive) return filteredItems
    const start = pagination.pageIndex * pagination.pageSize
    return filteredItems.slice(start, start + pagination.pageSize)
  }, [
    filteredItems,
    clientFilterActive,
    pagination.pageIndex,
    pagination.pageSize,
  ])

  const totalCount = clientFilterActive
    ? filteredItems.length
    : data?.total || 0

  // 快捷开关开启时跳回第一页，避免停留在越界页码。
  useEffect(() => {
    if (clientFilterActive && pagination.pageIndex !== 0) {
      onPaginationChange((prev) => ({ ...prev, pageIndex: 0 }))
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [clientFilterActive])

  const columns: ColumnDef<Channel>[] = [
    {
      accessorKey: 'name',
      header: t('Channel'),
      cell: ({ row }) => (
        <div className='flex min-w-0 flex-col gap-0.5'>
          <span className='truncate text-sm font-medium'>
            {row.original.name}
          </span>
          <span className='text-muted-foreground/60 font-mono text-xs'>
            #{row.original.id}
          </span>
        </div>
      ),
    },
    {
      accessorKey: 'group',
      header: t('Group'),
      cell: ({ row }) => (
        <span className='text-muted-foreground max-w-[160px] truncate text-xs'>
          {row.original.group || '-'}
        </span>
      ),
    },
    {
      id: 'model_count',
      header: t('Models'),
      accessorFn: (row) =>
        row.models.split(',').filter((name) => name.trim() !== '').length,
      cell: ({ row }) => (
        <span className='font-mono text-xs tabular-nums'>
          {row.getValue('model_count')}
        </span>
      ),
    },
    {
      accessorKey: 'status',
      header: t('Status'),
      cell: ({ row }) => {
        const enabled = row.original.status === 1
        return (
          <StatusBadge
            label={enabled ? t('Enabled') : t('Disabled')}
            variant={enabled ? 'success' : 'neutral'}
            size='sm'
            copyable={false}
          />
        )
      },
    },
    {
      id: 'discount_status',
      header: t('Discount Status'),
      cell: ({ row }) => {
        // 状态未加载时显示占位符，避免把已配置渠道误标为「未配置」。
        if (!configuredIdSet || !trialIdSet) {
          return <span className='text-muted-foreground text-xs'>-</span>
        }
        // 测试渠道是已配置的子集（显式全 0 折扣），单独标注渠道应收 0。
        if (trialIdSet.has(row.original.id)) {
          return (
            <UpstreamDiscountHoverCard
              channelId={row.original.id}
              channelName={row.original.name}
            >
              <StatusBadge
                label={t('Test Channel')}
                variant='warning'
                size='sm'
                copyable={false}
              />
            </UpstreamDiscountHoverCard>
          )
        }
        const configured = configuredIdSet.has(row.original.id)
        const badge = (
          <StatusBadge
            label={configured ? t('Configured') : t('Not Configured')}
            variant={configured ? 'success' : 'neutral'}
            size='sm'
            copyable={false}
          />
        )
        // 浮层只锚定「已配置」徽章本身（下方弹出、左缘对齐），未配置行不弹。
        if (!configured) return badge
        return (
          <UpstreamDiscountHoverCard
            channelId={row.original.id}
            channelName={row.original.name}
          >
            {badge}
          </UpstreamDiscountHoverCard>
        )
      },
      size: 110,
    },
    {
      id: 'total_topups',
      header: t('Total Top-ups'),
      cell: ({ row }) => {
        const summary = topupSummaryMap.get(row.original.id)
        if (!summary) {
          return <span className='text-muted-foreground text-xs'>-</span>
        }
        return (
          <div className='flex flex-col gap-0.5'>
            <span className='font-mono text-xs tabular-nums'>
              {formatQuotaWithCurrency(summary.total_quota, TOPUP_AMOUNT_FORMAT)}
            </span>
            <span className='text-muted-foreground/60 text-xs'>
              {summary.count}
            </span>
          </div>
        )
      },
      size: 120,
    },
    {
      id: 'actions',
      header: t('Actions'),
      cell: ({ row }) => (
        <div className='flex flex-wrap items-center gap-1'>
          <Button
            variant='outline'
            size='sm'
            onClick={() =>
              void navigate({
                to: '/upstream-discounts/$channelId',
                params: { channelId: String(row.original.id) },
              })
            }
          >
            {t('Configure')}
          </Button>
          <Button
            variant='outline'
            size='sm'
            onClick={() => setTopupChannel(row.original)}
          >
            {t('Top-up Records')}
          </Button>
        </div>
      ),
      size: 200,
    },
  ]

  const { table } = useDataTable({
    data: pageItems,
    columns,
    globalFilter,
    pagination,
    onPaginationChange,
    onGlobalFilterChange,
    manualPagination: true,
    manualFiltering: true,
    totalCount,
    ensurePageInRange,
  })

  return (
    <>
      <DataTablePage
        table={table}
        columns={columns}
        isLoading={isLoading}
        isFetching={isFetching}
        emptyTitle={t('No Channels Found')}
        emptyDescription={t(
          'Channel discounts are configured per channel. Create a channel first.'
        )}
        skeletonKeyPrefix='upstream-discounts-skeleton'
        applyHeaderSize
        toolbarProps={{
          searchPlaceholder: t('Search channels...'),
          afterFilters: (
            <div className='flex flex-wrap items-center gap-x-3 gap-y-1'>
              <label className='text-muted-foreground hover:text-foreground flex cursor-pointer items-center gap-1.5 text-xs select-none'>
                <Checkbox
                  checked={kindFilters.includes('llm')}
                  onCheckedChange={(v) => toggleKind('llm', v === true)}
                />
                {t('Language Model')}
              </label>
              <label className='text-muted-foreground hover:text-foreground flex cursor-pointer items-center gap-1.5 text-xs select-none'>
                <Checkbox
                  checked={kindFilters.includes('image')}
                  onCheckedChange={(v) => toggleKind('image', v === true)}
                />
                {t('Image Model')}
              </label>
              <label className='text-muted-foreground hover:text-foreground flex cursor-pointer items-center gap-1.5 text-xs select-none'>
                <Checkbox
                  checked={kindFilters.includes('video')}
                  onCheckedChange={(v) => toggleKind('video', v === true)}
                />
                {t('Video Model')}
              </label>
              <label className='text-muted-foreground hover:text-foreground flex cursor-pointer items-center gap-1.5 text-xs select-none'>
                <Checkbox
                  checked={hideDisabled}
                  onCheckedChange={(v) => setHideDisabled(v === true)}
                />
                {t('Hide Disabled')}
              </label>
            </div>
          ),
        }}
      />
      {topupChannel && (
        <ChannelTopupsDialog
          channelId={topupChannel.id}
          channelName={topupChannel.name}
          open={topupChannel !== null}
          onOpenChange={(open) => {
            if (!open) setTopupChannel(null)
          }}
        />
      )}
    </>
  )
}
