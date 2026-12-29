import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { canvasTime } from '@/features/rewards/canvas-api'
import { operationRequestId } from '@/lib/operation-client'

import type { ReviewAction } from '../lib/review'
import { selectClass } from '../lib/schema'
import { OperationDialog } from '../OperationDialog'
import { Field } from './Fields'

// 积分以十进制字符串传递，校验到服务端 int64 上限，避免经过 JS Number 丢失精度。
const adjustment = z
  .object({
    action: z.enum(['grant', 'debit']),
    source: z.enum(['register', 'login']),
    amount: z
      .string()
      .refine(
        (v) => /^[1-9]\d{0,18}$/.test(v) && BigInt(v) <= 9223372036854775807n
      ),
    expires: z.string().optional(),
  })
  .refine(
    ({ action, expires }) =>
      action === 'debit' ||
      (!!expires && Date.parse(`${expires}+08:00`) > Date.now()),
    { path: ['expires'] }
  )

// 每次调账绑定当前行和唯一幂等键。复核取消后保留输入，同一笔重试沿用原键。
export function PointAdjustment(props: {
  user: { id: number; username: string }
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
  const action = useWatch({ control, name: 'action' })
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
        { label: t('Point source'), value: t('Test quota') },
        { label: t('Point category'), value: t('Free points') },
      ]}
      confirmLabel={t('Review adjustment')}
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
      <Field
        label={t('Point amount')}
        inputMode='numeric'
        autoComplete='off'
        maxLength={19}
        required
        {...register('amount')}
        error={errors.amount && t('Enter a positive whole number.')}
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
