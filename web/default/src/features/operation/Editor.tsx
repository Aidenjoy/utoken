import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import {
  type Campaign,
  type Config,
  type Fields,
  type Row,
  useOperation,
} from './lib/api'
import {
  canvasKinds,
  creatorKinds,
  clientKinds,
  commerceKinds,
  defaults,
  identitySchema,
  options,
  sections,
} from './lib/schema'

export const selectClass =
  'rounded-lg border bg-background px-2 h-9 text-sm w-full'

// Dates are entered as ISO instants in the browser timezone and converted to Unix seconds.
function dateInput(value: number) {
  if (!value) return ''
  const d = new Date(value * 1000)
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000)
    .toISOString()
    .slice(0, 16)
}

// Render a controlled, typed configuration field.
export function Field({
  name,
  values,
  onChange,
  locked = false,
  scope,
}: {
  name: string
  values: Fields
  onChange: (v: Fields) => void
  locked?: boolean
  scope?: 'creator' | 'canvas' | 'client'
}) {
  const { t } = useTranslation()
  const v = values[name]
  const set = (next: Fields[string]) => {
    const update = { ...values, [name]: next }
    if (name === 'Kind') {
      update.Period = 'daily'
      update.Target = 1
      update.Repeat = true
      update.Source = ''
      update.Model = ''
      update.Threshold = 0
      if (
        values.Category === 'creator' ||
        values.Category === 'canvas' ||
        values.Category === 'client'
      ) {
        update.Category = 'login'
      }
      if (values.Kind === 'canvas_streak' || next === 'canvas_streak') {
        update.Tiers = ''
      }
      const canvas = canvasKinds.includes(String(next))
      const client = clientKinds.includes(String(next))
      if (creatorKinds.includes(String(next))) {
        update.Category = update.Source = 'creator'
        update.Period = 'once'
        update.Repeat = false
        if (next === 'contest_win') {
          update.Mode = 'auto'
          update.Audience = 'all'
          update.MemberOnly = false
        }
      }
      if (canvas || client) {
        update.Category = client ? 'client' : 'canvas'
        update.Source = update.Category
        if (client) {
          update.Enabled = false
          update.Visible = false
        }
        if (next === 'canvas_streak' || next === 'client_streak') {
          update.Period = 'continuous'
          update.Target = 2
        } else if (next === 'canvas_total' || next === 'client_invite') {
          update.Period = 'cumulative'
        } else if (next !== 'canvas_daily') {
          update.Period = 'once'
          update.Repeat = false
        }
      }
      if (commerceKinds.includes(String(next))) {
        update.Category = String(next).startsWith('member_')
          ? 'membership'
          : 'payment'
        update.Source = 'commerce'
        update.Period = 'cumulative'
      }
      if (next === 'member_return') {
        update.Category = 'membership'
        update.Source = 'session'
        update.Period = 'once'
        update.Repeat = false
      }
      if (next === 'bulk' || next === 'member_return') update.MemberOnly = false
      if (next === 'invitation' || next === 'voucher') {
        update.Category = next === 'invitation' ? 'invite' : 'redeem'
        update.Trigger = 'login'
        update.Period = 'cumulative'
        update.Mode = 'auto'
      }
      if (next === 'bulk') {
        update.Category = 'benefit'
        update.Period = 'once'
        update.Mode = 'auto'
        update.Repeat = false
      }
      if (next === 'creative_streak') update.Category = 'creation'
      if (next === 'streak' || next === 'creative_streak') {
        update.Period = 'continuous'
        update.Target = 2
      }
      if (['welcome', 'first_image', 'first_video'].includes(String(next))) {
        update.Period = 'once'
        update.Repeat = false
      }
      if (next === 'targeted') update.Audience = 'users'
    }
    onChange(update)
  }
  let label = t(`Ops ${name}`)
  if (name === 'Tiers' && values.Kind === 'canvas_streak') {
    label = t('Intermediate rewards by day')
  }
  if (
    name === 'Target' &&
    ['canvas_streak', 'client_streak'].includes(String(values.Kind))
  ) {
    label = t('Consecutive active days')
  }
  if (typeof v === 'boolean') {
    return (
      <label className='flex items-center gap-2 text-sm'>
        <input
          type='checkbox'
          className='accent-primary size-4'
          checked={v}
          onChange={(e) => set(e.target.checked)}
        />
        {label}
      </label>
    )
  }
  let control
  if (options[name]) {
    let choices = options[name]
    if (name === 'Kind' && scope) {
      choices = {
        canvas: canvasKinds,
        creator: creatorKinds,
        client: clientKinds,
      }[scope]
    }
    control = (
      <select
        aria-label={label}
        className={selectClass}
        value={String(v)}
        disabled={locked}
        onChange={(e) => set(e.target.value)}
      >
        {choices.map((o) => (
          <option key={o} value={o}>
            {name === 'PointScope' && o
              ? t(`Point scope ${o}`)
              : t(`Ops ${o || 'any'}`)}
          </option>
        ))}
      </select>
    )
  } else if (['Users', 'Roles', 'Blacklist'].includes(name)) {
    control = (
      <Input
        key={name}
        placeholder={t('Comma separated IDs')}
        defaultValue={Array.isArray(v) ? v.join(',') : ''}
        pattern='[0-9,， ]*'
        onChange={(e) =>
          set(
            e.target.value
              .split(/[,， ]+/)
              .filter(Boolean)
              .map(Number)
          )
        }
      />
    )
  } else if (
    [
      'Start',
      'End',
      'ExpireAt',
      'RegisteredFrom',
      'RegisteredUntil',
      'ActiveFrom',
      'ActiveUntil',
    ].includes(name)
  ) {
    control = (
      <Input
        type='datetime-local'
        value={dateInput(Number(v))}
        onChange={(e) =>
          set(e.target.value ? new Date(e.target.value).getTime() / 1000 : 0)
        }
      />
    )
  } else if (typeof v === 'number') {
    control = (
      <Input
        type='number'
        min={0}
        max={Number.MAX_SAFE_INTEGER}
        value={v || ''}
        placeholder='0'
        onChange={(e) => set(Number(e.target.value))}
      />
    )
  } else {
    control = (
      <Input
        disabled={locked}
        value={String(v ?? '')}
        onChange={(e) => set(e.target.value)}
      />
    )
  }
  return (
    <label className='grid gap-1.5 text-xs font-medium'>
      {label}
      {control}
    </label>
  )
}

// Editor keeps changes local until the operator reviews and confirms a versioned save.
export function Editor({
  uid,
  item,
  config,
  save,
  close,
  busy,
  propose,
  scope,
}: {
  uid: number
  propose: boolean
  scope?: 'creator' | 'canvas' | 'client'
  item?: Campaign
  config: Config
  save: (action: string, body: Row) => void
  close: () => void
  busy: boolean
}) {
  const { t } = useTranslation()
  const [rule, set] = useState<Fields>(
    item?.Rule.Data ?? {
      ...defaults,
      Zone: config.Settings.Data.Zone,
      Visible: scope === 'client' ? false : config.Settings.Data.DefaultVisible,
      ...(scope && {
        Category: scope,
        Source: scope,
        Kind: scope === 'creator' ? 'work_first' : `${scope}_first`,
        Period: 'once',
        Repeat: false,
      }),
    }
  )
  const {
    register,
    handleSubmit,
    watch,
    formState: { errors },
  } = useForm({
    resolver: zodResolver(identitySchema),
    defaultValues: {
      Name: String(rule.Name ?? ''),
      Code: item?.Code ?? '',
      Reason: '',
    },
  })
  const segments = useOperation<{
    Rows: { ID: string; Name: string; ActivitySafe: boolean }[]
  }>('/api/operation/segments?published=1', uid)
  const allowSegment =
    scope !== 'client' &&
    !['invitation', 'voucher', 'bulk', 'contest_win'].includes(
      String(rule.Kind)
    )
  const changed = Object.keys(rule).filter(
    (k) => item && JSON.stringify(rule[k]) !== JSON.stringify(item.Rule.Data[k])
  )
  const saveAction = item ? 'edit' : 'create'
  const label = item ? t('Save changes') : t('Save draft')
  const canvas = canvasKinds.includes(String(rule.Kind))
  const client = clientKinds.includes(String(rule.Kind))
  const inviting = ['invitation', 'client_invite'].includes(String(rule.Kind))
  const hidden = new Set([
    (propose || client) && 'Enabled',
    client && 'Visible',
    (canvas || client) && rule.Period === 'once' && 'Target',
    (canvas || client) &&
      (rule.Period === 'once' || rule.Kind === 'client_invite') &&
      'Repeat',
    rule.Kind === 'client_invite' && 'Target',
    !inviting && rule.Kind !== 'canvas_streak' && 'Tiers',
    ...(inviting
      ? []
      : ['Trigger', 'InviteDaily', 'InviteTotal', 'FriendPoints', 'BindDays']),
    (!inviting || rule.Trigger !== 'task') && 'TaskCode',
    rule.Kind !== 'voucher' && 'CodeUses',
    ...(rule.Kind === 'bulk'
      ? []
      : [
          'RegisteredFrom',
          'RegisteredUntil',
          'ActiveFrom',
          'ActiveUntil',
          'CreatedKind',
        ]),
    ![
      'first_image',
      'first_video',
      'image',
      'video',
      'creation',
      'model',
      ...creatorKinds.filter((k) => k !== 'contest_win'),
      'canvas_model',
    ].includes(String(rule.Kind)) && 'Model',
    rule.Audience !== 'users' && rule.Kind !== 'targeted' && 'Users',
    rule.Audience !== 'roles' && 'Roles',
    !commerceKinds.includes(String(rule.Kind)) && 'Threshold',
    ['bulk', 'member_return'].includes(String(rule.Kind)) && 'MemberOnly',
    !['return', 'member_return'].includes(String(rule.Kind)) && 'InactiveDays',
    rule.Expiry !== 'days' && 'Days',
    rule.Expiry !== 'date' && 'ExpireAt',
  ])
  const invalid =
    Number(rule.Amount) <= 0 ||
    Number(rule.Amount) > Number(rule.Budget) ||
    Number(rule.Target) < 1 ||
    ((canvas || client || creatorKinds.includes(String(rule.Kind))) &&
      Number(rule.UserTotal) < Number(rule.Amount)) ||
    (rule.Kind === 'canvas_model' && !String(rule.Model).trim()) ||
    (rule.Kind === 'canvas_streak' && !!rule.Tiers && !rule.Repeat) ||
    (rule.Expiry === 'days' && !rule.Days) ||
    (rule.Expiry === 'date' && !rule.ExpireAt) ||
    (!!rule.End && Number(rule.Start) >= Number(rule.End))
  return (
    <form
      className='space-y-4'
      onSubmit={handleSubmit(({ Name, Code, Reason }) =>
        save(propose ? 'propose' : saveAction, {
          ID: item?.ID,
          Revision: item?.Revision,
          Code,
          Reason,
          Rule: {
            ...rule,
            SegmentID: allowSegment ? rule.SegmentID : '0',
            Name,
          },
        })
      )}
    >
      <div className='flex items-center justify-between'>
        <h2 className='text-xl font-semibold'>
          {item ? t('Edit campaign') : t('New campaign')}
        </h2>
        <Button type='button' variant='outline' onClick={close}>
          {t('Back')}
        </Button>
      </div>
      <p className='text-muted-foreground text-sm'>
        {t(
          'Growth campaigns require a user cap. Client rewards require verified identity and are unavailable.'
        )}
      </p>
      {canvas && (
        <p>
          {t(
            'Only verified canvas results count. A workflow requires every node to succeed.'
          )}
        </p>
      )}
      {client && (
        <p role='status'>
          {t('Client identity is unverified. Publishing is disabled.')}
        </p>
      )}
      {(rule.Kind === 'checkin' || rule.Kind === 'streak') && (
        <p className='text-muted-foreground text-sm'>
          {t(
            'Higher priority check-ins run first. Ties favor the lower activity ID. Both activities must allow stacking to combine rewards.'
          )}
        </p>
      )}
      {rule.Kind === 'canvas_streak' && (
        <p>
          {t(
            'For a seven-day target, enter 3:5,5:10 for day three and day five. The main reward applies on day seven. Enable repeat for multiple tiers.'
          )}
        </p>
      )}
      <div className='grid gap-4 xl:grid-cols-[1fr_280px]'>
        <div className='space-y-4'>
          {allowSegment && (
            <label className='block text-sm'>
              {t('Additional activity audience')}
              <select
                className={selectClass}
                value={String(rule.SegmentID ?? '0')}
                onChange={(e) => set({ ...rule, SegmentID: e.target.value })}
              >
                <option value='0'>{t('No additional restriction')}</option>
                {!!rule.SegmentID &&
                  rule.SegmentID !== '0' &&
                  !segments.data?.Rows.some((s) => s.ID === rule.SegmentID) && (
                    <option disabled value={String(rule.SegmentID)}>
                      {t('Unavailable segment')}
                    </option>
                  )}
                {segments.data?.Rows.filter((s) => s.ActivitySafe).map((s) => (
                  <option key={s.ID} value={s.ID}>
                    {s.Name}
                  </option>
                ))}
              </select>
              {t(
                'Eligibility is checked again before payment. Dynamic activity-based audiences are excluded.'
              )}
              {segments.error && (
                <span role='alert'>{segments.error.message}</span>
              )}
            </label>
          )}
          {sections.map(([title, ...keys], i) => (
            <fieldset key={title} className='bg-card rounded-xl border p-5'>
              <h3 className='mb-4 font-semibold'>
                {i + 1}. {t(title)}
              </h3>
              <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-3'>
                {i === 0 &&
                  (['Name', 'Code'] as const).map((k) => (
                    <label key={k} className='grid gap-1.5 text-xs font-medium'>
                      {t(`Ops ${k}`)}
                      <Input
                        {...register(k)}
                        readOnly={!!item && k === 'Code'}
                      />
                      {errors[k] && (
                        <span className='text-destructive'>
                          {t(
                            'Required. Use letters, numbers, _ or - for the code.'
                          )}
                        </span>
                      )}
                    </label>
                  ))}
                {keys
                  .filter((k) => !hidden.has(k))
                  .map((k) => (
                    <Field
                      key={k}
                      name={k}
                      values={rule}
                      onChange={set}
                      scope={scope}
                      locked={
                        ((canvas || client) &&
                          ['Category', 'Source', 'Period'].includes(k)) ||
                        (!!item &&
                          item.Status !== 'draft' &&
                          ['Kind', 'Zone'].includes(k))
                      }
                    />
                  ))}
              </div>
            </fieldset>
          ))}
        </div>
        <aside className='bg-card sticky top-0 h-fit space-y-4 rounded-xl border p-5 text-sm'>
          <h3 className='font-semibold'>{t('Rule preview')}</h3>
          {commerceKinds.includes(String(rule.Kind)) && (
            <p>
              {t(
                'Set a per-user budget. Enable stacking to reward orders with a package bonus.'
              )}
            </p>
          )}
          {rule.MemberOnly && (
            <p>{t('Only plans listing this activity code are eligible.')}</p>
          )}
          <strong>
            {watch('Name')} · {t(`Ops ${rule.Kind}`)}
          </strong>
          <div className='text-3xl font-semibold'>
            {String(rule.Amount)}{' '}
            <small className='text-sm'>{t('Points')}</small>
          </div>
          {rule.Kind === 'canvas_streak' && rule.Tiers ? (
            <p>
              {t('Ops Budget')} · {String(rule.Budget)} {t('Points')}
            </p>
          ) : (
            <p>
              {t('Maximum issuance')} · {String(rule.Budget)} /{' '}
              {Math.floor(
                Number(rule.Budget) / Math.max(1, Number(rule.Amount))
              )}{' '}
              {t('Rewards')}
            </p>
          )}
          <p>
            {t(`Ops ${rule.Mode}`)} · {t(`Ops ${rule.Expiry}`)}{' '}
            {rule.Expiry === 'days' && String(rule.Days)}
          </p>
          <p className='text-muted-foreground'>
            {t(
              'Blank dates are open ended. Dates use browser time. Zero limits mean unlimited except total budget.'
            )}
          </p>
          {item && watch('Name') !== rule.Name && (
            <p>
              {String(rule.Name)} → {watch('Name')}
            </p>
          )}
          {changed.map((k) => (
            <p key={k} className='break-words'>
              {t(`Ops ${k}`)} · {String(item?.Rule.Data[k])} → {String(rule[k])}
            </p>
          ))}
          <label>
            {t('Reason')}
            <Input {...register('Reason')} required />
          </label>
          {invalid && (
            <p className='text-destructive'>
              {t('Check amount, target, validity and budget.')}
            </p>
          )}
          <Button className='w-full' disabled={busy || invalid} type='submit'>
            {propose ? t('Ops propose') : label}
          </Button>
        </aside>
      </div>
    </form>
  )
}
