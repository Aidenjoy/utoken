import { z } from 'zod'

export const messageTypes: Record<string, string> = {
  welcome: 'Welcome offer',
  promotion: 'Limited-time activity',
  model: 'New model release',
  welfare: 'Targeted benefit',
  announcement: 'Essential system notice',
  grant: 'Points credited',
  expiring: 'Points about to expire',
  expired: 'Points expired',
  debit: 'Points deducted',
  refund: 'Points returned',
  reward: 'Activity reward received',
  invitation: 'Invitation reward received',
  success: 'Creation completed',
  failure: 'Creation failed',
  workflow: 'Workflow completed',
  community: 'Community activity',
  reconciliation: 'Order reconciled',
  recharge: 'Top-up completed',
  activation: 'Membership activated',
  renewal: 'Membership renewed',
  member_expiring: 'Membership about to expire',
  periodic: 'Periodic points credited',
  refund_status: 'Refund status changed',
}
export function automatic(kind: string) {
  return !['welcome', 'promotion', 'model', 'welfare', 'announcement'].includes(
    kind
  )
}
export function expiring(kind: string) {
  return kind === 'expiring' || kind === 'member_expiring'
}

export const draftSchema = z.object({
  Kind: z.string().min(1),
  Title: z
    .string()
    .trim()
    .min(1)
    .max(120)
    .regex(/^[^<>]+$/),
  Body: z
    .string()
    .trim()
    .min(1)
    .max(3000)
    .regex(/^[^<>]+$/),
  Target: z
    .string()
    .trim()
    .max(200)
    .regex(/^(?:\/[a-z0-9_-][a-z0-9_/?=-]*)?$/i),
  Audience: z.enum(['users', 'segment', 'all']),
  Users: z.string(),
  SegmentID: z.string(),
  Schedule: z.string(),
  LeadDays: z.number().int().min(1).max(365),
  Reason: z.string().trim().min(1).max(500),
})
export type Draft = z.infer<typeof draftSchema>
export type Task = {
  ID: string
  Revision: number
  Template: boolean
  Title: string
  Kind: string
  Body: string
  Target: string
  LeadDays: number
  Users: { Data: number[] | null }
  SegmentID: string
  ScheduledAt: number
  All: boolean
  Status: string
  Attempts: number
  LastUserID: number
  NextRun: number
}

export type Delivery = {
  ID: string
  Title: string
  Kind: string
  UserID: number
  TaskID: string
  CreateTime: string
  Body: string
  Target: string
  ReadAt: number
}

export type Listing<T> = { Rows: T[]; Total: number }
export type InboxData = Listing<Delivery> & {
  Marketing: boolean
  Unread: number
}
export const adminBase = '/api/operation/messages/'
