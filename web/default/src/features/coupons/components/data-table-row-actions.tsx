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
import { Ban, ScrollText } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { DataTableRowActionMenu } from '@/components/data-table/core/row-action-menu'
import {
  DropdownMenuItem,
  DropdownMenuShortcut,
} from '@/components/ui/dropdown-menu'

import type { Coupon } from '../types'
import { useCoupons } from './coupons-provider'

interface DataTableRowActionsProps {
  row: Row<Coupon>
}

export function DataTableRowActions({ row }: DataTableRowActionsProps) {
  const { t } = useTranslation()
  const coupon = row.original
  const { setOpen, setCurrentRow } = useCoupons()

  return (
    <DataTableRowActionMenu ariaLabel={t('Open menu')} modal={false}>
      <DropdownMenuItem
        onClick={() => {
          setCurrentRow(coupon)
          setOpen('records')
        }}
      >
        {t('Deduction Records')}
        <DropdownMenuShortcut>
          <ScrollText size={16} />
        </DropdownMenuShortcut>
      </DropdownMenuItem>
      {coupon.status === 'active' && (
        <DropdownMenuItem
          variant='destructive'
          onClick={() => {
            setCurrentRow(coupon)
            setOpen('revoke')
          }}
        >
          {t('Revoke')}
          <DropdownMenuShortcut>
            <Ban size={16} />
          </DropdownMenuShortcut>
        </DropdownMenuItem>
      )}
    </DataTableRowActionMenu>
  )
}
