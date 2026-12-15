import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  type Product,
  type Rule,
  money,
  useShopAction,
} from '@/features/shop/api'

import { selectClass } from './Editor'
import { pointScopes } from './lib/schema'

export type Draft = { product?: Product; copy?: boolean }

// Retain seconds when editing a product in the operator's local timezone.
function localTime(seconds?: number) {
  if (!seconds) return ''
  const d = new Date(seconds * 1000)
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000)
    .toISOString()
    .slice(0, 19)
}

// An edit creates a new unpublished version. Copies never carry over an ID or listing state.
export function ProductEditor({
  uid,
  member,
  draft,
  close,
}: {
  uid: number
  member: boolean
  draft: Draft
  close: () => void
}) {
  const { t } = useTranslation()
  const { run, busy } = useShopAction(uid)
  const r = draft.product?.Rule.Data
  const target = draft.copy ? undefined : draft.product
  const [cycle, setCycle] = useState(r?.Cycle || 'month')
  const [grant, setGrant] = useState(r?.Grant || 'once')
  const fields: [keyof Rule, string, number, number?, number?][] = [
    ['Price', t('Price in CNY fen'), 1],
    [
      'Points',
      member ? t('Points per grant') : t('Top-up points'),
      member ? 0 : 1,
    ],
    ['PointDays', t('Point validity in days'), 0, 36500],
    ['Stock', t('Sales cap'), 0],
    ['Limit', t('Per user'), 0],
    ['Sort', t('Sort'), 0],
  ]
  if (member) {
    fields.push(
      ['Rate', t('Price ratio per 10000'), 1, 10000, 10000],
      ['Jobs', t('Concurrent jobs'), 1, 10000, 1]
    )
    if (cycle === 'days') fields.push(['Days', t('Membership days'), 1, 3650])
    if (grant === 'days') {
      fields.push(['Interval', t('Grant interval in days'), 1, 3650])
    }
  } else {
    fields.push(
      ['Bonus', t('Bonus points'), 0],
      ['BonusDays', t('Bonus validity in days'), 0, 36500]
    )
  }
  const heading = target ? t('Save and unlist') : t('Save product draft')
  return (
    <form
      className='bg-card space-y-4 rounded-xl border p-5 text-sm'
      onSubmit={(event) => {
        event.preventDefault()
        const data = new FormData(event.currentTarget)
        const value = (key: string) => String(data.get(key) ?? '').trim()
        const list = (key: string) =>
          value(key)
            .split(/[,，\s]+/)
            .filter(Boolean)
        const date = (key: string) =>
          value(key) ? Date.parse(value(key)) / 1000 : 0
        const users = list('Users').map(Number)
        const numbers = Object.fromEntries(
          fields.map(([key]) => [key, Number(value(key))])
        )
        if (
          users.some((id) => !Number.isSafeInteger(id) || id <= 0) ||
          Object.values(numbers).some((n) => !Number.isSafeInteger(n)) ||
          (date('End') && date('End') <= date('Start'))
        ) {
          toast.error(t('Check user IDs, dates and whole numbers.'))
          return
        }
        const rule = {
          ...numbers,
          Kind: member ? 'member' : 'recharge',
          Name: value('Name'),
          Description: value('Description'),
          Currency: 'CNY',
          Scope: value('Scope'),
          BonusScope: value('BonusScope'),
          Visible: data.has('Visible'),
          First: data.has('First'),
          Start: date('Start'),
          End: date('End'),
          Users: users,
          ...(member && {
            Level: value('Level'),
            Badge: value('Badge'),
            Cycle: cycle,
            Grant: grant,
            Models: list('Models'),
            Activities: list('Activities'),
          }),
        }
        run({
          action: 'save',
          label: heading,
          detail: [
            rule.Name,
            money(numbers.Price),
            numbers.Points,
            t('Points'),
          ].join(' · '),
          body: {
            Code: value('Code'),
            ID: target?.ID,
            Revision: target?.Revision,
            Rule: rule,
            Reason: value('Reason'),
          },
          done: close,
        })
      }}
    >
      <h3 className='font-semibold'>{heading}</h3>
      <p className='text-muted-foreground'>
        {t(
          'Use zero for unlimited stock, purchases or validity. Separate IDs and codes with commas. Empty user list allows everyone.'
        )}
      </p>
      <div className='grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4'>
        <label>
          {t('Product code')}
          <Input
            required
            name='Code'
            defaultValue={target?.Code}
            readOnly={!!target}
            maxLength={60}
          />
        </label>
        <label>
          {t('Product name')}
          <Input required name='Name' defaultValue={r?.Name} />
        </label>
        <label className='sm:col-span-2'>
          {t('Description')}
          <Input name='Description' defaultValue={r?.Description} />
        </label>
        {fields.map(([key, label, min, max, initial]) => (
          <label key={key}>
            {label}
            <Input
              name={key}
              type='number'
              required
              min={min}
              max={max ?? Number.MAX_SAFE_INTEGER}
              step={1}
              defaultValue={Number(r?.[key] ?? initial ?? min)}
            />
          </label>
        ))}
        <label>
          {t('Point usage')}
          <select name='Scope' className={selectClass} defaultValue={r?.Scope}>
            {pointScopes.map((scope) => (
              <option key={scope} value={scope}>
                {t(`Point scope ${scope}`)}
              </option>
            ))}
          </select>
        </label>
        {!member && (
          <label>
            {t('Bonus point usage')}
            <select
              name='BonusScope'
              className={selectClass}
              defaultValue={r?.BonusScope || ''}
            >
              <option value=''>{t('Same as top-up points')}</option>
              {pointScopes.map((scope) => (
                <option key={scope} value={scope}>
                  {t(`Point scope ${scope}`)}
                </option>
              ))}
            </select>
          </label>
        )}
        <label>
          {t('Sale starts')}
          <Input
            type='datetime-local'
            step={1}
            name='Start'
            defaultValue={localTime(r?.Start)}
          />
        </label>
        <label>
          {t('Sale ends')}
          <Input
            type='datetime-local'
            step={1}
            name='End'
            defaultValue={localTime(r?.End)}
          />
        </label>
        <label>
          {t('Eligible users')}
          <Input name='Users' defaultValue={r?.Users?.join(',')} />
        </label>
        {member && (
          <>
            <label>
              {t('Membership level')}
              <Input name='Level' required defaultValue={r?.Level} />
            </label>
            <label>
              {t('Member badge')}
              <Input name='Badge' defaultValue={r?.Badge} />
            </label>
            <label>
              {t('Membership term')}
              <select
                name='Cycle'
                className={selectClass}
                value={cycle}
                onChange={(e) => setCycle(e.currentTarget.value)}
              >
                <option value='month'>{t('One month')}</option>
                <option value='quarter'>{t('One quarter')}</option>
                <option value='year'>{t('One year')}</option>
                <option value='days'>{t('Custom days')}</option>
              </select>
            </label>
            <label>
              {t('Grant frequency')}
              <select
                name='Grant'
                className={selectClass}
                value={grant}
                onChange={(e) => setGrant(e.currentTarget.value)}
              >
                <option value='once'>{t('At activation')}</option>
                <option value='monthly'>{t('Monthly')}</option>
                <option value='days'>{t('Custom days')}</option>
              </select>
            </label>
            <label>
              {t('Member models')}
              <Input name='Models' defaultValue={r?.Models?.join(',')} />
            </label>
            <label>
              {t('Member activities')}
              <Input
                name='Activities'
                defaultValue={r?.Activities?.join(',')}
              />
            </label>
          </>
        )}
        <label className='flex items-center gap-2'>
          <input name='Visible' type='checkbox' defaultChecked={r?.Visible} />
          {t('Visible')}
        </label>
        <label className='flex items-center gap-2'>
          <input name='First' type='checkbox' defaultChecked={r?.First} />
          {t('First purchase only')}
        </label>
      </div>
      <label>
        {t('Reason')}
        <Input name='Reason' required />
      </label>
      <div className='flex gap-2'>
        <Button disabled={busy} type='submit'>
          {heading}
        </Button>
        <Button type='button' variant='outline' onClick={close}>
          {t('Cancel')}
        </Button>
      </div>
    </form>
  )
}
