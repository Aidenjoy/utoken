import { z } from 'zod'

export const navigation = z.object({
  work: z
    .string()
    .regex(/^w[1-9]\d{0,18}$/)
    .optional()
    .catch(undefined),
  creator: z.coerce
    .number()
    .int()
    .positive()
    .safe()
    .optional()
    .catch(undefined),
  publish: z.coerce.number().int().min(1).max(1).optional().catch(undefined),
  contest: z
    .string()
    .regex(/^c[1-9]\d{0,18}$/)
    .optional()
    .catch(undefined),
  view: z
    .enum(['mine', 'blocks', 'saved', 'cases', 'comments', 'leaders'])
    .optional()
    .catch(undefined),
})

export const profile = z.object({
  Nickname: z.string().trim().min(1).max(40),
  Bio: z.string().trim().max(300),
})
export const draft = z.object({
  Title: z.string().trim().min(1).max(120),
  Description: z.string().trim().max(2000),
  Category: z.string().trim().max(32),
  Tags: z.string(),
  Prompt: z.string().trim().max(2000),
  TemplateID: z.string().regex(/^\d{1,19}$/),
})
export const response = z.object({ Body: z.string().trim().min(1).max(1000) })
export function splitItems(value: string) {
  return [
    ...new Set(
      value
        .split(/[,，\n]/)
        .map((x) => x.trim())
        .filter(Boolean)
    ),
  ]
}
export const decision = z.object({
  Reason: z.string().trim().min(1).max(500),
  Restricted: z.boolean().optional(),
  Honor: z.string().trim().max(60).optional(),
})
const dictionary = z
  .string()
  .transform(splitItems)
  .pipe(
    z
      .array(
        z
          .string()
          .min(1)
          .max(32)
          .regex(/^[^%_\\"]+$/)
      )
      .max(200)
  )
const limit = z.number().int().min(1).max(1000)
export const limits = z.object({
  Review: z.enum(['pre', 'post']),
  CommentLimit: limit,
  PublishLimit: limit,
  Categories: dictionary,
  Tags: dictionary,
  Exempt: z
    .string()
    .transform(splitItems)
    .pipe(
      z
        .array(
          z
            .string()
            .regex(/^[1-9]\d*$/)
            .transform(Number)
            .pipe(z.number().int().positive().safe())
        )
        .max(500)
    ),
})
