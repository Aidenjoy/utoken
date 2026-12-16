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
import type { TFunction } from 'i18next'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTablePage, useDataTable } from '@/components/data-table'
import { formatLogQuota, formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { channelProfitMargin, formatChannelPercent } from '../lib/metrics'
import { formatChannelBucket } from '../lib/trend'
import type {
  ChannelDashboardDailyRow,
  ChannelDashboardMetrics,
  ChannelDashboardModelRow,
  ChannelDashboardUserRow,
} from '../types'

function quotaCell(value: number, className?: string) {
  return (
    <span className={cn('font-mono text-xs tabular-nums', className)}>
      {formatLogQuota(value)}
    </span>
  )
}

/** 两张下钻小表共用的指标列（请求数 / tokens / 实收 / 上游实付 / 利润 / 利润率）。 */
function metricColumns<T extends ChannelDashboardMetrics>(
  t: TFunction
): ColumnDef<T>[] {
  return [
    {
      accessorKey: 'request_count',
      header: t('Requests'),
      cell: ({ row }) => (
        <span className='font-mono text-xs tabular-nums'>
          {formatNumber(row.original.request_count)}
        </span>
      ),
      size: 90,
    },
    {
      accessorKey: 'token_used',
      header: t('Tokens'),
      cell: ({ row }) => (
        <span className='font-mono text-xs tabular-nums'>
          {formatNumber(row.original.token_used)}
        </span>
      ),
      size: 100,
    },
    {
      accessorKey: 'revenue_quota',
      header: t('User Revenue'),
      cell: ({ row }) => quotaCell(row.original.revenue_quota, 'font-semibold'),
      size: 110,
    },
    {
      accessorKey: 'upstream_paid_quota',
      header: t('Channel Received'),
      cell: ({ row }) =>
        quotaCell(row.original.upstream_paid_quota, 'text-rose-500'),
      size: 110,
    },
    {
      accessorKey: 'profit',
      header: t('Profit'),
      cell: ({ row }) =>
        quotaCell(
          row.original.profit,
          cn(
            'font-semibold',
            row.original.profit < 0 ? 'text-rose-500' : 'text-teal-600'
          )
        ),
      size: 110,
    },
    {
      id: 'profit_margin',
      header: t('Profit Margin'),
      accessorFn: (row) =>
        channelProfitMargin(row.profit, row.revenue_quota) ??
        Number.NEGATIVE_INFINITY,
      cell: ({ row }) => (
        <span className='font-mono text-xs tabular-nums'>
          {formatChannelPercent(
            channelProfitMargin(row.original.profit, row.original.revenue_quota)
          )}
        </span>
      ),
      size: 90,
    },
  ]
}

interface ModelBreakdownTableProps {
  rows: ChannelDashboardModelRow[]
  total: number
  loading: boolean
  fetching: boolean
}

export function ModelBreakdownTable(props: ModelBreakdownTableProps) {
  const { t } = useTranslation()

  const columns = useMemo<ColumnDef<ChannelDashboardModelRow>[]>(
    () => [
      {
        accessorKey: 'model_name',
        header: t('Model'),
        cell: ({ row }) => (
          <span className='block max-w-[180px] truncate font-mono text-xs'>
            {row.original.model_name || '-'}
          </span>
        ),
        size: 180,
      },
      ...metricColumns<ChannelDashboardModelRow>(t),
    ],
    [t]
  )

  const { table } = useDataTable({
    data: props.rows,
    columns,
    initialSorting: [{ id: 'revenue_quota', desc: true }],
    initialPagination: { pageIndex: 0, pageSize: 10 },
    autoResetPageIndex: true,
  })

  return (
    <div className='space-y-1.5'>
      <p className='text-sm font-medium'>{t('By Model')}</p>
      <DataTablePage
        table={table}
        columns={columns}
        isLoading={props.loading}
        isFetching={props.fetching}
        fixedHeight={false}
        paginationInFooter={false}
        emptyTitle={t('No Records Found')}
        emptyDescription={t('No records for the current filter.')}
        skeletonKeyPrefix='channel-dashboard-model-skeleton'
        toolbarProps={null}
      />
      {props.total > props.rows.length && (
        <p className='text-muted-foreground text-xs'>
          {t('Top {{count}} of {{total}} rows', {
            count: props.rows.length,
            total: props.total,
          })}
        </p>
      )}
    </div>
  )
}

interface UserBreakdownTableProps {
  rows: ChannelDashboardUserRow[]
  total: number
  loading: boolean
  fetching: boolean
}

export function UserBreakdownTable(props: UserBreakdownTableProps) {
  const { t } = useTranslation()

  const columns = useMemo<ColumnDef<ChannelDashboardUserRow>[]>(
    () => [
      {
        accessorKey: 'username',
        header: t('User'),
        cell: ({ row }) => (
          <span className='block max-w-[180px] truncate font-mono text-xs'>
            {row.original.username || `#${row.original.user_id}`}
          </span>
        ),
        size: 180,
      },
      ...metricColumns<ChannelDashboardUserRow>(t),
    ],
    [t]
  )

  const { table } = useDataTable({
    data: props.rows,
    columns,
    initialSorting: [{ id: 'revenue_quota', desc: true }],
    initialPagination: { pageIndex: 0, pageSize: 10 },
    autoResetPageIndex: true,
  })

  return (
    <div className='space-y-1.5'>
      <p className='text-sm font-medium'>{t('By User')}</p>
      <DataTablePage
        table={table}
        columns={columns}
        isLoading={props.loading}
        isFetching={props.fetching}
        fixedHeight={false}
        paginationInFooter={false}
        emptyTitle={t('No Records Found')}
        emptyDescription={t('No records for the current filter.')}
        skeletonKeyPrefix='channel-dashboard-user-skeleton'
        toolbarProps={null}
      />
      {props.total > props.rows.length && (
        <p className='text-muted-foreground text-xs'>
          {t('Top {{count}} of {{total}} rows', {
            count: props.rows.length,
            total: props.total,
          })}
        </p>
      )}
    </div>
  )
}

interface DailyBreakdownTableProps {
  rows: ChannelDashboardDailyRow[]
  total: number
  truncated: boolean
  loading: boolean
  fetching: boolean
}

export function DailyBreakdownTable(props: DailyBreakdownTableProps) {
  const { t } = useTranslation()

  const columns = useMemo<ColumnDef<ChannelDashboardDailyRow>[]>(
    () => [
      {
        accessorKey: 'day',
        header: t('Date'),
        cell: ({ row }) => (
          <span className='font-mono text-xs tabular-nums'>
            {formatChannelBucket(row.original.day, 'day')}
          </span>
        ),
        size: 110,
      },
      ...metricColumns<ChannelDashboardDailyRow>(t),
    ],
    [t]
  )

  const { table } = useDataTable({
    data: props.rows,
    columns,
    initialSorting: [{ id: 'day', desc: true }],
    initialPagination: { pageIndex: 0, pageSize: 10 },
    autoResetPageIndex: true,
  })

  return (
    <div className='space-y-1.5'>
      <p className='text-sm font-medium'>{t('By Day')}</p>
      <DataTablePage
        table={table}
        columns={columns}
        isLoading={props.loading}
        isFetching={props.fetching}
        fixedHeight={false}
        paginationInFooter={false}
        emptyTitle={t('No Records Found')}
        emptyDescription={t('No records for the current filter.')}
        skeletonKeyPrefix='channel-dashboard-daily-skeleton'
        toolbarProps={null}
      />
      {props.truncated && (
        <p className='text-muted-foreground text-xs'>
          {t('Only the most recent {{count}} days are shown.', {
            count: props.rows.length,
          })}
        </p>
      )}
    </div>
  )
}
