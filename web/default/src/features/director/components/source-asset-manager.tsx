import { useMutation, useQuery } from '@tanstack/react-query'
import { Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { CopyButton } from '@/components/copy-button'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { api } from '@/lib/api'

import type { SourceAsset } from './source-asset-card'

// 副本的数据库 ID 用于删除，渠道返回的 asset_id 只用于复制引用。
interface ChannelCopy {
  id: number
  channel_id: number
  asset_id: string
  status: string
}

interface AssetProvider {
  id: number
  name: string
}

// 保留原有渠道管理能力。只有显式选择渠道并点击同步才提交原件。
export function SourceAssetManager(props: {
  asset: SourceAsset
  userId: number
  onClose: () => void
  onDeleted: () => void
}) {
  const { t } = useTranslation()
  const [channel, setChannel] = useState<number | null>(null)
  const [deleting, setDeleting] = useState<'original' | ChannelCopy>()
  const providers = useQuery({
    queryKey: ['source-asset-providers', props.userId],
    queryFn: async () => {
      const { data } = await api.get<{ providers: AssetProvider[] }>(
        '/pg/assets/providers',
        { disableDuplicate: true }
      )
      if (!Array.isArray(data?.providers)) {
        throw new Error(t('Failed to load assets'))
      }
      return data.providers
    },
  })
  const copies = useQuery({
    queryKey: ['source-assets', props.userId, 'copies', props.asset.id],
    queryFn: async () => {
      const { data } = await api.get<{
        asset: SourceAsset
        channels: ChannelCopy[] | null
      }>(`/pg/source-assets/${props.asset.id}`, { disableDuplicate: true })
      if (data?.asset?.id !== props.asset.id) {
        throw new Error(t('Failed to load assets'))
      }
      return data.channels ?? []
    },
    refetchInterval: (query) =>
      query.state.data?.some((copy) => copy.status === 'pending')
        ? 15000
        : false,
  })
  const sync = useMutation({
    mutationFn: async (channelId: number) => {
      const { data } = await api.post<{ sync_tasks: { status: string }[] }>(
        '/pg/source-assets/sync',
        { source_asset_id: props.asset.id, channel_ids: [channelId] }
      )
      const task = data?.sync_tasks?.[0]
      if (!task || task.status === 'failed') {
        throw new Error(t('Operation failed'))
      }
    },
    onSuccess: () => {
      toast.success(t('Submitted'))
      void copies.refetch()
    },
    onError: () => toast.error(t('Operation failed')),
  })
  const remove = useMutation({
    mutationFn: async (item: 'original' | ChannelCopy) => {
      const { data } = await api.delete<{ success: boolean }>(
        item === 'original'
          ? `/pg/source-assets/${props.asset.id}`
          : `/pg/assets/${item.id}`
      )
      if (data?.success !== true) throw new Error(t('Operation failed'))
    },
    onSuccess: (_, item) => {
      toast.success(t('Deleted successfully'))
      if (item === 'original') {
        props.onDeleted()
        return
      }
      setDeleting(undefined)
      void copies.refetch()
    },
  })
  const options =
    providers.data?.map((item) => ({ value: item.id, label: item.name })) ?? []
  const busy = sync.isPending || remove.isPending
  const statuses: Record<string, string> = {
    active: t('Active'),
    failed: t('Failed'),
    pending: t('Processing'),
  }

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) props.onClose()
      }}
    >
      <DialogContent
        className='max-h-[85dvh] overflow-y-auto sm:max-w-md'
        showCloseButton={!busy}
      >
        <DialogHeader>
          <DialogTitle className='pe-6 leading-snug wrap-anywhere'>
            {props.asset.name}
          </DialogTitle>
          <DialogDescription className='wrap-anywhere'>
            #{props.asset.id} · {props.asset.ref_id || `yun-${props.asset.id}`}{' '}
            · {t('Status')} {statuses[props.asset.status] ?? props.asset.status}
          </DialogDescription>
        </DialogHeader>
        {deleting ? (
          <>
            <p className='wrap-anywhere'>
              {deleting === 'original'
                ? t(
                    'Remove this original from your library? Channel copies will be kept.'
                  )
                : t('Delete channel copy {{id}}? The original will be kept.', {
                    id: deleting.asset_id,
                  })}
            </p>
            <DialogFooter>
              <Button
                variant='outline'
                disabled={busy}
                onClick={() => setDeleting(undefined)}
              >
                {t('Cancel')}
              </Button>
              <Button
                variant='destructive'
                disabled={busy}
                onClick={() => remove.mutate(deleting)}
              >
                {t('Delete')}
              </Button>
            </DialogFooter>
          </>
        ) : (
          <>
            {(providers.isPending || copies.isPending) && (
              <p role='status'>{t('Loading...')}</p>
            )}
            {(providers.isError || copies.isError) && (
              <p role='alert'>{t('Failed to load assets')}</p>
            )}
            {options.length > 0 && (
              <div className='flex flex-wrap items-center gap-2'>
                <Select
                  items={options}
                  value={channel}
                  onValueChange={setChannel}
                  disabled={busy}
                >
                  <SelectTrigger
                    className='min-w-0 flex-1'
                    aria-label={t('Asset provider')}
                  >
                    <SelectValue placeholder={t('Asset provider')} />
                  </SelectTrigger>
                  <SelectContent>
                    {options.map((item) => (
                      <SelectItem key={item.value} value={item.value}>
                        {item.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Button
                  variant='outline'
                  disabled={busy || !channel}
                  onClick={() => {
                    if (channel) sync.mutate(channel)
                  }}
                >
                  {sync.isPending ? t('Syncing...') : t('Sync asset')}
                </Button>
              </div>
            )}
            {copies.data?.map((copy) => (
              <div
                key={copy.id}
                className='flex items-center gap-2 border-t pt-2'
              >
                <div className='min-w-0 flex-1'>
                  <div className='truncate'>
                    {options.find((item) => item.value === copy.channel_id)
                      ?.label ?? copy.channel_id}
                  </div>
                  <p
                    className='text-muted-foreground truncate text-xs'
                    title={copy.asset_id}
                  >
                    {copy.asset_id}
                  </p>
                </div>
                <span>{statuses[copy.status] ?? copy.status}</span>
                {copy.status === 'active' && (
                  <CopyButton
                    value={`asset://${copy.asset_id}`}
                    tooltip={t('Copy asset reference')}
                  />
                )}
                <Button
                  variant='ghost'
                  size='icon'
                  aria-label={t('Delete channel copy')}
                  disabled={busy}
                  onClick={() => setDeleting(copy)}
                >
                  <Trash2 aria-hidden />
                </Button>
              </div>
            ))}
            <DialogFooter>
              <Button
                variant='destructive'
                disabled={busy}
                onClick={() => setDeleting('original')}
              >
                {t('Delete original')}
              </Button>
              <Button variant='outline' disabled={busy} onClick={props.onClose}>
                {t('Close')}
              </Button>
            </DialogFooter>
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}
