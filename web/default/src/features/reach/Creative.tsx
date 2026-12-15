import { Bell, ChevronRight, Pin } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

import { track } from './api'
import {
  occurrenceKeys,
  safeImage,
  safeTarget,
  type Entry,
  type Placement,
} from './types'

// Render a small formatting vocabulary as text nodes. Markup and inline
// links are never parsed. Only the validated destination field is navigable.
export function RichText({ text }: { text: string }) {
  if (!text) return null
  const key = occurrenceKeys()
  return (
    <div className='space-y-1 text-sm leading-relaxed whitespace-pre-wrap'>
      {text.split('\n').map((line) => {
        const heading = line.startsWith('## ')
        const bullet = line.startsWith('- ')
        const body = line
          .replace(/^(?:##|-) /, '')
          .split(/\*\*([^*]+)\*\*/g)
          .map((s, k) => (k % 2 ? <strong key={key(s)}>{s}</strong> : s))
        if (heading) {
          return (
            <h2 key={key(line)} className='text-base font-semibold'>
              {body}
            </h2>
          )
        }
        if (bullet) {
          return (
            <ul key={key(line)} className='list-disc ps-5'>
              <li>{body}</li>
            </ul>
          )
        }
        return <p key={key(line)}>{line ? body : <br />}</p>
      })}
    </div>
  )
}

export function Destination(props: {
  target: string
  label: string
  preview?: boolean
  close?: () => void
}) {
  const { t } = useTranslation()
  if (!safeTarget(props.target)) return null
  return (
    <a
      className='bg-primary text-primary-foreground inline-flex max-w-full items-center gap-1 rounded-lg px-3 py-2 text-sm font-medium hover:opacity-90'
      href={props.preview ? undefined : props.target}
      onClick={props.close}
    >
      {props.label || t('View details')}
      <ChevronRight className='size-4 shrink-0' aria-hidden />
    </a>
  )
}

export function Creative(props: {
  item: Entry
  placement?: Placement
  close?: () => void
  mobile?: boolean
}) {
  const { item, placement } = props
  const s = item.Spec
  const popup = item.Kind === 'popup'
  const banner = item.Kind === 'banner'
  const { t } = useTranslation()
  const [read, setRead] = useState(false)
  const [saving, setSaving] = useState(false)
  const photo = safeImage(s.Image)
  const small = safeImage(s.MobileImage)
  const src = (props.mobile && small) || !photo ? s.MobileImage : s.Image
  const target = (
    <Destination
      target={s.Target}
      label={s.Button}
      close={props.close}
      preview={!placement}
    />
  )
  if (item.Kind === 'notice') {
    const service = ['maintenance', 'incident'].includes(s.Category)
    return (
      <details
        className={cn(
          'bg-muted/40 rounded-xl px-4 py-2 text-sm break-words',
          s.Importance === 'urgent' && 'bg-destructive/10',
          s.Importance === 'important' && 'bg-amber-500/10'
        )}
      >
        <summary className='cursor-pointer'>
          <span className='mr-2 inline-flex items-center gap-1 text-xs font-medium'>
            {s.Pinned ? (
              <Pin size={14} aria-hidden />
            ) : (
              <Bell size={14} aria-hidden />
            )}
            {service ? t('Service notice') : t('Announcement')}
            {s.Importance !== 'normal' && t(`Reach ${s.Importance}`)}
          </span>
          <span className='font-medium'>{s.Title}</span>
          {!(read || item.Read) && (
            <span className='text-primary ml-2 text-xs'>{t('Unread')}</span>
          )}
        </summary>
        <div className='space-y-3 pt-3'>
          <p>{s.Subtitle}</p>
          <RichText text={s.Body} />
          <div className='flex flex-wrap items-center gap-2'>
            {target}
            {placement && !(read || item.Read) && (
              <Button
                size='sm'
                variant='outline'
                disabled={saving}
                onClick={async () => {
                  setSaving(true)
                  if (await track('read', item, placement)) setRead(true)
                  else toast.error(t('Request failed'))
                  setSaving(false)
                }}
              >
                {t('Mark as read')}
              </Button>
            )}
          </div>
        </div>
      </details>
    )
  }
  return (
    <article
      className={cn(
        'flex min-w-0 flex-col gap-3 overflow-hidden rounded-xl break-words',
        banner && 'from-indigo-500/10 to-violet-500/5 bg-gradient-to-r p-3',
        banner && !props.mobile && 'sm:flex-row sm:items-center sm:gap-5'
      )}
    >
      {(photo || small) && (
        <picture
          className={cn('shrink-0', banner && !props.mobile && 'sm:w-1/4')}
        >
          {small && props.mobile === undefined && (
            <source media='(max-width:639px)' srcSet={s.MobileImage} />
          )}
          <img
            className={cn(
              'w-full rounded-lg object-cover',
              popup ? 'max-h-64' : 'max-h-28'
            )}
            alt=''
            src={src}
          />
        </picture>
      )}
      <div className='min-w-0 flex-1 space-y-1'>
        <h2 className={cn('font-semibold', popup && 'text-lg')}>{s.Title}</h2>
        {s.Subtitle && (
          <p className='text-muted-foreground text-sm'>{s.Subtitle}</p>
        )}
        <RichText text={s.Body} />
      </div>
      <div className='flex shrink-0 flex-wrap items-center gap-2'>
        {target}
        {popup && placement && (
          <Button variant='outline' onClick={props.close}>
            {t('Close')}
          </Button>
        )}
      </div>
    </article>
  )
}
