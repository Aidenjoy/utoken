import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Monitor, Smartphone } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import {
  useOperation,
  write,
  type Row,
  type Campaign as Activity,
} from '@/features/operation/lib/api'
import { instant } from '@/features/rewards/api'
import { cn } from '@/lib/utils'

import { Campaign } from './Campaign'
import { ContentEditor } from './ContentEditor'
import { Creative } from './Creative'
import { Toggle } from './EditorFields'
import {
  contentBase,
  type Entry,
  type Content,
  type ContentKind,
} from './types'

const switches = [
  'Enabled',
  'Banner',
  'Popup',
  'Notice',
  'Service',
  'Campaign',
  'Analytics',
] as const

type Save = (action: string, body: Row) => void

function Settings({
  data,
  locked,
  busy,
  save,
}: {
  data: Content
  locked: boolean
  busy: boolean
  save: Save
}) {
  const { t } = useTranslation()
  const [policy, set] = useState(data.Policy)
  const [reason, why] = useState('')
  return (
    <form
      className='bg-card space-y-3 rounded-xl border p-5 text-sm'
      onSubmit={(e) => {
        e.preventDefault()
        save('policy', {
          Policy: policy,
          Revision: data.Revision,
          Reason: reason,
        })
      }}
    >
      <h2 className='font-semibold'>
        {t('Content delivery')} · v{data.Revision}
      </h2>
      <fieldset
        disabled={locked || busy}
        className='flex flex-wrap items-center gap-x-5 gap-y-2'
      >
        {switches.map((k) => (
          <Toggle
            key={k}
            name={k}
            value={policy[k]}
            set={(v) => set({ ...policy, [k]: v })}
          />
        ))}
        <label className='inline-flex items-center gap-2'>
          {t('Attribution window in hours')}
          <Input
            className='w-24'
            type='number'
            name='WindowHours'
            min={1}
            max={720}
            required
            value={policy.WindowHours}
            onChange={(e) =>
              set({ ...policy, WindowHours: Number(e.target.value) })
            }
          />
        </label>
      </fieldset>
      <p className='text-muted-foreground'>
        {t(
          'Service notices cover maintenance and incidents. The master switch applies to all content.'
        )}
      </p>
      {!locked && (
        <div className='flex flex-wrap items-end gap-2'>
          <label className='min-w-0 flex-1'>
            {t('Reason')}
            <Input
              name='Reason'
              required
              maxLength={500}
              value={reason}
              onChange={(e) => why(e.target.value)}
            />
          </label>
          <Button type='submit' disabled={busy || !reason.trim()}>
            {t('Save delivery settings')}
          </Button>
        </div>
      )}
    </form>
  )
}

// A reviewer must see destinations and targeting even when the preview is
// intentionally non-interactive and the operator is outside the audience.
function ReviewSettings({ item, uid }: { item: Entry; uid: number }) {
  const { t } = useTranslation()
  const s = item.Spec
  const segments = useOperation<{ Rows: { ID: string; Name: string }[] }>(
    '/api/operation/segments?published=1',
    uid
  )
  const activities = useOperation<Activity[]>('activities', uid)
  const segment = segments.data?.Rows?.find((x) => x.ID === s.SegmentID)
  const activity = activities.data?.find((x) => x.ID === s.ActivityID)
  const targets = [
    ...new Set(
      [s.Target, ...(s.Blocks ?? []).map((b) => b.Target)].filter(Boolean)
    ),
  ]
  return (
    <section className='bg-muted/40 grid gap-2 rounded-xl p-3 text-sm break-words sm:grid-cols-2'>
      <p>
        {t('Reach Enabled')} · {s.Enabled ? t('On') : t('Off')}
      </p>
      <p>
        {instant(s.Start)} – {instant(s.End)}
      </p>
      <p>
        {t('Reach SegmentID')} ·{' '}
        {s.SegmentID === '0'
          ? t('All users')
          : `${segment?.Name ?? ''} #${s.SegmentID}`}
      </p>
      <p>
        {t('Linked activity')} ·{' '}
        {s.ActivityID === '0'
          ? t('None')
          : `${activity?.Rule.Data.Name ?? ''} #${s.ActivityID}`}
      </p>
      {item.Kind !== 'campaign' && (
        <p>
          {t(`Reach page ${s.Page}`)}{' '}
          {item.Kind !== 'popup' && t(`Reach ${s.Position || 'top'}`)} ·{' '}
          {t('Reach Priority')} {s.Priority} · {t('Reach Sort')} {s.Sort}
        </p>
      )}
      {item.Kind === 'notice' && (
        <p>
          {t(`Reach notice ${s.Category}`)} · {t(`Reach ${s.Importance}`)}
        </p>
      )}
      {item.Kind === 'popup' && (
        <>
          <p>
            {t(`Reach popup ${s.Category}`)} · {t(`Reach ${s.Trigger}`)}
          </p>
          <p>
            {t('Reach Daily')} {s.Daily} · {t('Reach Total')} {s.Total} ·{' '}
            {t('Reach Interval')} {s.Interval}
          </p>
          <p>
            {t('Reach Repeat')} · {s.Repeat ? t('On') : t('Off')} ·{' '}
            {t('Reach Exclusive')} · {s.Exclusive ? t('On') : t('Off')}
          </p>
        </>
      )}
      {targets.map((target) => (
        <p key={target}>
          {t('Reach Target')} · <code>{target}</code>
        </p>
      ))}
    </section>
  )
}

function Preview({
  item,
  uid,
  close,
}: {
  item: Entry
  uid: number
  close: () => void
}) {
  const { t } = useTranslation()
  const [mobile, toggle] = useState(false)
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) close()
      }}
    >
      <DialogContent className='max-h-[90dvh] overflow-y-auto sm:max-w-5xl'>
        <DialogTitle>{t('Preview')}</DialogTitle>
        <div className='flex flex-wrap gap-2'>
          <Button
            size='sm'
            aria-pressed={!mobile}
            variant={mobile ? 'outline' : 'default'}
            onClick={() => toggle(false)}
          >
            <Monitor />
            {t('Desktop preview')}
          </Button>
          <Button
            size='sm'
            aria-pressed={mobile}
            variant={mobile ? 'default' : 'outline'}
            onClick={() => toggle(true)}
          >
            <Smartphone />
            {t('Mobile preview')}
          </Button>
        </div>
        <div
          className={cn(
            'mx-auto w-full rounded-xl border p-3',
            (mobile || item.Kind === 'popup') && 'max-w-[390px]'
          )}
        >
          {item.Kind === 'campaign' ? (
            <Campaign item={item} mobile={mobile} />
          ) : (
            <Creative item={item} mobile={mobile} />
          )}
        </div>
        <ReviewSettings item={item} uid={uid} />
        <Button variant='outline' onClick={close}>
          {t('Close preview')}
        </Button>
      </DialogContent>
    </Dialog>
  )
}

type Intent = { action: string; item: Entry }

function Confirm(
  props: Intent & { busy: boolean; save: Save; close: () => void }
) {
  const { t } = useTranslation()
  const [slug, set] = useState('')
  const [reason, why] = useState('')
  const { item, action } = props
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !props.busy) props.close()
      }}
    >
      <DialogContent>
        <DialogTitle>{t(`Reach action ${action}`)}</DialogTitle>
        <p className='break-words'>
          {item.Spec.Title} · {item.Slug} · v{item.Revision}
        </p>
        <form
          className='space-y-3'
          onSubmit={(e) => {
            e.preventDefault()
            props.save(action, {
              ID: item.ID,
              Revision: item.Revision,
              Slug: slug,
              Reason: reason,
            })
          }}
        >
          {action === 'copy' && (
            <label>
              {t('Reach Slug')}
              <Input
                name='Slug'
                required
                maxLength={60}
                pattern='[a-z0-9][a-z0-9\-]*'
                value={slug}
                onChange={(e) => set(e.target.value)}
              />
            </label>
          )}
          <label className='block'>
            {t('Reason')}
            <Input
              name='Reason'
              required
              maxLength={500}
              value={reason}
              onChange={(e) => why(e.target.value)}
            />
          </label>
          <Button type='submit' disabled={props.busy || !reason.trim()}>
            {t('Confirm')}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function draft(kind: ContentKind): Entry {
  let category = ''
  if (kind === 'popup') category = 'welcome'
  if (kind === 'notice') category = 'update'
  return {
    ID: '0',
    Slug: '',
    Kind: kind,
    Status: 'draft',
    Revision: 0,
    Spec: {
      Title: '',
      Subtitle: '',
      Image: '',
      MobileImage: '',
      Body: '',
      Button: '',
      Target: '',
      Page: kind === 'campaign' ? 'campaign' : 'all',
      Position: 'top',
      Category: category,
      Trigger: 'enter',
      Importance: 'normal',
      SegmentID: '0',
      ActivityID: '0',
      Theme: '#4f46e5',
      Layout: 'wide',
      Start: 0,
      End: 0,
      Priority: 0,
      Sort: 0,
      Daily: 1,
      Total: 1,
      Interval: 3600,
      Enabled: false,
      Pinned: false,
      Repeat: false,
      Exclusive: true,
      Blocks: [],
    },
  }
}

const adminActions: Record<Entry['Status'], string[]> = {
  pending: ['publish', 'reject', 'archive'],
  published: ['pause', 'archive'],
  paused: ['resume', 'archive'],
  draft: ['archive'],
  archived: [],
}

export function ReachAdmin({
  uid,
  role,
  tab,
}: {
  uid: number
  role: number
  tab: string
}) {
  const { t } = useTranslation()
  const query = useOperation<Content>(contentBase, uid)
  const client = useQueryClient()
  const [editing, edit] = useState<Entry>()
  const [preview, view] = useState<Entry>()
  const [intent, confirm] = useState<Intent>()
  const [search, filter] = useState('')
  const change = useMutation({
    mutationFn: ({ action, body }: { action: string; body: Row }) =>
      write(`${contentBase}/${action}`, { ...body, Confirm: true }),
    onSuccess: async () => {
      await client.invalidateQueries({
        queryKey: ['operation', uid, contentBase],
      })
      edit(undefined)
      confirm(undefined)
      toast.success(t('Saved'))
    },
    retry: false,
  })
  function save(action: string, body: Row) {
    change.mutate({ action, body })
  }
  const data = query.data
  if (query.error) return <p role='alert'>{query.error.message}</p>
  if (!data) return <p>{t('Loading...')}</p>
  const rows = data.Rows.filter(
    (e) =>
      (e.Kind === tab || tab === 'content') &&
      [e.Slug, e.Spec.Title]
        .join(' ')
        .toLowerCase()
        .includes(search.toLowerCase())
  )
  const busy = change.isPending
  return (
    <section className='space-y-4'>
      {preview && (
        <Preview uid={uid} item={preview} close={() => view(undefined)} />
      )}
      {intent && (
        <Confirm
          {...intent}
          busy={busy}
          save={save}
          close={() => confirm(undefined)}
        />
      )}
      {change.error && (
        <p role='alert' className='text-destructive'>
          {change.error.message}
        </p>
      )}
      {editing ? (
        <ContentEditor
          uid={uid}
          busy={busy}
          item={editing}
          rows={data.Rows}
          preview={view}
          close={() => edit(undefined)}
          save={(item, Reason) =>
            save(item.Revision ? 'edit' : 'create', { ...item, Reason })
          }
        />
      ) : (
        <>
          {tab === 'content' && (
            <Settings
              key={data.Revision}
              data={data}
              locked={role !== 100}
              busy={busy}
              save={save}
            />
          )}
          <header className='flex flex-wrap items-center gap-2'>
            <h2 className='font-semibold'>
              {t(`Ops ${tab}`)} · {rows.length}
            </h2>
            <Input
              className='max-w-64'
              aria-label={t('Search')}
              placeholder={t('Search')}
              value={search}
              onChange={(e) => filter(e.target.value)}
            />
            {tab !== 'content' && (
              <Button
                className='ml-auto'
                onClick={() => edit(draft(tab as ContentKind))}
              >
                {t('Create content')}
              </Button>
            )}
          </header>
          {!rows.length && (
            <p className='text-muted-foreground rounded-xl border border-dashed p-10 text-center'>
              {t('No results')}
            </p>
          )}
          {rows.map((item) => {
            const actions = ['copy']
            const s = item.Spec
            if (item.Status === 'draft') actions.push('submit')
            if (role >= 10) actions.push(...adminActions[item.Status])
            return (
              <article
                key={item.ID}
                className='bg-card space-y-3 rounded-xl border p-4 text-sm break-words'
              >
                <header className='flex flex-wrap items-center gap-2'>
                  <h3 className='mr-auto font-semibold'>{s.Title}</h3>
                  <span className='bg-muted rounded-full px-2 py-1 text-xs'>
                    {t(`Reach status ${item.Status}`)} · v{item.Revision}
                  </span>
                  <span>{s.Enabled ? t('On') : t('Off')}</span>
                </header>
                <p className='text-muted-foreground'>
                  {t(`Ops ${item.Kind}`)} ·{' '}
                  {item.Kind === 'campaign'
                    ? `/campaign/${item.Slug}`
                    : item.Slug}
                  {item.Kind !== 'campaign' && (
                    <>
                      {' '}
                      · {t(`Reach page ${s.Page}`)} · {t('Reach Priority')}{' '}
                      {s.Priority}
                    </>
                  )}
                </p>
                {!!(s.Start || s.End) && (
                  <p>
                    {instant(s.Start)} – {instant(s.End)}
                  </p>
                )}
                <div className='flex flex-wrap gap-2'>
                  <Button
                    variant='outline'
                    size='sm'
                    onClick={() => view(item)}
                  >
                    {t('Preview')}
                  </Button>
                  {['draft', 'paused'].includes(item.Status) && (
                    <Button
                      variant='outline'
                      size='sm'
                      onClick={() => edit(item)}
                    >
                      {t('Edit')}
                    </Button>
                  )}
                  {actions.map((action) => (
                    <Button
                      key={action}
                      size='sm'
                      variant={
                        ['submit', 'publish', 'resume'].includes(action)
                          ? 'default'
                          : 'outline'
                      }
                      onClick={() => confirm({ item, action })}
                    >
                      {t(`Reach action ${action}`)}
                    </Button>
                  ))}
                </div>
              </article>
            )
          })}
        </>
      )}
    </section>
  )
}
