import { z } from 'zod'

export const categories = ['text', 'image', 'video'] as const
export type Category = (typeof categories)[number]

// Only the server's redacted view may be kept in the operator's query cache.
export type Channel = {
  Name: string
  BaseURL: string
  Enabled: boolean
  HasKey: boolean
  NeedsKey: boolean
  Remark: string
  Revision: number
  ModelMapping: Record<string, string> | null
  Catalogs: Record<
    Category,
    {
      SyncedAt: number
      Models: string[] | null
    }
  >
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
  ModelMapping: z
    .array(
      z.object({
        alias: z.string().trim().min(1),
        target: z.string().trim().min(1),
      })
    )
    .superRefine((rows, ctx) => {
      // 转回别名映射前拒绝重复项，避免后面的行覆盖前面的选择。
      const aliases = new Set<string>()
      rows.forEach(({ alias }, index) => {
        if (aliases.has(alias)) {
          ctx.addIssue({ code: 'custom', path: [index, 'alias'] })
        }
        aliases.add(alias)
      })
    }),
  Reason: z
    .string()
    .trim()
    .min(1)
    .refine((value) => new TextEncoder().encode(value).length <= 500),
})

export type ChannelForm = z.infer<typeof channelSchema>
