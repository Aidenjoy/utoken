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
import { parseTemplateDiscounts } from '@/features/discount-templates/lib'
import { formatTimestamp } from '@/lib/format'

import {
  addUserGroupMembers,
  getUserGroupMembers,
  removeUserGroupMembers,
} from '../api'
import type { UserGroup, UserGroupMember } from '../types'
import { UserPicker } from './user-picker'

type UserGroupMembersDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  group: UserGroup | null
}

export function UserGroupMembersDialog(props: UserGroupMembersDialogProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [removeTarget, setRemoveTarget] = useState<UserGroupMember | null>(null)
  const [removing, setRemoving] = useState(false)
  const [adding, setAdding] = useState(false)
  const [pickedUserIds, setPickedUserIds] = useState<string[]>([])

  const groupId = props.group?.id ?? 0
  const hasGroupDiscounts =
    Object.keys(parseTemplateDiscounts(props.group?.model_discounts ?? ''))
      .length > 0

  const { data, isLoading } = useQuery({
    queryKey: ['user-group-members', groupId],
    queryFn: () => getUserGroupMembers(groupId, { p: 1, page_size: 1000 }),
    enabled: props.open && groupId > 0,
  })

  const members = data?.data?.items ?? []

  const refreshMembers = () => {
    queryClient.invalidateQueries({ queryKey: ['user-group-members', groupId] })
    queryClient.invalidateQueries({ queryKey: ['user-groups'] })
  }

  const handleAdd = async () => {
    if (pickedUserIds.length === 0) return
    setAdding(true)
    try {
      const res = await addUserGroupMembers(groupId, pickedUserIds.map(Number))
      if (res.success) {
        toast.success(t('Updated successfully'))
        setPickedUserIds([])
        refreshMembers()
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
      const res = await removeUserGroupMembers(groupId, [removeTarget.user_id])
      if (res.success) {
        toast.success(t('Updated successfully'))
        setRemoveTarget(null)
        refreshMembers()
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
      <Dialog open={props.open} onOpenChange={props.onOpenChange}>
        <DialogContent className='flex max-h-[85vh] flex-col sm:max-w-2xl'>
          <DialogHeader className='text-start'>
            <DialogTitle>
              {t('Members')} — {props.group?.name}
            </DialogTitle>
            <DialogDescription>
              {t('Manage the users in this group.')}
            </DialogDescription>
          </DialogHeader>

          <div className='space-y-2'>
            <div className='flex items-start gap-2'>
              <div className='min-w-0 flex-1'>
                <UserPicker
                  enabled={props.open}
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
            {hasGroupDiscounts && (
              <p className='text-muted-foreground text-xs'>
                {t('New members automatically receive the current group discounts.')}
              </p>
            )}
          </div>

          <div className='min-h-0 flex-1 overflow-y-auto rounded-md border'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('ID')}</TableHead>
                  <TableHead>{t('Username')}</TableHead>
                  <TableHead>{t('Email')}</TableHead>
                  <TableHead>{t('Joined')}</TableHead>
                  <TableHead className='w-[80px]'>{t('Actions')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {isLoading || members.length === 0 ? (
                  <TableRow>
                    <TableCell
                      colSpan={5}
                      className='text-muted-foreground h-24 text-center'
                    >
                      {isLoading ? t('Loading...') : t('No results.')}
                    </TableCell>
                  </TableRow>
                ) : (
                  members.map((member) => (
                    <TableRow key={member.user_id}>
                      <TableCell className='tabular-nums'>
                        {member.user_id}
                      </TableCell>
                      <TableCell>
                        <div className='flex flex-col'>
                          <span className='font-medium'>{member.username}</span>
                          {member.display_name ? (
                            <span className='text-muted-foreground text-xs'>
                              {member.display_name}
                            </span>
                          ) : null}
                        </div>
                      </TableCell>
                      <TableCell className='text-muted-foreground'>
                        {member.email || '-'}
                      </TableCell>
                      <TableCell className='text-muted-foreground text-xs'>
                        {formatTimestamp(member.joined_at)}
                      </TableCell>
                      <TableCell>
                        <Button
                          variant='ghost'
                          size='sm'
                          className='text-destructive'
                          onClick={() => setRemoveTarget(member)}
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
        onOpenChange={(open) => {
          if (!open) setRemoveTarget(null)
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t('Remove Member')}</AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                'Remove {{name}} from this group? Their applied discounts are kept.',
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
                handleRemove()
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