import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { useOperation } from '@/features/operation/lib/api'

import { management, useContestAction, type Contest, type Page } from './api'
import { ContestEditor } from './ContestEditor'
import { ContestInfo, Entries } from './ContestPage'

function Inspect({
  uid,
  id,
  retry,
}: {
  uid: number
  id: string
  retry?: () => void
}) {
  const { t } = useTranslation()
  const q = useOperation<Page>(`${management}/${id}`, uid)
  const row = q.data?.Rows[0]
  if (q.error) return <p role='alert'>{t('Records unavailable')}</p>
  if (!row || !q.data) return <p>{t('Loading...')}</p>
  return (
    <div className='space-y-2'>
      {row.Status === 'ended' && (
        <p>
          {t('Reserved prizes')} {row.Reserved} · {t('Reservation pending')}{' '}
          {row.Pending}
        </p>
      )}
      {retry && row.Pending > 0 && (
        <Button type='button' onClick={retry}>
          {t('Contest action award')}
        </Button>
      )}
      <Entries admin row={row} items={q.data.Items} />
    </div>
  )
}

function ContestCard({
  row,
  uid,
  role,
  edit,
}: {
  row: Contest
  uid: number
  role: number
  edit: () => void
}) {
  const { t } = useTranslation()
  const [details, setDetails] = useState(false)
  const mutation = useContestAction(true, () => setDetails(true))
  const draft = row.Status === 'draft'
  const admin = role >= 10
  const actions: string[] = []
  if (draft) actions.push('submit')
  if (admin) {
    if (row.Status === 'submitted') actions.push('publish', 'reject')
    if (row.Status === 'published') actions.push('pause')
    if (row.State === 'awaiting') actions.push('settle')
    if (row.Status === 'paused') actions.push('resume')
    if (!['ended', 'cancelled'].includes(row.Status)) actions.push('cancel')
  }
  function change(action: string) {
    const Reason = window
      .prompt(
        `${t(`Contest action ${action}`)} · ${row.Rule.Name}\n${t('Reason')}`
      )
      ?.trim()
    if (!Reason || !window.confirm(t('Confirm this operation?'))) return
    mutation.mutate({
      action,
      body: { ID: row.ID, Revision: row.Revision, Reason },
    })
  }
  return (
    <article className='bg-card space-y-4 rounded-xl border p-4 text-sm'>
      <ContestInfo row={row} admin />
      <p className='text-muted-foreground break-all'>{`/contests?contest=c${row.ID}`}</p>
      <div className='flex flex-wrap gap-2'>
        {draft && (
          <Button type='button' variant='outline' onClick={edit}>
            {t('Edit')}
          </Button>
        )}
        {actions.map((action) => (
          <Button
            key={action}
            type='button'
            variant={
              ['cancel', 'reject'].includes(action) ? 'outline' : 'default'
            }
            disabled={mutation.isPending}
            onClick={() => change(action)}
          >
            {t(`Contest action ${action}`)}
          </Button>
        ))}
        {!draft && (
          <Button
            type='button'
            variant='outline'
            aria-expanded={details}
            onClick={() => setDetails(!details)}
          >
            {t('Entries and results')}
          </Button>
        )}
      </div>
      {details && !draft && (
        <Inspect
          uid={uid}
          id={row.ID}
          retry={
            admin && !mutation.isPending ? () => change('award') : undefined
          }
        />
      )}
    </article>
  )
}

export function ContestAdmin({ uid, role }: { uid: number; role: number }) {
  const { t } = useTranslation()
  const [editing, setEditing] = useState<Contest | 'new'>()
  const q = useOperation<Page>(management, uid)
  if (editing) {
    return (
      <ContestEditor
        row={editing === 'new' ? undefined : editing}
        uid={uid}
        close={() => setEditing(undefined)}
      />
    )
  }
  return (
    <section className='space-y-4'>
      <div className='flex flex-wrap items-center gap-3'>
        <h2 className='mr-auto font-semibold'>{t('Ops contests')}</h2>
        <Button type='button' onClick={() => setEditing('new')}>
          {t('New contest')}
        </Button>
      </div>
      <p className='text-muted-foreground text-sm'>
        {t(
          'After the announcement time, lock the results. Retry only pending reservations. Use reward management for failed ledger credits.'
        )}
      </p>
      {q.isLoading && <p>{t('Loading...')}</p>}
      {q.error && <p role='alert'>{t('Records unavailable')}</p>}
      {q.data?.Rows.map((row) => (
        <ContestCard
          key={row.ID}
          row={row}
          role={role}
          uid={uid}
          edit={() => setEditing(row)}
        />
      ))}
    </section>
  )
}
