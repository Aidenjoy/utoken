import type { TFunction } from 'i18next'
import { z } from 'zod'

import { formatCanvasYuan } from '@/lib/canvas-money'

import type { OperationRow } from '../OperationDialog'
import {
  cycles,
  type Cycle,
  type Product,
  positivePoints,
  productAmount,
  safeInteger,
  type SettingsReview,
  validModel,
} from './schema'

// 按后端精度统一放大到 10⁻⁸ 元。非法输入不进入 BigInt 解析。
function priceUnits(amount: string): bigint {
  if (!productAmount.test(amount)) return 0n
  const [whole, fraction = ''] = amount.split('.')
  return BigInt(whole + fraction.padEnd(8, '0'))
}

// 收款金额按分四舍五入；只在安全整数范围内转回 JSON 数字。
function cents(amount: string): number {
  const result = (priceUnits(amount) + 500000n) / 1000000n
  return result <= BigInt(Number.MAX_SAFE_INTEGER) ? Number(result) : 0
}

// 原价和现价的小数部分都参与计算，避免先把两项各自舍入到分导致立省金额相差一分。
export function tierDiscount(price: string, original: string): string {
  if (!productAmount.test(price) || !productAmount.test(original)) return '—'
  return formatCanvasYuan(
    String(priceUnits(original) - priceUnits(price)),
    100000000
  )
}

// 仅在分位不足时附带十进制原文，兼容旧订单和无需续费的商品。
export function productPrices(values: {
  price: string
  original: string
  renew?: string
}) {
  const { price, original, renew } = values
  return {
    price_cents: cents(price),
    original_cents: cents(original),
    renew_cents: renew ? cents(renew) : null,
    price_yuan: /\.\d{3,}$/.test(price) ? price : undefined,
    original_yuan: /\.\d{3,}$/.test(original) ? original : undefined,
    renew_yuan: renew && /\.\d{3,}$/.test(renew) ? renew : undefined,
  }
}

// 输入和展示都保留分位，兼容安全整数上界。
export function yuan(amount: number): string {
  const raw = String(amount).padStart(3, '0')
  return `${raw.slice(0, -2)}.${raw.slice(-2)}`
}

// 审批前用原始十进制值核对，可识别同一分位内的变动。
function reviewPrice(value: number, exact?: string): string {
  return exact ?? yuan(value)
}

const amount = z.string().refine((raw) => cents(raw) > 0)
const label = z
  .string()
  .trim()
  .min(1)
  .refine(
    (raw) => new TextEncoder().encode(raw).length <= 128 && !/\p{Cc}/u.test(raw)
  )
const common = { id: z.string().regex(/^[a-z0-9_-]{1,64}$/), name: label }
const price = { price: amount, original: amount }
const listing = {
  tag: z.union([label, z.literal('')]),
  description: z
    .string()
    .refine(
      (text) =>
        new TextEncoder().encode(text).length <= 1000 &&
        !/\p{Cc}/u.test(text.replaceAll(/[\r\n\t]/g, ''))
    ),
}

// 同时限制充值与赠送之和，订单按含赠量分摊实付。
export const packForm = z
  .object({
    ...common,
    ...price,
    ...listing,
    listed: z.boolean(),
    paid: z.union([z.literal('0'), positivePoints]),
    bonus: z.union([z.literal('0'), positivePoints]),
    months: safeInteger.positive().max((9999 - new Date().getFullYear()) * 12),
  })
  .refine((item) => priceUnits(item.original) >= priceUnits(item.price), {
    path: ['original'],
  })
  .refine(
    (item) =>
      Number(item.paid) + Number(item.bonus) > 0 &&
      Number.isSafeInteger(Number(item.paid) + Number(item.bonus)),
    { path: ['bonus'] }
  )

// 模型每行一个，按渠道原名精确去重，不拆分名称中的空格或标点。
export function modelList(text: string): string[] {
  return [
    ...new Set(
      text
        .split(/\r?\n/)
        .map((value) => value.trim())
        .filter(Boolean)
    ),
  ]
}

const planPrice = z.union([amount, z.string().regex(/^0+(?:\.0{1,8})?$/)])
const period = z
  .object({
    ...price,
    ...listing,
    name: label,
    price: planPrice,
    original: planPrice,
    points: z.union([z.literal('0'), positivePoints]),
    renew: z.union([amount, z.literal('')]),
    concurrency: safeInteger,
    storage: safeInteger,
    models: z
      .string()
      .refine((value) =>
        modelList(value).every((name) => validModel.safeParse(name).success)
      ),
  })
  .refine((item) => priceUnits(item.original) >= priceUnits(item.price), {
    path: ['original'],
  })

  .refine((item) => item.points === '0' || cents(item.price) > 0, {
    path: ['price'],
  })

// 同一档位各周期独立设置名称、积分和权益，共用上下架状态。
export const planForm = z
  .object({
    id: common.id,
    listed: z.boolean(),
    year: period,
    quarter: period,
    month: period,
  })
  .superRefine((tier, ctx) => {
    for (const cycle of cycles) {
      const item = tier[cycle]

      const periods = { year: 12, quarter: 3, month: 1 }
      if (!Number.isSafeInteger(Number(item.points) * periods[cycle])) {
        ctx.addIssue({
          code: 'custom',
          path: [cycle, 'points'],
          message: 'overflow',
        })
      }
    }
  })

// 逐周期保留该档实际权益及单价，包括与年付不同的月、季付配置。
export function periodDefaults(rows: Product[], cycle: Cycle) {
  const item = rows.find((row) => row.cycle === cycle)
  return {
    name: item?.name ?? '',
    description: item?.description ?? '',
    price: item?.price_yuan ?? (item ? yuan(item.price_cents) : ''),
    original: item?.original_yuan ?? (item ? yuan(item.original_cents) : ''),
    renew:
      item?.renew_yuan ?? (item?.renew_cents ? yuan(item.renew_cents) : ''),
    tag: item?.tag ?? '',
    points: item?.period_points ?? '0',
    concurrency: item?.concurrency,
    storage: item?.storage_gb,
    models: item?.models.join('\n') ?? '',
  }
}

// 保持全表原顺序，只替换目标档内同周期的行。新增时保留全表其余商品。
export function replaceTier(items: Product[], tier: Product[]): Product[] {
  if (!items.some((item) => item.id === tier[0].id)) return [...tier, ...items]
  return items.map(
    (item) =>
      tier.find((row) => row.id === item.id && row.cycle === item.cycle) ?? item
  )
}

// 用实际提交的档位对照同一周期的旧值。新档展示完整权益，旧档只列调整项并保留各周期售价。
export function tierReview(
  t: TFunction,
  tier: Product[],
  previous: Product[]
): SettingsReview {
  const first = tier[0]
  const active = previous.find((item) => item.id === first.id)
  const rows: OperationRow[] = [
    { label: t('Tier name'), before: active?.name, value: first.name },
    { label: t('Tier ID'), value: first.id },
  ]
  const details: [string, (item: Product) => string | number, 'CNY'?][] = [
    [
      t('Original price (CNY)'),
      (item) => reviewPrice(item.original_cents, item.original_yuan),
      'CNY',
    ],
    [t('Tier tagline'), (item) => item.tag || '—'],
    [t('Product description'), (item) => item.description || '—'],
  ]
  if (first.kind === 'pack') {
    details.push(
      [t('Paid points'), (item) => item.paid_points],
      [t('Bonus points'), (item) => item.bonus_points],
      [
        t('Total points'),
        (item) => Number(item.paid_points) + Number(item.bonus_points),
      ],
      [
        t('Validity in months'),
        (item) => item.valid_months || item.valid_years * 12,
      ]
    )
  } else {
    details.push([t('Tier name'), (item) => item.name])
    details.push(
      [
        t('Renewal price (CNY)'),
        (item) =>
          item.renew_cents === null
            ? t('One-time purchase')
            : reviewPrice(item.renew_cents, item.renew_yuan),
        'CNY',
      ],
      [t('Points per period'), (item) => item.period_points],
      [t('Concurrency'), (item) => item.concurrency],
      [t('Storage (GB)'), (item) => item.storage_gb],
      [
        t('Eligible models'),
        (item) =>
          item.models.join('\n') || t('No additional model restrictions'),
      ]
    )
  }
  const titles = {
    once: '',
    year: t('Annual plan'),
    quarter: t('Quarterly plan'),
    month: t('Monthly plan'),
  }
  for (const item of tier) {
    const old = previous.find(
      (entry) => entry.id === item.id && entry.cycle === item.cycle
    )
    const prefix = titles[item.cycle] ? `${titles[item.cycle]} · ` : ''
    rows.push({
      label: prefix + t('Sale status'),
      before: old && (old.off_sale ? t('Off sale') : t('On sale')),
      value: item.off_sale ? t('Off sale') : t('On sale'),
    })

    rows.push({
      label: prefix + t('Current price (CNY)'),
      currency: 'CNY',
      before: old && reviewPrice(old.price_cents, old.price_yuan),
      value: reviewPrice(item.price_cents, item.price_yuan),
    })
    for (const [label, read, currency] of details) {
      const before = old && read(old)
      const value = read(item)
      if (item.kind === 'plan' && !old?.off_sale && before === value) continue
      rows.push({ label: prefix + label, before, value, currency })
    }
  }
  const remove =
    tier.every((item) => item.off_sale) &&
    previous.some((item) => item.id === first.id && !item.off_sale)
  const description = t(
    'Changes apply to new purchases. Existing orders and benefits are preserved.'
  )
  return { rows, description, remove }
}
