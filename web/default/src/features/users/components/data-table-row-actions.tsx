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
import {
  Pencil,
  Trash2,
  Power,
  PowerOff,
  ArrowUp,
  ArrowDown,
  KeyRound,
  ShieldAlert,
  Link2,
  CreditCard,
  KeySquare,
  Percent,
  Mail,
  Handshake,
  TicketPercent,
  UserCheck,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { DataTableRowActionMenu } from '@/components/data-table/core/row-action-menu'
import { Button } from '@/components/ui/button'
import {
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
} from '@/components/ui/dropdown-menu'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { UserSubscriptionsDialog } from '@/features/subscriptions/components/dialogs/user-subscriptions-dialog'
import { useAuthStore } from '@/stores/auth-store'

import { manageUser, resetUserPasskey, resetUserTwoFA } from '../api'
import {
  USER_STATUS,
  USER_ROLE,
  ERROR_MESSAGES,
  isUserDeleted,
} from '../constants'
import { getUserActionMessage } from '../lib'
import type { User, ManageUserAction } from '../types'
import { UserAgentBindDialog } from './dialogs/user-agent-bind-dialog'
import { UserApiKeysDialog } from './dialogs/user-api-keys-dialog'
import { UserBindingDialog } from './dialogs/user-binding-dialog'
import { UserCouponsDialog } from './dialogs/user-coupons-dialog'
import { UserEmailBindDialog } from './dialogs/user-email-bind-dialog'
import { UserIdentityDialog } from './dialogs/user-identity-dialog'
import { UserModelDiscountDialog } from './dialogs/user-model-discount-dialog'
import { useUsers } from './users-provider'

interface DataTableRowActionsProps {
  row: Row<User>
}

export function DataTableRowActions({ row }: DataTableRowActionsProps) {
  const { t } = useTranslation()
  const user = row.original
  const { setOpen, setCurrentRow, triggerRefresh } = useUsers()
  const [resetPasskeyOpen, setResetPasskeyOpen] = useState(false)
  const [resetTwoFAOpen, setResetTwoFAOpen] = useState(false)
  const [bindingDialogOpen, setBindingDialogOpen] = useState(false)
  const [subscriptionsDialogOpen, setSubscriptionsDialogOpen] = useState(false)
  const [couponsDialogOpen, setCouponsDialogOpen] = useState(false)
  const [apiKeysDialogOpen, setApiKeysDialogOpen] = useState(false)
  const [discountDialogOpen, setDiscountDialogOpen] = useState(false)
  const [emailBindOpen, setEmailBindOpen] = useState(false)
  const [agentBindOpen, setAgentBindOpen] = useState(false)
  const [identityOpen, setIdentityOpen] = useState(false)

  const handleEdit = () => {
    setCurrentRow(user)
    setOpen('update')
  }

  const handleDelete = () => {
    setCurrentRow(user)
    setOpen('delete')
  }

  const handleManage = async (action: Exclude<ManageUserAction, 'delete'>) => {
    try {
      const result = await manageUser(user.id, action)
      if (result.success) {
        toast.success(t(getUserActionMessage(action)))
        triggerRefresh()
      } else {
        toast.error(
          result.message || t('Failed to {{action}} user', { action })
        )
      }
    } catch {
      toast.error(t(ERROR_MESSAGES.UNEXPECTED))
    }
  }

  const handleResetPasskey = async () => {
    try {
      const result = await resetUserPasskey(user.id)
      if (result.success) {
        toast.success(t('Passkey reset successfully'))
        triggerRefresh()
      } else {
        toast.error(result.message || t('Failed to reset Passkey'))
      }
    } catch {
      toast.error(t(ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setResetPasskeyOpen(false)
    }
  }

  const handleResetTwoFA = async () => {
    try {
      const result = await resetUserTwoFA(user.id)
      if (result.success) {
        toast.success(t('Two-factor authentication reset'))
        triggerRefresh()
      } else {
        toast.error(result.message || t('Failed to reset 2FA'))
      }
    } catch {
      toast.error(t(ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setResetTwoFAOpen(false)
    }
  }

  const handleOpenEmailBind = () => {
    if (user.email) {
      toast.error(t('This user has already bound an email'))
      return
    }
    setEmailBindOpen(true)
  }

  const isDisabled =
    user.status === USER_STATUS.DISABLED ||
    user.status === USER_STATUS.AUTO_DISABLED
  const isAdmin = user.role >= USER_ROLE.ADMIN
  const isRoot = user.role === USER_ROLE.ROOT
  // 当前登录者权限：用户管理员（运营）仅能启用/禁用/删除比自己角色低的用户
  const currentRole = useAuthStore((s) => s.auth.user?.role) ?? 0
  const canManageAll = currentRole >= USER_ROLE.ADMIN
  const canManageRow = currentRole === USER_ROLE.ROOT || currentRole > user.role

  if (isUserDeleted(user)) {
    return null
  }

  return (
    <div className='-ml-1.5 flex items-center gap-1'>
      {canManageAll && (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                variant='ghost'
                size='icon-sm'
                onClick={handleEdit}
                aria-label={t('Edit')}
              />
            }
          >
            <Pencil />
          </TooltipTrigger>
          <TooltipContent>{t('Edit')}</TooltipContent>
        </Tooltip>
      )}

      <DataTableRowActionMenu
        ariaLabel={t('Open menu')}
        contentClassName='w-48'
      >
        {isDisabled ? (
          <DropdownMenuItem
            onClick={() => handleManage('enable')}
            disabled={!canManageRow}
          >
            {t('Enable')}
            <DropdownMenuShortcut>
              <Power size={16} />
            </DropdownMenuShortcut>
          </DropdownMenuItem>
        ) : (
          <DropdownMenuItem
            onClick={() => handleManage('disable')}
            disabled={isRoot || !canManageRow}
          >
            {t('Disable')}
            <DropdownMenuShortcut>
              <PowerOff size={16} />
            </DropdownMenuShortcut>
          </DropdownMenuItem>
        )}

        {canManageAll && isAdmin && !isRoot && (
          <DropdownMenuItem onClick={() => handleManage('demote')}>
            {t('Demote')}
            <DropdownMenuShortcut>
              <ArrowDown size={16} />
            </DropdownMenuShortcut>
          </DropdownMenuItem>
        )}

        {canManageAll && !isAdmin && (
          <DropdownMenuItem onClick={() => handleManage('promote')}>
            {t('Promote')}
            <DropdownMenuShortcut>
              <ArrowUp size={16} />
            </DropdownMenuShortcut>
          </DropdownMenuItem>
        )}

        {canManageAll && (
          <>
            <DropdownMenuItem
              onSelect={(event) => {
                event.preventDefault()
                setBindingDialogOpen(true)
              }}
            >
              {t('Manage Bindings')}
              <DropdownMenuShortcut>
                <Link2 size={16} />
              </DropdownMenuShortcut>
            </DropdownMenuItem>

            <DropdownMenuItem
              onSelect={(event) => {
                event.preventDefault()
                setSubscriptionsDialogOpen(true)
              }}
            >
              {t('Manage Subscriptions')}
              <DropdownMenuShortcut>
                <CreditCard size={16} />
              </DropdownMenuShortcut>
            </DropdownMenuItem>

            <DropdownMenuItem
              onSelect={(event) => {
                event.preventDefault()
                setCouponsDialogOpen(true)
              }}
            >
              {t('Manage Coupons')}
              <DropdownMenuShortcut>
                <TicketPercent size={16} />
              </DropdownMenuShortcut>
            </DropdownMenuItem>

            <DropdownMenuItem
              onSelect={(event) => {
                event.preventDefault()
                setDiscountDialogOpen(true)
              }}
              disabled={!canManageRow}
            >
              {t('Model Discounts')}
              <DropdownMenuShortcut>
                <Percent size={16} />
              </DropdownMenuShortcut>
            </DropdownMenuItem>

            <DropdownMenuItem
              onSelect={(event) => {
                event.preventDefault()
                setApiKeysDialogOpen(true)
              }}
            >
              {t('API Keys')}
              <DropdownMenuShortcut>
                <KeySquare size={16} />
              </DropdownMenuShortcut>
            </DropdownMenuItem>

            <DropdownMenuItem
              onSelect={(event) => {
                event.preventDefault()
                handleOpenEmailBind()
              }}
            >
              {t('Bind Email')}
              <DropdownMenuShortcut>
                <Mail size={16} />
              </DropdownMenuShortcut>
            </DropdownMenuItem>

            <DropdownMenuItem
              onSelect={(event) => {
                event.preventDefault()
                setAgentBindOpen(true)
              }}
            >
              {t('Bind Agent')}
              <DropdownMenuShortcut>
                <Handshake size={16} />
              </DropdownMenuShortcut>
            </DropdownMenuItem>

            <DropdownMenuItem
              onSelect={(event) => {
                event.preventDefault()
                setIdentityOpen(true)
              }}
              disabled={!canManageRow}
            >
              {t('Set Identity')}
              <DropdownMenuShortcut>
                <UserCheck size={16} />
              </DropdownMenuShortcut>
            </DropdownMenuItem>
          </>
        )}

        <DropdownMenuSeparator />

        {canManageAll && (
          <>
            <DropdownMenuItem
              onSelect={(event) => {
                event.preventDefault()
                setResetPasskeyOpen(true)
              }}
              disabled={isRoot}
            >
              {t('Reset Passkey')}
              <DropdownMenuShortcut>
                <KeyRound size={16} />
              </DropdownMenuShortcut>
            </DropdownMenuItem>

            <DropdownMenuItem
              onSelect={(event) => {
                event.preventDefault()
                setResetTwoFAOpen(true)
              }}
              disabled={isRoot}
            >
              {t('Reset 2FA')}
              <DropdownMenuShortcut>
                <ShieldAlert size={16} />
              </DropdownMenuShortcut>
            </DropdownMenuItem>
          </>
        )}

        <DropdownMenuSeparator />

        <DropdownMenuItem
          onClick={handleDelete}
          className='text-destructive focus:text-destructive'
          disabled={isRoot || !canManageRow}
        >
          {t('Delete')}
          <DropdownMenuShortcut>
            <Trash2 size={16} />
          </DropdownMenuShortcut>
        </DropdownMenuItem>
      </DataTableRowActionMenu>

      {/* 弹窗只在打开时挂载：列表每行都带这套操作，常驻 9 个弹窗组件（含表单与查询订阅）会让整表渲染明显变慢。 */}
      {resetPasskeyOpen && (
        <ConfirmDialog
          open={resetPasskeyOpen}
          onOpenChange={setResetPasskeyOpen}
          title={t('Reset Passkey')}
          desc={t(
            'Reset Passkey for {{username}}? The user will need to register a new Passkey before using passwordless login.',
            { username: user.username }
          )}
          confirmText={t('Reset Passkey')}
          handleConfirm={handleResetPasskey}
        />
      )}

      {resetTwoFAOpen && (
        <ConfirmDialog
          open={resetTwoFAOpen}
          onOpenChange={setResetTwoFAOpen}
          title={t('Reset Two-Factor Authentication')}
          desc={t(
            'Reset 2FA for {{username}}? The user must set up 2FA again to continue using it.',
            { username: user.username }
          )}
          confirmText={t('Reset 2FA')}
          handleConfirm={handleResetTwoFA}
        />
      )}

      {bindingDialogOpen && (
        <UserBindingDialog
          open={bindingDialogOpen}
          onOpenChange={setBindingDialogOpen}
          userId={user.id}
          onUnbindSuccess={triggerRefresh}
        />
      )}

      {subscriptionsDialogOpen && (
        <UserSubscriptionsDialog
          open={subscriptionsDialogOpen}
          onOpenChange={setSubscriptionsDialogOpen}
          user={{ id: user.id, username: user.username }}
          onSuccess={triggerRefresh}
        />
      )}

      {couponsDialogOpen && (
        <UserCouponsDialog
          open={couponsDialogOpen}
          onOpenChange={setCouponsDialogOpen}
          user={{ id: user.id, username: user.username }}
          onSuccess={triggerRefresh}
        />
      )}

      {apiKeysDialogOpen && (
        <UserApiKeysDialog
          open={apiKeysDialogOpen}
          onOpenChange={setApiKeysDialogOpen}
          user={{ id: user.id, username: user.username }}
        />
      )}

      {emailBindOpen && (
        <UserEmailBindDialog
          open={emailBindOpen}
          onOpenChange={setEmailBindOpen}
          user={{ id: user.id, username: user.username }}
          onSuccess={triggerRefresh}
        />
      )}

      {agentBindOpen && (
        <UserAgentBindDialog
          open={agentBindOpen}
          onOpenChange={setAgentBindOpen}
          user={{
            id: user.id,
            username: user.username,
            display_name: user.display_name,
            agent_id: user.agent_id,
            agent_username: user.agent_username,
          }}
          onSuccess={triggerRefresh}
        />
      )}

      {discountDialogOpen && (
        <UserModelDiscountDialog
          open={discountDialogOpen}
          onOpenChange={setDiscountDialogOpen}
          user={{
            id: user.id,
            username: user.username,
            display_name: user.display_name,
          }}
          onSuccess={triggerRefresh}
        />
      )}

      {identityOpen && (
        <UserIdentityDialog
          open={identityOpen}
          onOpenChange={setIdentityOpen}
          userIds={[user.id]}
          currentTag={user.identity_tag ?? ''}
          onSuccess={triggerRefresh}
        />
      )}
    </div>
  )
}
