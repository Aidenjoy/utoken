import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import type { Campaign, Config, Fields, Row } from './lib/api'
import { defaults, identitySchema, options, sections } from './lib/schema'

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
}: {
  name: string
  values: Fields
  onChange: (v: Fields) => void
  locked?: boolean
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
      update.Tiers = ''
      update.Category = 'creation'
      if (next === 'welcome') update.Category = 'new'
      if (['login', 'checkin', 'streak'].includes(String(next))) {
        update.Category = 'login'
      }
      if (next === 'targeted' || next === 'benefit') update.Category = 'benefit'
      if (next === 'invitation' || next === 'voucher') {
        update.Category = next === 'invitation' ? 'invite' : 'redeem'
        update.Trigger = 'login'
        update.Period = 'cumulative'
        update.Mode = 'auto'
      }
      if (next === 'streak') {
        update.Period = 'continuous'
        update.Target = 2
      }
      if (
        ['welcome', 'first_creation', 'first_image', 'first_video'].includes(
          String(next)
        )
      ) {
        update.Period = 'once'
        update.Repeat = false
      }
      if (next === 'targeted') update.Audience = 'users'
    }
    onChange(update)
  }
  const label =
    name === 'Tiers' && values.Kind === 'streak'
      ? t('Streak rewards by day')
      : t(`Ops ${name}`)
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
    control = (
      <select
        aria-label={label}
        className={selectClass}
        value={String(v)}
        disabled={locked}
        onChange={(e) => set(e.target.value)}
      >
        {options[name].map((o) => (
          <option key={o} value={o}>
            {t(`Ops ${o || 'any'}`)}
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
  } else if (['Start', 'End', 'ExpireAt'].includes(name)) {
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
  item,
  config,
  save,
  close,
  busy,
  propose,
}: {
  propose: boolean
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
      Visible: config.Settings.Data.DefaultVisible,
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
  const changed = Object.keys(rule).filter(
    (k) => item && JSON.stringify(rule[k]) !== JSON.stringify(item.Rule.Data[k])
  )
  const rewardOnly =
    propose &&
    changed.length > 0 &&
    changed.every((k) =>
      ['Amount', 'FriendPoints', 'Days', 'ExpireAt', 'Expiry'].includes(k)
    ) &&
    watch('Name') === item?.Rule.Data.Name
  let saveAction = item ? 'edit' : 'create'
  if (propose) saveAction = rewardOnly ? 'adjust' : 'propose'

  const label = item ? t('Save changes') : t('Save draft')
  const hidden = new Set([
    propose && 'Enabled',
    ...(['invitation', 'voucher'].includes(String(rule.Kind))
      ? ['Period', 'Repeat', 'Target']
      : []),
    rule.Kind === 'voucher' && 'Mode',
    rule.Category !== 'creation' && 'Model',
    rule.Audience !== 'users' && rule.Kind !== 'targeted' && 'Users',
    rule.Audience !== 'roles' && 'Roles',
    ...(rule.Kind === 'invitation'
      ? []
      : ['Trigger', 'BindDays', 'InviteDaily', 'InviteTotal', 'FriendPoints']),
    (rule.Kind !== 'invitation' || rule.Trigger !== 'task') && 'TaskCode',
    rule.Kind !== 'invitation' && rule.Kind !== 'streak' && 'Tiers',
    rule.Kind !== 'voucher' && 'CodeUses',
    rule.Category !== 'creation' && 'Source',
    rule.Expiry !== 'days' && 'Days',
    rule.Expiry !== 'date' && 'ExpireAt',
  ])
  const invalid =
    (rule.Kind === 'invitation' &&
      (!rule.BindDays ||
        !rule.InviteDaily ||
        !rule.InviteTotal ||
        !rule.UserTotal)) ||
    (rule.Kind === 'voucher' &&
      (!rule.End || !rule.CodeUses || !rule.Total || !rule.UserTotal)) ||
    Number(rule.Amount) <= 0 ||
    Number(rule.Amount) > Number(rule.Budget) ||
    Number(rule.Target) < 1 ||
    (rule.Expiry === 'days' && !rule.Days) ||
    (rule.Expiry === 'date' && !rule.ExpireAt) ||
    (!!rule.End && Number(rule.Start) >= Number(rule.End))
  return (
    <form
      className='space-y-4'
      onSubmit={handleSubmit(({ Name, Code, Reason }) =>
        save(saveAction, {
          ID: item?.ID,
          Revision: item?.Revision,
          Code,
          Reason,
          Rule: { ...rule, Name },
        })
      )}
    >
      {(rule.Kind === 'checkin' || rule.Kind === 'streak') && (
        <p>
          {t(
            'Higher priority check-ins run first. Ties favor the lower activity ID. Both activities must allow stacking to combine rewards.'
          )}
        </p>
      )}
      {rule.Kind === 'streak' && (
        <p>
          {t(
            'Enter intermediate rewards as day:points, separated by commas. Set the final reward under Amount.'
          )}
        </p>
      )}
      {rule.Kind === 'invitation' && (
        <p>
          {t(
            'Set a binding window, daily and total invitation limits, and a points cap per user.'
          )}
        </p>
      )}
      {rule.Kind === 'voucher' && (
        <p>
          {t(
            'Set an end time, uses per code, total redemptions, and a points cap per user.'
          )}
        </p>
      )}
      <div className='flex items-center justify-between'>
        <h2 className='text-xl font-semibold'>
          {item ? t('Edit campaign') : t('New campaign')}
        </h2>
        <Button type='button' variant='outline' onClick={close}>
          {t('Back')}
        </Button>
      </div>
      {rule.Category === 'creation' && (
        <p className='text-muted-foreground text-sm'>
          {t(
            'Creation rewards require a successful video factory task or a settled canvas or image studio result.'
          )}
        </p>
      )}
      <div className='grid gap-4 xl:grid-cols-[1fr_280px]'>
        <div className='space-y-4'>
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
                      locked={
                        !!item &&
                        item.Status !== 'draft' &&
                        ['Kind', 'Zone'].includes(k)
                      }
                    />
                  ))}
              </div>
            </fieldset>
          ))}
        </div>
        <aside className='bg-card sticky top-0 h-fit space-y-4 rounded-xl border p-5 text-sm'>
          <h3 className='font-semibold'>{t('Rule preview')}</h3>
          <strong>
            {watch('Name')} · {t(`Ops ${rule.Kind}`)}
          </strong>
          <div className='text-3xl font-semibold'>
            {String(rule.Amount)}{' '}
            <small className='text-sm'>{t('Points')}</small>
          </div>
          <p>
            {t('Maximum issuance')} · {String(rule.Budget)} /{' '}
            {Math.floor(Number(rule.Budget) / Math.max(1, Number(rule.Amount)))}{' '}
            {t('Rewards')}
          </p>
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
            {propose ? t(`Ops ${saveAction}`) : label}
          </Button>
        </aside>
      </div>
    </form>
  )
}
