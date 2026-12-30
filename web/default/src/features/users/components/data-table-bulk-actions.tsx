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
import type { Table } from '@tanstack/react-table'
import { UserCheck } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { DataTableBulkActions as BulkActionsToolbar } from '@/components/data-table'
import { Button } from '@/components/ui/button'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'

import { USER_IDENTITY_TAG_MAX_BATCH } from '../constants'
import type { User } from '../types'
import { UserIdentityDialog } from './dialogs/user-identity-dialog'
import { useUsers } from './users-provider'

interface DataTableBulkActionsProps {
  table: Table<User>
}

export function DataTableBulkActions({ table }: DataTableBulkActionsProps) {
  const { t } = useTranslation()
  const { triggerRefresh } = useUsers()
  const [identityOpen, setIdentityOpen] = useState(false)

  const selectedRows = table.getFilteredSelectedRowModel().rows
  const userIds = selectedRows.map((row) => row.original.id)
  // 选中用户的标签一致时预选当前值；混合时不预选，由管理员显式选择。
  const tags = new Set(
    selectedRows.map((row) => row.original.identity_tag ?? '')
  )
  const currentTag =
    tags.size === 1 ? (selectedRows[0].original.identity_tag ?? '') : undefined
  // 后端按批次上限拒绝，直接禁用按钮并说明原因，省一次必然失败的请求。
  const overBatchLimit = userIds.length > USER_IDENTITY_TAG_MAX_BATCH

  return (
    <>
      <BulkActionsToolbar table={table} entityName='user'>
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant='outline'
                size='icon'
                onClick={() => setIdentityOpen(true)}
                disabled={overBatchLimit}
                className='size-8'
                aria-label={t('Set Identity')}
                title={t('Set Identity')}
              />
            }
          >
            <UserCheck />
            <span className='sr-only'>{t('Set Identity')}</span>
          </TooltipTrigger>
          <TooltipContent>
            <p>
              {overBatchLimit
                ? t('Select at most {{max}} users', {
                    max: USER_IDENTITY_TAG_MAX_BATCH,
                  })
                : t('Set Identity')}
            </p>
          </TooltipContent>
        </Tooltip>
      </BulkActionsToolbar>

      {identityOpen && (
        <UserIdentityDialog
          open={identityOpen}
          onOpenChange={setIdentityOpen}
          userIds={userIds}
          currentTag={currentTag}
          onSuccess={() => {
            table.resetRowSelection()
            triggerRefresh()
          }}
        />
      )}
    </>
  )
}
