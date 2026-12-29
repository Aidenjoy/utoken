import { t } from 'i18next'

import { api } from '@/lib/api'
import { formatCanvasYuan } from '@/lib/canvas-money'
import type { BusinessResponse } from '@/lib/operation-client'

export type Selection = {
  id: string
  kind: 'pack' | 'plan'
  cycle: 'once' | 'year' | 'quarter' | 'month'
  revision: number
}

export type Offer = Omit<Selection, 'revision'> & {
  name: string
  tag: string
  rank: number
  description?: string
  off_sale?: boolean
  price_yuan?: string
  original_yuan?: string
  renew_yuan?: string
  price_cents: number
  original_cents: number
  saving_cents: number
  renew_cents: number | null
  monthly_cents: number
  unit_price: string
  paid_points: string
  bonus_points: string
  valid_years: number
  valid_months?: number
  total_points: string
  periods: number
  period_points: string
  days: number
  models: string[]
  concurrency: number
  storage_gb: number
  purchasable: boolean
  reason: string
  upgrade: boolean
  test_quota?: boolean
}

export type Catalog = {
  auto_renew?: boolean
  revision: number
  items: Offer[]
  methods: string[]
}

export type Upgrade = {
  from_plan_id: string
  from_price_cents: number
  expires_at: number
  period_end: number
  remaining_periods: number
  used_points: string
  clear_points: string
  bonus_points: string
  batch_amount: string
  unit_price: string
  allocation_cents: number[]
  allocation_amounts: string[]
  period_difference: string
  subscription_cents: number
}

export type Quote = {
  revision: number
  offer: Offer
  payable_cents: number
  currency: string
  methods: string[]
  auto_renew: boolean
  upgrade_unit_ratio?: string
  upgrade_detail?: Upgrade
}

export type Order = {
  order_id: string
  qr_code?: string | null
  can_cancel?: boolean
  status:
    | 'pending'
    | 'paid'
    | 'fulfilled'
    | 'cancelled'
    | 'failed'
    | 'expired'
    | 'review'
  quote: Quote
  method: string
  expires_at: number
  server_time: number
  upgrade_unit_ratio?: string
  upgrade_result?: Upgrade
}

export type PaymentForm = {
  message: string
  url: string
  data: Record<string, string>
}

// 代购由当前登录的操作人发起，目标账号只出现在受控的后台路径中。
export function shopBase(target?: number) {
  return target === undefined
    ? '/api/canvas/'
    : `/api/operation/canvas/users/${target}/`
}
export function validity(offer: Pick<Offer, 'valid_months' | 'valid_years'>) {
  const months = offer.valid_months || offer.valid_years * 12
  return months % 12 === 0
    ? t('Valid for {{years}} years', { years: months / 12 })
    : t('Valid for {{months}} months', { months })
}
// 仅提交当前会话的明确购买操作。只有创建订单携带购买意图键。
export async function shopPost<T>(
  path: string,
  body: object,
  key?: string,
  signal?: AbortSignal,
  target?: number
): Promise<T> {
  const { data } = await api.post<BusinessResponse<T>>(
    shopBase(target) + path,
    body,
    {
      signal,
      timeout: 12000,
      skipBusinessError: true,
      skipErrorHandler: true,
      headers: {
        'X-Operation': '1',
        ...(key ? { 'Idempotency-Key': key } : {}),
      },
    }
  )
  if (!data.success) throw new Error(data.message)
  return data.data
}

// 金额单位为分，仅在展示时转换，不根据卡面价计算应付。
export function yuan(cents: number): string {
  return formatCanvasYuan(String(cents), 100)
}

// 按整元展示折月价，不用展示值计算支付或补差。
export function monthlyPrice(offer: Offer): string {
  return offer.price_yuan
    ? formatCanvasYuan(offer.price_yuan, offer.periods, '1', 0)
    : formatCanvasYuan(String(offer.price_cents), 100 * offer.periods, '1', 0)
}

// 赠分也计入分母，旧版参考单价已经截断，不能用它再次舍入。
export function pointPrice(offer: Offer): string {
  return offer.price_yuan
    ? formatCanvasYuan(offer.price_yuan, offer.total_points, '1', 3)
    : formatCanvasYuan(
        String(offer.price_cents),
        `${offer.total_points}00`,
        '1',
        3
      )
}
