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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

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
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { UserPicker } from '@/features/user-groups/components/user-picker'
import { formatTimestamp } from '@/lib/format'

import {
  assignDiscountTemplateUsers,
  getDiscountTemplateUsers,
  removeDiscountTemplateUsers,
} from '../api'
import type { DiscountTemplate, DiscountTemplateUser } from '../types'

type DiscountTemplateUsersDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  template: DiscountTemplate | null
  onSuccess?: () => void
}

export function DiscountTemplateUsersDialog({
  open,
  onOpenChange,
  template,
  onSuccess,
}: DiscountTemplateUsersDialogProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [removeTarget, setRemoveTarget] = useState<DiscountTemplateUser | null>(
    null
  )
  const [removing, setRemoving] = useState(false)
  const [adding, setAdding] = useState(false)
  const [pickedUserIds, setPickedUserIds] = useState<string[]>([])

  const templateId = template?.id ?? 0
  const { data, isLoading } = useQuery({
    queryKey: ['discount-template-users', templateId],
    queryFn: () =>
      getDiscountTemplateUsers(templateId, { p: 1, page_size: 1000 }),
    enabled: open && templateId > 0,
  })

  const users = data?.data?.items ?? []

  const refresh = () => {
    void queryClient.invalidateQueries({
      queryKey: ['discount-template-users', templateId],
    })
    void queryClient.invalidateQueries({ queryKey: ['discount-templates'] })
    onSuccess?.()
  }

  const handleAdd = async () => {
    if (pickedUserIds.length === 0) return
    setAdding(true)
    try {
      const res = await assignDiscountTemplateUsers(
        templateId,
        pickedUserIds.map(Number)
      )
      if (res.success) {
        toast.success(t('Users assigned successfully'))
        setPickedUserIds([])
        refresh()
      } else {
        toast.error(res.message || t('Operation failed'))
      }
    } catch (e: unknown) {
      toast.error(e instanceof Error ? e.message : t('Operation failed'))
    } finally {
      setAdding(false)
    }
  }

  const handleRemove = async () => {
    if (!removeTarget) return
    setRemoving(true)
    try {
      const res = await removeDiscountTemplateUsers(templateId, [
        removeTarget.user_id,
      ])
      if (res.success) {
        toast.success(t('User removed successfully'))
        setRemoveTarget(null)
        refresh()
      } else {
        toast.error(res.message || t('Operation failed'))
      }
    } catch (e: unknown) {
      toast.error(e instanceof Error ? e.message : t('Operation failed'))
    } finally {
      setRemoving(false)
    }
  }

  return (
    <>
      <Dialog open={open} onOpenChange={onOpenChange}>
        <DialogContent className='flex max-h-[85vh] flex-col sm:max-w-2xl'>
          <DialogHeader className='text-start'>
            <DialogTitle>
              {t('Applied users')} — {template?.name}
            </DialogTitle>
            <DialogDescription>
              {t('Manage the users this template is applied to.')}
            </DialogDescription>
          </DialogHeader>

          <div className='space-y-2'>
            <div className='flex items-start gap-2'>
              <div className='min-w-0 flex-1'>
                <UserPicker
                  enabled={open}
                  selected={pickedUserIds}
                  onChange={setPickedUserIds}
                />
              </div>
              <Button
                onClick={handleAdd}
                disabled={adding || pickedUserIds.length === 0}
              >
                {adding ? t('Saving...') : t('Add')}
              </Button>
            </div>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Assigning overwrites the selected users’ discounts with this template. Removing a user resets them to full price.'
              )}
            </p>
          </div>

          <div className='min-h-0 flex-1 overflow-y-auto rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('ID')}</TableHead>
                  <TableHead>{t('Username')}</TableHead>
                  <TableHead>{t('Joined')}</TableHead>
                  <TableHead className='w-[80px]'>{t('Actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {isLoading || users.length === 0 ? (
                  <TableRow>
                    <TableCell
                      colSpan={4}
                      className='text-muted-foreground h-24 text-center'
                    >
                      {isLoading ? t('Loading...') : t('No results.')}
                    </TableCell>
                  </TableRow>
                ) : (
                  users.map((user) => (
                    <TableRow key={user.user_id}>
                      <TableCell className='tabular-nums'>
                        {user.user_id}
                      </TableCell>
                      <TableCell>
                        <div className='flex flex-col'>
                          <span className='font-medium'>{user.username}</span>
                          {user.display_name ? (
                            <span className='text-muted-foreground text-xs'>
                              {user.display_name}
                            </span>
                          ) : null}
                        </div>
                      </TableCell>
                      <TableCell className='text-muted-foreground text-xs'>
                        {formatTimestamp(user.created_at)}
                      </TableCell>
                      <TableCell>
                        <Button
                          variant='ghost'
                          size='sm'
                          className='text-destructive'
                          onClick={() => setRemoveTarget(user)}
                        >
                          {t('Remove')}
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))
                )}
              </TableBody>
            </Table>
          </div>
        </DialogContent>
      </Dialog>

      <AlertDialog
        open={removeTarget != null}
        onOpenChange={(isOpen) => {
          if (!isOpen) setRemoveTarget(null)
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('Remove user?')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                'Removing {{name}} resets their model discounts to full price.',
                { name: removeTarget?.username }
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={removing}>
              {t('Cancel')}
            </AlertDialogCancel>
            <AlertDialogAction
              onClick={(e) => {
                e.preventDefault()
                void handleRemove()
              }}
              disabled={removing}
            >
              {removing ? t('Deleting...') : t('Remove')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
