import { useFieldArray, useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { selectClass } from '@/features/operation/Editor'
import { useOperation, type Campaign } from '@/features/operation/lib/api'

import {
  kinds,
  periods,
  useContestAction,
  type Contest,
  type Period,
  type Rule,
} from './api'

type Fields = Omit<Rule, Period | 'Judges' | 'Criteria' | 'Awards'> &
  Record<Period, string> & {
    Judges: string
    Reason: string
    Criteria: { Name: string; Weight: number }[]
    Awards: { Name: string; Places: number; ActivityID: string }[]
  }
type Segment = { ID: string; Name: string; Mode: string }

function localTime(seconds?: number) {
  if (!seconds) return ''
  const date = new Date(seconds * 1000)
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000)
    .toISOString()
    .slice(0, 19)
}

const judges = z
  .string()
  .regex(/^\s*(\d+([\s,，]+\d+)*)?\s*$/)
  .transform((v) =>
    v.trim()
      ? v
          .trim()
          .split(/[\s,，]+/)
          .map(Number)
      : []
  )
  .pipe(z.array(z.number().int().positive().safe()).max(50))

// Award amount and expiry come exclusively from an approved creator activity.
export function ContestEditor({
  row,
  uid,
  close,
}: {
  row?: Contest
  uid: number
  close: () => void
}) {
  const { t } = useTranslation()
  const r = row?.Rule
  const segments = useOperation<{ Rows: Segment[] }>(
    '/api/operation/segments?published=1',
    uid
  )
  const activities = useOperation<Campaign[]>('activities', uid)
  const save = useContestAction(true, close)
  const { register, handleSubmit, control } = useForm<Fields>({
    defaultValues: {
      Name: r?.Name ?? '',
      Description: r?.Description ?? '',
      Rules: r?.Rules ?? '',
      Kind: r?.Kind ?? 'image',
      Media: r?.Media ?? 'image',
      Category: r?.Category ?? '',
      Model: r?.Model ?? '',
      CoverID: r?.CoverID === '0' ? '' : r?.CoverID,
      SegmentID: r?.SegmentID ?? '0',
      Start: localTime(r?.Start),
      End: localTime(r?.End),
      VoteStart: localTime(r?.VoteStart),
      VoteEnd: localTime(r?.VoteEnd),
      ReviewStart: localTime(r?.ReviewStart),
      ReviewEnd: localTime(r?.ReviewEnd),
      AnnounceAt: localTime(r?.AnnounceAt),
      Entries: r?.Entries ?? 1,
      DailyVotes: r?.DailyVotes ?? 1,
      VoteWeight: r?.VoteWeight ?? 100,
      Budget: r?.Budget ?? 0,
      Judges: r?.Judges?.join(', ') ?? '',
      MinReviews: r?.MinReviews ?? 0,
      WithdrawOnJudgeBlock: r?.WithdrawOnJudgeBlock ?? false,
      Criteria: r?.Criteria ?? [],
      Awards: r?.Awards ?? [],
    },
  })
  const criteria = useFieldArray({ control, name: 'Criteria' })
  const awards = useFieldArray({ control, name: 'Awards' })
  const weight = useWatch({ control, name: 'VoteWeight' })
  const options = activities.data?.filter(
    (a) =>
      a.Status === 'published' &&
      a.Rule.Data.Kind === 'contest_win' &&
      a.Rule.Data.Mode === 'auto' &&
      a.Rule.Data.Audience === 'all' &&
      !a.Rule.Data.MemberOnly
  )
  const submit = handleSubmit((v) => {
    const panel = judges.safeParse(v.Judges)
    if (
      !panel.success ||
      v.Criteria.reduce((n, x) => n + x.Weight, v.VoteWeight) !== 100
    ) {
      toast.error(
        t('Check panel IDs and weights. All weights must total 100%.')
      )
      return
    }
    const rule = {
      ...v,
      MinReviews: v.VoteWeight === 100 ? 0 : v.MinReviews,
      Judges: v.VoteWeight === 100 ? [] : panel.data,
      WithdrawOnJudgeBlock:
        v.VoteWeight < 100 && panel.data.length > 0 && v.WithdrawOnJudgeBlock,
      CoverID: v.CoverID || '0',
      DailyVotes: v.VoteWeight ? v.DailyVotes : 0,
    }
    const times = Object.fromEntries(
      periods.map((k) => [
        k,
        v[k] ? Math.floor(new Date(v[k]).getTime() / 1000) : 0,
      ])
    )
    if (!window.confirm(t('Save these contest rules for review?'))) return
    save.mutate({
      action: row ? 'edit' : 'create',
      body: {
        ID: row?.ID ?? '0',
        Revision: row?.Revision ?? 0,
        Reason: v.Reason,
        Rule: { ...rule, ...times },
      },
    })
  })
  function relevant(k: Period) {
    if (k.startsWith('Vote')) return weight > 0
    if (k.startsWith('Review')) return weight < 100
    return true
  }
  return (
    <form
      className='bg-card space-y-4 rounded-xl border p-4 text-sm'
      onSubmit={submit}
    >
      <h2 className='font-semibold'>{t('Contest rules')}</h2>
      <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-3'>
        <label>
          {t('Contest name')}
          <Input required maxLength={100} {...register('Name')} />
        </label>
        <label>
          {t('Contest kind')}
          <select className={selectClass} {...register('Kind')}>
            {kinds.map((k) => (
              <option key={k} value={k}>
                {t(`Contest kind ${k}`)}
              </option>
            ))}
          </select>
        </label>
        <label>
          {t('Eligible media')}
          <select className={selectClass} {...register('Media')}>
            {['image', 'video', 'any'].map((k) => (
              <option key={k} value={k}>
                {t(`Contest media ${k}`)}
              </option>
            ))}
          </select>
        </label>
        <label>
          {t('Contest cover work ID')}
          <Input
            inputMode='numeric'
            pattern='[1-9][0-9]{0,18}'
            {...register('CoverID')}
          />
        </label>
        <label>
          {t('Required model code')}
          <Input maxLength={128} {...register('Model')} />
        </label>
        <label>
          {t('Required work category')}
          <Input maxLength={32} {...register('Category')} />
        </label>
        <label>
          {t('Eligible participant segment')}
          <select className={selectClass} {...register('SegmentID')}>
            <option value='0'>{t('All users')}</option>
            {segments.data?.Rows.filter((s) => s.Mode === 'fixed').map((s) => (
              <option key={s.ID} value={s.ID}>
                {s.Name}
              </option>
            ))}
          </select>
        </label>
        <label>
          {t('Entries per person')}
          <Input
            type='number'
            min={1}
            max={100}
            required
            {...register('Entries', { valueAsNumber: true })}
          />
        </label>
        <label>
          {t('Vote weight')} (%)
          <Input
            type='number'
            min={0}
            max={100}
            required
            {...register('VoteWeight', { valueAsNumber: true })}
          />
        </label>
        {weight > 0 && (
          <label>
            {t('Votes per day')}
            <Input
              type='number'
              min={1}
              max={1000}
              required
              {...register('DailyVotes', { valueAsNumber: true })}
            />
          </label>
        )}
        {periods.filter(relevant).map((k) => (
          <label key={k}>
            {t(`Contest ${k}`)}
            <Input type='datetime-local' step={1} required {...register(k)} />
          </label>
        ))}
        <label className='sm:col-span-2'>
          {t('Contest description')}
          <textarea
            className='w-full rounded-lg border p-2'
            maxLength={1200}
            {...register('Description')}
          />
        </label>
        <label className='sm:col-span-2'>
          {t('Contest rules')}
          <textarea
            required
            className='w-full rounded-lg border p-2'
            maxLength={3000}
            {...register('Rules')}
          />
        </label>
      </div>
      <p className='text-muted-foreground'>
        {t(
          'Local time. Voting and reviews start after entries close. Published rules cannot be edited.'
        )}
      </p>
      {(weight < 100 || criteria.fields.length > 0) && (
        <fieldset className='space-y-2 rounded-lg border p-3'>
          <legend>{t('Jury scoring')}</legend>
          <label>
            {t('Contest judge IDs')}
            <Input
              placeholder={t(
                'Comma-separated IDs. Leave blank for administrators.'
              )}
              {...register('Judges')}
            />
          </label>
          <label>
            {t('Minimum scores per entry (0 requires all assigned judges)')}
            <Input
              type='number'
              min={0}
              max={50}
              required
              {...register('MinReviews', { valueAsNumber: true })}
            />
          </label>
          <label className='flex items-start gap-2'>
            <input
              type='checkbox'
              className='mt-1'
              {...register('WithdrawOnJudgeBlock')}
            />
            {t(
              'Withdraw entries still awaiting a judge’s score if the author blocks that judge before reviews close. Requires judge IDs.'
            )}
          </label>
          <p>
            {t('Check panel IDs and weights. All weights must total 100%.')}
          </p>
          {criteria.fields.map((item, i) => (
            <div key={item.id} className='flex flex-wrap items-end gap-2'>
              <label>
                {t('Scoring dimension')}
                <Input
                  required
                  maxLength={40}
                  {...register(`Criteria.${i}.Name`)}
                />
              </label>
              <label>
                {t('Weight')} (%)
                <Input
                  type='number'
                  min={1}
                  max={100}
                  required
                  {...register(`Criteria.${i}.Weight`, { valueAsNumber: true })}
                />
              </label>
              <Button
                variant='outline'
                type='button'
                onClick={() => criteria.remove(i)}
              >
                {t('Remove')}
              </Button>
            </div>
          ))}
          <Button
            type='button'
            variant='outline'
            disabled={criteria.fields.length >= 10}
            onClick={() => criteria.append({ Name: '', Weight: 1 })}
          >
            {t('Add scoring dimension')}
          </Button>
        </fieldset>
      )}
      <fieldset className='space-y-3 rounded-lg border p-3'>
        <legend>{t('Contest prizes')}</legend>
        <label>
          {t('Prize pool')}
          <Input
            type='number'
            min={0}
            required
            {...register('Budget', { valueAsNumber: true })}
          />
        </label>
        <p className='text-muted-foreground'>
          {t(
            'Configure a published, automatic contest prize activity for all users. Its points and expiry are locked on approval. Use a zero pool for contests without prizes.'
          )}
        </p>
        {awards.fields.map((item, i) => (
          <div key={item.id} className='grid items-end gap-2 md:grid-cols-4'>
            <label>
              {t('Prize name')}
              <Input
                required
                maxLength={60}
                {...register(`Awards.${i}.Name`)}
              />
            </label>
            <label>
              {t('Prize places')}
              <Input
                type='number'
                min={1}
                max={100}
                required
                {...register(`Awards.${i}.Places`, { valueAsNumber: true })}
              />
            </label>
            <label>
              {t('Prize activity')}
              <select
                className={selectClass}
                required
                {...register(`Awards.${i}.ActivityID`)}
              >
                <option value=''>{t('Select an activity')}</option>
                {options?.map((a) => (
                  <option key={a.ID} value={a.ID}>
                    {a.Code} · {a.Rule.Data.Amount} {t('Points')} · v
                    {a.Revision}
                  </option>
                ))}
              </select>
            </label>
            <Button
              variant='outline'
              type='button'
              onClick={() => awards.remove(i)}
            >
              {t('Remove')}
            </Button>
          </div>
        ))}
        <Button
          type='button'
          variant='outline'
          disabled={awards.fields.length >= 20}
          onClick={() => awards.append({ Name: '', Places: 1, ActivityID: '' })}
        >
          {t('Add contest prize')}
        </Button>
      </fieldset>
      {(segments.error || activities.error) && (
        <p role='alert'>{t('Records unavailable')}</p>
      )}
      <label>
        {t('Reason')}
        <Input required maxLength={500} {...register('Reason')} />
      </label>
      <div className='flex flex-wrap gap-2'>
        <Button disabled={save.isPending} type='submit'>
          {t('Save draft')}
        </Button>
        <Button type='button' variant='outline' onClick={close}>
          {t('Cancel')}
        </Button>
      </div>
    </form>
  )
}
