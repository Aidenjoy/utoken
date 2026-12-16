import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Workflow } from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useAuthStore } from '@/stores/auth-store'

import {
  canvasWrite,
  readMedia,
  useCanvas,
  type Catalog,
  type Draft,
  type Estimate,
  type Node,
  type Offer,
} from './api'
import { History } from './History'

const select =
  'bg-background mt-1 w-full min-w-0 rounded-md border px-2 py-2 text-sm'
const fresh = (): Draft => ({
  Key: crypto.randomUUID(),
  After: '',
  Code: '',
  Prompt: '',
  Quantity: 1,
})

export function Canvas() {
  const uid = useAuthStore((s) => s.auth.user?.id)
  return <Workspace key={uid} uid={uid} />
}

// Each edit invalidates the old estimate. Only the explicit confirmation submits a workflow.
function Workspace({ uid }: { uid?: number }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const catalog = useCanvas<Catalog>('catalog', 15000)
  const data = catalog.data
  const [drafts, setDrafts] = useState<Draft[]>(() => [fresh()])
  const [estimate, setEstimate] = useState<Estimate>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [submitted, setSubmitted] = useState('')
  const requestID = useRef('')
  const form = useRef<HTMLFormElement>(null)
  const offers = data?.Offers ?? []
  const reload = () => {
    void client.invalidateQueries({ queryKey: ['canvas', uid] })
    void client.invalidateQueries({ queryKey: ['rewards', uid] })
  }
  function edit(next: Draft[]) {
    setDrafts(next)
    setEstimate(undefined)
    setError('')
    setSubmitted('')
  }
  function copy(nodes: Node[]) {
    if (nodes.some((node) => !offers.some((o) => o.Code === node.Code))) {
      setError(t('The original model is unavailable. Select a new model.'))
    } else {
      edit(
        nodes.map((n) => ({
          Key: n.Key,
          Code: n.Code,
          After: nodes.length === 1 ? '' : n.After,
          UseParentText: nodes.length > 1 && n.UseParentText,
          Quantity: n.Quantity,
          Prompt: n.Prompt,
        }))
      )
    }
    form.current?.scrollIntoView({ block: 'start' })
  }
  async function calculate(submit: boolean) {
    if (busy || !data || data.UserID !== uid || (submit && !estimate)) return
    setBusy(true)
    setError('')
    setSubmitted('')
    if (!submit) {
      requestID.current = crypto.randomUUID()
      setEstimate(undefined)
    }
    try {
      const bytes = drafts.reduce(
        (sum, n) =>
          sum +
          (n.Image?.size ?? 0) +
          (n.Mask?.size ?? 0) +
          (n.Audio?.size ?? 0),
        0
      )
      if (bytes > 8 * 1024 * 1024) {
        throw new Error(t('Upload up to 8 MiB per workflow.'))
      }
      const Nodes = await Promise.all(
        drafts.map(async (n, i) => {
          const offer = offers.find((o) => o.Code === n.Code)
          if (!offer) {
            throw new Error(
              t('The original model is unavailable. Select a new model.')
            )
          }
          return {
            ...n,
            CanvasMode: offer.CanvasMode,
            Image: await readMedia(n.Image),
            Mask: await readMedia(n.Mask),
            Audio: await readMedia(n.Audio),
            Quote: submit ? estimate?.Offers[i]?.Quote : '',
          }
        })
      )
      const body = { Nodes, RequestID: requestID.current, Mode: 'points' }
      if (submit) {
        const run = await canvasWrite<{ ID: string }>('submit', body)
        edit([fresh()])
        setSubmitted(run.ID)
        reload()
      } else {
        setEstimate(await canvasWrite<Estimate>('quote', body))
      }
    } catch (e) {
      setError(
        e instanceof Error
          ? e.message
          : t('Check your orders before submitting again.')
      )
      if (submit) reload()
    } finally {
      setBusy(false)
    }
  }
  if (data && uid !== data.UserID) {
    return (
      <p role='alert'>{t('Sign in again to verify the canvas account.')}</p>
    )
  }
  return (
    <main className='h-full overflow-y-auto'>
      <div className='mx-auto max-w-6xl space-y-6 px-4 py-6 md:p-9'>
        <div className='flex flex-wrap items-center justify-between gap-3'>
          <h1 className='flex items-center gap-2 text-2xl font-bold'>
            <Workflow />
            {t('Smart canvas')}
          </h1>
          <nav className='flex flex-wrap gap-4 text-sm font-medium'>
            <Link to='/rewards'>{t('Rewards center')}</Link>
            <Link to='/rewards' search={{ tab: 'orders' }}>
              {t('My orders')}
            </Link>
            <Link to='/rewards' search={{ tab: 'recharge' }}>
              {t('Top up points')}
            </Link>
            <Link to='/rewards' search={{ tab: 'membership' }}>
              {t('Membership center')}
            </Link>
          </nav>
        </div>
        {catalog.isError && <p role='alert'>{t('Points unavailable')}</p>}
        {data && (
          <section className='flex flex-wrap items-center justify-between gap-5 rounded-2xl bg-gradient-to-br from-indigo-950 via-indigo-900 to-violet-800 p-5 text-white'>
            <Link
              to='/rewards'
              search={{ tab: 'ledger' }}
              className='space-y-1 text-sm text-indigo-100'
            >
              {t('Available points')} ↗
              <strong className='block text-3xl text-white tabular-nums'>
                {data.Balance}
              </strong>
            </Link>
            <div className='text-sm'>
              {t('Frozen points')} <strong>{data.Frozen}</strong>
            </div>
            <div className='text-sm'>
              {t('Membership')} · {data.Level || t('No active membership')}
              {data.EndsAt > 0 && (
                <span>
                  {' '}
                  · {new Date(data.EndsAt * 1000).toLocaleDateString()}
                </span>
              )}
            </div>
          </section>
        )}
        <div className='grid gap-7 lg:grid-cols-[minmax(0,1.25fr)_minmax(0,1fr)]'>
          <form
            ref={form}
            className='min-w-0 space-y-4'
            onSubmit={(e) => {
              e.preventDefault()
              void calculate(false)
            }}
          >
            <h2 className='font-semibold'>{t('New workflow')}</h2>
            <p className='text-muted-foreground text-sm'>
              {t(
                'Only platform points are used. Each node settles independently.'
              )}
            </p>
            {!offers.length ? (
              <p className='rounded-xl border p-5 text-sm'>
                {data
                  ? t('No canvas models are enabled for your account.')
                  : t('Loading...')}
              </p>
            ) : (
              <fieldset disabled={busy} className='min-w-0 space-y-4'>
                {drafts.map((n, i) => {
                  const offer = offers.find((o) => o.Code === n.Code)
                  const predecessor = drafts.find((x) => x.Key === n.After)
                  const source = offers.find(
                    (o) => o.Code === predecessor?.Code
                  )
                  const patch = (v: Partial<Draft>) =>
                    edit(
                      drafts.map((d, j) => {
                        if (j === i) return { ...n, ...v }
                        if (v.Code !== undefined && d.After === n.Key)
                          {return { ...d, UseParentText: false }}
                        return d
                      })
                    )
                  const attachment = (
                    key: 'Image' | 'Mask' | 'Audio',
                    title: string,
                    accept: string
                  ) => (
                    <label className='block'>
                      {title}
                      <Input
                        key={key + n.Code}
                        className='mt-1'
                        type='file'
                        required
                        accept={accept}
                        onChange={(e) => patch({ [key]: e.target.files?.[0] })}
                      />
                    </label>
                  )
                  return (
                    <article
                      key={n.Key}
                      className='bg-card space-y-3 rounded-xl border p-4 text-sm'
                    >
                      <div className='flex items-center justify-between gap-2'>
                        <strong>
                          {t('Workflow node')} {i + 1}
                        </strong>
                        {drafts.length > 1 && (
                          <Button
                            type='button'
                            variant='ghost'
                            size='sm'
                            onClick={() =>
                              edit(
                                drafts
                                  .filter((d) => d.Key !== n.Key)
                                  .map((d) =>
                                    d.After === n.Key
                                      ? {
                                          ...d,
                                          After: '',
                                          UseParentText: false,
                                        }
                                      : d
                                  )
                              )
                            }
                          >
                            {t('Remove')}
                          </Button>
                        )}
                      </div>
                      <label className='block'>
                        {t('Model and specification')}
                        <select
                          className={select}
                          name='canvasModel'
                          required
                          value={n.Code}
                          onChange={(e) => {
                            const o = offers.find(
                              (x) => x.Code === e.target.value
                            )
                            patch({
                              Code: e.target.value,
                              UseParentText: false,
                              Quantity: o?.Unit === 'package' ? o.Maximum : 1,
                              Prompt: o?.Capability === 'asr' ? '' : n.Prompt,
                              Image: undefined,
                              Mask: undefined,
                              Audio: undefined,
                            })
                          }}
                        >
                          <option value=''>{t('Select model')}</option>
                          {offers.map((o) => (
                            <option value={o.Code} key={o.Code}>
                              {t(`Billing ${o.CanvasMode || o.Capability}`)} ·{' '}
                              {o.Model} · {o.Spec} · {o.Service} · {o.Code}
                            </option>
                          ))}
                        </select>
                      </label>
                      {i > 0 && (
                        <label className='block'>
                          {t('Start condition')}
                          <select
                            className={select}
                            value={n.After}
                            onChange={(e) =>
                              patch({
                                After: e.target.value,
                                UseParentText: false,
                              })
                            }
                          >
                            <option value=''>{t('Run independently')}</option>
                            {drafts.slice(0, i).map((other, j) => (
                              <option key={other.Key} value={other.Key}>
                                {t('After node {{n}} succeeds', { n: j + 1 })}
                              </option>
                            ))}
                          </select>
                        </label>
                      )}
                      {offer && (
                        <>
                          {source &&
                            ['asr', 'text'].includes(source.Capability) &&
                            offer.Capability !== 'asr' && (
                              <label className='flex items-center gap-2'>
                                <input
                                  type='checkbox'
                                  checked={!!n.UseParentText}
                                  onChange={(e) =>
                                    patch({ UseParentText: e.target.checked })
                                  }
                                />
                                {t(
                                  'Append the previous text result to this prompt'
                                )}
                              </label>
                            )}
                          {offer.Capability === 'asr' ? (
                            attachment(
                              'Audio',
                              t('WAV recording'),
                              'audio/wav,.wav'
                            )
                          ) : (
                            <label className='block'>
                              {t('Prompt')}
                              <textarea
                                name='canvasPrompt'
                                className={select}
                                rows={3}
                                required
                                value={n.Prompt}
                                onChange={(e) =>
                                  patch({ Prompt: e.target.value })
                                }
                              />
                            </label>
                          )}
                          {offer.CanvasMode &&
                            attachment(
                              'Image',
                              t('Source image'),
                              'image/jpeg,image/png'
                            )}
                          {['edit', 'expand'].includes(offer.CanvasMode) &&
                            attachment('Mask', t('PNG mask'), 'image/png')}
                          <div className='flex flex-wrap items-end justify-between gap-2'>
                            <label>
                              {{
                                text: t('Output token limit'),
                                video: t('Duration in seconds'),
                                image: t('Image count'),
                              }[offer.Capability] ?? t('Calls')}
                              <Input
                                name='canvasQuantity'
                                className='mt-1 w-28'
                                type='number'
                                required
                                min={1}
                                max={offer.Maximum}
                                readOnly={
                                  offer.Unit === 'package' ||
                                  offer.Maximum === 1
                                }
                                value={n.Quantity || ''}
                                onChange={(e) =>
                                  patch({ Quantity: Number(e.target.value) })
                                }
                              />
                            </label>
                            <div className='text-muted-foreground text-xs'>
                              {t('Billing canvas')} · {offer.Code} ·{' '}
                              {offer.Price} / {t(`Billing ${offer.Unit}`)} · v
                              {offer.Revision}
                              {offer.Unit === 'token' && (
                                <p>
                                  {t('Billing InputPrice')} {offer.InputPrice} ·{' '}
                                  {t('Billing InputLimit')} {offer.InputLimit}
                                </p>
                              )}
                            </div>
                          </div>
                        </>
                      )}
                      {estimate && <NodeQuote offer={estimate.Offers[i]} />}
                    </article>
                  )
                })}
                <Button
                  type='button'
                  variant='outline'
                  className='w-full'
                  disabled={drafts.length >= 12}
                  onClick={() => edit([...drafts, fresh()])}
                >
                  + {t('Add node')}
                </Button>
                <div className='flex flex-wrap items-center gap-3'>
                  <Button
                    type='submit'
                    variant={estimate ? 'outline' : 'default'}
                  >
                    {t('Get workflow quote')}
                  </Button>
                  {estimate && (
                    <>
                      <strong>
                        {t('Estimated total')} {estimate.Total}
                      </strong>
                      <Button
                        type='button'
                        onClick={() => void calculate(true)}
                      >
                        {t('Confirm and run')}
                      </Button>
                    </>
                  )}
                </div>
              </fieldset>
            )}
            {submitted && (
              <p role='status' className='text-sm break-all'>
                {t('Order received')} · #{submitted}
              </p>
            )}
            {error && (
              <p role='alert' className='text-destructive text-sm'>
                {error}
              </p>
            )}
          </form>
          <History
            key={submitted}
            reload={reload}
            copy={copy}
            disabled={busy || !offers.length}
          />
        </div>
      </div>
    </main>
  )
}

function NodeQuote({ offer: o }: { offer: Offer }) {
  const { t } = useTranslation()
  return (
    <p className='bg-muted rounded-lg p-3 font-medium'>
      {t('Estimated points')} {o.Points} · {o.Code} · v{o.Revision}
      {o.Free && <> · {t('Free trial')}</>}
      {o.Promotion && <> · {t('Promotional price')}</>}
      {o.Rate > 0 && (
        <>
          {' '}
          · {t('Member rate')} {o.Rate / 100}%
        </>
      )}
    </p>
  )
}
