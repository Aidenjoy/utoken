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
import { useQuery } from '@tanstack/react-query'
import { Check, Copy, Loader2, TriangleAlert } from 'lucide-react'
import { useState, useCallback } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { BadgeCell } from '@/components/data-table'
import { MaskedValueTrigger } from '@/components/masked-value-display'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { getAssetProviders } from '@/features/playground/api'
import { copyToClipboard } from '@/lib/copy-to-clipboard'

import { updateApiKeyChannel } from '../api'
import { ERROR_MESSAGES } from '../constants'
import type { ApiKey } from '../types'
import { useApiKeys } from './api-keys-provider'

export function ApiKeyCell({ apiKey }: { apiKey: ApiKey }) {
  const { t } = useTranslation()
  const {
    resolveRealKey,
    resolvedKeys,
    loadingKeys,
    copiedKeyId,
    markKeyCopied,
  } = useApiKeys()
  const [popoverOpen, setPopoverOpen] = useState(false)

  const isLoading = !!loadingKeys[apiKey.id]
  const resolvedFullKey = resolvedKeys[apiKey.id]
  const isCopied = copiedKeyId === apiKey.id
  const maskedKey = `sk-${apiKey.key}`

  const handlePopoverOpen = useCallback(
    (open: boolean) => {
      setPopoverOpen(open)
      if (open && !resolvedFullKey) {
        resolveRealKey(apiKey.id)
      }
    },
    [resolvedFullKey, resolveRealKey, apiKey.id]
  )

  const handleCopy = useCallback(async () => {
    const realKey = resolvedFullKey || (await resolveRealKey(apiKey.id))
    if (!realKey) return

    const ok = await copyToClipboard(realKey)
    if (ok) markKeyCopied(apiKey.id)
  }, [resolvedFullKey, resolveRealKey, apiKey.id, markKeyCopied])

  let copyIcon = <Copy className='size-3.5' />
  let copyTooltip = t('Copy API key')
  if (isLoading) {
    copyIcon = <Loader2 className='size-3.5 animate-spin' />
    copyTooltip = t('Loading...')
  } else if (isCopied) {
    copyIcon = <Check className='size-3.5 text-green-600' />
    copyTooltip = t('Copied!')
  }

  return (
    <div className='flex max-w-full min-w-0 items-center'>
      <Popover open={popoverOpen} onOpenChange={handlePopoverOpen}>
        <PopoverTrigger render={<MaskedValueTrigger />}>
          <span className='truncate'>{maskedKey}</span>
        </PopoverTrigger>
        <PopoverContent
          className='w-auto max-w-[min(90vw,28rem)]'
          align='start'
        >
          <div className='space-y-2'>
            <p className='text-muted-foreground text-xs'>{t('Full API Key')}</p>
            {isLoading ? (
              <div className='flex items-center gap-2 py-2'>
                <Loader2 className='size-3.5 animate-spin' />
                <span className='text-muted-foreground text-xs'>
                  {t('Loading...')}
                </span>
              </div>
            ) : (
              <input
                readOnly
                value={resolvedFullKey || maskedKey}
                autoFocus
                onFocus={(e) => e.target.select()}
                className='bg-muted/50 w-full min-w-[280px] rounded-md border px-3 py-2 font-mono text-xs outline-none'
              />
            )}
          </div>
        </PopoverContent>
      </Popover>
      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              variant='ghost'
              size='icon'
              className='size-7 shrink-0'
              onClick={handleCopy}
              disabled={isLoading}
            />
          }
        >
          {copyIcon}
        </TooltipTrigger>
        <TooltipContent>{copyTooltip}</TooltipContent>
      </Tooltip>
    </div>
  )
}

export function ApiKeyTypeCell({ apiKey }: { apiKey: ApiKey }) {
  const { t } = useTranslation()
  const labels = {
    '': t('Legacy Key'),
    language: t('Language Model'),
    image: t('Image Model'),
    video: t('Video Model'),
  }

  return (
    <StatusBadge
      label={labels[apiKey.key_type || '']}
      variant='neutral'
      copyable={false}
      className='-ml-1.5'
    />
  )
}

export function VideoKeyConfigCell({ apiKey }: { apiKey: ApiKey }) {
  const { t } = useTranslation()

  if (apiKey.key_type !== 'video') {
    return <span className='text-muted-foreground text-xs'>-</span>
  }

  // 渠道型视频 Key（超管按渠道创建）：模型跟随绑定渠道，不锁 4K 档位。
  if (!apiKey.video_model) {
    return (
      <StatusBadge
        label={t('Follows bound channel')}
        variant='neutral'
        copyable={false}
        className='-ml-1.5'
      />
    )
  }

  const model = apiKey.video_model
  const quality = apiKey.video_4k ? '4K' : t('Standard')

  // 模型名过长截断时，悬停展示完整模型名与分辨率档位
  return (
    <Tooltip>
      <TooltipTrigger
        render={<div className='flex min-w-0 items-center gap-2' />}
      >
        <span className='min-w-0 truncate font-mono text-xs'>{model}</span>
        <StatusBadge
          label={quality}
          variant={apiKey.video_4k ? 'info' : 'neutral'}
          copyable={false}
          className='shrink-0'
        />
      </TooltipTrigger>
      <TooltipContent side='top' className='max-w-xs break-all'>
        {model} · {quality}
      </TooltipContent>
    </Tooltip>
  )
}

type ApiKeyRestrictionProps = {
  apiKey: ApiKey
  detailsTrigger?: 'hover' | 'click'
}

export function ModelLimitsCell(props: ApiKeyRestrictionProps) {
  const { t } = useTranslation()
  const models = props.apiKey.model_limits_enabled
    ? (props.apiKey.model_limits || '').split(',').filter(Boolean)
    : []

  return (
    <ApiKeyRestrictionCell
      items={models}
      label={t('{{count}} models', { count: models.length })}
      title={t('Models')}
      emptyLabel={t('Unlimited')}
      detailsTrigger={props.detailsTrigger}
    />
  )
}

export function IpRestrictionsCell(props: ApiKeyRestrictionProps) {
  const { t } = useTranslation()
  const ips = (props.apiKey.allow_ips || '')
    .split('\n')
    .map((ip) => ip.trim())
    .filter(Boolean)

  return (
    <ApiKeyRestrictionCell
      items={ips}
      label={t('{{count}} IP(s)', { count: ips.length })}
      title={t('IP Restriction')}
      emptyLabel={t('No restriction')}
      detailsTrigger={props.detailsTrigger}
    />
  )
}

function ApiKeyRestrictionCell(props: {
  items: string[]
  label: string
  title: string
  emptyLabel: string
  detailsTrigger?: 'hover' | 'click'
}) {
  if (!props.items.length) {
    if (props.detailsTrigger === 'click') {
      return (
        <span className='inline-flex items-center gap-1.5 text-xs'>
          <span className='text-muted-foreground'>{props.title}</span>
          <span>{props.emptyLabel}</span>
        </span>
      )
    }
    return (
      <StatusBadge
        label={props.emptyLabel}
        variant='neutral'
        copyable={false}
        className='-ml-1.5'
      />
    )
  }

  const details = (
    <div className='max-h-[200px] space-y-1 overflow-y-auto text-xs'>
      {props.items.map((item) => (
        <div key={item} className='font-mono break-all'>
          {item}
        </div>
      ))}
    </div>
  )

  if (props.detailsTrigger === 'click') {
    return (
      <Popover>
        <PopoverTrigger
          render={
            <Button
              variant='ghost'
              size='sm'
              aria-label={`${props.title}: ${props.label}`}
              className='h-7 max-w-full justify-start px-0 text-xs font-normal underline decoration-dotted underline-offset-4'
            />
          }
        >
          {props.label}
        </PopoverTrigger>
        <PopoverContent align='start' className='max-w-[calc(100vw-2rem)]'>
          <PopoverTitle>{props.title}</PopoverTitle>
          {details}
        </PopoverContent>
      </Popover>
    )
  }

  return (
    <Tooltip>
      <TooltipTrigger render={<BadgeCell />}>
        <StatusBadge label={props.label} variant='neutral' copyable={false} />
      </TooltipTrigger>
      <TooltipContent side='top' className='max-w-xs'>
        {details}
      </TooltipContent>
    </Tooltip>
  )
}

export function ChannelBindingCell({ apiKey }: { apiKey: ApiKey }) {
  const { t } = useTranslation()
  const { triggerRefresh, canManage } = useApiKeys()
  const [saving, setSaving] = useState(false)
  const { data: assetProviders } = useQuery({
    queryKey: ['asset-providers'],
    queryFn: getAssetProviders,
    staleTime: 0,
  })

  const boundId = apiKey.channel_id ?? 0
  // 渠道状态非启用（含 0=渠道行已删除）时标记受影响密钥，兜底 auto_ban 等自动禁用场景
  const channelOffline =
    boundId > 0 &&
    apiKey.channel_status !== undefined &&
    apiKey.channel_status !== 1
  const providers = assetProviders ?? []
  const boundInList = providers.some((p) => p.id === boundId)

  const handleChange = useCallback(
    async (channelId: number) => {
      if (!canManage || channelId === (apiKey.channel_id ?? 0)) return
      setSaving(true)
      try {
        const res = await updateApiKeyChannel(apiKey.id, channelId)
        if (res.success) {
          triggerRefresh()
        } else {
          toast.error(res.message || t(ERROR_MESSAGES.UNEXPECTED))
        }
      } catch {
        toast.error(t(ERROR_MESSAGES.UNEXPECTED))
      } finally {
        setSaving(false)
      }
    },
    [apiKey.id, apiKey.channel_id, canManage, triggerRefresh, t]
  )

  return (
    <div className='flex flex-col gap-1'>
      <Select
        value={String(boundId)}
        onValueChange={(v) => void handleChange(Number(v))}
        disabled={saving || !canManage}
      >
        <SelectTrigger className='h-8 w-[150px] text-xs'>
          <SelectValue placeholder={t('Not bound')} />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value='0'>{t('Not bound')}</SelectItem>
          {/* 已下线/删除的渠道不在候选列表里，补一项保证当前绑定可回显 */}
          {boundId > 0 && !boundInList && (
            <SelectItem value={String(boundId)}>
              {apiKey.channel_name || t('Channel')} (#{boundId})
            </SelectItem>
          )}
          {providers.map((p) => (
            <SelectItem key={p.id} value={String(p.id)}>
              {p.name} (#{p.id})
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {channelOffline && (
        <Tooltip>
          <TooltipTrigger render={<span className='w-fit' />}>
            <StatusBadge
              label={t('Channel offline')}
              variant='warning'
              icon={TriangleAlert}
              copyable={false}
            />
          </TooltipTrigger>
          <TooltipContent className='max-w-xs'>
            {t(
              'The bound channel is offline or deleted. Rebind this key to a working channel.'
            )}
          </TooltipContent>
        </Tooltip>
      )}
    </div>
  )
}
