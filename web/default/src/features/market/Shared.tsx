import { Layers3 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'

import { selectStyle, type Template, type TemplateNode } from './api'

export function Categories({
  value,
  set,
  all,
}: {
  value: string
  set: (v: string) => void
  all?: boolean
}) {
  const { t } = useTranslation()
  return (
    <select
      aria-label={t('Template category')}
      className={selectStyle}
      value={value}
      onChange={(e) => set(e.target.value)}
    >
      {all && <option value=''>{t('All categories')}</option>}
      <option value='workflow'>{t('Canvas workflow')}</option>
      <option value='image'>{t('Image generation')}</option>
      <option value='video'>{t('Video generation')}</option>
      <option value='commerce'>{t('E-commerce design')}</option>
      <option value='tryon'>{t('Virtual try-on')}</option>
      <option value='hero'>{t('Product hero image')}</option>
      <option value='design'>{t('Creative design')}</option>
    </select>
  )
}

export function TemplatePreview({
  row,
  details = false,
}: {
  row: Template
  details?: boolean
}) {
  const { t } = useTranslation()
  const states: Record<string, string> = {
    draft: t('Draft'),
    submitted: t('Pending review'),
    rejected: t('Rejected'),
    withdrawn: t('Withdrawn'),
    archived: t('Archived'),
    published: t('Published'),
    hidden: t('Hidden'),
  }
  return (
    <>
      {row.CoverID !== '0' ? (
        <a href={`/community?work=w${row.CoverID}`} className='block'>
          <img
            src={`/api/community/cover/${row.CoverID}`}
            loading='lazy'
            alt={t('View example')}
            className='bg-muted aspect-video max-h-80 w-full rounded-xl object-contain'
          />
        </a>
      ) : (
        !details && (
          <div className='bg-muted text-muted-foreground flex aspect-video max-h-48 items-center justify-center gap-3 rounded-xl'>
            <Layers3 /> {row.Nodes.length} {t('Nodes')}
          </div>
        )
      )}
      <header className='space-y-1'>
        <div className='text-muted-foreground flex flex-wrap items-center gap-2 text-xs'>
          <a className='underline' href={`/community?creator=${row.UserID}`}>
            #{row.UserID}
          </a>
          <span>v{row.Version}</span> · {states[row.Status]}
          {row.Quality && (
            <span className='font-medium text-amber-600'>
              {t('Featured template')}
            </span>
          )}
          {row.MemberOnly && <span>{t('Members only')}</span>}
        </div>
        <h3 className='text-lg font-semibold break-words'>{row.Title}</h3>
        <p className='text-muted-foreground text-sm break-words whitespace-pre-wrap'>
          {row.Description}
        </p>
      </header>
      <p className='text-muted-foreground text-xs break-all'>
        {[...new Set(row.Nodes.map((n) => n.Model))].join(' · ')} ·{' '}
        {t('Verified uses')} {row.Uses}
      </p>
      {details &&
        row.Nodes.map((n) => (
          <section
            key={n.Key}
            className='bg-muted/50 space-y-1 rounded-lg p-3 text-sm break-words'
          >
            <NodeLabel node={n} />
            <p>
              {t('Quantity')} {n.Quantity} · {n.Unit}
            </p>
            {n.Hint && <p>{n.Hint}</p>}
            {n.Prompt && (
              <p className='whitespace-pre-wrap'>
                {t('Public prompt')} · {n.Prompt}
              </p>
            )}
          </section>
        ))}
    </>
  )
}

function NodeLabel({ node: n }: { node: TemplateNode }) {
  const { t } = useTranslation()
  return (
    <strong className='block text-sm break-all'>
      {n.Key} · {n.Model} · {n.Capability} {n.CanvasMode} · {n.Spec}
      {n.After && (
        <span className='text-muted-foreground'>
          {' '}
          ← {n.After} {n.UseParentText && t('Use parent text')}
        </span>
      )}
    </strong>
  )
}

export function NodeEditor({
  node: n,
  set,
  shared = false,
}: {
  node: TemplateNode
  set: (v: TemplateNode) => void
  shared?: boolean
}) {
  const { t } = useTranslation()
  return (
    <div className='grid min-w-0 gap-3 text-sm'>
      <NodeLabel node={n} />
      {shared ? (
        <label>
          {t('Input instructions')}
          <Input
            maxLength={300}
            value={n.Hint}
            onChange={(e) => set({ ...n, Hint: e.target.value })}
          />
        </label>
      ) : (
        n.Hint && <p className='break-words'>{n.Hint}</p>
      )}
      <label>
        {t('Quantity')} · {n.Unit}
        <Input
          required
          type='number'
          min={1}
          step={1}
          value={n.Quantity || ''}
          onChange={(e) => set({ ...n, Quantity: Number(e.target.value) })}
        />
      </label>
      {n.Capability !== 'asr' && (
        <label>
          {shared ? t('Public prompt (optional)') : t('Private prompt')}
          <Textarea
            maxLength={1500}
            value={n.Prompt}
            onChange={(e) => set({ ...n, Prompt: e.target.value })}
          />
        </label>
      )}
    </div>
  )
}
