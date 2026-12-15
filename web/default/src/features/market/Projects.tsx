import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  readMedia,
  useCanvas,
  type Estimate,
  type Run,
} from '@/features/canvas/api'
import { useCommunity } from '@/features/community/lib/api'
import type { Page } from '@/features/community/lib/types'
import { Pager } from '@/features/notifications/Pager'
import { write } from '@/features/operation/lib/api'

import { base, useMarketChange, type Workspace } from './api'
import { NodeEditor } from './Shared'

type Media = { Image?: File; Mask?: File; Audio?: File }
type Quoted = Estimate & {
  RequestID: string
  Inputs: { Image: string; Mask: string; Audio: string; Quote: string }[]
}

function Receipt({ id }: { id: string }) {
  const { t } = useTranslation()
  const history = useCanvas<Run[]>(`runs?id=${id}`, 3000)
  const run = history.data?.[0]
  return (
    <section role='status' className='bg-muted space-y-1 rounded-xl p-3'>
      <p className='break-all'>
        {t('Workflow submitted')} #{id}
      </p>
      {run && (
        <p>
          {t('Frozen')} {run.Frozen} · {t('Settled')} {run.Settled} ·{' '}
          {t('Returned')} {run.Returned}
        </p>
      )}
      <Link to='/canvas' className='underline'>
        {t('View results in Canvas')}
      </Link>
    </section>
  )
}

function Project({
  project,
  close,
}: {
  project: Workspace
  close: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const save = useMarketChange<Workspace>()
  const [nodes, set] = useState(project.Nodes)
  const [media, files] = useState<Media[]>(() => nodes.map(() => ({})))
  const [estimate, quote] = useState<Quoted>()
  const [run, submitted] = useState('')
  const [busy, loading] = useState(false)
  const [error, fail] = useState('')
  const dirty = nodes.some(
    (n, i) =>
      n.Quantity !== project.Nodes[i]?.Quantity ||
      n.Prompt !== project.Nodes[i]?.Prompt
  )
  const locked = busy || save.isPending
  const { ID, Revision } = project
  // Only a saved revision can be signed. Retry the very same signed body after an uncertain response.
  async function calculate(confirm: boolean) {
    if (locked || dirty) return
    loading(true)
    fail('')
    try {
      if (confirm && estimate) {
        const result: { ID: string } = await write(`${base}/run`, {
          ID,
          Revision,
          RequestID: estimate.RequestID,
          Inputs: estimate.Inputs,
        })
        submitted(result.ID)
        quote(undefined)
        void client.invalidateQueries({ queryKey: ['canvas'] })
        void client.invalidateQueries({ queryKey: ['rewards'] })
        return
      }
      const size = media.reduce(
        (sum, n) =>
          sum +
          (n.Image?.size ?? 0) +
          (n.Mask?.size ?? 0) +
          (n.Audio?.size ?? 0),
        0
      )
      if (size > 8 * 1024 * 1024) {
        throw new Error(t('Upload up to 8 MiB per workflow.'))
      }
      const Inputs = await Promise.all(
        media.map(async (n) => ({
          Image: await readMedia(n.Image),
          Mask: await readMedia(n.Mask),
          Audio: await readMedia(n.Audio),
        }))
      )
      const RequestID = crypto.randomUUID()
      const offered: Estimate = await write(`${base}/quote`, {
        ID,
        Revision,
        RequestID,
        Inputs,
      })
      quote({
        ...offered,
        RequestID,
        Inputs: Inputs.map((n, i) => ({
          ...n,
          Quote: offered.Offers[i].Quote,
        })),
      })
    } catch (e) {
      fail(e instanceof Error ? e.message : t('Request failed'))
    } finally {
      loading(false)
    }
  }
  return (
    <article className='bg-card mx-auto max-w-3xl space-y-4 rounded-xl border p-4 text-sm'>
      <header className='flex items-start justify-between gap-2'>
        <div className='min-w-0'>
          <h3 className='text-lg font-semibold break-words'>{project.Title}</h3>
          <p className='text-muted-foreground break-all'>
            #{ID} · v{project.Version}
          </p>
        </div>
        <Button variant='ghost' disabled={locked} onClick={close}>
          {t('Close')}
        </Button>
      </header>
      <p>
        {t(
          'Changes are private to this copy. Choose fresh files each time you open it.'
        )}
      </p>
      <fieldset disabled={locked} className='space-y-3'>
        {nodes.map((node, i) => {
          const inputs: (keyof Media)[] = []
          if (node.Capability === 'asr') {
            inputs.push('Audio')
          }
          if (node.CanvasMode) {
            inputs.push('Image')
          }
          if (['edit', 'expand'].includes(node.CanvasMode)) {
            inputs.push('Mask')
          }
          const labels = {
            Image: t('Input image'),
            Mask: t('PNG mask'),
            Audio: t('WAV audio'),
          }
          const types = {
            Image: 'image/jpeg,image/png',
            Mask: 'image/png',
            Audio: 'audio/wav,audio/x-wav',
          }
          return (
            <div key={node.Key} className='grid gap-3 rounded-xl border p-3'>
              <NodeEditor
                node={node}
                set={(next) => {
                  quote(undefined)
                  set(nodes.map((n, index) => (i === index ? next : n)))
                }}
              />
              {inputs.map((k) => (
                <label key={k}>
                  {labels[k]}
                  <Input
                    type='file'
                    accept={types[k]}
                    onChange={(e) => {
                      quote(undefined)
                      files(
                        media.map((n, j) =>
                          i === j ? { ...n, [k]: e.target.files?.[0] } : n
                        )
                      )
                    }}
                  />
                </label>
              ))}
            </div>
          )
        })}
        {dirty && (
          <Button
            onClick={() =>
              save.mutate({
                action: 'update',
                body: { ID, Revision, Nodes: nodes },
              })
            }
          >
            {t('Save my inputs')}
          </Button>
        )}
        {!dirty && estimate && (
          <section className='grid gap-2'>
            {estimate.Offers.map((o, i) => (
              <p key={nodes[i].Key}>
                {nodes[i].Key} · {o.Model} · {o.Points} {t('Points')}
              </p>
            ))}
            <strong>
              {t('Estimated total')} {estimate.Total} {t('Points')}
            </strong>
            <div className='flex flex-wrap gap-2'>
              <Button onClick={() => void calculate(true)}>
                {t('Confirm and run template')}
              </Button>
              <Button
                variant='outline'
                onClick={() => {
                  quote(undefined)
                  fail('')
                }}
              >
                {t('Discard quote')}
              </Button>
            </div>
          </section>
        )}
        {!dirty && !estimate && (
          <Button onClick={() => void calculate(false)}>
            {t('Get template quote')}
          </Button>
        )}
      </fieldset>
      {(error || save.isError) && (
        <p role='alert' className='text-destructive'>
          {error || save.error?.message}
        </p>
      )}
      {run && <Receipt id={run} />}
    </article>
  )
}

export function Projects() {
  const { t } = useTranslation()
  const [page, go] = useState(0)
  const [current, choose] = useState('')
  const q = useCommunity<Page<Workspace>>(`${base}/projects?page=${page}`)
  const rows = q.data?.Rows ?? []
  const picked = rows.find((p) => p.ID === current)
  if (q.isError) return <p role='alert'>{t('Unable to load projects')}</p>
  if (picked) {
    return <Project key={picked.ID} project={picked} close={() => choose('')} />
  }
  return (
    <div className='space-y-3'>
      {q.data && !rows.length && <p>{t('No available template copies.')}</p>}
      {rows.map((p) => (
        <article
          className='bg-card flex flex-wrap items-center justify-between gap-2 rounded-xl border p-4'
          key={p.ID}
        >
          <div className='min-w-0'>
            <strong className='break-words'>{p.Title}</strong>
            <p className='text-muted-foreground text-sm break-all'>
              #{p.ID} · v{p.Version}
            </p>
          </div>
          <Button onClick={() => choose(p.ID)}>{t('Edit and run')}</Button>
        </article>
      ))}
      {q.data && <Pager index={page} go={go} total={q.data.Total} />}
    </div>
  )
}
