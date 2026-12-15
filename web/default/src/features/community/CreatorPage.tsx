import { zodResolver } from '@hookform/resolvers/zod'
import { Link, useNavigate } from '@tanstack/react-router'
import { Award, Layers, PenLine } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'

import { Gallery } from './Gallery'
import { ImageInput } from './ImageInput'
import { CaseAction, Follow } from './Interactions'
import { useChange, useCommunity } from './lib/api'
import { profile } from './lib/schema'
import type { Creator, Page, Settings, Template } from './lib/types'
import { Avatar, CreatorLink, Notice } from './Shared'

function EditProfile({
  creator,
  close,
}: {
  creator: Creator
  close: () => void
}) {
  const { t } = useTranslation()
  const form = useForm({
    resolver: zodResolver(profile),
    defaultValues: { Nickname: creator.Nickname, Bio: creator.Bio },
  })
  const [avatar, set] = useState('')
  const [remove, discard] = useState(false)
  const [busy, upload] = useState(false)
  const change = useChange()
  return (
    <DialogContent>
      <DialogTitle>{t('Edit public profile')}</DialogTitle>
      <form
        className='space-y-4'
        onSubmit={form.handleSubmit((fields) =>
          change.mutate(
            {
              action: 'profile',
              body: {
                ...fields,
                Avatar: avatar,
                RemoveAvatar: !avatar && remove,
              },
            },
            {
              onSuccess: () => {
                toast.success(t('Saved'))
                close()
              },
            }
          )
        )}
      >
        <p className='text-muted-foreground'>
          {t(
            'These fields will be public. Keep private contact and login details out of your profile.'
          )}
        </p>
        <ImageInput
          name='Avatar'
          label={t('Profile picture')}
          value={avatar}
          set={set}
          busy={upload}
        />
        {creator.Avatar && !avatar && (
          <label className='flex items-center gap-2'>
            <input
              type='checkbox'
              checked={remove}
              onChange={(e) => discard(e.target.checked)}
            />
            {t('Remove current picture')}
          </label>
        )}
        <label className='grid gap-1'>
          {t('Public nickname')}
          <Input required maxLength={40} {...form.register('Nickname')} />
        </label>
        <label className='grid gap-1'>
          {t('Public bio')}
          <Textarea maxLength={300} {...form.register('Bio')} />
        </label>
        {Object.keys(form.formState.errors).length > 0 && (
          <p role='alert'>{t('Check your nickname and bio.')}</p>
        )}
        <Button type='submit' disabled={busy || change.isPending}>
          {t('Save public profile')}
        </Button>
      </form>
    </DialogContent>
  )
}

function CreatorTemplates({ uid }: { uid: number }) {
  const { t } = useTranslation()
  const q = useCommunity<Page<Template>>(`/api/market?creator=${uid}`)
  return (
    <section className='space-y-2'>
      <a
        className='flex items-center gap-2 font-medium hover:underline'
        href={`/templates?creator=${uid}`}
      >
        <Layers className='size-4' />
        {t('Published templates')} →
      </a>
      {q.isError && <p>{t('Templates unavailable')}</p>}
      {q.data && !q.data.Total && (
        <p className='text-muted-foreground'>
          {t('No templates published yet.')}
        </p>
      )}
      <div className='grid gap-2 sm:grid-cols-2 xl:grid-cols-4'>
        {q.data?.Rows?.slice(0, 4).map((row) => (
          <a
            key={row.ID}
            className='bg-muted hover:bg-accent flex min-w-0 items-center justify-between gap-2 rounded-xl p-3'
            href={`/templates?template=t${row.ID}`}
          >
            <span className='truncate'>{row.Title}</span>
            {row.MemberOnly && (
              <span className='text-muted-foreground shrink-0 text-xs'>
                {t('Members only')}
              </span>
            )}
          </a>
        ))}
      </div>
    </section>
  )
}

export function CreatorPage({ uid, cfg }: { uid: number; cfg: Settings }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [editing, edit] = useState(false)
  const q = useCommunity<Creator>(`creator?user=${uid}`)
  const row = q.data
  if (!row) {
    return <Notice error={q.isError} busy={q.isLoading} retry={q.refetch} />
  }
  const mine = uid === cfg.Me.UserID
  return (
    <>
      <section className='bg-card flex flex-col gap-5 rounded-2xl border p-5 sm:flex-row sm:items-center md:p-7'>
        <Avatar author={row} large />
        <div className='min-w-0 flex-1 space-y-3'>
          <div className='flex flex-wrap items-center gap-3'>
            <h2 className='text-2xl font-semibold break-words'>
              {row.Nickname}
            </h2>
            {row.Honor && (
              <span className='inline-flex items-center gap-1 rounded-full bg-amber-100 px-2 py-1 text-xs break-all text-amber-950'>
                <Award className='size-4' />
                {row.Honor}
              </span>
            )}
          </div>
          {row.Bio && (
            <p className='text-muted-foreground break-words whitespace-pre-wrap'>
              {row.Bio}
            </p>
          )}
          <dl className='flex flex-wrap gap-5'>
            {[
              [t('Followers'), row.Followers],
              [t('Following'), row.Following],
              [t('Likes received'), row.Likes],
            ].map(([name, count]) => (
              <div key={name} className='flex items-baseline gap-1'>
                <dt className='text-muted-foreground text-xs'>{name}</dt>
                <dd className='font-semibold tabular-nums'>{count}</dd>
              </div>
            ))}
          </dl>
        </div>
        {mine ? (
          <>
            <Button variant='outline' onClick={() => edit(true)}>
              <PenLine />
              {t('Edit public profile')}
            </Button>
            <Dialog open={editing} onOpenChange={edit}>
              {editing && (
                <EditProfile creator={row} close={() => edit(false)} />
              )}
            </Dialog>
          </>
        ) : (
          <div className='space-y-1'>
            <Follow
              onlyBlock={!cfg.Policy.Interactions}
              creator={row}
              afterBlock={() => void navigate({ to: '/community' })}
            />
            <CaseAction target='user' user={uid} />
          </div>
        )}
      </section>
      {cfg.Policy.Templates && <CreatorTemplates uid={uid} />}
      <h2 className='text-lg font-semibold'>{t('Published works')}</h2>
      <Gallery creator={uid} cfg={cfg} />
    </>
  )
}

export function Creators({ blocked }: { blocked: boolean }) {
  const { t } = useTranslation()
  const q = useCommunity<Page<Creator>>(blocked ? 'blocks' : 'leaders')
  if (!q.data) {
    return <Notice error={q.isError} busy={q.isLoading} retry={q.refetch} />
  }
  return (
    <section className='space-y-3'>
      {!blocked && (
        <p className='text-muted-foreground'>
          {t('Ranked by distinct supporters of public works.')}
        </p>
      )}
      {!q.data.Rows?.length && <Notice />}
      {q.data.Rows?.map((row, index) => (
        <article
          key={row.UserID}
          className='bg-card flex min-w-0 flex-wrap items-center justify-between gap-3 rounded-xl border p-4'
        >
          {blocked ? (
            <>
              <span>{row.Nickname}</span>
              <Follow creator={row} onlyBlock />
            </>
          ) : (
            <>
              <span className='text-muted-foreground text-lg font-semibold tabular-nums'>
                {index + 1}
              </span>
              <div className='min-w-0 flex-1'>
                <CreatorLink author={row} />
              </div>
              <Link
                to='/community'
                search={{ creator: row.UserID }}
                className='hover:underline'
              >
                {t('View profile')}
              </Link>
            </>
          )}
        </article>
      ))}
    </section>
  )
}
