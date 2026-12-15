import { Link } from '@tanstack/react-router'
import { ImageOff, Play, Star } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

import type { Creator, Work } from './lib/types'

const statuses: Record<string, string> = {
  draft: 'Draft',
  pending: 'Pending review',
  published: 'Published',
  rejected: 'Rejected',
  withdrawn: 'Withdrawn',
  removed: 'Taken down',
  deleted: 'Deleted',
  resolved: 'Resolved',
  dismissed: 'Dismissed',
}

export function Status({ state }: { state: string }) {
  const { t } = useTranslation()
  return (
    <Badge variant={state === 'published' ? 'default' : 'secondary'}>
      {t(statuses[state] || state)}
    </Badge>
  )
}

export function Timestamp({ at }: { at: number }) {
  if (!at) return null
  const date = new Date(at * 1000)
  return (
    <time
      className='text-muted-foreground text-xs'
      dateTime={date.toISOString()}
    >
      {date.toLocaleString(undefined, {
        dateStyle: 'medium',
        timeStyle: 'short',
      })}
    </time>
  )
}

export function Notice(props: {
  error?: boolean
  busy?: boolean
  retry?: () => void
  message?: string
}) {
  const { t } = useTranslation()
  let text = t('Nothing to show yet')
  if (props.error) text = t('Content unavailable or access restricted')
  if (props.busy) text = t('Loading...')
  return (
    <section
      role={props.error ? 'alert' : 'status'}
      className='text-muted-foreground grid place-items-center gap-3 rounded-xl border border-dashed px-4 py-12 text-center text-sm'
    >
      <p>{props.message ?? text}</p>
      {props.retry && (
        <Button size='sm' variant='outline' onClick={props.retry}>
          {t('Retry')}
        </Button>
      )}
    </section>
  )
}

export function Avatar({
  author,
  large,
  admin = false,
}: {
  author: Creator
  large?: boolean
  admin?: boolean
}) {
  const className = cn(
    'flex shrink-0 items-center justify-center rounded-full bg-indigo-100 font-semibold text-indigo-900',
    large ? 'size-20 text-2xl' : 'size-7 text-xs'
  )
  const avatarBase = admin
    ? '/api/operation/community/avatar/'
    : '/api/community/avatar/'
  if (
    author.Avatar?.startsWith(avatarBase) ||
    (admin && author.Avatar?.startsWith('/api/community/avatar/'))
  ) {
    return (
      <img
        className={cn(className, 'object-cover')}
        src={
          admin
            ? author.Avatar.replace('/api/community/avatar/', avatarBase)
            : author.Avatar
        }
        alt=''
        loading='lazy'
      />
    )
  }
  return (
    <span aria-hidden className={className}>
      {[...(author.Nickname || '')][0] || '✦'}
    </span>
  )
}

export function CreatorLink({ author }: { author: Creator }) {
  const { t } = useTranslation()
  return (
    <Link
      to='/community'
      search={{ creator: author.UserID }}
      className='hover:text-primary flex min-w-0 items-center gap-2 text-sm'
    >
      <Avatar author={author} />
      <span className='truncate'>{author.Nickname || t('Creator')}</span>
      {author.Honor && (
        <Star
          className='size-3 shrink-0 fill-amber-400 text-amber-500'
          aria-label={author.Honor}
        />
      )}
    </Link>
  )
}

// Do not reuse private source URLs as gallery URLs, even if the public copy fails.
export function WorkMedia({
  work,
  full = false,
  admin = false,
  previewCover = false,
}: {
  work: Work
  full?: boolean
  admin?: boolean
  previewCover?: boolean
}) {
  const { t } = useTranslation()
  const [broken, fail] = useState(false)
  const base = admin ? '/api/operation/community' : '/api/community'
  const cover = `${base}/cover/${work.ID}?v=${work.Revision}`
  const media = `${base}/media/${work.ID}?v=${work.Revision}`
  if (broken) {
    return (
      <span className='bg-muted text-muted-foreground grid aspect-[4/3] w-full place-content-center justify-items-center gap-2 text-xs'>
        <ImageOff />
        {t('Preview unavailable')}
      </span>
    )
  }
  if (full && work.Kind === 'video') {
    return (
      <video
        src={media}
        poster={cover}
        aria-label={work.Title}
        controls
        playsInline
        preload='metadata'
        onError={() => fail(true)}
        className='max-h-[72dvh] w-full rounded-xl bg-black'
      />
    )
  }
  return (
    <span className='bg-muted relative block w-full overflow-hidden rounded-xl'>
      <img
        src={full ? media : cover}
        loading={full || previewCover ? 'eager' : 'lazy'}
        decoding='async'
        alt={work.Title}
        onError={() => fail(true)}
        className={cn(
          'w-full',
          full || previewCover
            ? 'max-h-[72dvh] object-contain'
            : 'aspect-[4/3] object-cover motion-safe:transition-transform motion-safe:group-hover:scale-[1.035]'
        )}
      />
      {!full && !previewCover && work.Kind === 'video' && (
        <span className='absolute right-2 bottom-2 flex items-center gap-1 rounded-full bg-black/70 px-2 py-1 text-xs text-white'>
          <Play className='size-3' />
          {t('Video')}
        </span>
      )}
    </span>
  )
}
