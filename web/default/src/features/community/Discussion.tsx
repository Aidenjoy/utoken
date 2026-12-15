import { zodResolver } from '@hookform/resolvers/zod'
import { Link } from '@tanstack/react-router'
import { Reply, Send, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { Pager } from '@/features/notifications/Pager'

import { CaseAction } from './Interactions'
import { useChange, useCommunity } from './lib/api'
import { response } from './lib/schema'
import type { Comment, Page, Settings, Ticket, Work } from './lib/types'
import { CreatorLink, Notice, Status, Timestamp } from './Shared'

export function Discussion({ cfg, work }: { cfg: Settings; work?: Work }) {
  const { t } = useTranslation()
  const [page, go] = useState(0)
  const [replyID, setReply] = useState<string>()
  const form = useForm({ resolver: zodResolver(response) })
  const change = useChange()
  const scope = work ? `work=${work.ID}` : 'mine=1'
  const q = useCommunity<Page<Comment>>(`comments?${scope}&page=${page}`)
  if (!q.data) {
    return <Notice error={q.isError} busy={q.isLoading} retry={q.refetch} />
  }
  const rows = q.data.Rows ?? []
  // Keep the reply intent, never a copy of text removed by moderation or a block.
  const reply = rows.find((row) => row.ID === replyID)
  const unavailable = !!replyID && !reply
  const author = cfg.Me.UserID
  return (
    <section className='bg-card space-y-4 rounded-2xl border p-4 md:p-6'>
      <h2 className='text-base font-semibold'>
        {work ? t('Comments') : t('My comments')} · {q.data.Total}
      </h2>
      {work && (
        <form
          className='space-y-2'
          onSubmit={form.handleSubmit(({ Body }) => {
            if (unavailable) return
            change.mutate(
              {
                action: 'comment',
                body: { WorkID: work.ID, ParentID: replyID || '0', Body },
              },
              {
                onSuccess: () => {
                  form.reset()
                  setReply(undefined)
                  go(0)
                  toast.success(
                    t('Comment submitted. Check its status in My comments.')
                  )
                },
              }
            )
          })}
        >
          {replyID && (
            <div className='bg-muted flex items-center gap-2 rounded-lg px-3'>
              <Reply className='size-4 shrink-0' />
              <p className='line-clamp-2 min-w-0 flex-1 break-words'>
                {reply
                  ? `${reply.Author.Nickname} · ${reply.Body}`
                  : t(
                      'This comment is no longer on the page. Select another comment or cancel your reply.'
                    )}
              </p>
              <Button
                type='button'
                variant='ghost'
                size='sm'
                onClick={() => setReply(undefined)}
              >
                {t('Cancel reply')}
              </Button>
            </div>
          )}
          <Textarea
            maxLength={1000}
            required
            aria-label={t('Comment text')}
            placeholder={t('Share constructive feedback')}
            disabled={change.isPending}
            {...form.register('Body')}
          />
          {form.formState.errors.Body && (
            <p role='alert'>{t('Write a comment before sending.')}</p>
          )}
          <Button type='submit' disabled={change.isPending || unavailable}>
            <Send />
            {replyID ? t('Send reply') : t('Post comment')}
          </Button>
        </form>
      )}
      <div className='divide-y'>
        {rows.map((row) => {
          const mine = author === row.UserID
          const root = rows.find((c) => c.ID === row.ParentID)
          return (
            <article key={row.ID} className='space-y-2 py-4'>
              <div className='flex flex-wrap items-center gap-2'>
                {!cfg.Restricted && <CreatorLink author={row.Author} />}
                <Timestamp at={row.Created} />
                {!work && (
                  <>
                    <Status state={row.Status} />
                    {!cfg.Restricted && (
                      <Link
                        className='text-primary hover:underline'
                        to='/community'
                        search={{ work: `w${row.WorkID}` }}
                      >
                        {t('View work')}
                      </Link>
                    )}
                  </>
                )}
              </div>
              {row.ParentID !== '0' && (
                <p className='text-muted-foreground border-l-2 pl-3 text-xs break-words'>
                  {t('In reply to')}{' '}
                  {root
                    ? `${root.Author.Nickname} · ${root.Body}`
                    : `#${row.ParentID}`}
                </p>
              )}
              <p className='break-words whitespace-pre-wrap'>{row.Body}</p>
              {mine && row.Reason && (
                <p className='text-muted-foreground break-words'>
                  {row.Reason}
                </p>
              )}
              <div className='flex flex-wrap gap-2'>
                {work && row.ParentID === '0' && (
                  <Button
                    size='sm'
                    variant='ghost'
                    disabled={change.isPending}
                    onClick={() => {
                      setReply(row.ID)
                      form.setFocus('Body')
                    }}
                  >
                    <Reply />
                    {t('Reply')}
                  </Button>
                )}
                {!mine && <CaseAction target='comment' id={row.ID} />}
                {mine && ['rejected', 'removed'].includes(row.Status) && (
                  <CaseAction target='comment' id={row.ID} appeal />
                )}
                {mine && (
                  <Button
                    variant='ghost'
                    size='sm'
                    disabled={change.isPending}
                    onClick={() => {
                      if (
                        window.confirm(
                          t(
                            'Delete this comment? Replies will also become hidden.'
                          )
                        )
                      ) {
                        change.mutate({
                          action: 'remove',
                          body: { ID: row.ID, Confirm: true },
                        })
                      }
                    }}
                  >
                    <Trash2 />
                    {t('Delete comment')}
                  </Button>
                )}
              </div>
            </article>
          )
        })}
      </div>
      {!rows.length && <Notice />}
      <Pager index={page} go={go} total={q.data.Total} />
    </section>
  )
}

export function CaseDetails({ row }: { row: Ticket }) {
  const { t } = useTranslation()
  const subjects = {
    work: t('Work'),
    comment: t('Comment'),
    user: t('Creator'),
  }
  return (
    <>
      <div className='flex flex-wrap items-center gap-2'>
        <strong>{row.Kind === 'appeal' ? t('Appeal') : t('Report')}</strong>
        <Status state={row.Status} />
        <Timestamp at={row.Created} />
      </div>
      <p className='text-muted-foreground text-xs break-all'>
        {subjects[row.Target]} #{row.TargetID}
      </p>
      <p className='break-words whitespace-pre-wrap'>{row.Body}</p>
      {row.Reason && (
        <p className='bg-muted rounded-lg p-3 break-words whitespace-pre-wrap'>
          {t('Moderator response')} · {row.Reason}
        </p>
      )}
    </>
  )
}

export function CaseHistory() {
  const { t } = useTranslation()
  const [page, go] = useState(0)
  const q = useCommunity<Page<Ticket>>(`cases?page=${page}`)
  if (!q.data) {
    return <Notice error={q.isError} busy={q.isLoading} retry={q.refetch} />
  }
  return (
    <section className='space-y-3'>
      <h2 className='text-lg font-semibold'>{t('My reports and appeals')}</h2>
      {!q.data.Rows?.length && <Notice />}
      {q.data.Rows?.map((row) => (
        <article
          key={row.ID}
          className='bg-card space-y-3 rounded-xl border p-4'
        >
          <CaseDetails row={row} />
        </article>
      ))}
      <Pager index={page} go={go} total={q.data.Total} />
    </section>
  )
}
