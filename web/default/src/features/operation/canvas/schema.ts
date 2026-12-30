import { z } from 'zod'

import type { OperationRow } from '../OperationDialog'
import { scopes, type Tab } from './permissions'

export type { Tab } from './permissions'

// 金额与积分保留接口的原始类型，避免把缺失字段当作零提交。
export const safeInteger = z.number().int().nonnegative()
const points = z
  .string()
  .regex(/^\d+$/)
  .refine((value) => Number.isSafeInteger(Number(value)))
export const decimal = z
  .string()
  .max(40)
  .regex(/^\d+(\.\d+)?$/)
export const positiveDecimal = decimal.refine((value) => /[1-9]/.test(value))
// 写入时按八位小数四舍五入，结果必须大于零且含小数点不超过 40 个字符。
export const freeUnitPrice = positiveDecimal.refine((value) => {
  const [whole, fraction = ''] = value.split('.')
  const digits = whole.replace(/^0+/, '')
  if (digits) return digits.length <= 31
  return /[1-9]/.test(fraction.slice(0, 8)) || /[5-9]/.test(fraction.charAt(8))
})
export const positivePoints = points.refine((value) => /^[1-9]/.test(value))
export const validModel = z
  .string()
  .min(1)
  .refine(
    (value) =>
      value.trim() === value &&
      [...value].length <= 191 &&
      !/\p{Cc}/u.test(value)
  )

// 客服预览与保存使用同一地址校验，避免加载无效链接或用户名、密码。
export const qrLink = z.string().refine((raw) => {
  if (!raw) return true
  if (
    !raw.startsWith('https://') ||
    /\s/.test(raw) ||
    new TextEncoder().encode(raw).length > 2048 ||
    !URL.canParse(raw)
  ) {
    return false
  }
  const url = new URL(raw)
  return !url.username && !url.password && !!url.host
})

export const benefits = z.object({
  revision: safeInteger,
  register_enabled: z.boolean(),
  register_points: positivePoints,
  register_days: safeInteger.min(1).max(36500),
  login_enabled: z.boolean(),
  login_points: positivePoints,
  non_member_concurrency: safeInteger.min(1).max(4),
  non_member_storage_gb: safeInteger,
  support: z.object({
    qr_url: qrLink,
    email: z.union([z.literal(''), z.email().max(254)]),
  }),
})

export const cycles = ['year', 'quarter', 'month'] as const
// 商品金额最多 14 位整数、8 位小数；旧版仅返回整数分。
export const productAmount = /^\d{1,14}(?:\.\d{1,8})?$/
const rawPrice = z.string().regex(productAmount).optional()
const product = z.object({
  id: z.string().regex(/^[a-z0-9_-]{1,64}$/),
  name: z.string().min(1),
  tag: z.string(),
  description: z.string().optional(),
  off_sale: z.boolean().optional(),
  kind: z.enum(['pack', 'plan']),
  cycle: z.enum(['once', ...cycles]),
  price_yuan: rawPrice,
  original_yuan: rawPrice,
  renew_yuan: rawPrice,
  price_cents: safeInteger,
  original_cents: safeInteger,
  renew_cents: safeInteger.positive().nullable(),
  paid_points: points,
  bonus_points: points,
  valid_years: safeInteger,
  valid_months: safeInteger.optional(),
  period_points: points,
  rank: safeInteger,
  concurrency: safeInteger,
  storage_gb: safeInteger,
  models: z.array(validModel),
})

// 商品整组替换前保障每个会员档位年、季、月三行齐全。
const products = z
  .object({
    revision: safeInteger,
    format_version: z.literal(2).default(2),
    items: z.array(product),
  })
  .refine(({ items }) => {
    const ids = new Set(items.map((item) => item.id))
    return [...ids].every((id) => {
      const rows = items.filter((item) => item.id === id)
      if (rows[0].kind === 'pack') {
        return rows.length === 1 && rows[0].cycle === 'once'
      }
      return (
        rows.length === 3 &&
        cycles.every((cycle) =>
          rows.some((row) => row.kind === 'plan' && row.cycle === cycle)
        )
      )
    })
  })

export const components = [
  'input',
  'output',
  'cache_read',
  'cache_write',
  'image_input',
  'audio_input',
  'audio_output',
  'video_with_input',
  'video_without_input',
] as const
export const modes = [
  'token',
  'second',
  'second_io',
  'video_token',
  'image',
] as const
export type Mode = (typeof modes)[number]
const price = z.object({
  mode: z.enum(modes).optional(),
  tags: z.array(z.string()).optional(),
  billing_method: z.string().optional(),
  image_input: decimal.nullable().default(null),
  audio_input: decimal.nullable().default(null),
  audio_output: decimal.nullable().default(null),
  model: validModel,
  spec: z.string(),
  unit: z.enum(['image', 'second', 'million_tokens']),
  multiplier: positiveDecimal,
  input: decimal.nullable(),
  output: decimal.nullable(),
  cache_read: decimal.nullable(),
  cache_write: decimal.nullable(),
  video_with_input: decimal.nullable(),
  video_without_input: decimal.nullable(),
})

const pricing = z.object({
  revision: safeInteger,
  free_unit_price: positiveDecimal,
  replace: z.boolean().optional(),
  removed: z.array(z.string()).optional(),
  items: z.array(price),
})
export const schemas = { benefits, products, pricing }
export type Product = z.infer<typeof product>
export type Cycle = (typeof cycles)[number]
export type Price = z.infer<typeof price>
export type Settings = {
  [K in keyof typeof schemas]: z.infer<(typeof schemas)[K]>
}
export type SettingsReview = {
  rows: OperationRow[]
  description?: string
  remove?: boolean
  deleteModel?: boolean
}
export type EditorProps<K extends keyof Settings> = {
  writable: boolean
  uid: number
  data: Settings[K]
  confirm: (next: Settings[K], summary: SettingsReview) => void
}

export const canvasTabs = Object.keys(scopes) as Tab[]

// 复用运营页菜单，用独立角色判断保护新增入口。
export function isCanvasTab(tab: string): tab is Tab {
  return canvasTabs.some((item) => item === tab)
}
