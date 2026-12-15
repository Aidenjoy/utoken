import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'

import { CaseDetails } from './Discussion'
import { useChange } from './lib/api'
import { decision } from './lib/schema'
import type { Comment, Creator, Ticket, Work } from './lib/types'
import { Avatar, Status, Timestamp, WorkMedia } from './Shared'

type RecordItem = Comment | Work | Creator | Ticket
type Decision = {
  name: string
  active?: boolean
  label: string
  danger?: boolean
}

function Decide(props: {
  item: RecordItem
  choice: Decision
  close: () => void
}) {
  const { t } = useTranslation()
  const { item, choice } = props
  const creator = 'Nickname' in item ? item : undefined
  const change = useChange(true)
  const form = useForm({
    resolver: zodResolver(decision),
    defaultValues: {
      Reason: '',
      Honor: creator?.Honor,
      Restricted: creator?.Restricted,
    },
  })
  const submit = form.handleSubmit((fields) => {
    let action: string
    let body: Record<string, unknown>
    if ('Nickname' in item) {
      action = 'creator'
      body = {
        UserID: item.UserID,
        PreviousRestricted: item.Restricted,
        PreviousHonor: item.Honor,
        Restricted: fields.Restricted,
        Honor: fields.Honor,
      }
    } else if ('Target' in item) {
      action = 'resolve'
      body = { ID: item.ID, Action: choice.name }
    } else {
      action = 'Title' in item ? 'work' : 'comment'
      body = {
        ID: item.ID,
        Revision: item.Revision,
        Action: choice.name,
        Active: choice.active,
      }
    }
    change.mutate(
      { action, body: { ...body, Reason: fields.Reason, Confirm: true } },
      {
        onSuccess: () => {
          toast.success(t('Saved'))
          props.close()
        },
      }
    )
  })
  return (
    <DialogContent>
      <DialogTitle className='break-words'>
        {choice.label} · #{'ID' in item ? item.ID : item.UserID}
      </DialogTitle>
      <form onSubmit={submit} className='space-y-4'>
        {creator && (
          <>
            <label className='grid gap-1'>
              {t('Public honor')}
              <Input maxLength={60} {...form.register('Honor')} />
            </label>
            <label className='flex items-center gap-2'>
              <input type='checkbox' {...form.register('Restricted')} />
              {t('Restrict this user’s community access')}
            </label>
          </>
        )}
        {'Target' in item && (
          <p>
            {t(
              'Resolving a case does not change visibility. Apply any takedown, restoration or restriction separately.'
            )}
          </p>
        )}
        <label className='grid gap-2'>
          {t('Decision reason')}
          <Textarea required maxLength={500} {...form.register('Reason')} />
        </label>
        <p className='text-muted-foreground text-xs'>
          {t(
            'Authors or applicants may see this reason. Do not include private details.'
          )}
        </p>
        {form.formState.errors.Reason && (
          <p role='alert'>{t('Enter a reason')}</p>
        )}
        {change.isError && (
          <p role='alert'>
            {t(
              'Refresh the record and check the current permissions and status before trying again.'
            )}
          </p>
        )}
        <Button
          variant={choice.danger ? 'destructive' : 'default'}
          type='submit'
          disabled={change.isPending}
        >
          {t('Confirm')}
        </Button>
      </form>
    </DialogContent>
  )
}

function Decisions({
  item,
  recommendations,
}: {
  item: RecordItem
  recommendations: boolean
}) {
  const { t } = useTranslation()
  const [selected, select] = useState<Decision>()
  const choices: Decision[] = []
  if ('Nickname' in item) {
    choices.push({ name: 'creator', label: t('Edit access and honor') })
  } else if ('Target' in item) {
    if (item.Status === 'pending') {
      choices.push(
        { name: 'resolved', label: t('Resolve case') },
        { name: 'dismissed', label: t('Dismiss case') }
      )
    }
  } else {
    if (
      item.Status === 'pending' ||
      (item.Status === 'published' && !item.Reviewed)
    ) {
      if (!item.Author.Restricted) {
        choices.push({ name: 'approve', label: t('Approve') })
      }
      choices.push({ name: 'reject', label: t('Reject'), danger: true })
    }
    if (item.Status === 'published') {
      if ('Title' in item && item.Reviewed && !item.Author.Restricted) {
        if (recommendations || item.Featured) {
          choices.push({
            name: 'feature',
            active: !item.Featured,
            label: item.Featured ? t('Remove feature') : t('Feature work'),
          })
        }
        if (recommendations || item.Recommended) {
          choices.push({
            name: 'recommend',
            active: !item.Recommended,
            label: item.Recommended
              ? t('Stop recommending')
              : t('Recommend work'),
          })
        }
        if (!item.Quality) {
          choices.push({ name: 'quality', label: t('Mark as high quality') })
        }
      }
      choices.push({ name: 'remove', label: t('Take down'), danger: true })
    }
    if (item.Status === 'removed' && !item.Author.Restricted) {
      choices.push({ name: 'restore', label: t('Restore') })
    }
  }
  if (!choices.length) return null
  return (
    <div className='flex flex-wrap gap-2'>
      {choices.map((choice) => (
        <Button
          key={choice.name}
          variant={choice.danger ? 'destructive' : 'outline'}
          size='sm'
          onClick={() => select(choice)}
        >
          {choice.label}
        </Button>
      ))}
      <Dialog
        open={!!selected}
        onOpenChange={(open) => {
          if (!open) select(undefined)
        }}
      >
        {selected && (
          <Decide
            item={item}
            choice={selected}
            close={() => select(undefined)}
          />
        )}
      </Dialog>
    </div>
  )
}

function ReviewWork({ work }: { work: Work }) {
  const { t } = useTranslation()
  const [show, open] = useState(false)
  return (
    <div className='grid min-w-0 gap-4 sm:grid-cols-[9rem_minmax(0,1fr)]'>
      <button
        className='self-start'
        type='button'
        onClick={() => open(true)}
        aria-label={t('Preview work')}
      >
        <WorkMedia work={work} admin previewCover />
      </button>
      <Dialog open={show} onOpenChange={open}>
        <DialogContent className='max-h-[90dvh] overflow-auto sm:max-w-3xl'>
          <DialogTitle className='break-words'>{work.Title}</DialogTitle>
          {show && <WorkMedia work={work} full admin />}
        </DialogContent>
      </Dialog>
      <div className='space-y-2'>
        <h4 className='font-semibold'>{work.Title}</h4>
        <p className='text-muted-foreground text-xs'>
          {[work.Model, work.Category, ...(work.Tags ?? [])]
            .filter(Boolean)
            .join(' · ')}
        </p>
        <p className='whitespace-pre-wrap'>{work.Description}</p>
        {work.Prompt && (
          <p className='bg-muted rounded-lg p-3 whitespace-pre-wrap'>
            {t('Public prompt')} · {work.Prompt}
          </p>
        )}
        {work.TemplateID && work.TemplateID !== '0' && (
          <p>
            {t('Template')} #{work.TemplateID}
          </p>
        )}
        {work.Quality && (
          <p className='text-primary text-xs'>{t('High quality work')}</p>
        )}
      </div>
    </div>
  )
}

export function RecordCard({
  item,
  canEdit,
  recommendations,
}: {
  item: RecordItem
  canEdit: boolean
  recommendations: boolean
}) {
  const { t } = useTranslation()
  return (
    <article className='bg-card min-w-0 space-y-3 rounded-xl border p-4 break-words'>
      <div className='text-muted-foreground flex flex-wrap items-center gap-2 text-xs'>
        {'ID' in item && <span>#{item.ID}</span>}
        <span>
          {t('User ID')} · {item.UserID}
        </span>
        {'Author' in item && (
          <>
            <strong>{item.Author.Nickname}</strong>
            {item.Author.Restricted && (
              <span className='text-destructive'>{t('Restricted')}</span>
            )}
            <Timestamp at={item.Created} />
            <Status state={item.Status} />
            {item.Status === 'published' && !item.Reviewed && (
              <span>{t('Awaiting post-publication review')}</span>
            )}
          </>
        )}
      </div>
      {'Nickname' in item && (
        <>
          <div className='flex flex-wrap items-center gap-2'>
            <Avatar author={item} admin />
            <strong>{item.Nickname}</strong>
            {item.Honor && <span>{item.Honor}</span>}
            {item.Restricted && (
              <span className='text-destructive'>{t('Restricted')}</span>
            )}
          </div>
          {item.Bio && <p className='whitespace-pre-wrap'>{item.Bio}</p>}
        </>
      )}
      {'Target' in item && <CaseDetails row={item} />}
      {'Title' in item && <ReviewWork work={item} />}
      {'WorkID' in item && (
        <>
          <p className='text-muted-foreground text-xs'>
            {t('Work')} #{item.WorkID}{' '}
            {item.ParentID !== '0' && `· ${t('In reply to')} #${item.ParentID}`}
          </p>
          <p className='whitespace-pre-wrap'>{item.Body}</p>
        </>
      )}
      {'Author' in item && item.Reason && (
        <p className='text-muted-foreground'>
          {t('Decision reason')} · {item.Reason}
        </p>
      )}
      {canEdit && (
        <Decisions
          key={String(recommendations)}
          item={item}
          recommendations={recommendations}
        />
      )}
    </article>
  )
}
