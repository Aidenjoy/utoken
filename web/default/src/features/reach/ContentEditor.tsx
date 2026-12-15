import { zodResolver } from '@hookform/resolvers/zod'
import { useIsMutating } from '@tanstack/react-query'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { selectClass } from '@/features/operation/Editor'
import { useOperation, type Campaign } from '@/features/operation/lib/api'

import {
  BlockList,
  ImageInput,
  Options,
  TemplateFields,
  Toggle,
} from './EditorFields'
import type { Entry, Spec } from './types'

type Segments = { Rows: { ID: string; Name: string; Status: string }[] }

const identity = z.object({
  Slug: z
    .string()
    .trim()
    .regex(/^[a-z0-9][a-z0-9-]{0,59}$/),
  Title: z.string().trim().min(1).max(120),
  Reason: z.string().trim().min(1).max(500),
})

function Schedule({
  spec,
  set,
}: {
  spec: Spec
  set: (x: Partial<Spec>) => void
}) {
  const { t } = useTranslation()
  return (
    <>
      {(['Start', 'End'] as const).map((name) => {
        const d = new Date(spec[name] * 1000)
        const date = new Date(d.getTime() - d.getTimezoneOffset() * 60000)
          .toISOString()
          .slice(0, 19)
        return (
          <label key={name}>
            {t(`Reach ${name}`)}
            <Input
              type='datetime-local'
              name={name}
              step={1}
              value={spec[name] ? date : ''}
              onChange={(e) =>
                set({
                  [name]: e.target.value
                    ? Math.floor(Date.parse(e.target.value) / 1000)
                    : 0,
                })
              }
            />
          </label>
        )
      })}
    </>
  )
}

function NumberFields({
  names,
  spec,
  set,
}: {
  names: ('Daily' | 'Interval' | 'Total' | 'Priority' | 'Sort')[]
  spec: Spec
  set: (x: Partial<Spec>) => void
}) {
  const { t } = useTranslation()
  const bounds = {
    Daily: [1, 100],
    Total: [1, 100000],
    Interval: [60, 31536000],
    Priority: [-1000000, 1000000],
    Sort: [-1000000, 1000000],
  }
  return (
    <>
      {names.map((name) => (
        <label key={name}>
          {t(`Reach ${name}`)}
          <Input
            type='number'
            required
            name={name}
            min={bounds[name][0]}
            max={bounds[name][1]}
            value={spec[name]}
            onChange={(e) => set({ [name]: Number(e.target.value) })}
          />
        </label>
      ))}
    </>
  )
}

export function ContentEditor(props: {
  uid: number
  item: Entry
  rows: Entry[]
  busy: boolean
  close: () => void
  preview: (item: Entry) => void
  save: (item: Entry, reason: string) => void
}) {
  const { t } = useTranslation()
  const { item } = props
  const kind = item.Kind
  const [spec, update] = useState<Spec>(() => ({
    ...item.Spec,
    Blocks: (item.Spec.Blocks ?? []).map((block) => ({
      ...block,
      key: crypto.randomUUID(),
    })),
  }))
  const uploading = useIsMutating({ mutationKey: ['reach-image'] })
  const segments = useOperation<Segments>(
    '/api/operation/segments?published=1',
    props.uid
  )
  const activities = useOperation<Campaign[]>('activities', props.uid)
  const { register, getValues, handleSubmit, formState } = useForm({
    resolver: zodResolver(identity),
    defaultValues: { Slug: item.Slug, Title: item.Spec.Title, Reason: '' },
  })
  function set(values: Partial<Spec>) {
    update((previous) => ({ ...previous, ...values }))
  }
  function current({ Slug, Title }: z.infer<typeof identity>) {
    const Blocks = spec.Blocks.map(
      ({ Kind, Title, Body, Image, Button, Target }) => ({
        Kind,
        Title,
        Body,
        Image,
        Button,
        Target,
      })
    )
    return { ...item, Slug, Spec: { ...spec, Title, Blocks } }
  }
  const activeSegments =
    segments.data?.Rows?.filter((x) => x.Status === 'published') ?? []
  const targets = [
    '/canvas',
    '/community',
    '/templates',
    '/contests',
    '/director/drama',
    '/try-on/model-studio',
    '/viral-hero/hero-design',
    '/viral-design/fashion',
    '/rewards',
    '/rewards?tab=membership',
    '/rewards?tab=recharge',
    '/messages',
    ...props.rows
      .filter((e) => e.Kind === 'campaign' && e.Status !== 'archived')
      .map((e) => `/campaign/${e.Slug}`),
  ]
  return (
    <form
      className='bg-card space-y-4 rounded-xl border p-5 text-sm'
      onSubmit={handleSubmit((values) =>
        props.save(current(values), values.Reason)
      )}
    >
      <h2 className='text-base font-semibold'>
        {t(`Ops ${kind}`)} · {item.Revision ? t('Edit') : t('Create content')}
      </h2>
      <datalist id='reach-targets'>
        {targets.map((path) => (
          <option key={path} value={path} />
        ))}
      </datalist>
      <fieldset className='space-y-4' disabled={props.busy || !!uploading}>
        <p className='text-muted-foreground'>
          {t(
            'Only internal links. Use ## for headings, - for lists and **bold** for emphasis. No HTML.'
          )}
        </p>
        <div className='grid gap-3 sm:grid-cols-2'>
          <label>
            {t('Reach Title')}
            <Input required maxLength={120} {...register('Title')} />
          </label>
          <label>
            {t('Reach Slug')}
            <Input
              required
              maxLength={60}
              placeholder='summer-2026'
              {...register('Slug')}
            />
          </label>
          <label>
            {t('Reach Subtitle')}
            <Input
              value={spec.Subtitle}
              name='Subtitle'
              maxLength={240}
              onChange={(e) => set({ Subtitle: e.target.value })}
            />
          </label>
          <Toggle
            name='Enabled'
            value={spec.Enabled}
            set={(Enabled) => set({ Enabled })}
          />
          <TemplateFields mode={kind} values={spec} set={set} />
          {kind === 'banner' && (
            <ImageInput
              name='MobileImage'
              value={spec.MobileImage}
              set={(MobileImage) => set({ MobileImage })}
            />
          )}
        </div>
        <h3 className='border-t pt-4 font-semibold'>
          {t('Delivery settings')}
        </h3>
        <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-3'>
          {kind !== 'campaign' && (
            <>
              <Options
                name='Page'
                options={[
                  'all',
                  'home',
                  'canvas',
                  'director',
                  'tryon',
                  'hero',
                  'design',
                  'rewards',
                  'member',
                ]}
                value={spec.Page}
                set={(Page) => set({ Page })}
                prefix='page '
              />
              {kind !== 'popup' && (
                <Options
                  name='Position'
                  options={['top', 'bottom']}
                  value={spec.Position}
                  set={(Position) => set({ Position })}
                />
              )}
              <NumberFields
                names={['Priority', 'Sort']}
                spec={spec}
                set={set}
              />
            </>
          )}
          <Schedule spec={spec} set={set} />
          <label>
            {t('Reach SegmentID')}
            <select
              name='SegmentID'
              className={selectClass}
              value={spec.SegmentID}
              onChange={(e) => set({ SegmentID: e.target.value })}
            >
              <option value='0'>{t('All users')}</option>
              {spec.SegmentID !== '0' &&
                !activeSegments.some((x) => x.ID === spec.SegmentID) && (
                  <option disabled value={spec.SegmentID}>
                    #{spec.SegmentID} · {t('Unavailable')}
                  </option>
                )}
              {activeSegments.map((x) => (
                <option key={x.ID} value={x.ID}>
                  {x.Name}
                </option>
              ))}
            </select>
          </label>
          <label>
            {t('Linked activity')}
            <select
              name='ActivityID'
              className={selectClass}
              value={spec.ActivityID}
              onChange={(e) => set({ ActivityID: e.target.value })}
            >
              <option value='0'>
                {kind === 'campaign' ? t('Choose before review') : t('None')}
              </option>
              {activities.data?.map((x) => (
                <option key={x.ID} value={x.ID}>
                  {String(x.Rule.Data.Name)} · {x.Code} ·{' '}
                  {t(`Ops ${x.Runtime}`)}
                </option>
              ))}
            </select>
          </label>
          {kind === 'notice' && (
            <>
              <Options
                name='Category'
                options={[
                  'maintenance',
                  'update',
                  'activity',
                  'model',
                  'incident',
                ]}
                value={spec.Category}
                set={(Category) => set({ Category })}
                prefix='notice '
              />
              <Options
                name='Importance'
                options={['normal', 'important', 'urgent']}
                value={spec.Importance}
                set={(Importance) => set({ Importance })}
              />
              <Toggle
                name='Pinned'
                value={spec.Pinned}
                set={(Pinned) => set({ Pinned })}
              />
            </>
          )}
          {kind === 'popup' && (
            <>
              <Options
                name='Category'
                options={[
                  'welcome',
                  'newcomer',
                  'holiday',
                  'bonus',
                  'model',
                  'member',
                  'return',
                ]}
                value={spec.Category}
                set={(Category) => set({ Category })}
                prefix='popup '
              />
              <Options
                name='Trigger'
                options={['enter', 'idle', 'scroll']}
                value={spec.Trigger}
                set={(Trigger) => set({ Trigger })}
              />
              <NumberFields
                names={['Daily', 'Total', 'Interval']}
                spec={spec}
                set={set}
              />
              <Toggle
                name='Repeat'
                value={spec.Repeat}
                set={(Repeat) => set({ Repeat })}
              />
              <Toggle
                name='Exclusive'
                value={spec.Exclusive}
                set={(Exclusive) => set({ Exclusive })}
              />
            </>
          )}
          {kind === 'campaign' && (
            <>
              <Options
                name='Layout'
                options={['wide', 'compact']}
                value={spec.Layout}
                set={(Layout) => set({ Layout })}
              />
              <label>
                {t('Theme color')}
                <Input
                  name='Theme'
                  type='color'
                  value={spec.Theme}
                  onChange={(e) => set({ Theme: e.target.value })}
                />
              </label>
            </>
          )}
        </div>
        {(segments.isError || activities.isError) && (
          <p role='alert'>{t('Records unavailable')}</p>
        )}
        {kind === 'campaign' && (
          <BlockList blocks={spec.Blocks} set={(Blocks) => set({ Blocks })} />
        )}
        <label className='block'>
          {t('Reason')}
          <Input required maxLength={500} {...register('Reason')} />
        </label>
        {Object.keys(formState.errors).length > 0 && (
          <p role='alert' className='text-destructive'>
            {t(
              'Check the title, reason and slug. Use lowercase letters, digits and hyphens only for the slug.'
            )}
          </p>
        )}
        <footer className='flex flex-wrap gap-2'>
          <Button type='submit'>{t('Save draft')}</Button>
          <Button
            type='button'
            variant='outline'
            onClick={() => props.preview(current(getValues()))}
          >
            {t('Preview')}
          </Button>
          <Button type='button' variant='ghost' onClick={props.close}>
            {t('Cancel')}
          </Button>
        </footer>
      </fieldset>
    </form>
  )
}
