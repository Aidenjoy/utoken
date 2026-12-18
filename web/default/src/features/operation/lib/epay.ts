import { z } from 'zod'

/** Only the redacted server view may enter the operator's query cache. */
export type EpaySettings = {
  Revision: number
  Enabled: boolean
  Compliance: boolean
  Address: string
  PublicURL: string
  CallbackURL: string
  Merchant: string
  HasKey: boolean
  Methods: string[]
  Prices: Record<string, number>
}

// Keep the preview and submitted URL in sync when a base already ends in a slash.
export function baseAddress(value = ''): string {
  return value.trim().replace(/\/+$/, '')
}

const address = z
  .string()
  .trim()
  .refine((v) => {
    if (!v) return true
    if (!/^https:\/\/[^/]/.test(v) || /[?#&\\\s]/.test(v)) return false
    try {
      const url = new URL(v)
      return Boolean(url.hostname && !url.username && !url.password)
    } catch {
      return false
    }
  })

// Preserve identifiers as text until duplicate and safe-integer checks have passed.
const positive = z
  .string()
  .regex(/^[1-9]\d*$/)
  .refine((v) => Number.isSafeInteger(Number(v)))
export const epaySchema = z
  .object({
    Enabled: z.boolean(),
    Compliance: z.boolean(),
    Address: address,
    PublicURL: address,
    CallbackURL: address,
    Merchant: z
      .string()
      .trim()
      .regex(/^[a-zA-Z0-9_-]{0,32}$/),
    Methods: z
      .string()
      .trim()
      .refine(
        (v) =>
          !v || v.split(',').every((m) => /^[a-z0-9_]{1,32}$/.test(m.trim()))
      ),
    Prices: z
      .array(z.object({ points: positive, fen: positive }))
      .refine(
        (rows) => new Set(rows.map((row) => row.points)).size === rows.length
      ),
    Reason: z
      .string()
      .trim()
      .min(1)
      .refine((v) => new TextEncoder().encode(v).length <= 500),
  })
  .superRefine((v, ctx) => {
    if (!v.Enabled) return
    for (const name of [
      'Address',
      'PublicURL',
      'Merchant',
      'Methods',
      'Compliance',
    ] as const) {
      if (!v[name]) {
        ctx.addIssue({ code: 'custom', path: [name], message: 'Required' })
      }
    }
  })

export type EpayForm = z.infer<typeof epaySchema>
