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
import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { formatLogQuota, formatNumber } from '@/lib/format'
import { cn } from '@/lib/utils'

import type { WorkbenchBreakdownRow, WorkbenchUserRow } from '../types'

interface DetailColumn<T> {
  key: string
  label: string
  render: (row: T) => ReactNode
}

interface DetailTableProps<T> {
  title: string
  rows: T[]
  columns: DetailColumn<T>[]
  rowKey: (row: T) => string
}

function DetailTable<T>(props: DetailTableProps<T>) {
  const { t } = useTranslation()

  return (
    <div className='space-y-1'>
      <p className='text-sm font-medium'>{props.title}</p>
      {props.rows.length === 0 ? (
        <p className='text-muted-foreground text-xs'>{t('No records yet')}</p>
      ) : (
        <div className='max-h-64 overflow-y-auto rounded-md border'>
          <Table>
            <TableHeader>
              <TableRow>
                {props.columns.map((column) => (
                  <TableHead key={column.key} className='h-8 text-xs'>
                    {column.label}
                  </TableHead>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody>
              {props.rows.map((row) => (
                <TableRow key={props.rowKey(row)}>
                  {props.columns.map((column) => (
                    <TableCell key={column.key} className='py-1.5 text-xs'>
                      {column.render(row)}
                    </TableCell>
                  ))}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
    </div>
  )
}

function amount(value: number, className?: string) {
  return (
    <span className={cn('font-mono tabular-nums', className)}>
      {formatLogQuota(value)}
    </span>
  )
}

function profitAmount(value: number) {
  return amount(
    value,
    cn('font-semibold', value < 0 ? 'text-rose-500' : 'text-teal-600')
  )
}

interface WorkbenchBreakdownListProps {
  title: string
  rows: WorkbenchBreakdownRow[]
  onRowClick?: (row: WorkbenchBreakdownRow) => void
}

export function WorkbenchBreakdownList(props: WorkbenchBreakdownListProps) {
  const { t } = useTranslation()

  return (
    <DetailTable
      title={props.title}
      rows={props.rows}
      rowKey={(row) => `${row.dim}-${row.id}-${row.key}`}
      columns={[
        {
          key: 'name',
          label: t('Name'),
          render: (row) => {
            const name = row.key || `#${row.id}`
            if (!props.onRowClick) {
              return (
                <span className='block max-w-[180px] truncate'>{name}</span>
              )
            }
            return (
              <button
                type='button'
                className='text-primary block max-w-[180px] cursor-pointer truncate text-left font-medium underline-offset-2 hover:underline'
                onClick={() => props.onRowClick?.(row)}
              >
                {name}
              </button>
            )
          },
        },
        {
          key: 'revenue',
          label: t('Revenue'),
          render: (row) =>
            amount(row.wallet_consume + row.org_pool_consume, 'font-medium'),
        },
        {
          key: 'upstream',
          label: t('Upstream Cost'),
          render: (row) => amount(row.upstream_cost, 'text-rose-500'),
        },
        {
          key: 'profit',
          label: t('Profit'),
          render: (row) => profitAmount(row.profit),
        },
        {
          key: 'requests',
          label: t('Requests'),
          render: (row) => (
            <span className='font-mono tabular-nums'>
              {formatNumber(row.request_count)}
            </span>
          ),
        },
      ]}
    />
  )
}

interface WorkbenchUserListProps {
  title: string
  rows: WorkbenchUserRow[]
  onRowClick?: (row: WorkbenchUserRow) => void
}

export function WorkbenchUserList(props: WorkbenchUserListProps) {
  const { t } = useTranslation()

  return (
    <DetailTable
      title={props.title}
      rows={props.rows}
      rowKey={(row) => String(row.user_id)}
      columns={[
        {
          key: 'name',
          label: t('User'),
          render: (row) => {
            const name = row.username || `#${row.user_id}`
            if (!props.onRowClick) {
              return (
                <span className='block max-w-[140px] truncate'>{name}</span>
              )
            }
            return (
              <button
                type='button'
                className='text-primary block max-w-[140px] cursor-pointer truncate text-left font-medium underline-offset-2 hover:underline'
                onClick={() => props.onRowClick?.(row)}
              >
                {name}
              </button>
            )
          },
        },
        {
          key: 'consume',
          label: t('Total Consumption'),
          render: (row) => (
            <div className='flex flex-col gap-0.5'>
              {amount(row.total_consume, 'font-medium')}
              <span className='text-muted-foreground text-[11px]'>
                {t('Personal')} {formatLogQuota(row.wallet_consume)} ·{' '}
                {t('Enterprise')} {formatLogQuota(row.org_pool_consume)}
              </span>
            </div>
          ),
        },
        {
          key: 'upstream',
          label: t('Upstream Cost'),
          render: (row) => amount(row.upstream_cost, 'text-rose-500'),
        },
        {
          key: 'profit',
          label: t('Profit'),
          render: (row) => profitAmount(row.profit),
        },
        {
          key: 'requests',
          label: t('Requests'),
          render: (row) => (
            <span className='font-mono tabular-nums'>
              {formatNumber(row.request_count + row.org_request_count)}
            </span>
          ),
        },
      ]}
    />
  )
}
