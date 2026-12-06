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
import { Edit, Percent, Trash2, Users } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { DataTableRowActionMenu } from '@/components/data-table/core/row-action-menu'
import { TableId } from '@/components/table-id'
import {
  DropdownMenuItem,
  DropdownMenuSeparator,
} from '@/components/ui/dropdown-menu'
import { parseTemplateDiscounts } from '@/features/discount-templates/lib'
import { formatTimestamp } from '@/lib/format'

import type { UserGroup } from '../types'

export type UserGroupActions = {
  onEdit: (group: UserGroup) => void
  onSetDiscounts: (group: UserGroup) => void
  onViewMembers: (group: UserGroup) => void
  onDelete: (group: UserGroup) => void
}

export function useUserGroupColumns(
  actions: UserGroupActions
): ColumnDef<UserGroup>[] {
  const { t } = useTranslation()

  return [
    {
      accessorKey: 'id',
      header: t('ID'),
      meta: { mobileHidden: true },
      cell: ({ row }) => <TableId value={row.original.id} className='w-[60px]' />,
      size: 80,
    },
    {
      accessorKey: 'name',
      header: t('Group Name'),
      meta: { mobileTitle: true },
      cell: ({ row }) => (
        <div className='flex flex-col'>
          <span className='max-w-[220px] truncate font-medium'>
            {row.original.name}
          </span>
          {row.original.remark ? (
            <span className='text-muted-foreground max-w-[220px] truncate text-xs'>
              {row.original.remark}
            </span>
          ) : null}
        </div>
      ),
      size: 220,
    },
    {
      accessorKey: 'member_count',
      header: t('Member Count'),
      meta: { mobileBadge: true },
      cell: ({ row }) => (
        <span className='tabular-nums'>{row.original.member_count}</span>
      ),
      size: 110,
    },
    {
      accessorKey: 'model_discounts',
      header: t('Model Discounts'),
      cell: ({ row }) => {
        const count = Object.keys(
          parseTemplateDiscounts(row.original.model_discounts)
        ).length
        return count > 0 ? (
          <span className='tabular-nums'>{t('{{count}} models', { count })}</span>
        ) : (
          <span className='text-muted-foreground'>-</span>
        )
      },
      size: 140,
    },
    {
      accessorKey: 'created_at',
      header: t('Created At'),
      meta: { mobileHidden: true },
      cell: ({ row }) => (
        <span className='text-muted-foreground text-xs'>
          {formatTimestamp(row.original.created_at)}
        </span>
      ),
      size: 160,
    },
    {
      id: 'actions',
      header: t('Actions'),
      cell: ({ row }) => {
        const group = row.original
        return (
          <DataTableRowActionMenu ariaLabel={t('Open menu')} modal={false}>
            <DropdownMenuItem onClick={() => actions.onEdit(group)}>
              <Edit />
              {t('Edit')}
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => actions.onSetDiscounts(group)}>
              <Percent />
              {t('Model Discounts')}
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => actions.onViewMembers(group)}>
              <Users />
              {t('View Members')}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              variant='destructive'
              onClick={() => actions.onDelete(group)}
            >
              <Trash2 />
              {t('Delete')}
            </DropdownMenuItem>
          </DataTableRowActionMenu>
        )
      },
      size: 80,
    },
  ]
}