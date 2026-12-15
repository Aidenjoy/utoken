import { Link } from '@tanstack/react-router'
import { Bookmark, Heart, MessageCircle, Search, Star } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Pager } from '@/features/notifications/Pager'
import { selectClass } from '@/features/operation/Editor'

import { useCommunity } from './lib/api'
import type { Page, Policy, Settings, Work } from './lib/types'
import { OwnerActions } from './Publication'
import { CreatorLink, Notice, Status, WorkMedia } from './Shared'

type Filters = {
  kind: string
  category: string
  tag: string
  q: string
  contest: string
}
type Contest = { ID: string; Rule: { Name: string } }

function GalleryFilters(props: {
  policy: Policy
  filters: Filters
  apply: (filters: Filters) => void
  explore: boolean
}) {
  const { t } = useTranslation()
  const p = props.policy
  const [fields, set] = useState(props.filters)
  const showContests = props.explore && p.Contests
  const contests = useCommunity<{ Rows: Contest[] }>(
    '/api/contests',
    false,
    showContests
  )
  const update = (diff: Partial<Filters>) => {
    const next = { ...fields, ...diff }
    set(next)
    props.apply(next)
  }
  return (
    <form
      className='grid grid-cols-2 gap-2 md:flex md:flex-wrap'
      onSubmit={(e) => {
        e.preventDefault()
        props.apply(fields)
      }}
    >
      <div className='col-span-2 flex min-w-0 gap-2 md:min-w-52 md:flex-1'>
        <Input
          type='search'
          value={fields.q}
          maxLength={60}
          className='h-9'
          placeholder={t('Search titles, descriptions or models')}
          aria-label={t('Search works')}
          onChange={(e) => set({ ...fields, q: e.target.value })}
        />
        <Button size='lg' type='submit'>
          <Search />
          <span className='sr-only'>{t('Search works')}</span>
        </Button>
      </div>
      <select
        value={fields.kind}
        onChange={(e) => update({ kind: e.target.value })}
        aria-label={t('Media type')}
        className={`${selectClass} md:w-32`}
      >
        <option value=''>{t('All media')}</option>
        <option value='image'>{t('Images')}</option>
        <option value='video'>{t('Videos')}</option>
      </select>
      {(['category', 'tag'] as const).map((key) => {
        const options = key === 'category' ? p.Categories : p.Tags
        const name = key === 'category' ? t('All categories') : t('All tags')
        if (!options?.length) {
          return (
            <Input
              className='h-9 md:w-36'
              key={key}
              value={fields[key]}
              aria-label={name}
              placeholder={name}
              maxLength={32}
              onChange={(e) => set({ ...fields, [key]: e.target.value })}
            />
          )
        }
        return (
          <select
            key={key}
            value={fields[key]}
            onChange={(e) => update({ [key]: e.target.value })}
            aria-label={name}
            className={`${selectClass} md:w-36`}
          >
            <option value=''>{name}</option>
            {options.map((o) => (
              <option value={o} key={o}>
                {o}
              </option>
            ))}
          </select>
        )
      })}
      {showContests && (
        <select
          className={`${selectClass} md:w-44`}
          value={fields.contest}
          aria-label={t('Contest entries')}
          onChange={(e) => update({ contest: e.target.value })}
        >
          <option value=''>{t('All contests')}</option>
          {fields.contest &&
            !contests.data?.Rows?.some((c) => c.ID === fields.contest) && (
              <option value={fields.contest}>#{fields.contest}</option>
            )}
          {contests.data?.Rows?.map((c) => (
            <option key={c.ID} value={c.ID}>
              {c.Rule.Name}
            </option>
          ))}
        </select>
      )}
    </form>
  )
}

function Artwork({
  work,
  cfg,
  mine,
}: {
  work: Work
  cfg: Settings
  mine: boolean
}) {
  const { t } = useTranslation()
  return (
    <article className='bg-card min-w-0 space-y-3 rounded-2xl border p-2.5 transition-shadow hover:shadow-md'>
      <Link
        to='/community'
        search={{ work: `w${work.ID}` }}
        aria-label={work.Title}
        className='group relative block space-y-2'
      >
        <WorkMedia work={work} />
        {cfg.Policy.Recommendations && work.Featured && (
          <Badge className='absolute top-2 left-2 bg-amber-100 text-amber-950'>
            <Star />
            {t('Featured')}
          </Badge>
        )}
        <h3 className='truncate px-1 font-medium group-hover:underline'>
          {work.Title}
        </h3>
      </Link>
      <div className='flex min-w-0 flex-wrap items-center justify-between gap-2 px-1'>
        {mine ? (
          <Status state={work.Status} />
        ) : (
          <CreatorLink author={work.Author} />
        )}
        <div className='text-muted-foreground flex items-center gap-2 text-xs tabular-nums'>
          {cfg.Policy.Interactions && (
            <>
              <span className='inline-flex items-center gap-1'>
                <Heart
                  className='size-3.5'
                  fill={work.Liked ? 'currentColor' : 'none'}
                  aria-label={t('Likes')}
                />
                {work.Likes}
              </span>
              <span className='inline-flex items-center gap-1'>
                <Bookmark
                  className='size-3.5'
                  fill={work.Saved ? 'currentColor' : 'none'}
                  aria-label={t('Bookmarks')}
                />
                {work.Saves}
              </span>
            </>
          )}
          {cfg.Policy.Comments && (
            <span className='inline-flex items-center gap-1'>
              <MessageCircle className='size-3.5' aria-label={t('Comments')} />
              {work.Comments}
            </span>
          )}
        </div>
      </div>
      {mine && (
        <>
          {work.Reason && (
            <p className='text-muted-foreground text-xs break-words'>
              {work.Reason}
            </p>
          )}
          <OwnerActions
            key={`${work.Revision}:${work.TemplateID}:${cfg.Revision}`}
            work={work}
            cfg={cfg}
          />
        </>
      )}
    </article>
  )
}

export function Gallery(props: {
  cfg: Settings
  creator?: number
  contest?: string
  collection?: 'mine' | 'saved'
}) {
  const { t } = useTranslation()
  const p = props.cfg.Policy
  const [sort, choose] = useState('latest')
  const [filters, set] = useState<Filters>({
    kind: '',
    category: '',
    tag: '',
    q: '',
    contest: props.contest ?? '',
  })
  const [page, go] = useState(0)
  const tabs = [['latest', t('Latest works')]]
  if (p.Recommendations) {
    tabs.push(['recommended', t('Recommended')], ['featured', t('Featured')])
  }
  if (p.Boards && p.Popular) tabs.push(['popular', t('Popular')])
  if (p.Boards && p.Week) tabs.push(['week', t('Weekly chart')])
  if (p.Boards && p.Month) tabs.push(['month', t('Monthly chart')])
  const active =
    props.collection || (tabs.some(([k]) => k === sort) ? sort : 'latest')
  const query = new URLSearchParams({ sort: active, page: String(page) })
  for (const [k, v] of Object.entries(filters)) {
    if (k === 'contest' && !p.Contests) continue
    if (v.trim()) query.set(k, v.trim())
  }
  if (props.creator) query.set('user', String(props.creator))
  const q = useCommunity<Page<Work>>(`works?${query}`)
  const rows = q.data?.Rows ?? []
  return (
    <section className='space-y-4'>
      {!props.collection && (
        <nav className='flex flex-wrap gap-2' aria-label={t('Sort works')}>
          {tabs.map(([key, title]) => (
            <Button
              key={key}
              size='sm'
              aria-pressed={key === active}
              variant={key === active ? 'default' : 'outline'}
              className='rounded-full px-4'
              onClick={() => {
                choose(key)
                go(0)
              }}
            >
              {title}
            </Button>
          ))}
        </nav>
      )}
      {!props.cfg.Restricted && (
        <GalleryFilters
          explore={!props.collection && !props.creator}
          filters={filters}
          policy={p}
          apply={(v) => {
            set(v)
            go(0)
          }}
        />
      )}
      {!q.data && (
        <Notice error={q.isError} busy={q.isLoading} retry={q.refetch} />
      )}
      {q.data && !rows.length && (
        <Notice message={t('No works match these filters.')} />
      )}
      {q.data && rows.length > 0 && (
        <div className='grid grid-cols-1 gap-4 min-[520px]:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-4'>
          {rows.map((row) => (
            <Artwork
              key={`${row.ID}:${row.Revision}`}
              work={row}
              cfg={props.cfg}
              mine={active === 'mine'}
            />
          ))}
        </div>
      )}
      {q.data && <Pager index={page} go={go} total={q.data.Total} />}
    </section>
  )
}
