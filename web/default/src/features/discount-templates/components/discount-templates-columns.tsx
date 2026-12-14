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

import { StatusBadge } from '@/components/status-badge'
import { TableId } from '@/components/table-id'
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { toIntlLocale } from '@/i18n/languages'
import { formatModelDiscount } from '@/lib/discount'
import { formatTimestampToDate } from '@/lib/format'

import { parseTemplateDiscounts } from '../lib'
import type { DiscountTemplate } from '../types'
import { DataTableRowActions } from './data-table-row-actions'

export function useDiscountTemplatesColumns(): ColumnDef<DiscountTemplate>[] {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  return [
    {
      accessorKey: 'id',
      header: t('ID'),
      meta: { mobileHidden: true },
      cell: ({ row }) => (
        <TableId value={row.getValue('id') as number} className='w-[60px]' />
      ),
      size: 70,
    },
    {
      accessorKey: 'name',
      header: t('Template name'),
      meta: { mobileTitle: true },
      cell: ({ row }) => (
        <span className='font-medium'>{row.getValue('name') as string}</span>
      ),
      size: 180,
    },
    {
      id: 'discounts',
      header: t('Discounted models'),
      cell: ({ row }) => {
        const entries = Object.entries(
          parseTemplateDiscounts(row.original.discounts)
        )
          .filter(([, ratio]) => ratio < 1)
          .sort(([a], [b]) => a.localeCompare(b))
        if (entries.length === 0) {
          return (
            <span className='text-muted-foreground text-xs'>
              {t('No model discounts')}
            </span>
          )
        }
        return (
          <TooltipProvider>
            <Tooltip>
              <TooltipTrigger render={<span />}>
                <StatusBadge
                  label={t('{{total}} discounted', { total: entries.length })}
                  variant='success'
                  copyable={false}
                />
              </TooltipTrigger>
              <TooltipContent side='top' className='max-w-xs'>
                <ul className='space-y-0.5'>
                  {entries.map(([model, ratio]) => (
                    <li key={model} className='flex items-center gap-2'>
                      <span className='font-mono'>{model}</span>
                      <span className='text-background/70 ml-auto font-mono tabular-nums'>
                        {formatModelDiscount(ratio, locale)}
                      </span>
                    </li>
                  ))}
                </ul>
              </TooltipContent>
            </Tooltip>
          </TooltipProvider>
        )
      },
      size: 160,
    },
    {
      id: 'applied_users',
      header: t('Applied users'),
      cell: ({ row }) => {
        const count = row.original.applied_user_count
        if (!count) {
          return (
            <span className='text-muted-foreground text-xs'>
              {t('No applied users')}
            </span>
          )
        }
        const users = row.original.applied_users ?? []
        const overflow = count - users.length
        return (
          <TooltipProvider>
            <Tooltip>
              <TooltipTrigger render={<span />}>
                <StatusBadge
                  label={t('{{total}} users', { total: count })}
                  variant='info'
                  copyable={false}
                />
              </TooltipTrigger>
              <TooltipContent side='top' className='max-w-xs'>
                <ul className='space-y-0.5'>
                  {users.map((user) => (
                    <li key={user.id} className='font-mono'>
                      {user.username}
                    </li>
                  ))}
                  {overflow > 0 && (
                    <li className='text-background/70'>
                      {t('+{{count}} more', { count: overflow })}
                    </li>
                  )}
                </ul>
              </TooltipContent>
            </Tooltip>
          </TooltipProvider>
        )
      },
      size: 140,
    },
    {
      accessorKey: 'remark',
      header: t('Remark'),
      meta: { mobileHidden: true },
      cell: ({ row }) => {
        const remark = row.getValue('remark') as string
        return remark ? (
          <span className='text-muted-foreground line-clamp-2 text-xs'>
            {remark}
          </span>
        ) : (
          <span className='text-muted-foreground/50 text-xs'>—</span>
        )
      },
      size: 180,
    },
    {
      accessorKey: 'updated_at',
      header: t('Updated'),
      meta: { mobileHidden: true },
      cell: ({ row }) => (
        <span className='text-muted-foreground text-xs tabular-nums'>
          {formatTimestampToDate(row.getValue('updated_at') as number)}
        </span>
      ),
      size: 150,
    },
    {
      id: 'actions',
      cell: ({ row }) => <DataTableRowActions row={row} />,
      size: 60,
    },
  ]
}
