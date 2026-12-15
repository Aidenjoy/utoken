import { zodResolver } from '@hookform/resolvers/zod'
import { Ban, Bookmark, Flag, Heart, UserCheck, UserPlus } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { Textarea } from '@/components/ui/textarea'

import { useChange } from './lib/api'
import { response } from './lib/schema'
import type { Creator, Subject, Work } from './lib/types'

export function CaseAction(props: {
  target: Subject
  id?: string
  user?: number
  appeal?: boolean
}) {
  const { t } = useTranslation()
  const [active, open] = useState(false)
  const mutation = useChange()
  const form = useForm({ resolver: zodResolver(response) })
  const title = props.appeal ? t('Appeal decision') : t('Report')
  return (
    <>
      <Button size='sm' variant='ghost' onClick={() => open(true)}>
        <Flag />
        {title}
      </Button>
      <Dialog open={active} onOpenChange={open}>
        <DialogContent>
          <DialogTitle>{title}</DialogTitle>
          <form
            className='space-y-3'
            onSubmit={form.handleSubmit(({ Body }) =>
              mutation.mutate(
                {
                  action: props.appeal ? 'appeal' : 'report',
                  body: {
                    Target: props.target,
                    ID: props.id,
                    UserID: props.user,
                    Body,
                  },
                },
                {
                  onSuccess: () => {
                    open(false)
                    form.reset()
                    toast.success(t('Sent to the moderation team'))
                  },
                }
              )
            )}
          >
            <label className='grid gap-2'>
              {t('Explain what happened')}
              <Textarea
                required
                maxLength={1000}
                rows={4}
                {...form.register('Body')}
              />
            </label>
            {form.formState.errors.Body && (
              <p role='alert'>{t('Enter a reason')}</p>
            )}
            <Button type='submit' disabled={mutation.isPending}>
              {t('Submit')}
            </Button>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}

export function Follow(props: {
  creator: Creator
  afterBlock?: () => void
  onlyBlock?: boolean
}) {
  const { t } = useTranslation()
  const creator = props.creator
  const mutation = useChange()
  return (
    <div className='flex flex-wrap gap-2'>
      {!props.onlyBlock && !creator.Blocked && (
        <Button
          variant={creator.Followed ? 'outline' : 'default'}
          size='sm'
          disabled={mutation.isPending}
          onClick={() =>
            mutation.mutate({
              action: 'follow',
              body: { UserID: creator.UserID, Active: !creator.Followed },
            })
          }
        >
          {creator.Followed ? <UserCheck /> : <UserPlus />}
          {creator.Followed ? t('Unfollow') : t('Follow')}
        </Button>
      )}
      <Button
        size='sm'
        variant='ghost'
        disabled={mutation.isPending}
        onClick={() => {
          if (
            !creator.Blocked &&
            !window.confirm(
              [
                t(
                  'Block this creator? You will no longer see each other’s content.'
                ),
                t(
                  'In contests with a withdrawal rule, blocking an assigned judge before reviews close permanently withdraws entries they have not scored.'
                ),
              ].join('\n')
            )
          ) {
            return
          }
          mutation.mutate(
            {
              action: 'block',
              body: { UserID: creator.UserID, Active: !creator.Blocked },
            },
            { onSuccess: () => props.afterBlock?.() }
          )
        }}
      >
        <Ban />
        {creator.Blocked ? t('Unblock') : t('Block creator')}
      </Button>
    </div>
  )
}

export function WorkActions({ work, own }: { work: Work; own: boolean }) {
  const { t } = useTranslation()
  const mutation = useChange()
  return (
    <div className='flex flex-wrap items-center gap-2'>
      {!own && (
        <Button
          variant={work.Liked ? 'default' : 'outline'}
          aria-pressed={work.Liked}
          disabled={mutation.isPending}
          onClick={() =>
            mutation.mutate({
              action: 'like',
              body: { ID: work.ID, Active: !work.Liked },
            })
          }
        >
          <Heart fill={work.Liked ? 'currentColor' : 'none'} />
          {work.Liked ? t('Unlike') : t('Like')} · {work.Likes}
        </Button>
      )}
      <Button
        variant={work.Saved ? 'default' : 'outline'}
        aria-pressed={work.Saved}
        disabled={mutation.isPending}
        onClick={() =>
          mutation.mutate({
            action: 'savepoint',
            body: { ID: work.ID, Active: !work.Saved },
          })
        }
      >
        <Bookmark fill={work.Saved ? 'currentColor' : 'none'} />
        {work.Saved ? t('Remove bookmark') : t('Bookmark')} · {work.Saves}
      </Button>
      {!own && <CaseAction target='work' id={work.ID} />}
    </div>
  )
}
