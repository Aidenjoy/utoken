import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import type { Work } from '@/features/community/lib/types'
import { selectClass } from '@/features/operation/Editor'
import { useOperation } from '@/features/operation/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import {
  periods,
  useContest,
  useContestAction,
  type Contest,
  type Entry,
} from './api'

export function ContestInfo({
  row,
  admin = false,
}: {
  row: Contest
  admin?: boolean
}) {
  const { t } = useTranslation()
  const r = row.Rule
  return (
    <div className='min-w-0 space-y-3 break-words'>
      <div className='flex flex-wrap items-center gap-3'>
        {r.CoverID !== '0' && (
          <img
            src={`/api/community/cover/${r.CoverID}`}
            className='size-16 rounded-lg object-cover'
            loading='lazy'
            alt=''
          />
        )}
        <h2 className='text-lg font-semibold'>{r.Name}</h2>
        <span className='bg-muted rounded-full px-3 py-1 text-xs'>
          {t(`Contest state ${row.State}`)}
        </span>
      </div>
      <p className='text-muted-foreground text-sm'>
        {t(`Contest kind ${r.Kind}`)} · {t(`Contest media ${r.Media}`)}{' '}
        {r.Model} {r.Category}
      </p>
      <p className='whitespace-pre-wrap'>{r.Description}</p>
      <dl className='grid gap-2 text-xs sm:grid-cols-2 lg:grid-cols-3'>
        {periods
          .filter((k) => r[k] > 0)
          .map((k) => (
            <div key={k}>
              <dt className='text-muted-foreground'>{t(`Contest ${k}`)}</dt>
              <dd className='tabular-nums'>
                {new Date(r[k] * 1000).toLocaleString()}
              </dd>
            </div>
          ))}
      </dl>
      <p className='whitespace-pre-wrap'>{r.Rules}</p>
      {r.VoteWeight < 100 && (
        <p>
          {t('Required scores per entry')} ·{' '}
          {r.MinReviews || r.Judges?.length || 1}
        </p>
      )}
      {r.WithdrawOnJudgeBlock && (
        <p className='font-medium'>
          {t(
            'If you block an assigned judge before reviews close, entries they have not scored are permanently withdrawn.'
          )}
        </p>
      )}
      <p>
        {t('Entries per person')}: {r.Entries} · {t('Votes per day')}:{' '}
        {r.DailyVotes}
      </p>
      {r.VoteWeight < 100 && (
        <p className='text-muted-foreground text-xs'>
          {t(
            'Every eligible work needs scores from the full designated panel or at least one administrator when no panel is assigned.'
          )}
        </p>
      )}
      {r.Kind === 'workflow' && (
        <p className='text-muted-foreground text-xs'>
          {t(
            'All nodes in the source canvas run must have settled successfully.'
          )}
        </p>
      )}
      <div className='flex flex-wrap gap-2'>
        <span className='bg-muted rounded px-2 py-1'>
          {t('Vote weight')} {r.VoteWeight}%
        </span>
        {r.Criteria?.map((c) => (
          <span key={c.Name} className='bg-muted rounded px-2 py-1'>
            {c.Name} {c.Weight}%
          </span>
        ))}
      </div>
      {admin && (
        <p className='text-muted-foreground text-xs'>
          {t('Contest segment ID')} {r.SegmentID} · {t('Contest judge IDs')}{' '}
          {r.Judges?.join(', ') || t('Administrators')} · v{row.Revision}
        </p>
      )}
      {!!r.Awards?.length && (
        <div className='space-y-1 rounded-lg border p-3'>
          <strong>
            {t('Prize pool')} · {r.Budget} {t('Points')}
          </strong>
          {r.Awards.map((a) => (
            <p key={a.Name}>
              {a.Name} × {a.Places} · {a.Points} {t('Points')} ·{' '}
              {t(`Prize expiry ${a.Expiry}`)} {a.Expiry === 'days' && a.Days}{' '}
              {a.Expiry === 'date' &&
                new Date(a.ExpireAt * 1000).toLocaleString()}{' '}
              · {t(`Point scope ${a.Scope || 'all'}`)}{' '}
              {admin && (
                <span>
                  {' '}
                  #{a.ActivityID} v{a.Revision}
                </span>
              )}
            </p>
          ))}
        </div>
      )}
    </div>
  )
}

function Enter({ row, items }: { row: Contest; items: Entry[] }) {
  const { t } = useTranslation()
  const [page, setPage] = useState(0)
  const uid = useAuthStore((s) => s.auth.user?.id) ?? 0
  const q = useOperation<{ Rows: Work[]; Total: number }>(
    `/api/community/works?sort=mine&page=${page}`,
    uid
  )
  const mutation = useContestAction()
  const { register, handleSubmit } = useForm<{ WorkID: string }>()
  const r = row.Rule
  const entered = new Set(items.filter((w) => w.Mine).map((w) => w.WorkID))
  const choices = q.data?.Rows?.filter(
    (w) =>
      w.Status === 'published' &&
      w.Reviewed &&
      !entered.has(w.ID) &&
      (r.Media === 'any' || r.Media === w.Kind) &&
      (!r.Category || w.Category === r.Category) &&
      (!r.Model || w.Model === r.Model) &&
      (r.Kind !== 'workflow' || w.Origin === 'canvas')
  )
  return (
    <form
      className='bg-muted/40 flex flex-wrap items-end gap-2 rounded-xl border p-4'
      onSubmit={handleSubmit(({ WorkID }) => {
        if (
          !choices?.some((w) => w.ID === WorkID) ||
          !window.confirm(
            [
              t('Submit this public work? Entries cannot be replaced.'),
              r.WithdrawOnJudgeBlock &&
                t(
                  'If you block an assigned judge before reviews close, entries they have not scored are permanently withdrawn.'
                ),
            ]
              .filter(Boolean)
              .join('\n')
          )
        ) {
          return
        }
        mutation.mutate({
          action: 'enter',
          body: { ID: row.ID, Revision: row.Revision, WorkID },
        })
      })}
    >
      <label className='min-w-0 flex-1'>
        {t('Reviewed public work')}
        <select className={selectClass} required {...register('WorkID')}>
          <option value=''>{t('Choose an eligible work')}</option>
          {choices?.map((w) => (
            <option key={w.ID} value={w.ID}>
              {w.Title}
            </option>
          ))}
        </select>
      </label>
      <Button type='submit' disabled={!choices?.length || mutation.isPending}>
        {t('Enter contest')}
      </Button>
      <a className='text-primary py-2 underline' href='/community?view=mine'>
        {t('My works')}
      </a>
      {q.error && <p role='alert'>{t('Records unavailable')}</p>}
      {(page > 0 || (q.data?.Total ?? 0) > 20) && (
        <div className='flex w-full items-center gap-2'>
          <Button
            variant='outline'
            type='button'
            disabled={page === 0}
            onClick={() => setPage(page - 1)}
          >
            {t('Previous')}
          </Button>
          <span>{page + 1}</span>
          <Button
            variant='outline'
            type='button'
            disabled={(page + 1) * 20 >= (q.data?.Total ?? 0)}
            onClick={() => setPage(page + 1)}
          >
            {t('Next')}
          </Button>
        </div>
      )}
    </form>
  )
}

function Score({ row, entry }: { row: Contest; entry: Entry }) {
  const { t } = useTranslation()
  const mutation = useContestAction()
  const { register, handleSubmit } = useForm<{ Scores: number[] }>()
  return (
    <form
      className='space-y-2'
      onSubmit={handleSubmit(({ Scores }) => {
        if (
          window.confirm(t('Submit final scores? Scores cannot be changed.'))
        ) {
          mutation.mutate({
            action: 'score',
            body: {
              ID: row.ID,
              Revision: row.Revision,
              EntryID: entry.ID,
              Scores,
            },
          })
        }
      })}
    >
      {row.Rule.Criteria?.map((c, i) => (
        <label key={c.Name} className='flex items-center justify-between gap-2'>
          {c.Name} · {c.Weight}%
          <Input
            type='number'
            required
            min={0}
            max={100}
            step={1}
            className='w-24'
            {...register(`Scores.${i}`, { valueAsNumber: true })}
          />
        </label>
      ))}
      <Button type='submit' disabled={mutation.isPending}>
        {t('Submit jury scores')}
      </Button>
    </form>
  )
}

export function Entries({
  row,
  items,
  admin = false,
}: {
  row: Contest
  items: Entry[]
  admin?: boolean
}) {
  const { t } = useTranslation()
  const mutation = useContestAction()
  if (!items.length) {
    return <p className='text-muted-foreground'>{t('No visible entries')}</p>
  }
  return (
    <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-3'>
      {items.map((w) => (
        <article
          key={w.ID}
          className='bg-card min-w-0 space-y-3 rounded-xl border p-3'
        >
          <a className='block space-y-2' href={`/community?work=w${w.WorkID}`}>
            <img
              loading='lazy'
              alt=''
              className='bg-muted aspect-video w-full rounded-lg object-contain'
              src={`/api/community/cover/${w.WorkID}`}
            />
            <h3 className='font-medium break-words'>
              {w.Place > 0 && (
                <span className='text-primary'>#{w.Place} · </span>
              )}
              {w.Title}
            </h3>
          </a>
          {(admin || row.Ranked) && (
            <p className='text-muted-foreground text-xs'>
              {t('Contest votes')} {w.Votes} · {t('Reviews received')}{' '}
              {w.Reviews} · {t('Contest score')} {(w.Total / 100).toFixed(2)}
            </p>
          )}
          {w.Award && (
            <p className='font-medium text-amber-700 dark:text-amber-400'>
              {w.Award}
            </p>
          )}
          {admin &&
            w.Jury?.map((judge) => (
              <p key={judge.JudgeID} className='text-muted-foreground text-xs'>
                {t('Contest judge IDs')} #{judge.JudgeID} ·{' '}
                {judge.Scores.join(' / ')} · {t('Contest score')}{' '}
                {(judge.Weighted / 100).toFixed(2)}
              </p>
            ))}
          {w.RewardState && (
            <p className='text-xs break-all'>
              {t('Prize status')} ·{' '}
              {w.RewardState === 'pending'
                ? t('Reservation pending')
                : t(`Ops ${w.RewardState}`)}{' '}
              {admin && w.RewardID !== '0' && `#${w.RewardID}`}
            </p>
          )}
          {!admin && !w.Mine && w.Voted && <p>{t('Vote recorded')}</p>}
          {!admin && !w.Mine && w.Scored && <p>{t('Scores recorded')}</p>}
          {!admin && row.CanVote && !w.Mine && !w.Voted && !w.Excluded && (
            <Button
              type='button'
              disabled={mutation.isPending}
              onClick={() => {
                if (
                  window.confirm(
                    t('Cast one final vote? Votes cannot be withdrawn.')
                  )
                ) {
                  mutation.mutate({
                    action: 'vote',
                    body: { ID: row.ID, Revision: row.Revision, EntryID: w.ID },
                  })
                }
              }}
            >
              {t('Vote for this work')}
            </Button>
          )}
          {!admin && row.CanScore && !w.Mine && !w.Scored && !w.Excluded && (
            <Score row={row} entry={w} />
          )}
        </article>
      ))}
    </div>
  )
}

// The server filters withdrawn, blocked and superseded publications before returning entries.
export function ContestPage({ id }: { id?: string }) {
  const { t } = useTranslation()
  const query = useContest(id)
  const row = query.data?.Rows[0]
  return (
    <main className='bg-muted/20 h-full overflow-auto'>
      <div className='mx-auto max-w-6xl space-y-5 p-4 text-sm md:p-7'>
        <header className='flex flex-wrap items-center gap-3'>
          <h1 className='mr-auto text-2xl font-semibold'>
            {t('Creative contests')}
          </h1>
          {id && (
            <a className='text-primary' href='/contests'>
              {t('All contests')}
            </a>
          )}
          <a className='text-primary' href='/community'>
            {t('Community')}
          </a>
          <Button variant='outline' onClick={() => void query.refetch()}>
            {t('Refresh')}
          </Button>
        </header>
        {query.isLoading && <p>{t('Loading...')}</p>}
        {query.error && <p role='alert'>{t('Contests are unavailable.')}</p>}
        {!query.error &&
          query.data &&
          (!id ? (
            <div className='grid gap-4 lg:grid-cols-2'>
              {query.data.Rows.length === 0 && (
                <p>{t('No contests published')}</p>
              )}
              {query.data.Rows.map((c) => (
                <article
                  key={c.ID}
                  className='bg-card space-y-4 rounded-xl border p-5'
                >
                  <ContestInfo row={c} />
                  <a
                    className='text-primary underline'
                    href={`/contests?contest=c${c.ID}`}
                  >
                    {t('View entries')}
                  </a>
                </article>
              ))}
            </div>
          ) : (
            row && (
              <>
                <section className='bg-card space-y-3 rounded-xl border p-5'>
                  <ContestInfo row={row} />
                  <p className='text-muted-foreground text-xs'>
                    {t(
                      'Votes require an active account registered before voting opens. One final vote per work. No self-voting. Daily limits reset at midnight Beijing time.'
                    )}
                  </p>
                  <p className='text-muted-foreground text-xs'>
                    {t(
                      'Vote scores use the leading vote count as the denominator. Ties use vote count, then entry time. A positive score is required and each author wins at most one prize.'
                    )}
                  </p>
                </section>
                <p className='text-muted-foreground text-xs'>
                  {t(
                    'Judges cannot vote. Direct referral partners cannot vote for or score each other. Blocking an assigned judge prevents entry.'
                  )}
                </p>
                {row.CanEnter && <Enter row={row} items={query.data.Items} />}
                <Entries row={row} items={query.data.Items} />
              </>
            )
          ))}
      </div>
    </main>
  )
}
