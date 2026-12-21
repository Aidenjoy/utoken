import { z } from 'zod'

export const categories = ['text', 'image', 'video'] as const
export type Category = (typeof categories)[number]

// Only the server's redacted view may be kept in the operator's query cache.
export type Channel = {
  Name: string
  BaseURL: string
  Enabled: boolean
  Remark: string
  Revision: number
  ModelMapping: Record<string, string> | null
  Catalogs: Record<
    Category,
    {
      HasKey: boolean
      SyncedAt: number
      Models: string[] | null
    }
  >
}

// Check the release editor's alias-to-model format. The server checks catalog membership.
function validMapping(raw: string) {
  if (!raw) return true
  try {
    const parsed: unknown = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return false
    }
    return Object.entries(parsed).every(
      ([from, to]) => from.trim() && typeof to === 'string' && to.trim()
    )
  } catch {
    return false
  }
}

export const channelSchema = z.object({
  Name: z.string().trim().min(1).max(128),
  BaseURL: z
    .string()
    .trim()
    .url()
    .max(512)
    .refine((raw) => /^https?:\/\//i.test(raw) && !/[?#@\\\s]/.test(raw)),
  Enabled: z.boolean(),
  Remark: z.string().trim().max(255),
  ModelMapping: z.string().trim().refine(validMapping),
  Reason: z
    .string()
    .trim()
    .min(1)
    .refine((value) => new TextEncoder().encode(value).length <= 500),
})

export type ChannelForm = z.infer<typeof channelSchema>
