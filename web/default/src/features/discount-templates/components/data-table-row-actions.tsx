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
import type { Row } from '@tanstack/react-table'
import { Copy, Pencil, Trash2, Users } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { DataTableRowActionMenu } from '@/components/data-table/core/row-action-menu'
import {
  DropdownMenuItem,
  DropdownMenuShortcut,
} from '@/components/ui/dropdown-menu'

import type { DiscountTemplate } from '../types'
import { useDiscountTemplates } from './discount-templates-provider'

interface DataTableRowActionsProps {
  row: Row<DiscountTemplate>
}

export function DataTableRowActions({ row }: DataTableRowActionsProps) {
  const { t } = useTranslation()
  const template = row.original
  const { setOpen, setCurrentRow } = useDiscountTemplates()

  return (
    <DataTableRowActionMenu ariaLabel={t('Open menu')} modal={false}>
      <DropdownMenuItem
        onClick={() => {
          setCurrentRow(template)
          setOpen('edit')
        }}
      >
        {t('Edit')}
        <DropdownMenuShortcut>
          <Pencil size={16} />
        </DropdownMenuShortcut>
      </DropdownMenuItem>
      <DropdownMenuItem
        onClick={() => {
          setCurrentRow(template)
          setOpen('duplicate')
        }}
      >
        {t('Duplicate')}
        <DropdownMenuShortcut>
          <Copy size={16} />
        </DropdownMenuShortcut>
      </DropdownMenuItem>
      <DropdownMenuItem
        onClick={() => {
          setCurrentRow(template)
          setOpen('assign-users')
        }}
      >
        {t('Assign users')}
        <DropdownMenuShortcut>
          <Users size={16} />
        </DropdownMenuShortcut>
      </DropdownMenuItem>
      <DropdownMenuItem
        variant='destructive'
        onClick={() => {
          setCurrentRow(template)
          setOpen('delete')
        }}
      >
        {t('Delete')}
        <DropdownMenuShortcut>
          <Trash2 size={16} />
        </DropdownMenuShortcut>
      </DropdownMenuItem>
    </DataTableRowActionMenu>
  )
}
