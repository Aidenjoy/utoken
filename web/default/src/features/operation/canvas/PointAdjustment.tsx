import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { canvasTime, formatPoints } from '@/features/rewards/canvas-api'
import { operationRequestId } from '@/lib/operation-client'

import type { ReviewAction } from '../lib/review'
import { selectClass } from '../lib/schema'
import { OperationDialog } from '../OperationDialog'
import { Field } from './Fields'

// 可扣数来自余额列表的同一份快照，只用于展示和预校验，不随调账请求提交。
export type AdjustmentTarget = {
  id: number
  username: string
  test_grants?: { register: string; login: string }
}

// 积分以十进制字符串传递，校验到服务端 int64 上限，避免经过 JS Number 丢失精度。
const positiveInteger = /^[1-9]\d{0,18}$/
const adjustment = z
  .object({
    action: z.enum(['grant', 'debit']),
    source: z.enum(['register', 'login']),
    amount: z
      .string()
      .refine(
        (v) => positiveInteger.test(v) && BigInt(v) <= 9223372036854775807n
      ),
    expires: z.string().optional(),
  })
  .refine(
    ({ action, expires }) =>
      action === 'debit' ||
      (!!expires && Date.parse(`${expires}+08:00`) > Date.now()),
    { path: ['expires'] }
  )

// 调账按所选赠礼检查测试额度，发放不受余额限制。复核取消后保留输入和幂等键。
export function PointAdjustment(props: {
  user: AdjustmentTarget
  reviewing: boolean
  close: () => void
  save: ReviewAction
}) {
  const { t } = useTranslation()
  const [request] = useState(operationRequestId)
  const [earliest] = useState(() =>
    canvasTime(Math.floor(Date.now() / 1000) + 1).replace(' ', 'T')
  )
  const {
    register,
    control,
    handleSubmit,
    formState: { errors },
  } = useForm({
    defaultValues: {
      action: 'grant',
      source: 'register',
      amount: '',
      expires: '',
    },
    resolver: zodResolver(adjustment),
    mode: 'onBlur',
  })
  const [action, source, amount] = useWatch({
    control,
    name: ['action', 'source', 'amount'],
  })
  const available =
    action === 'debit' ? props.user.test_grants?.[source] : undefined
  const empty = available === '0'
  const exceeds =
    available !== undefined &&
    positiveInteger.test(amount) &&
    BigInt(amount) > BigInt(available)
  const insufficient = t(
    'Insufficient test quota for this gift. Standard quota and other gifts cannot be deducted.'
  )
  let amountError = errors.amount && t('Enter a positive whole number.')
  if (exceeds) amountError = insufficient
  const submit = handleSubmit((data) => {
    const { action, source, amount, expires } = data
    props.save(
      `/api/operation/points/${props.user.id}/${action}`,
      {
        request_key: request,
        confirm: true,
        source,
        amount,
        ...(action === 'grant' && {
          expires_at: Date.parse(`${expires}+08:00`) / 1000,
        }),
      },
      { previous: { Username: props.user.username } }
    )
  })
  if (props.reviewing) return null
  return (
    <OperationDialog
      title={t('Point adjustment')}
      rows={[
        { label: t('Username'), value: props.user.username },
        { label: t('Quota source'), value: t('Test quota') },
        { label: t('Point category'), value: t('Free points') },
      ]}
      confirmLabel={t('Review adjustment')}
      disabled={empty || exceeds}
      onCancel={props.close}
      onConfirm={() => void submit()}
    >
      <div className='grid grid-cols-1 gap-4 text-sm sm:grid-cols-2'>
        <label className='grid min-w-0 gap-1.5 font-medium'>
          {t('Actions')}
          <select className={selectClass} {...register('action')}>
            <option value='grant'>{t('Ops grant')}</option>
            <option value='debit'>{t('Ops debit')}</option>
          </select>
        </label>
        <label className='grid min-w-0 gap-1.5 font-medium'>
          {t('Source')}
          <select className={selectClass} {...register('source')}>
            <option value='register'>{t('Registration gift')}</option>
            <option value='login'>{t('Daily sign-in gift')}</option>
          </select>
        </label>
      </div>
      {action === 'debit' && (
        <div
          role='status'
          className='text-muted-foreground text-sm tabular-nums'
        >
          {available === undefined
            ? t('Only test quota from the selected gift can be deducted.')
            : t('You can deduct up to {{amount}} test points from this gift.', {
                amount: formatPoints(available),
              })}
          {empty && (
            <p className='text-foreground mt-1 text-sm'>{insufficient}</p>
          )}
        </div>
      )}
      <Field
        label={t('Point amount')}
        inputMode='numeric'
        autoComplete='off'
        maxLength={19}
        required
        {...register('amount')}
        disabled={empty}
        error={empty ? undefined : amountError}
      />
      {action === 'grant' && (
        <Field
          label={t('Expires at (UTC+8)')}
          type='datetime-local'
          min={earliest}
          max='9999-12-31T23:59:59'
          step={1}
          required
          {...register('expires')}
          error={errors.expires && t('Select a future expiration time.')}
        />
      )}
    </OperationDialog>
  )
}
