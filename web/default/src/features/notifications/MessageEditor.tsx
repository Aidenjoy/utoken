import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { selectClass } from '@/features/operation/Editor'
import { useOperation, type Row } from '@/features/operation/lib/api'

import {
  automatic,
  draftSchema,
  expiring,
  messageTypes,
  type Draft,
  type Task,
} from './lib/schema'

export type Selection = { template: boolean; row?: Task; edit?: boolean }

function defaults({ row, edit }: Selection): Draft {
  let when = ''
  if (edit && row?.ScheduledAt) {
    const start = new Date(row.ScheduledAt * 1000)
    when = new Date(start.getTime() - start.getTimezoneOffset() * 60000)
      .toISOString()
      .slice(0, 16)
  }
  let audience: Draft['Audience'] = 'users'
  if (edit && row?.All) audience = 'all'
  if (edit && Number(row?.SegmentID) > 0) audience = 'segment'
  return {
    Title: row?.Title ?? '',
    Body: row?.Body ?? '',
    Target: row?.Target ?? '',
    Kind: row?.Kind ?? 'promotion',
    LeadDays: row?.LeadDays || 1,
    SegmentID: edit ? (row?.SegmentID ?? '0') : '0',
    Users: edit ? (row?.Users.Data?.join(', ') ?? '') : '',
    Audience: audience,
    Schedule: when,
    Reason: '',
  }
}

export function MessageEditor({
  uid,
  selection,
  save,
  busy,
  close,
}: {
  uid: number
  selection: Selection
  save: (action: string, body: Row) => void
  busy: boolean
  close: () => void
}) {
  const { t } = useTranslation()
  const { template, row, edit } = selection
  const segments = useOperation<{ Rows: { ID: string; Name: string }[] }>(
    '/api/operation/segments?published=1',
    uid
  )
  const {
    watch,
    register,
    handleSubmit,
    setError,
    formState: { errors },
  } = useForm<Draft>({
    defaultValues: defaults(selection),
    resolver: zodResolver(draftSchema),
  })
  const kind = watch('Kind')
  const audience = watch('Audience')
  const submit = (v: Draft) => {
    const names =
      !template && v.Audience === 'users'
        ? v.Users.trim().split(/[\s,，]+/)
        : []
    if (
      names.length > 500 ||
      names.some(
        (id) =>
          !/^\d+$/.test(id) || !Number.isSafeInteger(Number(id)) || !Number(id)
      ) ||
      new Set(names.map(Number)).size !== names.length
    ) {
      setError('Users', { message: t('Enter up to 500 distinct user IDs.') })
      return
    }
    if (!template && v.Audience === 'segment' && !Number(v.SegmentID)) {
      setError('SegmentID', { message: t('Choose a published segment.') })
      return
    }
    save('save', {
      ID: edit && row ? row.ID : '0',
      Revision: edit && row ? row.Revision : 0,
      Template: template,
      Kind: v.Kind,
      Title: v.Title,
      Body: v.Body,
      Target: v.Target,
      LeadDays: expiring(v.Kind) ? v.LeadDays : 0,
      All: !template && v.Audience === 'all',
      Users: names.map(Number),
      SegmentID: !template && v.Audience === 'segment' ? v.SegmentID : '0',
      ScheduledAt: v.Schedule
        ? Math.floor(new Date(v.Schedule).getTime() / 1000)
        : 0,
      Reason: v.Reason,
    })
  }
  return (
    <form
      onSubmit={handleSubmit(submit)}
      className='bg-card grid gap-4 rounded-xl border p-5 text-sm sm:grid-cols-2'
    >
      <h3 className='font-semibold sm:col-span-2'>
        {template ? t('Message template') : t('Delivery draft')}
      </h3>
      <label>
        {t('Message type')}
        <select className={selectClass} {...register('Kind')}>
          {Object.entries(messageTypes)
            .filter(([key]) => template || !automatic(key))
            .map(([key, value]) => (
              <option key={key} value={key}>
                {t(value)}
              </option>
            ))}
        </select>
      </label>
      <label>
        {t('Title')}
        <Input {...register('Title')} required maxLength={120} />
      </label>
      {kind === 'announcement' && (
        <p className='text-muted-foreground sm:col-span-2'>
          {t(
            'Only super admins can approve essential notices. Marketing opt-outs do not apply.'
          )}
        </p>
      )}
      <label className='sm:col-span-2'>
        {t('Message body')}
        <Textarea {...register('Body')} rows={4} required maxLength={3000} />
        {automatic(kind) && (
          <span className='text-muted-foreground text-xs'>
            {t('Published templates send automatically. You can insert')}{' '}
            {'{reference} · {status}'}
            {[
              'grant',
              'expiring',
              'expired',
              'debit',
              'refund',
              'reward',
              'invitation',
              'periodic',
              'reconciliation',
            ].includes(kind) && ' · {amount}'}
          </span>
        )}
      </label>
      <label>
        {t('Internal link')}
        <Input {...register('Target')} placeholder='/rewards' maxLength={200} />
      </label>
      {expiring(kind) && (
        <label>
          {t('Days before expiry')}
          <Input
            type='number'
            min={1}
            max={365}
            required
            {...register('LeadDays', { valueAsNumber: true })}
          />
        </label>
      )}
      {!template && (
        <>
          <label>
            {t('Schedule in local time or leave blank for immediate delivery')}
            <Input type='datetime-local' {...register('Schedule')} />
          </label>
          <label>
            {t('Recipients')}
            <select className={selectClass} {...register('Audience')}>
              <option value='users'>{t('Specific users')}</option>
              <option value='segment'>{t('User segment')}</option>
              <option value='all'>{t('All users')}</option>
            </select>
          </label>
          {audience === 'users' && (
            <label>
              {t('User IDs separated by commas')}
              <Textarea {...register('Users')} required rows={2} />
            </label>
          )}
          {audience === 'segment' && (
            <label>
              {t('Published segment')}
              <select className={selectClass} {...register('SegmentID')}>
                <option value='0'>{t('Choose a published segment.')}</option>
                {segments.data?.Rows.map((s) => (
                  <option key={s.ID} value={s.ID}>
                    {s.Name} · {s.ID}
                  </option>
                ))}
              </select>
              {segments.isError && (
                <p role='alert'>{t('Cannot load segments')}</p>
              )}
            </label>
          )}
        </>
      )}
      <label className='sm:col-span-2'>
        {t('Reason')}
        <Input {...register('Reason')} required maxLength={500} />
      </label>
      {!!Object.keys(errors).length && (
        <p className='text-destructive sm:col-span-2' role='alert'>
          {errors.Users?.message ??
            errors.SegmentID?.message ??
            t('Check the fields. Use plain text and internal links only.')}
        </p>
      )}
      <div className='flex gap-2 sm:col-span-2'>
        <Button type='submit' disabled={busy}>
          {t('Save draft')}
        </Button>
        <Button type='button' variant='outline' onClick={close}>
          {t('Cancel')}
        </Button>
      </div>
    </form>
  )
}
