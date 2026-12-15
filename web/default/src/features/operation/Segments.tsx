import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import { selectClass } from './Editor'
import { useOperation, write, type Campaign, type Row } from './lib/api'

const base = '/api/operation/segments'
type RangeKey = 'Balance' | 'Creations' | 'Images' | 'Videos' | 'Invitations'
type Flag = 'Member' | 'Paid' | 'Client' | 'Participated'
type DateKey = 'RegisteredFrom' | 'RegisteredUntil' | 'LoginFrom' | 'LoginUntil'
type Days = 'RegisteredDays' | 'ActiveDays' | 'SilentDays' | 'ExpiresDays'
type Pair = { Min?: number; Max?: number }
type Criteria = Partial<
  Record<RangeKey, Pair> &
    Record<Flag, boolean> &
    Record<DateKey | Days, number> & {
      Users: number[]
      Level: string
      Model: string
      ActivityID: string
      EligibleID: string
    }
>
type Segment = {
  ID: string
  Name: string
  Revision: number
  Rule: Criteria
  Mode: 'dynamic' | 'fixed'
  Status: string
  FrozenCount: number
}
type Action = { action: string; data: Row }
type Outcome = { Count: number; Users?: number[] }
const idList = z
  .string()
  .regex(/^\s*(?:\d+(?:[\s,，]+\d+)*)?\s*$/)
  .transform((s) =>
    s
      .trim()
      .split(/[\s,，]+/)
      .filter(Boolean)
      .map(Number)
  )
  .pipe(
    z.array(z.number().int().positive().max(Number.MAX_SAFE_INTEGER)).max(500)
  )

// 输入与显示都使用浏览器本地时区，接口时间统一为 Unix 秒。
function localDate(value?: number) {
  if (!value) return ''
  const date = new Date(value * 1000)
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000)
    .toISOString()
    .slice(0, 19)
}

// 表单只收集结构化条件，预览和保存都调用服务端同一筛选器。
function SegmentEditor(p: {
  uid: number
  current?: Segment
  copy: boolean
  initial: Criteria
  eligible: boolean
  pending: boolean
  count?: number
  clear: () => void
  run: (request: Action) => void
  cancel: () => void
}) {
  const { t } = useTranslation()
  const rule = p.initial
  const activities = useOperation<Campaign[]>('activities', p.uid)
  const { register, handleSubmit } = useForm<{
    Name: string
    Mode: string
    IDs: string
  }>()
  const times: Record<DateKey, string> = {
    RegisteredFrom: t('Registered from'),
    RegisteredUntil: t('Registered before'),
    LoginFrom: t('Last login from'),
    LoginUntil: t('Last login before'),
  }
  const days: Record<Days, string> = {
    RegisteredDays: t('Registered in the last N days'),
    ActiveDays: t('Logged in during the last N days'),
    SilentDays: t('Days since last login, at least'),
    ExpiresDays: t('Membership ends within N days'),
  }
  const flags: Record<Flag, string> = {
    Member: t('Active membership'),
    Paid: t('Confirmed paying customer'),
    Client: t('Verified desktop session use'),
    Participated: t('Participated in activity'),
  }
  const ranges: Record<RangeKey, string> = {
    Creations: t('Completed creations'),
    Images: t('Completed images'),
    Videos: t('Completed videos'),
    Balance: t('Spendable points'),
    Invitations: t('Successful invitations'),
  }
  const existing = p.current && !p.copy ? p.current : undefined
  const readOnly = existing && existing.Status !== 'draft'
  const submit = handleSubmit((values, event) => {
    if (!event || readOnly || p.pending) return
    const form = event?.target
    if (!(form instanceof HTMLFormElement)) return
    const preview =
      (event.nativeEvent as SubmitEvent).submitter?.getAttribute('value') ===
      'preview'
    if (!preview && !values.Name.trim()) {
      toast.error(t('Enter a segment name'))
      return
    }
    const ids = idList.safeParse(values.IDs)
    if (!ids.success) {
      toast.error(t('Enter up to 500 positive user IDs'))
      return
    }
    const inputs = new FormData(form)
    const text = (key: string) => String(inputs.get(key) ?? '').trim()
    const filters: Criteria = {
      Users: ids.data,
      Level: text('Level'),
      Model: text('Model'),
      ActivityID: text('ActivityID') || '0',
      EligibleID: text('EligibleID') || '0',
    }
    for (const key of Object.keys(days) as Days[]) {
      filters[key] = Number(text(key))
    }
    for (const key of Object.keys(times) as DateKey[]) {
      filters[key] = text(key)
        ? Math.floor(new Date(text(key)).getTime() / 1000)
        : 0
    }
    for (const key of Object.keys(flags) as Flag[]) {
      if (text(key)) filters[key] = text(key) === 'true'
    }
    for (const key of Object.keys(ranges) as RangeKey[]) {
      const min = text(`${key}Min`),
        max = text(`${key}Max`)
      if (min && max && Number(min) > Number(max)) {
        toast.error(t('Minimum exceeds maximum'))
        return
      }
      filters[key] = {
        Min: min ? Number(min) : undefined,
        Max: max ? Number(max) : undefined,
      }
    }
    if (filters.ActivityID !== '0' && filters.Participated === undefined) {
      toast.error(t('Choose participation status for the selected activity'))
      return
    }
    let action = existing ? 'edit' : 'create'
    if (preview) action = 'preview'
    p.run({
      action,
      data: {
        ID: existing?.ID ?? '0',
        Revision: existing?.Revision ?? 0,
        Name: values.Name.trim(),
        Mode: values.Mode,
        Rule: filters,
      },
    })
  })
  if (activities.error) return <p role='alert'>{activities.error.message}</p>
  if (!activities.data) return <p>{t('Loading...')}</p>
  return (
    <form
      className='grid gap-4 rounded-xl border p-4 text-sm'
      onChange={p.clear}
      onSubmit={submit}
    >
      <fieldset
        className='grid gap-3 sm:grid-cols-2 lg:grid-cols-3'
        disabled={p.pending || readOnly}
      >
        <label>
          {t('Segment name')}
          <Input
            {...register('Name')}
            maxLength={160}
            defaultValue={p.current?.Name}
          />
        </label>
        <label>
          {t('Audience selection')}
          <select
            className={selectClass}
            {...register('Mode')}
            defaultValue={p.current?.Mode ?? 'dynamic'}
          >
            <option value='dynamic'>{t('Evaluate at delivery')}</option>
            <option value='fixed'>{t('Freeze audience on publication')}</option>
          </select>
        </label>
        <label>
          {t('Local user IDs')}
          <Input
            {...register('IDs')}
            placeholder={t('Comma separated IDs')}
            defaultValue={rule.Users?.join(',')}
          />
        </label>
        <p className='text-muted-foreground col-span-full'>
          {t(
            'All filters must match. Blank fields apply no restriction. Times are local and end times are exclusive.'
          )}
        </p>
        {Object.entries(times).map(([key, label]) => (
          <label key={key}>
            {label}
            <Input
              name={key}
              type='datetime-local'
              step={1}
              defaultValue={localDate(rule[key as DateKey])}
            />
          </label>
        ))}
        {Object.entries(days).map(([key, label]) => (
          <label key={key}>
            {label}
            <Input
              name={key}
              type='number'
              min={1}
              max={36500}
              defaultValue={rule[key as Days] || ''}
            />
          </label>
        ))}
        {Object.entries(ranges).map(([key, label]) => (
          <fieldset key={key} className='flex gap-1'>
            <legend>{label}</legend>
            {(['Min', 'Max'] as const).map((k) => {
              const side = k === 'Min' ? t('Minimum value') : t('Maximum value')
              return (
                <Input
                  key={k}
                  type='number'
                  aria-label={`${label} ${side}`}
                  placeholder={side}
                  name={key + k}
                  min={0}
                  max={Number.MAX_SAFE_INTEGER}
                  defaultValue={rule[key as RangeKey]?.[k] ?? ''}
                />
              )
            })}
          </fieldset>
        ))}
        {Object.entries(flags).map(([key, label]) => (
          <label key={key}>
            {label}
            <select
              className={selectClass}
              name={key}
              defaultValue={String(rule[key as Flag] ?? '')}
            >
              <option value=''>{t('Ops any')}</option>
              <option value='true'>{t('Yes')}</option>
              <option value='false'>{t('No')}</option>
            </select>
          </label>
        ))}
        <label>
          {t('Membership level code')}
          <Input name='Level' maxLength={64} defaultValue={rule.Level} />
        </label>
        <label>
          {t('Used model code')}
          <Input name='Model' maxLength={120} defaultValue={rule.Model} />
        </label>
        {(['ActivityID', 'EligibleID'] as const).map((k) => (
          <label key={k}>
            {k === 'ActivityID'
              ? t('Activity participation filter')
              : t('Eligible for activity')}
            <select
              className={selectClass}
              name={k}
              defaultValue={rule[k] === '0' ? '' : rule[k]}
              required={k === 'EligibleID' && p.eligible}
            >
              <option value=''>{t('Ops any')}</option>
              {activities.data?.map((row) => (
                <option key={row.ID} value={row.ID}>
                  {String(row.Rule.Data.Name)} · {row.Code}
                </option>
              ))}
            </select>
          </label>
        ))}

        <p className='text-muted-foreground col-span-full'>
          {t(
            'Desktop use requires an authenticated request after authorization. Payments exclude simulations. Delivery does not guarantee rewards.'
          )}
        </p>
        <p className='text-muted-foreground col-span-full'>
          {t(
            'Snapshots and lists support 2,000 users. Narrow eligibility checks to 200 candidates.'
          )}
        </p>
      </fieldset>
      <div className='flex flex-wrap items-center gap-2'>
        {!readOnly && (
          <>
            {' '}
            <Button
              type='submit'
              value='preview'
              variant='outline'
              disabled={p.pending}
            >
              {t('Preview audience')}
            </Button>
            {p.count !== undefined && (
              <output>
                {t('Matching users')} · {p.count}
              </output>
            )}
            <Button type='submit' value='save' disabled={p.pending}>
              {t('Save draft')}
            </Button>
          </>
        )}
        <Button
          type='button'
          variant='ghost'
          onClick={p.cancel}
          disabled={p.pending}
        >
          {t('Cancel')}
        </Button>
      </div>
    </form>
  )
}

// 运营只能修改草稿。发布后规则不可覆写，调整受众时复制成新的草稿再审批。
export function Segments({ uid, role }: { uid: number; role: number }) {
  const { t } = useTranslation()
  const list = useOperation<{ Rows: Segment[] }>(base, uid)
  const client = useQueryClient()
  const [editor, setEditor] = useState<{
    current?: Segment
    copy: boolean
    initial: Criteria
    eligible?: boolean
    key: number
  }>()
  const [count, setCount] = useState<number>()
  const [extracted, setExtracted] = useState<string>()
  const presets: { label: string; rule: Criteria; eligible?: boolean }[] = [
    { label: t('All available users'), rule: {} },
    { label: t('Newly registered'), rule: { RegisteredDays: 7 } },
    { label: t('No completed creations'), rule: { Creations: { Max: 0 } } },
    { label: t('Recently active'), rule: { ActiveDays: 7 } },
    { label: t('Frequent creators'), rule: { Creations: { Min: 10 } } },
    { label: t('Inactive users'), rule: { SilentDays: 30 } },
    { label: t('Confirmed paying customer'), rule: { Paid: true } },
    { label: t('Active membership'), rule: { Member: true } },
    {
      label: t('Membership ending soon'),
      rule: { Member: true, ExpiresDays: 7 },
    },
    { label: t('Eligible for activity'), rule: {}, eligible: true },
  ]
  const change = useMutation({
    mutationFn: ({ action, data }: Action): Promise<Outcome> =>
      write(`${base}/${action}`, data),
    onSuccess: async (result, { action }) => {
      if (action === 'preview') {
        setCount(result.Count)
        return
      }
      if (action === 'users') {
        setExtracted(result.Users?.join(',') ?? '')
        return
      }
      setEditor(undefined)
      setExtracted(undefined)
      setCount(undefined)
      await client.invalidateQueries({ queryKey: ['operation'] })
      toast.success(t('Saved'))
    },
    onError: (error) => toast.error(error.message),
  })
  const run = ({ action, data }: Action) => {
    if (change.isPending) return
    if (action === 'preview') {
      change.mutate({ action, data })
      return
    }
    const reason = window.prompt(t('Reason'))?.trim()
    if (
      !reason ||
      !window.confirm(
        `${t('Confirm this operation?')} ${String(data.Name)} · ${reason}`
      )
    ) {
      return
    }
    change.mutate({ action, data: { ...data, Reason: reason, Confirm: true } })
  }
  const start = (
    initial: Criteria,
    current?: Segment,
    copy = false,
    eligible = false
  ) => {
    setCount(undefined)
    setExtracted(undefined)
    setEditor((prev) => ({
      key: (prev?.key ?? 0) + 1,
      initial,
      current,
      copy,
      eligible,
    }))
  }
  return (
    <section className='grid gap-4'>
      <div>
        <h2 className='font-semibold'>{t('Ops segments')}</h2>
        <p className='text-muted-foreground text-sm'>
          {t(
            'Start with a preset and adjust its filters before saving a draft.'
          )}
        </p>
      </div>
      <div className='flex flex-wrap gap-2'>
        {presets.map((p) => (
          <Button
            size='sm'
            variant='outline'
            key={p.label}
            onClick={() => start(p.rule, undefined, false, p.eligible)}
            disabled={change.isPending}
          >
            {p.label}
          </Button>
        ))}
      </div>
      {editor && (
        <SegmentEditor
          key={editor.key}
          {...{ uid, run, count }}
          initial={editor.initial}
          current={editor.current}
          copy={editor.copy}
          eligible={!!editor.eligible}
          pending={change.isPending}
          clear={() => setCount(undefined)}
          cancel={() => setEditor(undefined)}
        />
      )}
      {extracted !== undefined && (
        <label className='grid gap-2 text-sm'>
          {t(
            'Paste these IDs into the activity user list. Future segment changes will not update that list.'
          )}
          <Input
            readOnly
            value={extracted}
            onFocus={(e) => e.currentTarget.select()}
          />
          {!extracted && t('No matching users')}
        </label>
      )}
      {list.error && <p role='alert'>{list.error.message}</p>}
      {list.data?.Rows.map((s) => {
        const actions: string[] = []
        if (s.Status === 'draft') actions.push('submit')
        if (role >= 10) {
          if (s.Status === 'submitted') actions.push('publish', 'reject')
          if (s.Status === 'published') actions.push('pause', 'users')
          if (s.Status === 'paused') actions.push('resume')
          if (['draft', 'paused'].includes(s.Status)) actions.push('archive')
        }
        return (
          <article
            className='grid gap-3 rounded-xl border p-4 text-sm'
            key={s.ID}
          >
            <header className='flex flex-wrap items-center gap-2'>
              <h3 className='font-semibold break-all'>{s.Name}</h3>
              <span>{t(`Ops ${s.Status}`)}</span>
              <span className='text-muted-foreground'>
                v{s.Revision} ·{' '}
                {s.Mode === 'fixed'
                  ? t('Fixed audience')
                  : t('Dynamic audience')}
              </span>
              {s.FrozenCount > 0 && (
                <span>
                  {t('Users at publication')} · {s.FrozenCount}
                </span>
              )}
            </header>
            <div className='flex flex-wrap gap-2'>
              <Button
                size='sm'
                variant='outline'
                disabled={change.isPending}
                onClick={() => start(s.Rule, s)}
              >
                {s.Status === 'draft' ? t('Edit') : t('View audience rules')}
              </Button>
              <Button
                size='sm'
                variant='outline'
                disabled={change.isPending}
                onClick={() => start(s.Rule, s, true)}
              >
                {t('Copy')}
              </Button>
              {actions.map((action) => (
                <Button
                  key={action}
                  size='sm'
                  variant={
                    ['submit', 'publish', 'resume'].includes(action)
                      ? 'default'
                      : 'outline'
                  }
                  disabled={change.isPending}
                  onClick={() =>
                    run({
                      action,
                      data: { ID: s.ID, Name: s.Name, Revision: s.Revision },
                    })
                  }
                >
                  {action === 'users'
                    ? t('Generate activity user list')
                    : t(`Ops ${action}`)}
                </Button>
              ))}
            </div>
          </article>
        )
      })}
    </section>
  )
}
