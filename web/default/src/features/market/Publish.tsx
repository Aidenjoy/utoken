import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { useCommunity } from '@/features/community/lib/api'
import type { Page, Work } from '@/features/community/lib/types'
import { Pager } from '@/features/notifications/Pager'

import {
  base,
  selectStyle,
  useMarketChange,
  type Spec,
  type Source,
  type Template,
} from './api'
import { Categories, NodeEditor } from './Shared'

function Cover({ id, set }: { id: string; set: (id: string) => void }) {
  const { t } = useTranslation()
  const [page, go] = useState(0)
  const works = useCommunity<Page<Work>>(`works?sort=mine&page=${page}`)
  const rows =
    works.data?.Rows?.filter((w) => w.Reviewed && w.Status === 'published') ??
    []
  return (
    <div className='space-y-2'>
      <label className='grid gap-1'>
        {t('Example from my approved works')}
        <select
          className={selectStyle}
          value={id}
          onChange={(e) => set(e.target.value)}
        >
          <option value='0'>{t('No cover')}</option>
          {id !== '0' && !rows.some((w) => w.ID === id) && (
            <option value={id}>#{id}</option>
          )}
          {rows.map((w) => (
            <option key={w.ID} value={w.ID}>
              {w.Title}
            </option>
          ))}
        </select>
      </label>
      {id !== '0' && (
        <img
          src={`/api/community/cover/${id}`}
          alt={t('View example')}
          className='h-28 max-w-full rounded-xl object-contain'
        />
      )}
      {works.data && <Pager index={page} total={works.data.Total} go={go} />}
      {works.isError && <p role='alert'>{t('Unable to load examples')}</p>}
    </div>
  )
}

export function Publisher({
  template,
  close,
}: {
  template?: Template
  close: () => void
}) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [page, go] = useState(0)
  const [view, choose] = useState('canvas')
  const [source, select] = useState<Source | undefined>(
    template?.Source && template.SourceID
      ? {
          Source: template.Source,
          SourceID: template.SourceID,
          Nodes: template.Nodes,
        }
      : undefined
  )
  const [spec, set] = useState<Spec>({
    Title: template?.Title ?? '',
    Description: template?.Description ?? '',
    CoverID: template?.CoverID ?? '0',
    Category: template?.Category ?? 'workflow',
    Nodes: template?.Nodes ?? [],
  })
  const sources = useCommunity<Page<Source>>(
    `${base}/sources?view=${view}&page=${page}`,
    false,
    !source
  )
  const change = useMarketChange<Template>()
  return (
    <section className='bg-card mx-auto max-w-3xl space-y-4 rounded-xl border p-4 text-sm'>
      <header className='flex flex-wrap items-center justify-between gap-2'>
        <h2 className='font-semibold'>
          {template
            ? t('Prepare a new version')
            : t('Create from a settled project')}
        </h2>
        <Button variant='ghost' disabled={change.isPending} onClick={close}>
          {t('Cancel')}
        </Button>
      </header>
      {!source ? (
        <div className='grid gap-3'>
          <p>
            {t(
              'Select a successful job with matching canvas models. Source prompts and private media are never imported.'
            )}
          </p>
          <select
            className={selectStyle}
            aria-label={t('Project source')}
            value={view}
            onChange={(e) => {
              choose(e.target.value)
              go(0)
            }}
          >
            <option value='canvas'>{t('Canvas workflow')}</option>
            <option value='workbench'>{t('Workbench')}</option>
            <option value='director'>{t('Video factory')}</option>
          </select>
          {sources.data?.Rows?.map((s) => (
            <button
              key={s.SourceID}
              type='button'
              className='hover:bg-muted space-y-1 rounded-xl border p-3 text-left break-words'
              onClick={() => {
                select(s)
                set({ ...spec, Nodes: s.Nodes })
              }}
            >
              <strong>#{s.SourceID}</strong>
              <p>{s.Nodes.map((n) => n.Model).join(' · ')}</p>
            </button>
          ))}
          {sources.isError && (
            <p role='alert'>{t('Unable to load projects')}</p>
          )}
          {sources.data && !sources.data.Rows?.length && (
            <p>{t('No supported jobs on this page.')}</p>
          )}
          {sources.data && (
            <Pager index={page} go={go} total={sources.data.Total} />
          )}
        </div>
      ) : (
        <form
          onSubmit={(e) => {
            e.preventDefault()
            change.mutate(
              {
                action: 'save',
                body: {
                  ID: template?.ID,
                  Revision: template?.Revision,
                  Source: source.Source,
                  SourceID: source.SourceID,
                  ...spec,
                },
              },
              {
                onSuccess: () => {
                  close()
                  void navigate({ to: '/templates', search: { view: 'mine' } })
                },
              }
            )
          }}
        >
          <fieldset disabled={change.isPending} className='grid gap-3'>
            <p>
              {t('Source project')} #{source.SourceID}
            </p>
            <label>
              {t('Template title')}
              <Input
                required
                maxLength={120}
                value={spec.Title}
                onChange={(e) => set({ ...spec, Title: e.target.value })}
              />
            </label>
            <Categories
              value={spec.Category}
              set={(Category) => set({ ...spec, Category })}
            />
            <label>
              {t('Description')}
              <Textarea
                maxLength={1200}
                value={spec.Description}
                onChange={(e) => set({ ...spec, Description: e.target.value })}
              />
            </label>
            <Cover
              id={spec.CoverID}
              set={(CoverID) => set({ ...spec, CoverID })}
            />
            <p className='text-muted-foreground'>
              {t(
                'Only enter prompts you want to share. Leave a prompt blank to ask the user for their own input.'
              )}
            </p>
            {spec.Nodes.map((node, i) => (
              <div key={node.Key} className='rounded-xl border p-3'>
                <NodeEditor
                  shared
                  node={node}
                  set={(next) =>
                    set({
                      ...spec,
                      Nodes: spec.Nodes.map((n, index) =>
                        index === i ? next : n
                      ),
                    })
                  }
                />
              </div>
            ))}
            <label className='flex items-center gap-2'>
              <input required type='checkbox' />
              {t(
                'I have the right to share these parameters and public prompts.'
              )}
            </label>
            {change.isError && (
              <p role='alert' className='text-destructive'>
                {change.error.message}
              </p>
            )}
            <Button type='submit'>{t('Save template draft')}</Button>
          </fieldset>
        </form>
      )}
    </section>
  )
}
