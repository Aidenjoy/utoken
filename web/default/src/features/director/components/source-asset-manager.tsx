import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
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
import { api } from '@/lib/api'

import {
  type SourceAsset,
  type VirtualAsset,
  deleteVirtualAsset,
  submitForReview,
  listVirtualAssets,
} from '../source-asset-api'

// 查看原件的审核记录，主动提交审核或分别删除原件与虚拟素材。
export function SourceAssetManager(props: {
  asset: SourceAsset
  userId: number
  onClose: () => void
  onDeleted: () => void
  onSubmitted: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [deleting, setDeleting] = useState<'original' | VirtualAsset>()
  const copies = useQuery({
    queryKey: ['source-assets', props.userId, 'copies', props.asset.id],
    queryFn: ({ signal }) =>
      listVirtualAssets({ source_asset_id: props.asset.id }, signal),
    refetchInterval: (query) =>
      query.state.data?.assets.some((copy) => copy.status === 'pending')
        ? 15000
        : false,
  })
  const sync = useMutation({
    mutationFn: () => submitForReview({ source_asset_id: props.asset.id }),
    onSuccess: () => props.onSubmitted(),
    onError: (error) => toast.error(error.message),
  })
  const remove = useMutation({
    mutationFn: async (item: 'original' | VirtualAsset) => {
      if (item !== 'original') return deleteVirtualAsset(item.id)
      const { data } = await api.delete<{ success: boolean }>(
        `/pg/source-assets/${props.asset.id}`,
        { skipErrorHandler: true, skipBusinessError: true }
      )
      if (data?.success !== true) throw new Error(t('Operation failed'))
    },
    onError: () => toast.error(t('Operation failed')),
    onSuccess: (_, item) => {
      toast.success(t('Deleted successfully'))
      if (item === 'original') {
        props.onDeleted()
        return
      }
      setDeleting(undefined)
      void copies.refetch()
      void client.invalidateQueries({
        queryKey: ['source-assets', props.userId, 'virtual'],
      })
    },
  })
  const canSubmit = copies.isSuccess && !copies.data.already_submitted
  const busy = sync.isPending || remove.isPending
  const statuses: Record<string, string> = {
    active: t('Approved'),
    failed: t('Failed'),
    pending: t('Under review'),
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
            · {t('Status')}{' '}
            {props.asset.status === 'active' ? t('Active') : t('Not available')}
          </DialogDescription>
        </DialogHeader>
        {deleting ? (
          <>
            <p className='wrap-anywhere'>
              {deleting === 'original'
                ? t(
                    'Remove this original from your library? Virtual assets will be kept.'
                  )
                : t(
                    'Delete virtual asset {{id}}? Its reference may stop working. Originals will be kept.',
                    {
                      id: deleting.asset_id || deleting.name,
                    }
                  )}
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
            {copies.isPending && <p role='status'>{t('Loading...')}</p>}
            {copies.isError && (
              <div role='alert' className='flex items-center justify-between'>
                {t('Failed to load assets')}
                <Button variant='outline' onClick={() => void copies.refetch()}>
                  {t('Retry')}
                </Button>
              </div>
            )}
            {canSubmit && (
              <p className='text-muted-foreground text-sm'>
                {t(
                  'Submit this original for review to use it as a virtual asset.'
                )}
              </p>
            )}
            {copies.data?.assets.map((copy) => (
              <div
                key={copy.id}
                className='flex items-center gap-2 border-t pt-2'
              >
                <div className='min-w-0 flex-1'>
                  <div className='truncate'>
                    {copy.name || t('Virtual Human Library')}
                  </div>
                  <p
                    className='text-muted-foreground truncate text-xs'
                    title={copy.asset_id}
                  >
                    {copy.asset_id}
                  </p>
                </div>
                <span>{statuses[copy.status] ?? t('Not available')}</span>
                {copy.status === 'active' && copy.asset_id && (
                  <CopyButton
                    value={`asset://${copy.asset_id}`}
                    tooltip={t('Copy asset reference')}
                  />
                )}
                <Button
                  variant='ghost'
                  size='icon'
                  aria-label={t('Delete virtual asset')}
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
              {canSubmit ? (
                <Button disabled={busy} onClick={() => sync.mutate()}>
                  {sync.isPending ? t('Submitting...') : t('Submit for review')}
                </Button>
              ) : (
                <Button
                  variant='outline'
                  disabled={busy}
                  onClick={props.onClose}
                >
                  {t('Close')}
                </Button>
              )}
            </DialogFooter>
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}
