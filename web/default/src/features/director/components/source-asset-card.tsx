import { ExternalLink, FileQuestion, Music2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { CopyButton } from '@/components/copy-button'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ZoomableImage } from '@/components/zoomable-image'
import { isHttpUrl } from '@/lib/content-format'
import dayjs from '@/lib/dayjs'

// 登录用户的原始文件。status 是原件状态，与各个渠道的审核结果独立。
export interface SourceAsset {
  id: number
  ref_id: string
  name: string
  source_url: string
  asset_type: 'Image' | 'Video' | 'Audio'
  file_size: number
  status: string
  created_at: number
}

// 按文件大小选择单位；通过 URL 登记的素材可能没有字节数。
function formatSize(bytes: number) {
  if (!bytes) return '—'
  if (bytes < 1024) return `${bytes} B`
  if (bytes < 1024 ** 2) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 ** 2).toFixed(1)} MB`
}

// 在卡片内直接预览原件；复制链接与复制素材引用分别用于普通 URL 和素材协议。
export function SourceAssetCard(props: {
  asset: SourceAsset
  onManage: (asset: SourceAsset) => void
}) {
  const { t } = useTranslation()
  const asset = props.asset
  const labels = { Image: t('Image'), Video: t('Video'), Audio: t('Audio') }
  const url = isHttpUrl(asset.source_url) ? asset.source_url : ''
  const ref = asset.ref_id || `yun-${asset.id}`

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
      </div>
      <div className='flex flex-1 flex-col gap-1.5 px-3 pt-3 pb-2'>
        <div className='truncate text-sm font-medium' title={asset.name}>
          {asset.name || ref}
        </div>
        <div className='text-muted-foreground flex justify-between gap-2 text-xs tabular-nums'>
          <span>{dayjs.unix(asset.created_at).format('YYYY-MM-DD HH:mm')}</span>
          <span>{formatSize(asset.file_size)}</span>
        </div>
        <div className='flex items-center gap-1'>
          <code className='text-muted-foreground truncate text-xs' title={ref}>
            {ref}
          </code>
          <CopyButton
            value={`asset://${ref}`}
            tooltip={t('Copy asset reference')}
            className='size-6'
            iconClassName='size-3.5'
          />
        </div>
      </div>
      <div className='flex items-center gap-1 border-t px-2 py-1.5'>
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
          className='ms-auto'
          variant='ghost'
          size='sm'
          onClick={() => props.onManage(asset)}
        >
          {t('Manage')}
        </Button>
      </div>
    </li>
  )
}
