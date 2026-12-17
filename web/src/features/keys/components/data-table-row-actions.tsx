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
  Trash2,
  Edit,
  Power,
  PowerOff,
  ExternalLink,
  ArrowRightLeft,
  Copy,
  Link,
  Loader2,
  KeyRound,
} from 'lucide-react'
import { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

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
import type { SystemStatus } from '@/features/auth/types'
import { useStatus } from '@/hooks/use-status'
import { getUserModels } from '@/lib/api'
import { encodeChannelConnectionInfo } from '@/lib/channel-connection-info'
import { copyToClipboard } from '@/lib/copy-to-clipboard'
import { handleServerError } from '@/lib/handle-server-error'
import { useAuthStore } from '@/stores/auth-store'

import { updateApiKeyStatus } from '../api'
import { API_KEY_STATUS, ERROR_MESSAGES, SUCCESS_MESSAGES } from '../constants'
import { buildAstrLinkImportUrl, getAstrLinkModelGroups } from '../lib'
import { apiKeySchema } from '../types'
import { useApiKeys } from './api-keys-provider'

/**
 * fork 契约：本仓库的密钥行菜单不加载 chat-presets（上游 main 复用
 * useChatPresets().serverAddress），因此这里自己解析服务地址。解析优先级对齐上游：
 * 先取 /api/status 响应里的 server_address，再回退到本地缓存快照，最后才是当前站点。
 */
function getServerAddress(status?: SystemStatus | null): string {
  const fromStatus =
    (status?.server_address as string | undefined) ??
    (status?.serverAddress as string | undefined) ??
    status?.data?.server_address ??
    (status?.data as Record<string, unknown> | undefined)?.serverAddress
  if (typeof fromStatus === 'string' && fromStatus) return fromStatus

  try {
    const raw = localStorage.getItem('status')
    if (raw) {
      const cached = JSON.parse(raw)
      if (cached.server_address) return cached.server_address as string
    }
  } catch {
    /* empty */
  }
  return window.location.origin
}

type DataTableRowActionsProps<TData> = {
  row: Row<TData>
}

export function DataTableRowActions<TData>({
  row,
}: DataTableRowActionsProps<TData>) {
  const { t } = useTranslation()
  const apiKey = apiKeySchema.parse(row.original)
  const {
    setOpen,
    setCurrentRow,
    triggerRefresh,
    setResolvedKey,
    resolveRealKey,
    loadingKeys,
    canManage,
  } = useApiKeys()
  const isEnabled = apiKey.status === API_KEY_STATUS.ENABLED
  const { status } = useStatus()
  const userGroup = useAuthStore((s) => s.auth.user?.group) ?? ''
  const serverAddress = getServerAddress(status)
  const systemName =
    (typeof status?.system_name === 'string' && status.system_name) ||
    (typeof status?.data?.system_name === 'string' &&
      status.data.system_name) ||
    ''
  const [isTogglingStatus, setIsTogglingStatus] = useState(false)
  const [isOpeningAstrLink, setIsOpeningAstrLink] = useState(false)
  const isRealKeyLoading = Boolean(loadingKeys[apiKey.id])

  const toggleLabel = isEnabled ? t('Disable') : t('Enable')

  const handleOpenAstrLink = useCallback(async () => {
    if (isOpeningAstrLink) return
    setIsOpeningAstrLink(true)
    try {
      const hasExplicitLimits =
        apiKey.model_limits_enabled &&
        Boolean(apiKey.model_limits?.split(',').some((item) => item.trim()))

      let modelsPromise: Promise<string[]>
      if (hasExplicitLimits) {
        modelsPromise = Promise.resolve([])
      } else {
        const groups = getAstrLinkModelGroups({
          tokenGroup: apiKey.group,
          autoGroups: apiKey.auto_groups,
          userGroup,
        })
        const request =
          groups === null
            ? getUserModels().then((res) => [res])
            : Promise.all(groups.map((group) => getUserModels(group)))
        modelsPromise = request
          .then((results) =>
            results.flatMap((res) =>
              res.success && Array.isArray(res.data) ? res.data : []
            )
          )
          .catch(() => [])
      }

      const [realKey, fetchedModels] = await Promise.all([
        resolveRealKey(apiKey.id),
        modelsPromise,
      ])
      if (!realKey) return

      const fallbackOrigin =
        typeof window !== 'undefined' ? window.location.origin : undefined
      const astrLinkUrl = buildAstrLinkImportUrl({
        serverAddress,
        apiKey: realKey,
        systemName,
        tokenName: apiKey.name,
        models: fetchedModels,
        modelLimitsEnabled: apiKey.model_limits_enabled,
        modelLimits: apiKey.model_limits,
        fallbackOrigin,
      })

      if (!astrLinkUrl) {
        toast.error(
          t('Invalid AstrLink import link. Please contact your administrator.')
        )
        return
      }

      if (typeof window === 'undefined') return

      try {
        window.open(astrLinkUrl, '_blank', 'noopener')
      } catch {
        window.location.href = astrLinkUrl
      }
    } finally {
      setIsOpeningAstrLink(false)
    }
  }, [
    isOpeningAstrLink,
    resolveRealKey,
    apiKey.id,
    apiKey.name,
    apiKey.group,
    apiKey.auto_groups,
    apiKey.model_limits_enabled,
    apiKey.model_limits,
    userGroup,
    serverAddress,
    systemName,
    t,
  ])

  const handleToggleStatus = async (
    event?: React.MouseEvent<HTMLButtonElement>
  ) => {
    event?.stopPropagation()
    const newStatus = isEnabled
      ? API_KEY_STATUS.DISABLED
      : API_KEY_STATUS.ENABLED

    setIsTogglingStatus(true)
    try {
      const result = await updateApiKeyStatus(apiKey.id, newStatus)
      if (result.success) {
        const message = isEnabled
          ? t(SUCCESS_MESSAGES.API_KEY_DISABLED)
          : t(SUCCESS_MESSAGES.API_KEY_ENABLED)
        toast.success(message)
        triggerRefresh()
      } else {
        handleServerError(result, t(ERROR_MESSAGES.STATUS_UPDATE_FAILED))
      }
    } catch (error) {
      handleServerError(error, t(ERROR_MESSAGES.UNEXPECTED))
    } finally {
      setIsTogglingStatus(false)
    }
  }

  let statusIcon = <Power className='size-4' />
  if (isTogglingStatus) {
    statusIcon = <Loader2 className='size-4 animate-spin' />
  } else if (isEnabled) {
    statusIcon = <PowerOff className='size-4' />
  }

  // “全部用户”视图只读；指定用户视图允许管理员代管。
  if (!canManage) return null

  return (
    <div className='-ml-1.5 flex items-center gap-1'>
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              variant='ghost'
              size='icon-sm'
              onClick={handleToggleStatus}
              disabled={isTogglingStatus}
              aria-label={toggleLabel}
              className={
                isEnabled
                  ? 'text-destructive hover:text-destructive'
                  : 'text-emerald-600 hover:text-emerald-600 dark:text-emerald-400 dark:hover:text-emerald-400'
              }
            />
          }
        >
          {statusIcon}
        </TooltipTrigger>
        <TooltipContent>{toggleLabel}</TooltipContent>
      </Tooltip>

      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              variant='ghost'
              size='icon-sm'
              onClick={() => {
                setCurrentRow(apiKey)
                setOpen('update')
              }}
              aria-label={t('Edit')}
            />
          }
        >
          <Edit />
        </TooltipTrigger>
        <TooltipContent>{t('Edit')}</TooltipContent>
      </Tooltip>

      {/* 纯图标形态发现性差（用户反馈找不到），改为直接可见的中文文案按钮 */}
      <Button
        variant='ghost'
        size='sm'
        onClick={() => {
          setCurrentRow(apiKey)
          setOpen('access-key')
        }}
        className='text-muted-foreground hover:text-foreground h-7 gap-1.5 px-2 text-xs'
      >
        <KeyRound className='size-3.5' />
        {t('Ark AK/SK')}
      </Button>

      <DataTableRowActionMenu
        ariaLabel={t('Open menu')}
        contentClassName='w-[200px]'
        modal={false}
      >
        <DropdownMenuItem
          disabled={isRealKeyLoading}
          onClick={async () => {
            const realKey = await resolveRealKey(apiKey.id)
            if (!realKey) return
            const ok = await copyToClipboard(realKey)
            if (ok) toast.success(t('Copied'))
          }}
        >
          {t('Copy Key')}
          <DropdownMenuShortcut>
            <Copy size={16} />
          </DropdownMenuShortcut>
        </DropdownMenuItem>
        <DropdownMenuItem
          disabled={isRealKeyLoading}
          onClick={async () => {
            const realKey = await resolveRealKey(apiKey.id)
            if (!realKey) return
            const connStr = encodeChannelConnectionInfo(
              realKey,
              getServerAddress(status)
            )
            const ok = await copyToClipboard(connStr)
            if (ok) toast.success(t('Copied'))
          }}
        >
          {t('Copy Connection Info')}
          <DropdownMenuShortcut>
            <Link size={16} />
          </DropdownMenuShortcut>
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem
          disabled={isRealKeyLoading || isOpeningAstrLink}
          onClick={handleOpenAstrLink}
        >
          {t('AstrLink')}
          <DropdownMenuShortcut>
            <ExternalLink size={16} aria-hidden='true' />
          </DropdownMenuShortcut>
        </DropdownMenuItem>
        <DropdownMenuItem
          disabled={isRealKeyLoading}
          onClick={async () => {
            const realKey = await resolveRealKey(apiKey.id)
            if (!realKey) return
            setResolvedKey(realKey)
            setCurrentRow(apiKey)
            setOpen('cc-switch')
          }}
        >
          {t('CC Switch')}
          <DropdownMenuShortcut>
            <ArrowRightLeft size={16} />
          </DropdownMenuShortcut>
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem
          onClick={() => {
            setCurrentRow(apiKey)
            setOpen('delete')
          }}
          className='text-destructive focus:text-destructive'
        >
          {t('Delete')}
          <DropdownMenuShortcut>
            <Trash2 size={16} />
          </DropdownMenuShortcut>
        </DropdownMenuItem>
      </DataTableRowActionMenu>
    </div>
  )
}
