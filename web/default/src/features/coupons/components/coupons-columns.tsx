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
import { useTranslation } from 'react-i18next'

import { LongText } from '@/components/long-text'
import { StatusBadge } from '@/components/status-badge'
import { TableId } from '@/components/table-id'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { formatQuota, formatTimestampToDate } from '@/lib/format'

import { COUPON_STATUSES } from '../constants'
import { couponRemaining, isCouponExpired, parseCouponModels } from '../lib'
import type { Coupon } from '../types'
import { DataTableRowActions } from './data-table-row-actions'

export function useCouponsColumns(): ColumnDef<Coupon>[] {
  const { t } = useTranslation()
  return [
    {
      accessorKey: 'id',
      header: t('ID'),
      meta: { mobileHidden: true },
      cell: ({ row }) => (
        <TableId value={row.getValue('id') as number} className='w-[60px]' />
      ),
      size: 80,
    },
    {
      accessorKey: 'user_id',
      header: t('User'),
      meta: { mobileTitle: true },
      cell: ({ row }) => {
        const coupon = row.original
        if (!coupon.username) {
          return (
            <StatusBadge
              label={t('User {{id}}', { id: coupon.user_id })}
              variant='neutral'
              copyable={false}
              className='-ml-1.5'
            />
          )
        }
        return (
          <div className='flex min-w-[160px] flex-col gap-1'>
            <LongText className='max-w-[180px] font-medium'>
              {coupon.username}
            </LongText>
            {coupon.display_name && coupon.display_name !== coupon.username && (
              <LongText className='text-muted-foreground max-w-[180px] text-xs'>
                {coupon.display_name}
              </LongText>
            )}
            {coupon.user_remark && (
              <LongText className='max-w-[180px] text-xs text-emerald-600 dark:text-emerald-400'>
                {coupon.user_remark}
              </LongText>
            )}
          </div>
        )
      },
      size: 220,
    },
    {
      accessorKey: 'status',
      header: t('Status'),
      meta: { mobileBadge: true },
      cell: ({ row }) => {
        const coupon = row.original
        if (isCouponExpired(coupon)) {
          return (
            <StatusBadge
              label={t('Expired')}
              variant='warning'
              copyable={false}
              className='-ml-1.5'
            />
          )
        }
        const statusConfig = COUPON_STATUSES[coupon.status]
        if (!statusConfig) return null
        return (
          <StatusBadge
            label={t(statusConfig.labelKey)}
            variant={statusConfig.variant}
            copyable={false}
            className='-ml-1.5'
          />
        )
      },
      size: 110,
    },
    {
      id: 'balance',
      header: t('Balance'),
      cell: ({ row }) => {
        const coupon = row.original
        return (
          <div className='text-sm'>
            <div className='font-medium'>
              {formatQuota(couponRemaining(coupon))}
            </div>
            <div className='text-muted-foreground text-xs'>
              {t('Total {{value}}', {
                value: formatQuota(coupon.amount_total),
              })}
            </div>
          </div>
        )
      },
      size: 130,
    },
    {
      id: 'models',
      header: t('Applicable Models'),
      cell: ({ row }) => {
        const models = parseCouponModels(row.original.models)
        if (models.length === 0) {
          return (
            <StatusBadge
              label={t('All models')}
              variant='neutral'
              copyable={false}
              className='-ml-1.5'
            />
          )
        }
        const visible = models.slice(0, 2).join(', ')
        const label =
          models.length > 2 ? `${visible} +${models.length - 2}` : visible
        return (
          <Tooltip>
            <TooltipTrigger
              render={
                <span className='block max-w-[220px] truncate text-sm'>
                  {label}
                </span>
              }
            />
            <TooltipContent>
              <div className='max-w-[320px] text-xs break-all'>
                {models.join(', ')}
              </div>
            </TooltipContent>
          </Tooltip>
        )
      },
      size: 200,
    },
    {
      accessorKey: 'expires_at',
      header: t('Expires'),
      meta: { mobileHidden: true },
      cell: ({ row }) => {
        const expiresAt = row.getValue('expires_at') as number
        const isPast = expiresAt <= Date.now() / 1000
        return (
          <div
            className={`min-w-[160px] font-mono text-sm ${isPast ? 'text-destructive' : ''}`}
          >
            {formatTimestampToDate(expiresAt)}
          </div>
        )
      },
      size: 180,
    },
    {
      accessorKey: 'remark',
      header: t('Remark'),
      meta: { mobileHidden: true },
      cell: ({ row }) => {
        const remark = row.getValue('remark') as string
        if (!remark) {
          return <span className='text-muted-foreground text-sm'>-</span>
        }
        return (
          <span className='block max-w-[180px] truncate text-sm' title={remark}>
            {remark}
          </span>
        )
      },
      size: 160,
    },
    {
      accessorKey: 'created_at',
      header: t('Created'),
      meta: { mobileHidden: true },
      cell: ({ row }) => (
        <div className='min-w-[160px] font-mono text-sm'>
          {formatTimestampToDate(row.getValue('created_at'))}
        </div>
      ),
      size: 180,
    },
    {
      id: 'actions',
      header: () => t('Actions'),
      cell: ({ row }) => <DataTableRowActions row={row} />,
      meta: { pinned: 'right' as const },
    },
  ]
}
