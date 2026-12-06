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
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTablePage, useDataTable } from '@/components/data-table'
import { Button } from '@/components/ui/button'
import { formatLogQuota, formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import { formatWorkbenchPercent, workbenchGrossMargin } from '../lib/metrics'
import type { WorkbenchBreakdownDim, WorkbenchBreakdownRow } from '../types'

interface WorkbenchBreakdownTableProps {
  dim: WorkbenchBreakdownDim
  rows: WorkbenchBreakdownRow[]
  total: number
  loading: boolean
  fetching: boolean
  onSelect: (row: WorkbenchBreakdownRow) => void
  onOpenChannelBilling: () => void
}

function quotaCell(value: number, className?: string) {
  return (
    <span className={cn('font-mono text-xs tabular-nums', className)}>
      {formatLogQuota(value)}
    </span>
  )
}

export function WorkbenchBreakdownTable(props: WorkbenchBreakdownTableProps) {
  const { t } = useTranslation()

  const columns = useMemo<ColumnDef<WorkbenchBreakdownRow>[]>(() => {
    const dimLabels: Record<WorkbenchBreakdownDim, string> = {
      org: t('Enterprise'),
      channel: t('Channel'),
      model: t('Model'),
    }
    const nameColumn: ColumnDef<WorkbenchBreakdownRow> = {
      accessorKey: 'key',
      header: dimLabels[props.dim],
      cell: ({ row }) => {
        if (props.dim === 'channel') {
          return (
            <div className='flex min-w-[150px] flex-col gap-0.5'>
              <span className='font-medium'>{row.original.key}</span>
              <span className='text-muted-foreground text-xs'>
                #{row.original.id}
              </span>
            </div>
          )
        }
        return (
          <button
            type='button'
            className='flex min-w-[150px] cursor-pointer flex-col gap-0.5 text-left'
            onClick={() => props.onSelect(row.original)}
          >
            <span className='text-primary font-medium underline-offset-2 hover:underline'>
              {row.original.key}
            </span>
            {props.dim === 'org' && (
              <span className='text-muted-foreground text-xs'>
                #{row.original.id}
              </span>
            )}
          </button>
        )
      },
      size: 200,
    }

    const profitColumn: ColumnDef<WorkbenchBreakdownRow> = {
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
    }

    const upstreamColumn: ColumnDef<WorkbenchBreakdownRow> = {
      accessorKey: 'upstream_cost',
      header: t('Upstream Cost'),
      cell: ({ row }) =>
        quotaCell(row.original.upstream_cost, 'font-semibold text-rose-500'),
      size: 130,
    }

    const requestsColumn: ColumnDef<WorkbenchBreakdownRow> = {
      accessorKey: 'request_count',
      header: t('Requests'),
      cell: ({ row }) => (
        <span className='font-mono text-xs tabular-nums'>
          {formatNumber(row.original.request_count)}
        </span>
      ),
      size: 100,
    }

    const actionsColumn: ColumnDef<WorkbenchBreakdownRow> = {
      id: 'actions',
      header: '',
      cell: ({ row }) => (
        <Button
          variant='ghost'
          size='xs'
          onClick={() => {
            if (props.dim === 'channel') {
              props.onOpenChannelBilling()
              return
            }
            props.onSelect(row.original)
          }}
        >
          {props.dim === 'channel' ? t('Channel Billing') : t('Details')}
        </Button>
      ),
      size: 120,
    }

    if (props.dim === 'org') {
      return [
        nameColumn,
        {
          accessorKey: 'pool_recharge',
          header: t('Enterprise Recharge'),
          cell: ({ row }) => quotaCell(row.original.pool_recharge),
          size: 140,
        },
        {
          accessorKey: 'org_pool_consume',
          header: t('Enterprise Pool Consumption'),
          cell: ({ row }) =>
            quotaCell(row.original.org_pool_consume, 'font-semibold'),
          size: 160,
        },
        upstreamColumn,
        profitColumn,
        requestsColumn,
        {
          accessorKey: 'active_members',
          header: t('Active Members'),
          cell: ({ row }) => (
            <span className='font-mono text-xs tabular-nums'>
              {formatNumber(row.original.active_members)}
            </span>
          ),
          size: 120,
        },
        actionsColumn,
      ]
    }

    if (props.dim === 'channel') {
      return [
        nameColumn,
        upstreamColumn,
        {
          accessorKey: 'wallet_consume',
          header: t('Revenue'),
          cell: ({ row }) =>
            quotaCell(
              row.original.wallet_consume + row.original.org_pool_consume,
              'font-semibold'
            ),
          size: 140,
        },
        profitColumn,
        requestsColumn,
        {
          accessorKey: 'token_used',
          header: t('Tokens'),
          meta: { mobileHidden: true },
          cell: ({ row }) => (
            <span className='font-mono text-xs tabular-nums'>
              {formatNumber(row.original.token_used)}
            </span>
          ),
          size: 120,
        },
        {
          accessorKey: 'cache_saved_quota',
          header: t('Cache Saved Quota'),
          meta: { mobileHidden: true },
          cell: ({ row }) => quotaCell(row.original.cache_saved_quota),
          size: 140,
        },
        actionsColumn,
      ]
    }

    return [
      nameColumn,
      {
        accessorKey: 'wallet_consume',
        header: t('Revenue'),
        cell: ({ row }) =>
          quotaCell(
            row.original.wallet_consume + row.original.org_pool_consume,
            'font-semibold'
          ),
        size: 140,
      },
      {
        accessorKey: 'org_pool_consume',
        header: t('Enterprise Pool Consumption'),
        meta: { mobileHidden: true },
        cell: ({ row }) => quotaCell(row.original.org_pool_consume),
        size: 160,
      },
      upstreamColumn,
      profitColumn,
      {
        id: 'gross_margin',
        header: t('Gross Margin'),
        cell: ({ row }) => (
          <span className='font-mono text-xs tabular-nums'>
            {formatWorkbenchPercent(
              workbenchGrossMargin(
                row.original.profit,
                row.original.wallet_consume + row.original.org_pool_consume
              )
            )}
          </span>
        ),
        size: 110,
      },
      requestsColumn,
      {
        accessorKey: 'token_used',
        header: t('Tokens'),
        meta: { mobileHidden: true },
        cell: ({ row }) => (
          <span className='font-mono text-xs tabular-nums'>
            {formatNumber(row.original.token_used)}
          </span>
        ),
        size: 120,
      },
      {
        accessorKey: 'cache_saved_quota',
        header: t('Cache Saved Quota'),
        meta: { mobileHidden: true },
        cell: ({ row }) => quotaCell(row.original.cache_saved_quota),
        size: 140,
      },
      actionsColumn,
    ]
  }, [props, t])

  const { table } = useDataTable({
    data: props.rows,
    columns,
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
        skeletonKeyPrefix={`operations-workbench-${props.dim}-skeleton`}
        toolbarProps={{ hideViewOptions: true }}
      />
      <p className='text-muted-foreground text-xs'>
        {t('Top {{count}} of {{total}} rows', {
          count: props.rows.length,
          total: props.total,
        })}
      </p>
      {props.dim === 'org' && (
        <p className='text-muted-foreground text-xs'>
          {t(
            'Enterprise profit is pool spend minus member upstream cost; upstream cost is attributed by membership, so it includes requests that fell back to personal wallets.'
          )}
        </p>
      )}
    </div>
  )
}
