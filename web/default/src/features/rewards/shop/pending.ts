import { z } from 'zod'

import type { Order, Selection } from './api'

export type ShopTab = 'shop' | 'plans'

const orderId = z.string().regex(/^[1-9][0-9]*$/)
const product = z.object({
  id: z.string().min(1),
  kind: z.enum(['plan', 'pack']),
  cycle: z.enum(['year', 'quarter', 'month', 'once']),
})

// 只保留本人重试所需的原始意图和单号，绝不缓存带签名的付款表单。
const pendingSchema = z.object({
  key: z.string().regex(/^[a-z0-9_-]{1,64}$/),
  orderId: orderId.optional(),
  checkout: product.extend({
    revision: z.number().int().nonnegative(),
    payable_cents: z.number().int().nonnegative(),
    method: z.string().regex(/^[a-z0-9_]{1,32}$/),
  }),
})

export type Pending = z.infer<typeof pendingSchema>
const reviewSchema = product.extend({ orderId })
export type Review = z.infer<typeof reviewSchema>

export function storageKey(uid: number | string): string {
  return `canvas:checkout:${uid}`
}

export function readPending(uid: number | string): Pending | undefined {
  try {
    const raw = localStorage.getItem(storageKey(uid))
    if (raw) return pendingSchema.safeParse(JSON.parse(raw)).data
  } catch {
    // 禁用本地存储时仍允许浏览商品，下单前检查能否可靠恢复。
  }
}

export function pendingCanvasTab(uid: number | string): ShopTab | undefined {
  const pending = readPending(uid)
  if (pending?.orderId) {
    return pending.checkout.kind === 'plan' ? 'plans' : 'shop'
  }
}

// 另一窗口可能已经确认到账并创建新单，只能清理原意图。
export function clearPending(uid: number | string, key: string): void {
  if (readPending(uid)?.key === key) localStorage.removeItem(storageKey(uid))
}

// 核对记录仅作本人查单索引，不含重试键、金额或任何支付结果。
export function readReviews(uid: number | string): Review[] {
  try {
    const raw = localStorage.getItem(`canvas:reviews:${uid}`)
    if (raw) return reviewSchema.array().parse(JSON.parse(raw))
  } catch {
    // 无效的本地记录不能用于查单。
  }
  return []
}

// 只根据本人查单结果更新索引。写入失败时保留原支付意图，避免丢失单号。
export function syncReview(uid: number | string, order: Order): boolean {
  const reviews = readReviews(uid)
  const others = reviews.filter((r) => r.orderId !== order.order_id)
  if (order.status === 'review') {
    const { id, kind, cycle } = order.quote.offer
    others.push({ id, kind, cycle, orderId: order.order_id })
  } else if (others.length === reviews.length) {
    return true
  }
  try {
    localStorage.setItem(`canvas:reviews:${uid}`, JSON.stringify(others))
    return true
  } catch {
    return false
  }
}

// 同款同周期先查核对单，避免误引导到其他商品的收银台。未知结果仍须恢复原请求。
export function existingOrder(
  uid: number | string,
  item: Selection
): Pending | Review | undefined {
  return (
    readReviews(uid).find(
      (r) => r.id === item.id && r.kind === item.kind && r.cycle === item.cycle
    ) ?? readPending(uid)
  )
}
