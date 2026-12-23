import type { TFunction } from 'i18next'
import { z } from 'zod'

import type { OperationRow } from '../OperationDialog'
import {
  cycles,
  type Cycle,
  type Product,
  positivePoints,
  safeInteger,
  type SettingsReview,
  validModel,
} from './schema'

// 元和分只移动小数点。先检查整数范围，禁止在校验前用浮点乘 100。
export function cents(amount: string): number {
  const [yuan, fraction = ''] = amount.split('.')
  return Number(yuan + fraction.padEnd(2, '0'))
}

// 输入和展示都保留分位，兼容安全整数上界。
export function yuan(amount: number): string {
  const raw = String(amount).padStart(3, '0')
  return `${raw.slice(0, -2)}.${raw.slice(-2)}`
}

const amount = z
  .string()
  .max(17)
  .regex(/^\d+(\.\d{1,2})?$/)
  .refine((raw) => Number.isSafeInteger(cents(raw)) && cents(raw) > 0)
const label = z
  .string()
  .trim()
  .min(1)
  .refine(
    (raw) => new TextEncoder().encode(raw).length <= 128 && !/\p{Cc}/u.test(raw)
  )
const common = { id: z.string().regex(/^[a-z0-9_-]{1,64}$/), name: label }
const price = { price: amount, original: amount }

// 同时限制充值与赠送之和，订单按含赠量分摊实付。
export const packForm = z
  .object({
    ...common,
    ...price,
    paid: positivePoints,
    bonus: z.union([z.literal('0'), positivePoints]),
    years: safeInteger.positive().max(9999 - new Date().getFullYear()),
  })
  .refine((item) => cents(item.original) >= cents(item.price), {
    path: ['original'],
  })
  .refine(
    (item) => Number.isSafeInteger(Number(item.paid) + Number(item.bonus)),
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

const period = z
  .object({
    ...price,
    tag: label,
    points: positivePoints,
    renew: z.union([amount, z.literal('')]),
    concurrency: safeInteger.positive(),
    storage: safeInteger.positive(),
    models: z
      .string()
      .refine((value) =>
        modelList(value).every((name) => validModel.safeParse(name).success)
      ),
  })
  .refine((item) => cents(item.original) >= cents(item.price), {
    path: ['original'],
  })

// 一个档位三个周期共同编辑。仅至尊年付是一次性付款。
export const planForm = z
  .object({
    ...common,
    rank: safeInteger.positive(),
    year: period,
    quarter: period,
    month: period,
  })
  .superRefine((tier, ctx) => {
    for (const cycle of cycles) {
      const item = tier[cycle]
      if (tier.id === 'standard' && item.concurrency < 5) {
        ctx.addIssue({
          code: 'custom',
          path: [cycle, 'concurrency'],
          message: 'standard',
        })
      }
      if (!(tier.id === 'supreme' && cycle === 'year') && !item.renew) {
        ctx.addIssue({
          code: 'custom',
          path: [cycle, 'renew'],
          message: 'required',
        })
      }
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
    price: item ? yuan(item.price_cents) : '',
    original: item ? yuan(item.original_cents) : '',
    renew: item?.renew_cents ? yuan(item.renew_cents) : '',
    tag: item?.tag ?? '',
    points: item?.period_points ?? '',
    concurrency: item?.concurrency,
    storage: item?.storage_gb,
    models: item?.models.join('\n') ?? '',
  }
}

// 保持全表原顺序，只替换目标档内同周期的行。新增时保留全表其余商品。
export function replaceTier(items: Product[], tier: Product[]): Product[] {
  if (!items.some((item) => item.id === tier[0].id)) return [...items, ...tier]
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
  const details: [string, (item: Product) => string | number][] = [
    [t('Original price (CNY)'), (item) => `¥${yuan(item.original_cents)}`],
  ]
  if (first.kind === 'pack') {
    details.push(
      [t('Paid points'), (item) => item.paid_points],
      [t('Bonus points'), (item) => item.bonus_points],
      [
        t('Total points'),
        (item) => Number(item.paid_points) + Number(item.bonus_points),
      ],
      [t('Validity in years'), (item) => item.valid_years]
    )
  } else {
    rows.push({ label: t('Rank'), before: active?.rank, value: first.rank })
    details.push(
      [
        t('Renewal price (CNY)'),
        (item) =>
          item.renew_cents === null
            ? t('One-time purchase')
            : `¥${yuan(item.renew_cents)}`,
      ],
      [t('Points per period'), (item) => item.period_points],
      [t('Concurrency'), (item) => item.concurrency],
      [t('Storage (GB)'), (item) => item.storage_gb],
      [
        t('Eligible models'),
        (item) =>
          item.models.join('\n') || t('No additional model restrictions'),
      ],
      [t('Tier tagline'), (item) => item.tag]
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
      label: prefix + t('Current price (CNY)'),
      before: old && `¥${yuan(old.price_cents)}`,
      value: `¥${yuan(item.price_cents)}`,
    })
    for (const [label, read] of details) {
      const before = old && read(old)
      const value = read(item)
      if (item.kind === 'plan' && before === value) continue
      rows.push({ label: prefix + label, before, value })
    }
  }
  return {
    rows,
    description: t(
      'Changes apply to new purchases. Existing orders and benefits are preserved.'
    ),
  }
}
