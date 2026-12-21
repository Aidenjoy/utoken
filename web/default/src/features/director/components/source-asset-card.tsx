import { ExternalLink, FileQuestion, Music2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ZoomableImage } from '@/components/zoomable-image'
import { isHttpUrl } from '@/lib/content-format'
import dayjs from '@/lib/dayjs'

import type { SourceAsset, VirtualAsset } from '../source-asset-api'

export const ASSET_GRID =
  'grid grid-cols-[repeat(auto-fill,minmax(min(100%,15rem),1fr))] gap-4'

// 按文件大小选择单位；通过 URL 登记的素材可能没有字节数。
function formatSize(bytes: number) {
  if (!bytes) return '—'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 ** 2) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 ** 2).toFixed(1)} MB`
}

// 审核状态与凭据可用性独立，已换渠道的通过记录也不能直接用于生成。
export function ReviewStatus(props: { asset: VirtualAsset }) {
  const { t } = useTranslation()
  if (!props.asset.usable) return t('Unavailable on the current channel')
  switch (props.asset.status) {
    case 'active':
      return t('Approved')
    case 'pending':
      return t('Under review')
    case 'failed':
      return t('Failed')
    default:
      return t('Not available')
  }
}

// 原件复制本地引用，虚拟素材仅在当前凭证下审核通过后允许复制引用。
export function SourceAssetCard(props: {
  asset: SourceAsset | VirtualAsset
  onAction: () => void
}) {
  const { t } = useTranslation()
  const asset = props.asset
  const labels = { Image: t('Image'), Video: t('Video'), Audio: t('Audio') }
  const virtual = 'asset_id' in asset
  const url = isHttpUrl(asset.source_url) ? asset.source_url : ''
  const ref = virtual ? asset.asset_id : asset.ref_id || `yun-${asset.id}`
  const canCopy = !virtual || (asset.usable && asset.status === 'active')

  return (
    <li className='bg-card text-card-foreground flex min-w-0 flex-col overflow-hidden rounded-xl border transition-shadow hover:shadow-md'>
      <div className='bg-muted relative flex aspect-[16/10] items-center justify-center overflow-hidden'>
        {!url && (
          <FileQuestion
            aria-label={t('Not available')}
            className='text-muted-foreground size-8'
          />
        )}
        {url && asset.asset_type === 'Image' && (
          <ZoomableImage
            src={url}
            alt={asset.name}
            className='size-full'
            referrerPolicy='no-referrer'
          />
        )}
        {url && asset.asset_type === 'Video' && (
          <video
            src={url}
            controls
            playsInline
            preload='metadata'
            aria-label={asset.name}
            className='size-full object-contain'
          />
        )}
        {url && asset.asset_type === 'Audio' && (
          <div className='flex w-full flex-col items-center gap-4 px-3'>
            <Music2 aria-hidden className='text-muted-foreground size-8' />
            <audio
              src={url}
              controls
              preload='none'
              aria-label={asset.name}
              className='h-9 w-full'
            />
          </div>
        )}
        <Badge className='pointer-events-none absolute start-2 top-2'>
          {labels[asset.asset_type] ?? t('File')}
        </Badge>
        {virtual && (
          <Badge
            className='pointer-events-none absolute end-2 top-2 h-auto max-w-2/3 text-end whitespace-normal'
            variant={asset.status === 'failed' ? 'destructive' : 'secondary'}
          >
            <ReviewStatus asset={asset} />
          </Badge>
        )}
      </div>
      <div className='flex flex-1 flex-col gap-1.5 px-3 pt-3 pb-2'>
        <div className='truncate text-sm font-medium' title={asset.name}>
          {asset.name || ref}
        </div>
        <div className='text-muted-foreground flex justify-between gap-2 text-xs tabular-nums'>
          <span>{dayjs.unix(asset.created_at).format('YYYY-MM-DD HH:mm')}</span>
          {!virtual && <span>{formatSize(asset.file_size)}</span>}
        </div>
        <div className='flex items-center gap-1'>
          <code className='text-muted-foreground truncate text-xs' title={ref}>
            {ref}
          </code>
          {ref && canCopy && (
            <CopyButton
              value={`asset://${ref}`}
              tooltip={t('Copy asset reference')}
              className='size-6'
              iconClassName='size-3.5'
            />
          )}
        </div>
      </div>
      <div className='flex flex-wrap items-center gap-1 border-t px-2 py-1.5'>
        {url && (
          <>
            <CopyButton value={url} tooltip={t('Copy link')} size='sm'>
              {t('Copy link')}
            </CopyButton>
            <Button
              size='icon-sm'
              variant='ghost'
              aria-label={t('Open in new tab')}
              title={t('Open in new tab')}
              render={<a href={url} target='_blank' rel='noreferrer' />}
            >
              <ExternalLink aria-hidden />
            </Button>
          </>
        )}
        <Button
          className={virtual ? 'text-destructive ms-auto' : 'ms-auto'}
          variant='ghost'
          size='sm'
          onClick={props.onAction}
        >
          {virtual ? t('Delete') : t('Manage & review')}
        </Button>
      </div>
    </li>
  )
}
