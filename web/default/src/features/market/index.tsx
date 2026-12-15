import { Link, useNavigate } from '@tanstack/react-router'
import { Bookmark, Boxes, Copy, Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { useCommunity } from '@/features/community/lib/api'
import { Pager } from '@/features/notifications/Pager'
import { useAuthStore } from '@/stores/auth-store'

import { base, useMarketChange, type List, type Template } from './api'
import { Projects } from './Projects'
import { Publisher } from './Publish'
import { Categories, TemplatePreview } from './Shared'

export { MarketAdmin } from './MarketAdmin'

type Search = {
  template?: string
  creator?: number
  view?: 'mine' | 'favorites' | 'top' | 'projects' | 'create'
}

function Entry({
  row,
  detail,
  mine,
  policy,
  edit,
}: {
  row: Template
  detail: boolean
  mine: boolean
  policy: List
  edit: (row: Template) => void
}) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const change = useMarketChange<Template>()
  function act(action: string) {
    if (
      action === 'archive' &&
      !window.confirm(t('Archive this template permanently?'))
    ) {
      return
    }
    if (
      action === 'submit' &&
      !window.confirm(
        t('Submit these public parameters and prompts for publication?')
      )
    ) {
      return
    }
    change.mutate(
      {
        action,
        body: { ID: row.ID, Revision: row.Revision, Favorite: !row.Favorite },
      },
      {
        onSuccess: () => {
          if (action === 'copy') {
            void navigate({ to: '/templates', search: { view: 'projects' } })
          }
        },
      }
    )
  }
  return (
    <article className='bg-card min-w-0 space-y-3 rounded-2xl border p-4'>
      <TemplatePreview row={row} details={detail || mine} />
      {detail && (
        <p className='text-sm font-medium'>
          {row.Estimate === undefined
            ? t('Current model or plan unavailable')
            : `${t('Estimated points at current rates')} · ${row.Estimate}`}
        </p>
      )}
      <fieldset
        disabled={change.isPending}
        className='flex flex-wrap items-center gap-2'
      >
        {mine ? (
          <>
            {policy.Publishing &&
              ['draft', 'withdrawn', 'rejected'].includes(row.Status) && (
                <Button variant='outline' onClick={() => edit(row)}>
                  {t('Prepare a new version')}
                </Button>
              )}
            {policy.Publishing && row.Status === 'draft' && (
              <Button onClick={() => act('submit')}>
                {t('Submit template')}
              </Button>
            )}
            {['submitted', 'published'].includes(row.Status) && (
              <Button variant='outline' onClick={() => act('withdraw')}>
                {t('Withdraw template')}
              </Button>
            )}
            {row.Status !== 'archived' && (
              <Button variant='destructive' onClick={() => act('archive')}>
                {t('Archive template')}
              </Button>
            )}
          </>
        ) : (
          <>
            {detail ? (
              <Button
                disabled={row.Estimate === undefined}
                onClick={() => act('copy')}
              >
                <Copy />
                {t('Copy to my projects')}
              </Button>
            ) : (
              <Link
                className='text-sm font-medium underline'
                to='/templates'
                search={{ template: `t${row.ID}` }}
              >
                {t('Template details')}
              </Link>
            )}
            {policy.Interactions && (
              <Button variant='outline' onClick={() => act('favorite')}>
                <Bookmark fill={row.Favorite ? 'currentColor' : 'none'} />
                {row.Favorite ? t('Remove bookmark') : t('Bookmark template')}
              </Button>
            )}
          </>
        )}
      </fieldset>
      {change.isError && (
        <p className='text-destructive' role='alert'>
          {change.error.message}
        </p>
      )}
    </article>
  )
}

export function TemplateMarket(props: Search) {
  const uid = useAuthStore((s) => s.auth.user?.id)
  if (!uid) return null
  return <Market key={uid} {...props} />
}

function Market({ template, creator, view }: Search) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [page, go] = useState(0)
  const [category, filter] = useState('')
  const [editing, edit] = useState<Template>()
  const mode = template ? undefined : view
  const query = new URLSearchParams({ page: String(page), category })
  if (mode && mode !== 'projects' && mode !== 'create') query.set('view', mode)
  if (template) query.set('template', template.slice(1))
  if (creator) query.set('creator', String(creator))
  const q = useCommunity<List>(`${base}?${query}`)
  const data = q.data
  const tabs: [Search['view'], string][] = [
    [undefined, t('Browse templates')],
    ['mine', t('My templates')],
    ['projects', t('My copies')],
  ]
  if (data?.Interactions) tabs.push(['favorites', t('Bookmarked templates')])
  if (data?.Boards) tabs.push(['top', t('Template usage chart')])
  const publishing = !!data?.Publishing && (mode === 'create' || !!editing)
  return (
    <main className='mx-auto w-full max-w-6xl space-y-5 px-4 py-6 md:px-8'>
      <header className='flex flex-wrap items-center justify-between gap-3'>
        <h1 className='flex items-center gap-2 text-2xl font-semibold'>
          <Boxes />
          {t('Template market')}
        </h1>
        {data?.Publishing && !publishing && (
          <Button
            onClick={() =>
              void navigate({ to: '/templates', search: { view: 'create' } })
            }
          >
            <Plus />
            {t('New template')}
          </Button>
        )}
      </header>
      <nav
        className='flex flex-wrap items-center gap-2'
        aria-label={t('Template market')}
      >
        {tabs.map(([v, name]) => (
          <Link
            key={name}
            to='/templates'
            search={{ view: v }}
            className='aria-[current=page]:bg-muted rounded-lg border px-3 py-2 text-sm hover:underline'
            aria-current={
              mode === v && !creator && !template ? 'page' : undefined
            }
          >
            {name}
          </Link>
        ))}
      </nav>
      {q.isLoading && <p role='status'>{t('Loading...')}</p>}
      {q.isError && <p role='alert'>{t('Templates unavailable')}</p>}
      {data && publishing && (
        <Publisher
          template={editing}
          close={() => {
            edit(undefined)
            if (mode === 'create') {
              void navigate({ to: '/templates', search: { view: 'mine' } })
            }
          }}
        />
      )}
      {data && mode === 'projects' && <Projects />}
      {data && !publishing && mode === 'create' && (
        <p>{t('Publishing is disabled.')}</p>
      )}
      {data && !publishing && mode !== 'projects' && mode !== 'create' && (
        <>
          {!template && (
            <div className='flex flex-wrap items-center gap-2'>
              {creator && <span>#{creator}</span>}
              <Categories
                all
                value={category}
                set={(v) => {
                  go(0)
                  filter(v)
                }}
              />
              {mode === 'top' && (
                <p className='text-muted-foreground text-sm'>
                  {t('Ranked by distinct verified users.')}
                </p>
              )}
            </div>
          )}
          {!data.Rows.length && <p>{t('No matching templates.')}</p>}
          <div
            className={
              template
                ? 'mx-auto max-w-3xl'
                : 'grid items-start gap-4 sm:grid-cols-2 lg:grid-cols-3'
            }
          >
            {data.Rows.map((row) => (
              <Entry
                key={row.ID}
                row={row}
                policy={data}
                edit={edit}
                detail={!!template}
                mine={mode === 'mine'}
              />
            ))}
          </div>
          <Pager index={page} total={data.Total} go={go} />
        </>
      )}
    </main>
  )
}
