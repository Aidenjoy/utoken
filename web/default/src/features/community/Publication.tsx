import { zodResolver } from '@hookform/resolvers/zod'
import { useNavigate } from '@tanstack/react-router'
import { Check, LockKeyhole } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Pager } from '@/features/notifications/Pager'

import { ImageInput } from './ImageInput'
import { CaseAction } from './Interactions'
import { useChange, useCommunity } from './lib/api'
import { draft, splitItems } from './lib/schema'
import type {
  Page,
  Policy,
  Settings,
  Source,
  Template,
  Work,
} from './lib/types'
import { Notice, Timestamp, WorkMedia } from './Shared'

function sourceUrl(s: Source) {
  return `/api/community/source?source=${s.Source}&id=${s.SourceID}&index=${s.Index}`
}

// Only the owner's server-listed results may be selected. Source prompts and references never enter this form.
function Sources({ choose }: { choose: (source: Source) => void }) {
  const { t } = useTranslation()
  const [page, go] = useState(0)
  const q = useCommunity<Page<Source>>(`sources?page=${page}`)
  if (!q.data) {
    return <Notice error={q.isError} busy={q.isLoading} retry={q.refetch} />
  }
  return (
    <>
      <p>
        {t(
          'Choose a finished result. Only results with a verifiable owner and supported media can be shared.'
        )}
      </p>
      {!q.data.Rows?.length && (
        <Notice message={t('No supported results on this page')} />
      )}
      <div className='grid grid-cols-2 gap-3 md:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5'>
        {q.data.Rows?.map((s) => (
          <button
            type='button'
            key={sourceUrl(s)}
            onClick={() => choose(s)}
            className='hover:border-primary bg-card focus-visible:ring-primary min-w-0 space-y-1.5 rounded-xl border p-2 text-left text-xs transition-colors focus-visible:ring-2'
          >
            {s.Kind === 'image' ? (
              <img
                src={sourceUrl(s)}
                loading='lazy'
                className='bg-muted aspect-[4/3] w-full rounded-lg object-cover'
                alt={s.Model}
              />
            ) : (
              <video
                muted
                playsInline
                preload='metadata'
                aria-label={s.Model}
                className='bg-muted aspect-[4/3] w-full rounded-lg object-cover'
                src={sourceUrl(s)}
              />
            )}
            <strong className='block truncate'>{s.Model}</strong>
            <span className='block truncate'>
              {s.Origin} · {s.Kind === 'image' ? t('Image') : t('Video')}
            </span>
            <Timestamp at={s.Created} />
          </button>
        ))}
      </div>
      <Pager index={page} total={q.data.Total} go={go} />
    </>
  )
}

function TemplateSelect({
  value,
  update,
}: {
  value: string
  update: (value: string) => void
}) {
  const { t } = useTranslation()
  const [page, go] = useState(0)
  const q = useCommunity<Page<Template>>(`/api/market?view=mine&page=${page}`)
  const list = q.data?.Rows?.filter((row) => row.Status === 'published') ?? []
  return (
    <div className='space-y-1'>
      <label className='grid gap-1'>
        {t('Link one of my public templates')}
        <select
          className='bg-background h-9 min-w-0 rounded-lg border px-2'
          value={value}
          onChange={(e) => update(e.target.value)}
        >
          <option value='0'>{t('None')}</option>
          {value !== '0' && !list.some((r) => r.ID === value) && (
            <option value={value}>#{value}</option>
          )}
          {list.map((r) => (
            <option value={r.ID} key={r.ID}>
              {r.Title}
            </option>
          ))}
        </select>
      </label>
      {q.isError && <p role='alert'>{t('Templates unavailable')}</p>}
      {q.data && <Pager index={page} go={go} total={q.data.Total} />}
    </div>
  )
}

function DetailsForm(props: {
  work?: Work
  source?: Source
  policy: Policy
  close?: () => void
}) {
  const { t } = useTranslation()
  const { work, source, policy } = props
  const change = useChange<Work>()
  const [cover, setCover] = useState('')
  const [busy, upload] = useState(false)
  const [share, show] = useState(!!work?.Prompt)
  const navigate = useNavigate()
  const { register, setValue, handleSubmit, watch, formState } = useForm({
    resolver: zodResolver(draft),
    defaultValues: {
      Title: work?.Title ?? '',
      Description: work?.Description ?? '',
      Category: work?.Category ?? '',
      Tags: work?.Tags?.join(', ') ?? '',
      Prompt: work?.Prompt ?? '',
      TemplateID: work?.TemplateID || '0',
    },
  })
  const tags = splitItems(watch('Tags'))
  const template = watch('TemplateID')
  const unavailableTemplate = !!work?.HasTemplate && work.TemplateID === '0'
  const [confirmedRemoval, confirmRemoval] = useState(false)
  const needsConfirmation =
    unavailableTemplate && template === '0' && !confirmedRemoval
  // A dictionary change may retire tags from a saved draft. Keep them removable.
  const retiredTags = policy.Tags?.length
    ? tags.filter((tag) => !policy.Tags.includes(tag))
    : []
  const invalidTags =
    tags.length > 8 || tags.some((x) => x.length > 32 || /[%_\\"]/.test(x))
  const submit = handleSubmit((fields) => {
    if (
      needsConfirmation ||
      retiredTags.length ||
      invalidTags ||
      busy ||
      change.isPending
    ) {
      return
    }
    if (source?.Kind === 'video' && !cover) {
      toast.error(t('Choose a video cover'))
      return
    }
    const body = {
      ...fields,
      ID: work?.ID,
      Revision: work?.Revision,
      Source: source?.Source,
      SourceID: source?.SourceID,
      Index: source?.Index,
      Tags: tags,
      TemplateID: policy.Templates ? fields.TemplateID : '0',
      RemoveTemplate: !!work?.HasTemplate && fields.TemplateID === '0',
      Prompt: share ? fields.Prompt : '',
      Cover: cover,
    }
    change.mutate(
      { action: 'save', body },
      {
        onSuccess: () => {
          toast.success(t('Draft saved privately'))
          props.close?.()
          void navigate({ to: '/community', search: { view: 'mine' } })
        },
      }
    )
  })
  return (
    <form className='grid min-w-0 gap-5 md:grid-cols-2' onSubmit={submit}>
      <aside className='min-w-0 space-y-3'>
        {work && <WorkMedia work={work} full />}
        {source?.Kind === 'video' && (
          <video
            src={sourceUrl(source)}
            controls
            playsInline
            preload='metadata'
            className='max-h-96 w-full rounded-xl bg-black'
          />
        )}
        {source?.Kind === 'image' && (
          <img
            src={sourceUrl(source)}
            className='max-h-96 w-full rounded-xl object-contain'
            alt={source.Model}
          />
        )}
        <p className='text-muted-foreground text-xs break-all'>
          {work?.Model ?? source?.Model}
        </p>
        <ImageInput
          name='Cover'
          label={
            source?.Kind === 'video'
              ? t('Video cover (required)')
              : t('Custom cover (optional)')
          }
          value={cover}
          busy={upload}
          set={setCover}
        />
      </aside>
      <fieldset className='min-w-0 space-y-4' disabled={change.isPending}>
        <label className='grid gap-1'>
          {t('Work title')}
          <Input maxLength={120} required {...register('Title')} />
        </label>
        <label className='grid gap-1'>
          {t('Description')}
          <Textarea maxLength={2000} rows={3} {...register('Description')} />
        </label>
        <label className='grid gap-1'>
          {t('Category')}
          {policy.Categories?.length ? (
            <select
              className='bg-background h-9 rounded-lg border px-2'
              required
              {...register('Category')}
            >
              <option value=''>{t('Choose a category')}</option>
              {policy.Categories.map((c) => (
                <option key={c} value={c}>
                  {c}
                </option>
              ))}
            </select>
          ) : (
            <Input maxLength={32} {...register('Category')} />
          )}
        </label>
        {policy.Tags?.length ? (
          <div className='flex flex-wrap gap-2'>
            <span>{t('Tags')}</span>
            {retiredTags.map((tag) => (
              <Button
                key={tag}
                type='button'
                size='sm'
                variant='destructive'
                onClick={() =>
                  setValue(
                    'Tags',
                    tags.filter((item) => item !== tag).join(', ')
                  )
                }
              >
                {t('Remove')} · {tag}
              </Button>
            ))}
            {policy.Tags.map((tag) => (
              <Button
                key={tag}
                type='button'
                size='sm'
                variant={tags.includes(tag) ? 'default' : 'outline'}
                aria-pressed={tags.includes(tag)}
                onClick={() =>
                  setValue(
                    'Tags',
                    (tags.includes(tag)
                      ? tags.filter((x) => x !== tag)
                      : [...tags, tag]
                    ).join(', ')
                  )
                }
              >
                {tag}
              </Button>
            ))}
          </div>
        ) : (
          <label className='grid gap-1'>
            {t('Tags (comma-separated)')}
            <Input {...register('Tags')} />
          </label>
        )}
        {invalidTags && (
          <p role='alert'>
            {t(
              'Use up to eight tags of 32 characters each. Avoid double quotes, %, underscores and backslashes.'
            )}
          </p>
        )}
        {policy.Templates && (
          <TemplateSelect
            value={template}
            update={(id) => setValue('TemplateID', id)}
          />
        )}
        {unavailableTemplate && template === '0' && (
          <label className='bg-muted flex items-start gap-2 rounded-lg p-3'>
            <input
              required
              className='mt-1'
              type='checkbox'
              checked={confirmedRemoval}
              onChange={(e) => confirmRemoval(e.target.checked)}
            />
            {t(
              'The linked template is unavailable. I confirm that saving will unlink it from this work.'
            )}
          </label>
        )}
        <label className='flex items-center gap-2'>
          <input
            type='checkbox'
            checked={share}
            onChange={(e) => show(e.target.checked)}
          />
          {t('Share a public prompt')}
        </label>
        {share && (
          <label className='grid gap-1'>
            {t(
              'Write a prompt for visitors. Leave out credentials, links and private details.'
            )}
            <Textarea rows={3} maxLength={2000} {...register('Prompt')} />
          </label>
        )}
        {change.isError && (
          <p role='alert'>
            {t(
              'Check the selected result, cover format and public text. Remove any private details or links.'
            )}
          </p>
        )}
        {Object.keys(formState.errors).length > 0 && (
          <p role='alert'>{t('Check the title and public fields.')}</p>
        )}
        <div className='flex flex-wrap gap-2'>
          <Button
            type='submit'
            disabled={
              busy || invalidTags || retiredTags.length > 0 || needsConfirmation
            }
          >
            <LockKeyhole />
            {t('Save draft')}
          </Button>
          <Button
            variant='outline'
            type='button'
            onClick={props.close ?? (() => void navigate({ to: '/community' }))}
          >
            {t('Cancel')}
          </Button>
        </div>
      </fieldset>
    </form>
  )
}

export function Publication({
  policy,
  work,
  close,
}: {
  policy: Policy
  work?: Work
  close?: () => void
}) {
  const { t } = useTranslation()
  const [source, choose] = useState<Source>()
  return (
    <section className='bg-card space-y-5 rounded-2xl border p-4 text-sm md:p-6'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <h2 className='text-lg font-semibold'>
          {work ? t('Edit work') : t('Share a work')}
        </h2>
        {!work && source && (
          <Button variant='outline' onClick={() => choose(undefined)}>
            {t('Choose another result')}
          </Button>
        )}
      </div>
      {work || source ? (
        <DetailsForm
          policy={policy}
          source={source}
          work={work}
          close={close}
        />
      ) : (
        <Sources choose={choose} />
      )}
    </section>
  )
}

// Publishing requires a separate confirmation after the private draft has been saved.
export function OwnerActions({ work, cfg }: { work: Work; cfg: Settings }) {
  const { t } = useTranslation()
  const [action, select] = useState('')
  const change = useChange<Work>()
  const navigate = useNavigate()
  const state = work.Status
  const canSubmit = cfg.Policy.Publishing && !cfg.Restricted
  const titles: Record<string, string> = {
    submit: t('Submit for publication'),
    withdraw: t('Withdraw work'),
    delete: t('Delete work'),
  }
  return (
    <div className='flex flex-wrap gap-1.5'>
      {canSubmit &&
        state === 'draft' &&
        work.HasTemplate &&
        work.TemplateID === '0' && (
          <p className='text-muted-foreground w-full text-xs'>
            {t(
              'Edit this draft to remove or replace its unavailable template before submitting.'
            )}
          </p>
        )}
      {canSubmit &&
        state === 'draft' &&
        !(work.HasTemplate && work.TemplateID === '0') && (
          <Button size='sm' onClick={() => select('submit')}>
            {titles.submit}
          </Button>
        )}
      {canSubmit && ['draft', 'rejected', 'withdrawn'].includes(state) && (
        <Button variant='outline' size='sm' onClick={() => select('edit')}>
          {t('Edit work')}
        </Button>
      )}
      {['pending', 'published'].includes(state) && (
        <Button variant='outline' size='sm' onClick={() => select('withdraw')}>
          {titles.withdraw}
        </Button>
      )}
      {['removed', 'rejected'].includes(state) && (
        <CaseAction target='work' id={work.ID} appeal />
      )}
      {state !== 'deleted' && (
        <Button
          variant='destructive'
          size='sm'
          onClick={() => select('delete')}
        >
          {titles.delete}
        </Button>
      )}
      <Dialog
        open={!!action}
        onOpenChange={(value) => {
          if (!value && !change.isPending) select('')
        }}
      >
        <DialogContent className='max-h-[90dvh] overflow-auto sm:max-w-xl md:max-w-3xl'>
          <DialogTitle>
            {action === 'edit' ? t('Edit work') : titles[action]}
          </DialogTitle>
          {action === 'edit' ? (
            <Publication
              policy={cfg.Policy}
              work={work}
              close={() => select('')}
            />
          ) : (
            <form
              className='min-w-0 space-y-3'
              onSubmit={(e) => {
                e.preventDefault()
                change.mutate(
                  {
                    action,
                    body: {
                      ID: work.ID,
                      Revision: work.Revision,
                      Confirm: true,
                    },
                  },
                  {
                    onSuccess: () => {
                      select('')
                      toast.success(t('Saved'))
                      if (action === 'delete') {
                        void navigate({
                          to: '/community',
                          search: { view: 'mine' },
                        })
                      }
                    },
                  }
                )
              }}
            >
              <h3 className='font-medium break-words'>{work.Title}</h3>
              {action === 'submit' && (
                <>
                  <div className='grid items-start gap-4 sm:grid-cols-[minmax(0,1fr)_9rem]'>
                    <WorkMedia work={work} full />
                    <figure className='max-w-36 space-y-1'>
                      <figcaption className='text-muted-foreground text-xs'>
                        {t('Cover')}
                      </figcaption>
                      <WorkMedia work={work} previewCover />
                    </figure>
                  </div>
                  <p className='break-words whitespace-pre-wrap'>
                    {work.Description}
                  </p>
                  <p className='text-muted-foreground break-words'>
                    {work.Model} · {work.Category} {work.Tags?.join(' · ')}
                  </p>
                  {work.TemplateID && work.TemplateID !== '0' && (
                    <p>
                      {t('Template')} #{work.TemplateID}
                    </p>
                  )}
                  {work.Prompt && (
                    <p className='bg-muted rounded-xl p-3 break-words whitespace-pre-wrap'>
                      {t('Public prompt')} · {work.Prompt}
                    </p>
                  )}
                  <label className='flex items-start gap-2'>
                    <input type='checkbox' className='mt-1' required />
                    {t(
                      'I have the rights to share this work. I confirm the selected result, cover and listed fields may be public immediately.'
                    )}
                  </label>
                </>
              )}
              {action === 'delete' && (
                <p>
                  {t(
                    'This removes the community copy. Your private source stays unchanged.'
                  )}
                </p>
              )}
              {change.isError && (
                <p role='alert'>
                  {t(
                    'Refresh the record and check the current permissions and status before trying again.'
                  )}
                </p>
              )}
              <Button type='submit' disabled={change.isPending}>
                <Check />
                {t('Confirm')}
              </Button>
            </form>
          )}
        </DialogContent>
      </Dialog>
    </div>
  )
}
