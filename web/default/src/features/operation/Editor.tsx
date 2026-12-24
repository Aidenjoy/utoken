import { zodResolver } from '@hookform/resolvers/zod'
import { ArrowLeft, ClipboardList } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import type { Campaign, Config, Fields } from './lib/api'
import {
  changeRows,
  changedKeys,
  fieldValue,
  type ReviewAction,
} from './lib/review'
import {
  defaults,
  identitySchema,
  options,
  sections,
  selectClass,
} from './lib/schema'
import { OperationRows } from './OperationDialog'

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
      <label className='flex min-h-9 cursor-pointer items-center gap-2 self-end text-sm font-medium max-sm:min-h-10'>
        <input
          type='checkbox'
          className='accent-primary size-4 shrink-0 cursor-pointer'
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
            {fieldValue(name, o)}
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
    <label className='grid min-w-0 gap-1.5 text-sm font-medium [&_input]:h-9 max-sm:[&_input]:h-10 max-sm:[&_select]:h-10'>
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
  save: ReviewAction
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
  const changed = item ? changedKeys(item.Rule.Data, rule) : []
  const name = watch('Name')
  const rewardOnly =
    propose &&
    changed.length > 0 &&
    changed.every((k) =>
      ['Amount', 'FriendPoints', 'Days', 'ExpireAt', 'Expiry'].includes(k)
    ) &&
    name === item?.Rule.Data.Name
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
      className='@container/editor space-y-4'
      onSubmit={handleSubmit(({ Name, Code, Reason }) =>
        save(
          saveAction,
          {
            ID: item?.ID,
            Revision: item?.Revision,
            Code,
            Reason,
            Rule: { ...rule, Name },
          },
          { previous: item?.Rule.Data }
        )
      )}
    >
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <h2 className='text-lg font-semibold'>
          {item ? t('Edit campaign') : t('New campaign')}
        </h2>
        <Button type='button' variant='outline' onClick={close}>
          <ArrowLeft aria-hidden />
          {t('Back')}
        </Button>
      </div>
      {(rule.Kind === 'checkin' || rule.Kind === 'streak') && (
        <p className='text-muted-foreground text-sm'>
          {t(
            'Higher priority check-ins run first. Ties favor the lower activity ID. Both activities must allow stacking to combine rewards.'
          )}
        </p>
      )}
      {rule.Kind === 'streak' && (
        <p className='text-muted-foreground text-sm'>
          {t(
            'Enter intermediate rewards as day:points, separated by commas. Set the final reward under Amount.'
          )}
        </p>
      )}
      {rule.Kind === 'invitation' && (
        <p className='text-muted-foreground text-sm'>
          {t(
            'Set a binding window, daily and total invitation limits, and a points cap per user.'
          )}
        </p>
      )}
      {rule.Kind === 'voucher' && (
        <p className='text-muted-foreground text-sm'>
          {t(
            'Set an end time, uses per code, total redemptions, and a points cap per user.'
          )}
        </p>
      )}
      {rule.Category === 'creation' && (
        <p className='text-muted-foreground text-sm'>
          {t(
            'Creation rewards require a successful video factory task or a settled canvas or image studio result.'
          )}
        </p>
      )}
      <div className='grid gap-4 @min-[58rem]/editor:grid-cols-[minmax(0,1fr)_18rem]'>
        <div className='bg-card @container/fields min-w-0 divide-y rounded-xl border'>
          {sections.map(([title, ...keys], i) => (
            <fieldset
              key={title}
              aria-label={t(title)}
              className='min-w-0 p-4 sm:p-5'
            >
              <h3 className='mb-4 font-semibold'>{t(title)}</h3>
              <div className='grid items-end gap-x-4 gap-y-3 @md/fields:grid-cols-2 @3xl/fields:grid-cols-3'>
                {i === 0 &&
                  (['Name', 'Code'] as const).map((k) => (
                    <label
                      key={k}
                      className='grid min-w-0 gap-1.5 text-sm font-medium [&_input]:h-9 max-sm:[&_input]:h-10 max-sm:[&_select]:h-10'
                    >
                      {t(`Ops ${k}`)}
                      <Input
                        {...register(k)}
                        aria-invalid={!!errors[k]}
                        readOnly={!!item && k === 'Code'}
                      />
                      {errors[k] && (
                        <span className='text-destructive'>
                          {k === 'Name'
                            ? t('This field is required.')
                            : t(
                                'Use 1–60 letters, digits, underscores or hyphens.'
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
        <aside className='bg-card h-fit min-w-0 space-y-3 rounded-xl border p-4 text-sm wrap-anywhere sm:p-5 @min-[58rem]/editor:sticky @min-[58rem]/editor:top-4'>
          <h3 className='flex items-center gap-2 border-b pb-3 text-base font-semibold'>
            <ClipboardList
              aria-hidden
              className='text-muted-foreground size-4'
            />
            {t('Rule preview')}
          </h3>
          <strong className='block font-medium'>
            {name || t('New campaign')} · {t(`Ops ${rule.Kind}`)}
          </strong>
          <div className='text-2xl font-semibold tabular-nums'>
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
          {item && (!!changed.length || name !== rule.Name) && (
            <div className='max-h-48 overflow-auto'>
              <OperationRows
                rows={changeRows(item.Rule.Data, { ...rule, Name: name })}
              />
            </div>
          )}
          <label className='grid gap-1.5 border-t pt-3 font-medium'>
            {t('Reason')}
            <Input
              {...register('Reason')}
              required
              maxLength={500}
              aria-invalid={!!errors.Reason}
            />
            {errors.Reason && (
              <span role='alert' className='text-destructive text-xs'>
                {t(
                  'Check the highlighted fields. Use a reason of up to 500 bytes.'
                )}
              </span>
            )}
          </label>
          {invalid && (
            <p className='text-destructive'>
              {t('Check amount, target, validity and budget.')}
            </p>
          )}
          <Button
            className='h-auto min-h-9 w-full whitespace-normal max-sm:min-h-10'
            disabled={
              busy ||
              invalid ||
              (!!item && !changed.length && name.trim() === item.Rule.Data.Name)
            }
            type='submit'
          >
            {propose ? t(`Ops ${saveAction}`) : label}
          </Button>
        </aside>
      </div>
    </form>
  )
}
