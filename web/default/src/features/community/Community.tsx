import { Link } from '@tanstack/react-router'
import { ArrowUpRight, GalleryVerticalEnd, Plus } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'

import { CreatorPage, Creators } from './CreatorPage'
import { CaseHistory, Discussion } from './Discussion'
import { Gallery } from './Gallery'
import { CaseAction, WorkActions } from './Interactions'
import { useCommunity } from './lib/api'
import type { Query, Settings, Work } from './lib/types'
import { OwnerActions, Publication } from './Publication'
import { Avatar, CreatorLink, Notice, Status, WorkMedia } from './Shared'

function WorkDetail({ id, cfg }: { id: string; cfg: Settings }) {
  const { t } = useTranslation()
  const q = useCommunity<Work>(`work?id=${id}`)
  const work = q.data
  if (!work) {
    return <Notice error={q.isError} busy={q.isLoading} retry={q.refetch} />
  }
  const own = work.UserID === cfg.Me.UserID
  const visible = work.Status === 'published' && !cfg.Restricted
  return (
    <>
      <article className='bg-card grid items-start gap-5 rounded-2xl border p-4 md:p-6 lg:grid-cols-[minmax(0,1fr)_minmax(18rem,32%)]'>
        <WorkMedia work={work} full key={work.Revision} />
        <div className='min-w-0 space-y-4 break-words'>
          <div className='flex flex-wrap gap-2'>
            {own && <Status state={work.Status} />}
            {cfg.Policy.Recommendations && work.Featured && (
              <Badge>{t('Featured')}</Badge>
            )}
            {work.Category && (
              <Badge variant='secondary'>{work.Category}</Badge>
            )}
          </div>
          <h2 className='text-2xl font-semibold'>{work.Title}</h2>
          {!cfg.Restricted && <CreatorLink author={work.Author} />}
          {work.Description && (
            <p className='leading-relaxed whitespace-pre-wrap'>
              {work.Description}
            </p>
          )}
          <p className='text-muted-foreground text-xs'>
            {work.Origin} · {work.Model}
          </p>
          {work.Tags?.length > 0 && (
            <p className='text-muted-foreground text-xs'>
              {work.Tags.map((tag) => `#${tag}`).join(' ')}
            </p>
          )}
          {work.Prompt && (
            <details className='bg-muted rounded-xl p-3'>
              <summary className='cursor-pointer font-medium'>
                {t('Public prompt')}
              </summary>
              <p className='mt-2 whitespace-pre-wrap'>{work.Prompt}</p>
            </details>
          )}
          {cfg.Policy.Templates &&
            visible &&
            work.TemplateID &&
            work.TemplateID !== '0' && (
              <a
                href={`/templates?template=t${work.TemplateID}`}
                className='text-primary inline-flex items-center gap-1 hover:underline'
              >
                {t('View linked template')}
                <ArrowUpRight className='size-4' />
              </a>
            )}
          {visible && cfg.Policy.Interactions && (
            <WorkActions work={work} own={own} />
          )}
          {visible && !cfg.Policy.Interactions && !own && (
            <CaseAction target='work' id={work.ID} />
          )}
          {own && work.Reason && (
            <p className='text-muted-foreground'>{work.Reason}</p>
          )}
          {own && (
            <OwnerActions
              key={`${work.Revision}:${work.TemplateID}:${cfg.Revision}`}
              work={work}
              cfg={cfg}
            />
          )}
        </div>
      </article>
      {visible && cfg.Policy.Comments && <Discussion cfg={cfg} work={work} />}
    </>
  )
}

function Content({ query, cfg }: { query: Query; cfg: Settings }) {
  const p = cfg.Policy
  if (query.work) return <WorkDetail id={query.work.slice(1)} cfg={cfg} />
  if (query.view === 'blocks') return <Creators blocked />
  if (query.view === 'comments') return <Discussion cfg={cfg} />
  if (query.view === 'cases') return <CaseHistory />
  if (query.view === 'mine' || cfg.Restricted) {
    return <Gallery cfg={cfg} collection='mine' />
  }
  if (query.creator) return <CreatorPage uid={query.creator} cfg={cfg} />
  if (query.publish && p.Publishing) return <Publication policy={p} />
  if (query.view === 'leaders' && p.Boards && p.Leaders) {
    return <Creators blocked={false} />
  }
  if (query.view === 'saved' && p.Interactions) {
    return <Gallery cfg={cfg} collection='saved' />
  }
  if (query.view || query.publish || (query.contest && !p.Contests)) {
    return <Notice error />
  }
  return <Gallery cfg={cfg} contest={query.contest?.slice(1)} />
}

export function Community({ query }: { query: Query }) {
  const { t } = useTranslation()
  const q = useCommunity<Settings>('config')
  if (!q.data) {
    return <Notice error={q.isError} busy={q.isLoading} retry={q.refetch} />
  }
  const cfg = q.data
  const p = cfg.Policy
  if (!p.Enabled) {
    return <Notice message={t('The community is currently closed.')} />
  }
  const tabs: [Query['view'], string][] = []
  if (!cfg.Restricted) {
    tabs.push([undefined, t('Explore works')])
    if (p.Boards && p.Leaders) tabs.push(['leaders', t('Creator chart')])
    if (p.Interactions) tabs.push(['saved', t('Bookmarks')])
  }
  tabs.push(
    ['mine', t('My works')],
    ['comments', t('My comments')],
    ['blocks', t('Blocked creators')],
    ['cases', t('Reports and appeals')]
  )
  const tabClass =
    'hover:text-foreground inline-flex items-center gap-1 border-b-2 border-transparent px-1 py-3 whitespace-nowrap'
  const active = cfg.Restricted && !query.view ? 'mine' : query.view
  return (
    <main
      key={`${cfg.Me.UserID}:${JSON.stringify(query)}:${cfg.Restricted}`}
      className='h-full min-w-0 overflow-y-auto'
    >
      <div className='mx-auto max-w-7xl space-y-5 px-4 py-5 text-sm md:p-8'>
        <header className='flex min-w-0 flex-wrap items-center justify-between gap-4'>
          <h1 className='flex items-center gap-3 text-2xl font-semibold tracking-tight'>
            <span className='bg-primary/10 text-primary rounded-xl p-2'>
              <GalleryVerticalEnd className='size-5' />
            </span>
            {t('Community gallery')}
          </h1>
          {!cfg.Restricted && (
            <div className='flex flex-wrap items-center gap-3'>
              <Link
                to='/community'
                search={{ creator: cfg.Me.UserID }}
                className='hover:text-primary inline-flex items-center gap-2'
              >
                <Avatar author={cfg.Me} />
                {t('My profile')}
              </Link>
              {p.Publishing && !query.publish && (
                <Link
                  className='bg-primary text-primary-foreground inline-flex h-9 items-center gap-1.5 rounded-lg px-4 font-medium hover:opacity-90'
                  to='/community'
                  search={{ publish: 1 }}
                >
                  <Plus className='size-4' />
                  {t('Share a work')}
                </Link>
              )}
            </div>
          )}
        </header>
        {cfg.Restricted && (
          <section className='bg-muted flex flex-wrap items-center justify-between gap-2 rounded-xl p-4'>
            {t(
              'Your community access is restricted. You can manage your content or appeal.'
            )}
            <CaseAction target='user' user={cfg.Me.UserID} appeal />
          </section>
        )}
        <nav
          aria-label={t('Community gallery')}
          className='text-muted-foreground flex flex-wrap gap-x-4 border-b'
        >
          {tabs.map(([view, name]) => {
            const current =
              active === view && !query.work && !query.publish && !query.creator
            return (
              <Link
                to='/community'
                key={view ?? 'all'}
                search={view ? { view } : {}}
                aria-current={current ? 'page' : undefined}
                className={cn(
                  tabClass,
                  current && 'border-primary text-foreground font-semibold'
                )}
              >
                {name}
              </Link>
            )
          })}
          {!cfg.Restricted && p.Templates && (
            <a href='/templates' className={tabClass}>
              {t('Template market')}
              <ArrowUpRight className='size-3.5' />
            </a>
          )}
          {!cfg.Restricted && p.Templates && p.Boards && (
            <a href='/templates?view=top' className={tabClass}>
              {t('Template chart')}
              <ArrowUpRight className='size-3.5' />
            </a>
          )}
          {!cfg.Restricted && p.Contests && (
            <a href='/contests' className={tabClass}>
              {t('Creative contests')}
              <ArrowUpRight className='size-3.5' />
            </a>
          )}
        </nav>
        <Content query={query} cfg={cfg} />
      </div>
    </main>
  )
}
