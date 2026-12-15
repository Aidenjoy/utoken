import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { useOperation, write, type Row } from '@/features/operation/lib/api'

import {
  adminBase,
  automatic,
  messageTypes,
  type Delivery,
  type Listing,
  type Task,
} from './lib/schema'
import { MessageEditor, type Selection } from './MessageEditor'
import { Pager } from './Pager'

type Config = { Revision: number; Enabled: boolean; Marketing: boolean }
type Access = { uid: number; role: number; tab: string }

const transitions: Record<string, string[]> = {
  draft: ['submit', 'archive'],
  submitted: ['publish', 'reject'],
  published: ['pause'],
  paused: ['publish', 'archive'],
  failed: ['retry', 'archive'],
  done: ['archive'],
}
const states: Record<string, string> = {
  draft: 'Draft',
  submitted: 'Ops submitted',
  published: 'Ops published',
  paused: 'Ops paused',
  failed: 'Failed',
  done: 'Completed',
  archived: 'Ops archived',
}

function Deliveries({ uid, task }: { uid: number; task?: string }) {
  const { t } = useTranslation()
  const [index, go] = useState(0)
  const [filter, setFilter] = useState(task ?? '')
  const [query, lookup] = useState(filter)
  const { data, error, isLoading } = useOperation<
    Listing<Delivery> & { Unread: number }
  >(`${adminBase}deliveries?page=${index}&task=${query || '0'}`, uid)
  return (
    <section className='bg-card space-y-3 rounded-xl border p-4'>
      <div className='flex flex-wrap items-center gap-2'>
        <h3 className='font-medium'>{t('Delivery records')}</h3>
        {!task && (
          <>
            <Input
              className='max-w-56'
              aria-label={t('Task ID')}
              placeholder={t('Task ID')}
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              inputMode='numeric'
            />
            <Button
              size='sm'
              variant='outline'
              disabled={!/^\d{0,19}$/.test(filter)}
              onClick={() => {
                go(0)
                lookup(filter)
              }}
            >
              {t('Search')}
            </Button>
          </>
        )}
      </div>
      {error && <p role='alert'>{error.message}</p>}
      {isLoading && <p role='status'>{t('Loading...')}</p>}
      {data && (
        <>
          <div className='flex flex-wrap gap-5 text-sm'>
            <span>
              {t('Messages delivered')} · {data.Total}
            </span>
            <span>
              {t('Read')} · {data.Total - data.Unread}
            </span>
            <span>
              {t('Unread')} · {data.Unread}
            </span>
          </div>
          <div className='divide-y'>
            {data.Rows.map((d) => (
              <article
                className='flex flex-wrap items-center justify-between gap-2 py-3 text-sm wrap-anywhere'
                key={d.ID}
              >
                <div>
                  <h4 className='font-medium'>{d.Title}</h4>
                  <p className='text-muted-foreground text-xs'>
                    {t('Task ID')} {d.TaskID} · {t('User ID')} {d.UserID} ·{' '}
                    {new Date(d.CreateTime).toLocaleString()}
                  </p>
                </div>
                <span className='text-xs'>
                  {d.ReadAt
                    ? `${t('Read')} · ${new Date(d.ReadAt * 1000).toLocaleString()}`
                    : t('Unread')}
                </span>
              </article>
            ))}
          </div>
          <Pager index={index} go={go} total={data.Total} />
        </>
      )}
    </section>
  )
}

function TaskList({ uid, role, tab }: Access) {
  const { t } = useTranslation()
  const template = tab === 'templates'
  const [index, go] = useState(0)
  const [selected, open] = useState<Selection>()
  const [detail, inspect] = useState('')
  const queryClient = useQueryClient()
  const settings = useOperation<Config>(`${adminBase}settings`, uid)
  const config = settings.data
  const list = useOperation<Listing<Task>>(
    `${adminBase}${template ? 'templates' : 'tasks'}?page=${index}`,
    uid
  )
  const mutation = useMutation({
    mutationFn: ({ action, body }: { action: string; body: Row }) =>
      write(`${adminBase}${action}`, body),
    onSuccess: async (_, input) => {
      if (input.action === 'save') {
        if (!selected?.edit) go(0)
        toast.success(
          selected?.template === false && template
            ? t('Draft saved in the message center')
            : t('Saved')
        )
        open(undefined)
      } else toast.success(t('Saved'))
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['operation', uid] }),
        queryClient.invalidateQueries({ queryKey: ['inbox'] }),
      ])
    },
    onError: (err) => toast.error(err.message),
  })
  const save = (action: string, body: Row) => {
    if (mutation.isPending) return
    const reason = String(
      body.Reason ?? window.prompt(t('Reason')) ?? ''
    ).trim()
    if (!reason) return
    if (
      action !== 'save' &&
      !window.confirm(
        `${t('Confirm this operation?')}\n${action === 'settings' ? t('Message settings') : t(`Ops ${action}`)} · ${reason}\n${JSON.stringify(body)}`
      )
    ) {
      return
    }
    mutation.mutate({ action, body: { ...body, Reason: reason } })
  }
  const busy = mutation.isPending
  return (
    <section className='space-y-4'>
      {(list.error || settings.error) && (
        <p role='alert'>{list.error?.message ?? settings.error?.message}</p>
      )}
      {config && (
        <div className='bg-card flex flex-wrap items-center gap-4 rounded-xl border p-4 text-sm'>
          <h3 className='font-semibold'>
            {t('Message settings')} · v{config.Revision}
          </h3>
          {(['Enabled', 'Marketing'] as const).map((key) => (
            <label className='flex items-center gap-2' key={key}>
              <Switch
                disabled={role !== 100 || busy}
                checked={config[key]}
                onCheckedChange={(value) =>
                  save('settings', {
                    Enabled: config.Enabled,
                    Marketing: config.Marketing,
                    Revision: config.Revision,
                    [key]: value,
                  })
                }
              />
              {key === 'Enabled'
                ? t('In-app delivery')
                : t('Marketing delivery')}
            </label>
          ))}
        </div>
      )}
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <h2 className='font-semibold'>
          {template ? t('Message templates') : t('Scheduled and bulk messages')}
        </h2>
        {!selected && (
          <Button disabled={busy} onClick={() => open({ template })}>
            {template ? t('New template') : t('New message')}
          </Button>
        )}
      </div>
      {selected && (
        <MessageEditor
          uid={uid}
          selection={selected}
          busy={busy}
          save={save}
          close={() => open(undefined)}
        />
      )}
      {list.isLoading && <p role='status'>{t('Loading...')}</p>}
      {list.data && !list.data.Total && (
        <p className='text-muted-foreground text-sm'>{t('No records yet')}</p>
      )}
      {list.data?.Rows.map((row) => {
        const permitted = (transitions[row.Status] ?? []).filter((a) => {
          if (a === 'submit') return true
          if (row.Kind === 'announcement' && ['publish', 'retry'].includes(a)) {
            return role === 100
          }
          return role >= 10
        })
        const manual = template && !automatic(row.Kind)
        return (
          <article
            key={row.ID}
            className='bg-card space-y-3 rounded-xl border p-4 text-sm wrap-anywhere'
          >
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <h3 className='font-semibold'>{row.Title}</h3>
              <span className='bg-muted rounded-full px-3 py-1 text-xs'>
                {t(states[row.Status])} · v{row.Revision}
              </span>
            </div>
            <div className='text-muted-foreground flex flex-wrap gap-3 text-xs'>
              <span>{t(messageTypes[row.Kind])}</span>
              <span>
                {t('Task ID')} {row.ID}
              </span>
              {template && (
                <span>
                  {manual ? t('For manual delivery') : t('Automatic reminder')}
                </span>
              )}
              {row.LeadDays > 0 && (
                <span>
                  {t('Days before expiry')} {row.LeadDays}
                </span>
              )}
              {!template && (
                <span>
                  {row.ScheduledAt
                    ? new Date(row.ScheduledAt * 1000).toLocaleString()
                    : t('Deliver after approval')}
                </span>
              )}
              {row.Attempts > 0 && (
                <span className='text-destructive'>
                  {t('Failed attempts')} · {row.Attempts}
                </span>
              )}
            </div>
            <p className='whitespace-pre-wrap'>{row.Body}</p>
            {row.Target && <p className='font-mono text-xs'>{row.Target}</p>}
            {!template && (
              <div className='text-xs'>
                {row.All && <strong>{t('All users')}</strong>}
                {row.SegmentID !== '0' && (
                  <span>
                    {t('User segment')} · {row.SegmentID}
                  </span>
                )}
                {!!row.Users.Data?.length && (
                  <p>
                    {t('Recipients')} · {row.Users.Data.join(', ')}
                  </p>
                )}
              </div>
            )}
            <div className='flex flex-wrap gap-2'>
              {!selected && (
                <>
                  {row.Status === 'draft' && (
                    <Button
                      variant='outline'
                      size='sm'
                      onClick={() => open({ template, row, edit: true })}
                    >
                      {t('Edit')}
                    </Button>
                  )}
                  <Button
                    size='sm'
                    variant='outline'
                    onClick={() => open({ template, row })}
                  >
                    {t('Copy to draft')}
                  </Button>
                  {manual && row.Status === 'published' && (
                    <Button
                      size='sm'
                      onClick={() => open({ row, template: false })}
                    >
                      {t('Use template')}
                    </Button>
                  )}
                  {permitted.map((action) => (
                    <Button
                      disabled={busy}
                      key={action}
                      variant={action === 'publish' ? 'default' : 'outline'}
                      size='sm'
                      onClick={() =>
                        save(action, { ID: row.ID, Revision: row.Revision })
                      }
                    >
                      {t(`Ops ${action}`)}
                    </Button>
                  ))}
                </>
              )}
              {!manual && (
                <Button
                  size='sm'
                  variant='outline'
                  aria-expanded={detail === row.ID}
                  onClick={() => inspect(detail === row.ID ? '' : row.ID)}
                >
                  {t('Delivery records')}
                </Button>
              )}
            </div>
            {detail === row.ID && <Deliveries uid={uid} task={row.ID} />}
          </article>
        )
      })}
      {list.data && <Pager index={index} go={go} total={list.data.Total} />}
    </section>
  )
}

export function NotificationAdmin(props: Access) {
  if (props.tab === 'deliveries') return <Deliveries uid={props.uid} />
  return <TaskList {...props} />
}
