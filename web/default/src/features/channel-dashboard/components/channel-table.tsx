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
import { ChevronDown, ChevronUp } from 'lucide-react'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTablePage, useDataTable } from '@/components/data-table'
import { Button } from '@/components/ui/button'
import { CHANNEL_TYPES } from '@/features/channels/constants'
import { formatLogQuota, formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { channelProfitMargin, formatChannelPercent } from '../lib/metrics'
import type { ChannelDashboardChannelRow } from '../types'

interface ChannelTableProps {
  rows: ChannelDashboardChannelRow[]
  total: number
  loading: boolean
  fetching: boolean
  selectedChannelId: number | null
  onSelect: (row: ChannelDashboardChannelRow) => void
}

function quotaCell(value: number, className?: string) {
  return (
    <span className={cn('font-mono text-xs tabular-nums', className)}>
      {formatLogQuota(value)}
    </span>
  )
}

export function ChannelTable(props: ChannelTableProps) {
  const { t } = useTranslation()

  const columns = useMemo<ColumnDef<ChannelDashboardChannelRow>[]>(() => {
    return [
      {
        accessorKey: 'channel_name',
        header: t('Channel'),
        cell: ({ row }) => {
          const selected = props.selectedChannelId === row.original.channel_id
          return (
            <button
              type='button'
              className='flex min-w-[150px] cursor-pointer flex-col gap-0.5 text-left'
              aria-expanded={selected}
              onClick={() => props.onSelect(row.original)}
            >
              <span
                className={cn(
                  'font-medium underline-offset-2 hover:underline',
                  selected ? 'text-primary' : 'text-foreground'
                )}
              >
                {row.original.channel_name}
              </span>
              <span className='text-muted-foreground text-xs'>
                #{row.original.channel_id}
              </span>
            </button>
          )
        },
        size: 200,
      },
      {
        accessorKey: 'channel_type',
        header: t('Type'),
        cell: ({ row }) => (
          <span className='text-muted-foreground text-xs'>
            {t(
              CHANNEL_TYPES[
                row.original.channel_type as keyof typeof CHANNEL_TYPES
              ] ?? 'Unknown'
            )}
          </span>
        ),
        size: 110,
      },
      {
        accessorKey: 'request_count',
        header: t('Requests'),
        cell: ({ row }) => (
          <span className='font-mono text-xs tabular-nums'>
            {formatNumber(row.original.request_count)}
          </span>
        ),
        size: 100,
      },
      {
        accessorKey: 'token_used',
        header: t('Tokens'),
        meta: { mobileHidden: true },
        cell: ({ row }) => (
          <span className='font-mono text-xs tabular-nums'>
            {formatNumber(row.original.token_used)}
          </span>
        ),
        size: 110,
      },
      {
        accessorKey: 'revenue_quota',
        header: t('User Revenue'),
        cell: ({ row }) =>
          quotaCell(row.original.revenue_quota, 'font-semibold'),
        size: 130,
      },
      {
        accessorKey: 'upstream_paid_quota',
        header: t('Channel Received'),
        cell: ({ row }) =>
          quotaCell(
            row.original.upstream_paid_quota,
            'font-semibold text-rose-500'
          ),
        size: 130,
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
        size: 130,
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
              channelProfitMargin(
                row.original.profit,
                row.original.revenue_quota
              )
            )}
          </span>
        ),
        size: 110,
      },
      {
        id: 'actions',
        header: '',
        cell: ({ row }) => {
          const selected = props.selectedChannelId === row.original.channel_id
          return (
            <Button
              variant='ghost'
              size='icon-xs'
              aria-label={t('Details')}
              aria-expanded={selected}
              onClick={() => props.onSelect(row.original)}
            >
              {selected ? (
                <ChevronUp aria-hidden='true' />
              ) : (
                <ChevronDown aria-hidden='true' />
              )}
            </Button>
          )
        },
        size: 60,
      },
    ]
  }, [props, t])

  const { table } = useDataTable({
    data: props.rows,
    columns,
    initialSorting: [{ id: 'revenue_quota', desc: true }],
    initialPagination: { pageIndex: 0, pageSize: 20 },
    autoResetPageIndex: true,
  })

  return (
    <div className='space-y-2'>
      <DataTablePage
        table={table}
        columns={columns}
        isLoading={props.loading}
        isFetching={props.fetching}
        fixedHeight={false}
        paginationInFooter={false}
        emptyTitle={t('No Records Found')}
        emptyDescription={t('No records for the current filter.')}
        skeletonKeyPrefix='channel-dashboard-table-skeleton'
        toolbarProps={{ hideViewOptions: true }}
      />
      <p className='text-muted-foreground text-xs'>
        {t('Click a channel row to expand model and daily breakdowns below.')}
        {props.total > props.rows.length && (
          <>
            {' '}
            {t('Top {{count}} of {{total}} rows', {
              count: props.rows.length,
              total: props.total,
            })}
          </>
        )}
      </p>
    </div>
  )
}
