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
import { Loader2 } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

import {
  getChannelBoundTokens,
  rebindChannelTokens,
  type ChannelBoundToken,
  type ChannelRebindCandidate,
} from '../../api'

interface ChannelOfflineGuardDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  channelIds: number[]
  channelNames: string[]
  action: 'disable' | 'delete'
  // 原始下线/删除动作：无绑定密钥时直接执行，有绑定密钥时由管理员确认后执行
  onProceed: () => void
}

/**
 * 渠道下线/删除守卫：B 端 Key 硬锁渠道，渠道下线会让绑定其上的 Key 全部报错。
 * 先查询受影响的绑定密钥，无影响直接放行；有影响则展示清单，并允许管理员
 * 选择替代渠道批量改派后再下线，或明确确认后直接下线。
 */
export function ChannelOfflineGuardDialog({
  open,
  onOpenChange,
  channelIds,
  channelNames,
  action,
  onProceed,
}: ChannelOfflineGuardDialogProps) {
  const { t } = useTranslation()
  const [loading, setLoading] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [tokens, setTokens] = useState<ChannelBoundToken[]>([])
  const [candidates, setCandidates] = useState<ChannelRebindCandidate[]>([])
  const [targetId, setTargetId] = useState<number | null>(null)

  // 回调走 ref，避免父组件每次渲染传入新函数导致影响评估重复请求
  const proceedRef = useRef(onProceed)
  proceedRef.current = onProceed
  const openChangeRef = useRef(onOpenChange)
  openChangeRef.current = onOpenChange

  const idsKey = channelIds.join(',')
  useEffect(() => {
    if (!open || idsKey === '') return
    const ids = idsKey.split(',').map(Number)
    let cancelled = false
    setLoading(true)
    setTokens([])
    setCandidates([])
    setTargetId(null)
    void getChannelBoundTokens(ids)
      .then((res) => {
        if (cancelled) return
        if (!res.success || !res.data) {
          toast.error(res.message || t('Failed to load bound API keys'))
          openChangeRef.current(false)
          return
        }
        if (res.data.total === 0) {
          openChangeRef.current(false)
          proceedRef.current()
          return
        }
        setTokens(res.data.tokens)
        setCandidates(res.data.candidates)
      })
      .catch(() => {
        if (cancelled) return
        toast.error(t('Failed to load bound API keys'))
        openChangeRef.current(false)
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [open, idsKey, t])

  const handleRebindAndProceed = async () => {
    if (!targetId) return
    setSubmitting(true)
    try {
      const res = await rebindChannelTokens(channelIds, targetId)
      if (!res.success || !res.data) {
        toast.error(res.message || t('Failed to rebind API keys'))
        return
      }
      const { rebound, failed } = res.data
      if (rebound > 0) {
        toast.success(
          t('{{count}} key(s) rebound to the replacement channel', {
            count: rebound,
          })
        )
      }
      if (failed.length > 0) {
        toast.warning(
          t(
            '{{count}} key(s) could not be rebound and remain bound to the offline channel',
            { count: failed.length }
          ),
          {
            description: failed
              .slice(0, 3)
              .map((f) => `${f.name}: ${f.reason}`)
              .join('\n'),
          }
        )
      }
      onOpenChange(false)
      onProceed()
    } catch {
      toast.error(t('Failed to rebind API keys'))
    } finally {
      setSubmitting(false)
    }
  }

  const multi = channelIds.length > 1
  let title: string
  if (action === 'delete') {
    title = multi ? t('Delete Channels?') : t('Delete Channel')
  } else {
    title = multi ? t('Disable Channels') : t('Disable Channel')
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={title}
      description={
        <>
          {channelNames.length === 1
            ? t(
                'Channel "{{name}}" has {{count}} bound API key(s). After it goes offline, these keys will stop working.',
                { name: channelNames[0], count: tokens.length }
              )
            : t(
                'The selected {{channels}} channel(s) have {{count}} bound API key(s). After they go offline, these keys will stop working.',
                { channels: channelIds.length, count: tokens.length }
              )}
          {action === 'delete' && <> {t('This action cannot be undone.')}</>}
        </>
      }
      contentHeight='auto'
      bodyClassName='space-y-4'
      footer={
        <>
          <Button
            variant='outline'
            onClick={() => onOpenChange(false)}
            disabled={submitting}
          >
            {t('Cancel')}
          </Button>
          <Button
            variant={action === 'delete' ? 'destructive' : 'outline'}
            disabled={loading || submitting}
            onClick={() => {
              onOpenChange(false)
              onProceed()
            }}
          >
            {t('Continue without rebinding')}
          </Button>
          <Button
            disabled={loading || submitting || !targetId}
            onClick={() => void handleRebindAndProceed()}
          >
            {submitting && <Loader2 className='size-4 animate-spin' />}
            {t('Rebind and continue')}
          </Button>
        </>
      }
    >
      {loading ? (
        <div className='flex items-center justify-center gap-2 py-8'>
          <Loader2 className='size-4 animate-spin' />
          <span className='text-muted-foreground text-sm'>
            {t('Loading...')}
          </span>
        </div>
      ) : (
        <>
          <div className='space-y-2'>
            <p className='text-sm font-medium'>{t('Bound API Keys')}</p>
            <div className='max-h-[240px] space-y-1 overflow-y-auto rounded-md border p-2'>
              {tokens.map((token) => (
                <div
                  key={token.id}
                  className='flex items-center justify-between gap-2 text-xs'
                >
                  <div className='min-w-0'>
                    <span className='font-medium'>{token.name}</span>
                    <span className='text-muted-foreground ml-2 font-mono'>
                      sk-{token.key}
                    </span>
                  </div>
                  <div className='text-muted-foreground shrink-0'>
                    {token.username && (
                      <span>
                        #{token.user_id} {token.username}
                      </span>
                    )}
                    {token.video_model && (
                      <span className='ml-2 font-mono'>
                        {token.video_model}
                      </span>
                    )}
                  </div>
                </div>
              ))}
            </div>
          </div>
          <div className='space-y-2'>
            <p className='text-sm font-medium'>
              {t('Select a replacement channel')}
            </p>
            {candidates.length === 0 ? (
              <p className='text-muted-foreground text-xs'>
                {t('No replacement channel available')}
              </p>
            ) : (
              <Select
                value={targetId ? String(targetId) : ''}
                onValueChange={(v) => setTargetId(Number(v))}
                disabled={submitting}
              >
                <SelectTrigger className='w-full'>
                  <SelectValue
                    placeholder={t('Select a replacement channel')}
                  />
                </SelectTrigger>
                <SelectContent>
                  {candidates.map((c) => (
                    <SelectItem key={c.id} value={String(c.id)}>
                      {c.name} (#{c.id})
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          </div>
        </>
      )}
    </Dialog>
  )
}
