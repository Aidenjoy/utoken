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

import type { WorkbenchUserRow } from '../types'

interface WorkbenchUserTableProps {
  rows: WorkbenchUserRow[]
  total: number
  loading: boolean
  fetching: boolean
  onSelect: (row: WorkbenchUserRow) => void
}

export function WorkbenchUserTable(props: WorkbenchUserTableProps) {
  const { t } = useTranslation()

  const columns = useMemo<ColumnDef<WorkbenchUserRow>[]>(
    () => [
      {
        accessorKey: 'username',
        header: t('User'),
        cell: ({ row }) => (
          <button
            type='button'
            className='flex min-w-[140px] cursor-pointer flex-col gap-0.5 text-left'
            onClick={() => props.onSelect(row.original)}
          >
            <span className='text-primary font-medium underline-offset-2 hover:underline'>
              {row.original.username || '-'}
            </span>
            <span className='text-muted-foreground text-xs'>
              #{row.original.user_id}
            </span>
          </button>
        ),
        size: 170,
      },
      {
        accessorKey: 'total_consume',
        header: t('Total Consumption'),
        cell: ({ row }) => (
          <div className='flex min-w-[150px] flex-col gap-0.5'>
            <span className='font-mono text-xs font-semibold tabular-nums'>
              {formatLogQuota(row.original.total_consume)}
            </span>
            <span className='text-muted-foreground font-mono text-[11px] tabular-nums'>
              {t('Personal')} {formatLogQuota(row.original.wallet_consume)} ·{' '}
              {t('Enterprise')} {formatLogQuota(row.original.org_pool_consume)}
            </span>
          </div>
        ),
        size: 190,
      },
      {
        accessorKey: 'test_consume',
        header: t('Test Consumption'),
        meta: { mobileHidden: true },
        cell: ({ row }) => (
          <span className='text-muted-foreground font-mono text-xs tabular-nums'>
            {formatLogQuota(row.original.test_consume)}
          </span>
        ),
        size: 130,
      },
      {
        accessorKey: 'cash_consume',
        header: t('Cash Consumption'),
        cell: ({ row }) => (
          <span className='font-mono text-xs font-medium tabular-nums'>
            {formatLogQuota(row.original.cash_consume)}
          </span>
        ),
        size: 130,
      },
      {
        accessorKey: 'coupon_consume',
        header: t('Coupon Consumption'),
        meta: { mobileHidden: true },
        cell: ({ row }) => (
          <span className='text-muted-foreground font-mono text-xs tabular-nums'>
            {formatLogQuota(row.original.coupon_consume)}
          </span>
        ),
        size: 130,
      },
      {
        accessorKey: 'subscription_consume',
        header: t('Subscription Consumption'),
        meta: { mobileHidden: true },
        cell: ({ row }) => (
          <span className='text-muted-foreground font-mono text-xs tabular-nums'>
            {formatLogQuota(row.original.subscription_consume)}
          </span>
        ),
        size: 150,
      },
      {
        accessorKey: 'upstream_cost',
        header: t('Upstream Cost'),
        cell: ({ row }) => (
          <span className='font-mono text-xs font-semibold text-rose-500 tabular-nums'>
            {formatLogQuota(row.original.upstream_cost)}
          </span>
        ),
        size: 130,
      },
      {
        accessorKey: 'profit',
        header: t('Profit'),
        cell: ({ row }) => (
          <span
            className={cn(
              'font-mono text-xs font-semibold tabular-nums',
              row.original.profit < 0 ? 'text-rose-500' : 'text-teal-600'
            )}
          >
            {formatLogQuota(row.original.profit)}
          </span>
        ),
        size: 130,
      },
      {
        accessorKey: 'request_count',
        header: t('Requests'),
        cell: ({ row }) => (
          <div className='flex flex-col gap-0.5'>
            <span className='font-mono text-xs tabular-nums'>
              {formatNumber(
                row.original.request_count + row.original.org_request_count
              )}
            </span>
            {row.original.org_request_count > 0 && (
              <span className='text-muted-foreground font-mono text-[11px] tabular-nums'>
                {t('Enterprise')} {formatNumber(row.original.org_request_count)}
              </span>
            )}
          </div>
        ),
        size: 110,
      },
      {
        id: 'actions',
        header: '',
        cell: ({ row }) => (
          <Button
            variant='ghost'
            size='xs'
            onClick={() => props.onSelect(row.original)}
          >
            {t('Details')}
          </Button>
        ),
        size: 90,
      },
    ],
    [props, t]
  )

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
        skeletonKeyPrefix='operations-workbench-skeleton'
        toolbarProps={{ hideViewOptions: true }}
      />
      <p className='text-muted-foreground text-xs'>
        {t('Top {{count}} of {{total}} users by profit', {
          count: props.rows.length,
          total: props.total,
        })}
      </p>
    </div>
  )
}
