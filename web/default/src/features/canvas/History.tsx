import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import { canvasWrite, useCanvas, type Node, type Run } from './api'

type Props = {
  reload: () => void
  copy: (nodes: Node[]) => void
  disabled: boolean
}

// Uncertain results must be reconciled before retrying from history.
export function History({ reload, copy, disabled }: Props) {
  const { t } = useTranslation()
  const [pages, setPages] = useState<string[]>([])
  const [error, setError] = useState('')
  const q = useCanvas<Run[]>(
    pages.length ? `runs?before=${pages.at(-1)}` : 'runs',
    5000
  )
  async function cancel(id: string) {
    if (!window.confirm(t('Confirm this operation?'))) return
    try {
      await canvasWrite('cancel', {
        ID: id,
        RequestID: crypto.randomUUID(),
        Reason: 'canvas cancellation',
        Confirm: true,
      })
      setError('')
    } catch {
      setError(t('Check the latest status before retrying.'))
    }
    reload()
  }
  return (
    <section className='space-y-4'>
      <div className='flex items-center justify-between gap-2'>
        <h2 className='font-semibold'>{t('Workflow history')}</h2>
        <Button variant='outline' size='sm' onClick={reload}>
          {t('Refresh')}
        </Button>
      </div>
      {(q.isError || error) && (
        <p role='alert'>{error || t('Records unavailable')}</p>
      )}
      {!q.data?.length && !q.isError && (
        <p className='text-muted-foreground text-sm'>
          {q.isPending ? t('Loading...') : t('No records')}
        </p>
      )}
      {q.data?.map((run) => (
        <article
          key={run.ID}
          className='bg-card space-y-3 rounded-xl border p-4 text-sm'
        >
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <strong className='break-all'>#{run.ID}</strong>
            <time className='text-muted-foreground text-xs'>
              {new Date(run.CreatedAt).toLocaleString()}
            </time>
          </div>
          <div className='flex flex-wrap gap-3 tabular-nums'>
            <span>
              {t('Estimated total')} {run.Total}
            </span>
            <span>
              {t('Frozen points')} {run.Frozen}
            </span>
            <span>
              {t('Billing Settled')} {run.Settled}
            </span>
            <span>
              {t('Billing Returned')} {run.Returned}
            </span>
          </div>
          {run.Nodes.map((node, i) => {
            const terminal = ['settled', 'refunded'].includes(node.Status)
            return (
              <div key={node.ID} className='space-y-1.5 border-t pt-3'>
                <div className='flex flex-wrap items-center justify-between gap-2'>
                  <strong className='break-all'>
                    {i + 1}. {node.Model} · {node.Spec}
                  </strong>
                  <span
                    className={
                      terminal
                        ? 'text-muted-foreground'
                        : 'text-amber-700 dark:text-amber-300'
                    }
                  >
                    {t(`Order ${node.Status}`)}
                  </span>
                </div>
                <div className='text-muted-foreground text-xs break-all'>
                  #{node.ID} · {t('Frozen points')} {node.Frozen} ·{' '}
                  {t('Billing Settled')} {node.Settled} ·{' '}
                  {t('Billing Returned')} {node.Returned}
                </div>
                {node.Status === 'settled' && node.InputTokens > 0 && (
                  <p>
                    {t('Input and output tokens')} {node.InputTokens} /{' '}
                    {node.OutputTokens}
                  </p>
                )}
                {['review', 'unknown'].includes(node.Status) && (
                  <p>
                    {t(
                      'Contact support with the order number before retrying.'
                    )}
                  </p>
                )}
                {node.Results?.map((result, j) => {
                  if (['text', 'asr'].includes(node.Capability)) {
                    return (
                      <p
                        key={result}
                        className='max-h-56 overflow-auto break-words whitespace-pre-wrap'
                      >
                        {result}
                      </p>
                    )
                  }
                  if (node.Capability === 'audio') {
                    return (
                      <audio
                        className='max-w-full'
                        key={result}
                        controls
                        preload='none'
                        src={result}
                      />
                    )
                  }
                  return (
                    <a
                      key={result}
                      className='me-3 underline'
                      href={result}
                      target='_blank'
                      rel='noreferrer'
                    >
                      {t('Open result')} {j + 1} ↗
                    </a>
                  )
                })}
                {node.Status === 'queued' && (
                  <Button
                    variant='outline'
                    size='sm'
                    onClick={() => void cancel(node.ID)}
                  >
                    {t('Cancel')}
                  </Button>
                )}
                {terminal && (
                  <Button
                    size='sm'
                    variant='ghost'
                    disabled={disabled}
                    onClick={() => {
                      const parent = run.Nodes.find((n) => n.Key === node.After)
                      const previous =
                        node.UseParentText && parent?.Results?.[0]
                      copy([
                        {
                          ...node,
                          Prompt: previous
                            ? `${node.Prompt}\n${previous}`
                            : node.Prompt,
                        },
                      ])
                    }}
                  >
                    {t('Run this node again')}
                  </Button>
                )}
              </div>
            )
          })}
          {run.Nodes.length > 1 &&
            run.Nodes.every((n) =>
              ['settled', 'refunded'].includes(n.Status)
            ) && (
              <Button
                variant='outline'
                disabled={disabled}
                onClick={() => copy(run.Nodes)}
              >
                {t('Run workflow again')}
              </Button>
            )}
        </article>
      ))}
      {(pages.length > 0 || q.data?.length === 10) && (
        <div className='flex gap-2'>
          <Button
            variant='outline'
            disabled={!pages.length}
            onClick={() => setPages(pages.slice(0, -1))}
          >
            {t('Previous')}
          </Button>
          <Button
            variant='outline'
            disabled={q.data?.length !== 10}
            onClick={() => {
              const last = q.data?.at(-1)
              if (last) setPages([...pages, last.ID])
            }}
          >
            {t('Next')}
          </Button>
        </div>
      )}
    </section>
  )
}
