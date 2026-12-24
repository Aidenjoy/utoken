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
}

export type Catalog = { revision: number; items: Offer[]; methods: string[] }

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

// 仅提交当前会话的明确购买操作。只有创建订单携带购买意图键。
export async function shopPost<T>(
  path: string,
  body: object,
  key?: string,
  signal?: AbortSignal
): Promise<T> {
  const { data } = await api.post<BusinessResponse<T>>(
    `/api/canvas/${path}`,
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

// 旧版 monthly_cents 已取整到元，直接用原价除以期数可保留分位。
export function monthlyPrice(offer: Offer): string {
  return offer.price_yuan
    ? formatCanvasYuan(offer.price_yuan, offer.periods)
    : formatCanvasYuan(String(offer.price_cents), 100 * offer.periods)
}

// 赠分也计入分母，旧版参考单价已经截断，不能用它再次舍入。
export function pointPrice(offer: Offer): string {
  return offer.price_yuan
    ? formatCanvasYuan(offer.price_yuan, offer.total_points)
    : formatCanvasYuan(String(offer.price_cents), `${offer.total_points}00`)
}
