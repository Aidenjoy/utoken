import { useQuery } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { type ReactNode, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { formatPoints } from '@/features/rewards/canvas-api'
import { api } from '@/lib/api'
import { formatCanvasYuan } from '@/lib/canvas-money'
import type { BusinessResponse } from '@/lib/operation-client'
import { useAuthStore } from '@/stores/auth-store'

type Rate = {
  model: string
  spec: string
  multiplier: string
  unit: string
  priced: boolean
}
export type RateSheet = { billing_enabled: boolean; items: Rate[] }
type Quote = {
  amount: string
  exact_amount?: string
  points: string
  sufficient: boolean
  multiplier: string
}

// 试算限于按图计价的单张样例。实际请求仍由服务端校验真实图片及批次，动态模型不推测用量。
export function ImagePointEstimate({ rates }: { rates: Rate[] }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [spec, setSpec] = useState(rates[0]?.spec ?? '')
  const [count, setCount] = useState('1')
  const uid = useAuthStore((s) => s.auth.user?.id)
  const rate =
    rates.find((r) => r.priced && r.spec === spec) ??
    rates.find((r) => r.priced)
  const valid = /^\d{1,3}$/.test(count) && Number(count) <= 128
  const query = useQuery({
    queryKey: ['canvas', uid, 'image-price', rate, count],
    retry: false,
    enabled: rate?.unit === 'image' && open && valid,
    queryFn: async ({ signal }) => {
      if (!rate) throw new Error(t('Pricing unavailable'))
      const { data } = await api.post<BusinessResponse<Quote>>(
        '/api/canvas/points/quote',
        {
          model: rate.model,
          spec: rate.spec,
          usage: {
            input: Number(count),
            output: 1,
            cache_read: 0,
            cache_write: 0,
            video_with_input: 0,
            video_without_input: 0,
          },
        },
        {
          headers: { 'X-Operation': '1' },
          signal,
          timeout: 8000,
          skipBusinessError: true,
          skipErrorHandler: true,
        }
      )
      if (!data.success) throw new Error(data.message)
      return data.data
    },
  })
  if (!rate) {
    return (
      <span className='text-destructive text-xs'>
        {t('Pricing unavailable')}
      </span>
    )
  }
  let estimate: ReactNode = t('Loading...')
  if (!valid) {
    estimate = t('Enter a whole number from 0 to 128')
  } else if (query.isError) {
    const error = isAxiosError(query.error)
      ? query.error.response?.data?.message
      : null
    estimate = (
      <div role='alert'>
        {error || t('Pricing unavailable')}{' '}
        <Button size='sm' variant='ghost' onClick={() => void query.refetch()}>
          {t('Retry')}
        </Button>
      </div>
    )
  } else if (query.data) {
    estimate = (
      <>
        <strong className='break-all tabular-nums'>
          {formatPoints(query.data.points)} {t('Points')} ·{' '}
          {t('Prepaid amount')}{' '}
          {formatCanvasYuan(
            query.data.exact_amount ?? query.data.amount,
            1,
            '1',
            8
          )}
        </strong>
        {!query.data.sufficient && (
          <p className='text-destructive'>{t('Insufficient points')}</p>
        )}
      </>
    )
  }
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger className='text-muted-foreground hover:text-foreground px-1 py-2 text-xs underline underline-offset-4'>
        {t('Billed in points')}
      </PopoverTrigger>
      <PopoverContent className='w-80 max-w-[calc(100vw-24px)] gap-3 p-4'>
        <PopoverTitle>{t('Single image estimate')}</PopoverTitle>
        <p className='text-muted-foreground text-xs break-all'>
          {rate.model} · {rate.multiplier}×
        </p>
        {rates.length > 1 && (
          <label className='flex items-center justify-between gap-3'>
            {t('Specification')}
            <select
              className='bg-background h-8 max-w-[65%] min-w-0 rounded-md border px-2'
              value={rate.spec}
              onChange={(e) => setSpec(e.target.value)}
            >
              {rates.map((item) => (
                <option
                  key={item.spec}
                  value={item.spec}
                  disabled={!item.priced}
                >
                  {item.spec || t('Default')}
                  {!item.priced && ` · ${t('Pricing unavailable')}`}
                </option>
              ))}
            </select>
          </label>
        )}
        {rate.unit !== 'image' ? (
          <p>{t('Settled from actual usage after generation.')}</p>
        ) : (
          <>
            <label className='flex items-center justify-between gap-3'>
              {t('Reference image count')}
              <Input
                type='number'
                min={0}
                max={128}
                step={1}
                className='w-20'
                value={count}
                onChange={(e) => setCount(e.target.value)}
              />
            </label>
            <div className='border-t pt-3' aria-live='polite'>
              {estimate}
            </div>
            <p className='text-muted-foreground text-xs'>
              {t(
                'This estimate does not reserve points. Each image is billed separately when submitted.'
              )}
            </p>
          </>
        )}
      </PopoverContent>
    </Popover>
  )
}
