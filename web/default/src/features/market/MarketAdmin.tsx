import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useCommunity } from '@/features/community/lib/api'
import { Pager } from '@/features/notifications/Pager'

import { adminBase, useMarketChange, type List, type Template } from './api'
import { TemplatePreview } from './Shared'

function Review({
  row,
  uid,
  role,
}: {
  row: Template
  uid: number
  role: number
}) {
  const { t } = useTranslation()
  const [reason, set] = useState('')
  const [exclusive, check] = useState(row.MemberOnly)
  const change = useMarketChange<Template>(true)
  const review =
    !row.Approved &&
    row.UserID !== uid &&
    ['submitted', 'published'].includes(row.Status)
  function act(action: string) {
    if (!window.confirm(t('Apply this template decision?'))) return
    change.mutate({
      action,
      body: {
        ID: row.ID,
        Revision: row.Revision,
        Reason: reason.trim(),
        MemberOnly: action === 'approve' ? exclusive : !row.MemberOnly,
        Quality: !row.Quality,
      },
    })
  }
  return (
    <article className='bg-card min-w-0 space-y-3 rounded-xl border p-4'>
      <p className='text-muted-foreground text-xs break-all'>
        #{row.ID} · {t('Verified uses')} {row.Uses}
      </p>
      <TemplatePreview row={row} details />
      {role >= 10 &&
        (review ||
          row.Status === 'published' ||
          (row.Status === 'hidden' && row.UserID !== uid)) && (
          <>
            <Input
              aria-label={t('Decision reason')}
              placeholder={t('Decision reason')}
              maxLength={160}
              value={reason}
              onChange={(e) => set(e.target.value)}
            />
            {review && (
              <label className='flex items-center gap-2 text-sm'>
                <input
                  type='checkbox'
                  checked={exclusive}
                  onChange={(e) => check(e.target.checked)}
                />
                {t('Members only')}
              </label>
            )}
            <fieldset
              className='flex flex-wrap gap-2'
              disabled={!reason.trim() || change.isPending}
            >
              {review && (
                <>
                  <Button onClick={() => act('approve')}>
                    {t('Approve template')}
                  </Button>
                  <Button variant='destructive' onClick={() => act('reject')}>
                    {t('Reject template')}
                  </Button>
                </>
              )}
              {row.Status === 'published' && (
                <>
                  {row.Approved && row.UserID !== uid && (
                    <>
                      <Button variant='outline' onClick={() => act('quality')}>
                        {row.Quality
                          ? t('Remove featured status')
                          : t('Feature template')}
                      </Button>
                      <Button variant='outline' onClick={() => act('access')}>
                        {row.MemberOnly
                          ? t('Open to all users')
                          : t('Limit to members')}
                      </Button>
                    </>
                  )}
                  <Button variant='destructive' onClick={() => act('hide')}>
                    {t('Hide template')}
                  </Button>
                </>
              )}
              {row.Status === 'hidden' && (
                <Button onClick={() => act('restore')}>
                  {t('Restore template')}
                </Button>
              )}
            </fieldset>
            {change.isError && <p role='alert'>{change.error.message}</p>}
          </>
        )}
    </article>
  )
}

export function MarketAdmin({ uid, role }: { uid: number; role: number }) {
  const { t } = useTranslation()
  const [page, go] = useState(0)
  const q = useCommunity<List>(`${adminBase}?page=${page}`, true)
  return (
    <section className='space-y-4'>
      <h2 className='text-lg font-semibold'>{t('Template management')}</h2>
      {q.isError && <p role='alert'>{t('Templates unavailable')}</p>}
      {q.data && !q.data.Rows.length && <p>{t('No templates to review.')}</p>}
      <div className='grid items-start gap-4 xl:grid-cols-2'>
        {q.data?.Rows.map((row) => (
          <Review
            key={`${row.ID}-${row.Revision}`}
            row={row}
            uid={uid}
            role={role}
          />
        ))}
      </div>
      {q.data && <Pager index={page} total={q.data.Total} go={go} />}
    </section>
  )
}
