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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useCallback, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { DataTablePage, useDataTable } from '@/components/data-table'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'

import { deleteUserGroup, getUserGroups } from '../api'
import type { UserGroup } from '../types'
import { useUserGroupColumns } from './user-group-columns'
import { UserGroupDiscountDialog } from './user-group-discount-dialog'
import { UserGroupMembersDialog } from './user-group-members-dialog'
import { UserGroupMutateDialog } from './user-group-mutate-dialog'

export function UserGroupsTable() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()

  const [pageIndex, setPageIndex] = useState(0)
  const [pageSize, setPageSize] = useState(20)
  const [keyword, setKeyword] = useState('')

  const [mutateOpen, setMutateOpen] = useState(false)
  const [editing, setEditing] = useState<UserGroup | null>(null)
  const [discountTarget, setDiscountTarget] = useState<UserGroup | null>(null)
  const [membersTarget, setMembersTarget] = useState<UserGroup | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<UserGroup | null>(null)
  const [isDeleting, setIsDeleting] = useState(false)

  const { data, isLoading, isFetching } = useQuery({
    queryKey: ['user-groups', pageIndex, pageSize, keyword],
    queryFn: async () => {
      const result = await getUserGroups({
        p: pageIndex + 1,
        page_size: pageSize,
        keyword: keyword.trim() || undefined,
      })
      if (!result.success) {
        toast.error(result.message || t('Failed to load data'))
        return { items: [] as UserGroup[], total: 0 }
      }
      return {
        items: result.data?.items ?? [],
        total: result.data?.total ?? 0,
      }
    },
    placeholderData: (previous) => previous,
  })

  const refresh = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: ['user-groups'] })
  }, [queryClient])

  const openEdit = useCallback((group: UserGroup | null) => {
    setEditing(group)
    setMutateOpen(true)
  }, [])

  const columns = useUserGroupColumns(
    useMemo(
      () => ({
        onEdit: (group: UserGroup) => openEdit(group),
        onSetDiscounts: (group: UserGroup) => setDiscountTarget(group),
        onViewMembers: (group: UserGroup) => setMembersTarget(group),
        onDelete: (group: UserGroup) => setDeleteTarget(group),
      }),
      [openEdit]
    )
  )

  const { table } = useDataTable({
    data: data?.items ?? [],
    columns,
    globalFilter: keyword,
    onGlobalFilterChange: setKeyword,
    pagination: { pageIndex, pageSize },
    onPaginationChange: (updater) => {
      const next =
        typeof updater === 'function'
          ? updater({ pageIndex, pageSize })
          : updater
      setPageIndex(next.pageIndex)
      setPageSize(next.pageSize)
    },
    manualPagination: true,
    manualFiltering: true,
    totalCount: data?.total ?? 0,
  })

  const confirmDelete = async () => {
    if (!deleteTarget) return
    setIsDeleting(true)
    try {
      const result = await deleteUserGroup(deleteTarget.id)
      if (!result.success) {
        toast.error(result.message || t('Operation failed'))
        return
      }
      toast.success(t('Deleted successfully'))
      setDeleteTarget(null)
      refresh()
    } finally {
      setIsDeleting(false)
    }
  }

  const primaryButtons = (
    <Button size='sm' onClick={() => openEdit(null)}>
      <Plus className='size-4' />
      {t('Create Group')}
    </Button>
  )

  return (
    <>
      <DataTablePage
        table={table}
        columns={columns}
        isLoading={isLoading}
        isFetching={isFetching}
        emptyTitle={t('No results.')}
        emptyDescription={t(
          'Create a group to batch-apply model discounts to users.'
        )}
        emptyAction={primaryButtons}
        skeletonKeyPrefix='user-groups-skeleton'
        applyHeaderSize
        toolbarProps={{
          searchPlaceholder: t('Search by name or remark...'),
          searchDebounceMs: 300,
          preActions: primaryButtons,
        }}
      />

      <UserGroupMutateDialog
        open={mutateOpen}
        group={editing}
        onOpenChange={setMutateOpen}
        onSuccess={refresh}
      />

      <UserGroupDiscountDialog
        open={discountTarget !== null}
        group={discountTarget}
        onOpenChange={(open) => {
          if (!open) setDiscountTarget(null)
        }}
        onSuccess={refresh}
      />

      <UserGroupMembersDialog
        open={membersTarget !== null}
        group={membersTarget}
        onOpenChange={(open) => {
          if (!open) setMembersTarget(null)
        }}
      />

      <AlertDialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null)
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('Delete Group')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                'Delete group {{name}}? Members keep their applied discounts.',
                { name: deleteTarget?.name ?? '' }
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={isDeleting}>
              {t('Cancel')}
            </AlertDialogCancel>
            <AlertDialogAction
              disabled={isDeleting}
              onClick={(event) => {
                event.preventDefault()
                void confirmDelete()
              }}
            >
              {isDeleting ? t('Deleting...') : t('Delete')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}