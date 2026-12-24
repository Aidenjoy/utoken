import { z } from 'zod'

export const siteNameSchema = z.object({
  Name: z
    .string()
    .trim()
    .min(1)
    .refine(
      (name) => [...name].length <= 64 && !/[\p{Cc}\p{Zl}\p{Zp}]/u.test(name)
    ),
})

export const identitySchema = z.object({
  Name: z.string().trim().min(1),
  Code: z.string().regex(/^[a-zA-Z0-9_-]{1,60}$/),
  Reason: z
    .string()
    .trim()
    .min(1)
    .refine((v) => new TextEncoder().encode(v).length <= 500),
})
// 顶层奖励记录允许把筛选写到地址，活动内嵌的记录页只保存本页筛选。
export const recordStatuses = [
  '',
  'ready',
  'review',
  'claim',
  'paid',
  'expired',
  'failed',
  'cancelled',
  'limited',
  'progress',
  'pending',
  'done',
]

export const categories = [
  'new',
  'login',
  'creation',
  'invite',
  'benefit',
  'redeem',
]
export const options: Record<string, string[]> = {
  Category: categories,
  Kind: [
    'checkin',
    'welcome',
    'login',
    'streak',
    'benefit',
    'targeted',
    'invitation',
    'voucher',
    'first_creation',
    'first_image',
    'first_video',
    'image',
    'video',
    'creation',
  ],
  Trigger: ['login', 'first_creation', 'task'],
  Audience: ['all', 'new', 'old', 'users', 'roles'],
  Period: [
    'once',
    'daily',
    'weekly',
    'monthly',
    'continuous',
    'cumulative',
    'limited',
  ],
  Mode: ['auto', 'manual', 'review'],
  Expiry: ['permanent', 'today', 'days', 'date'],
  Source: ['', 'director', 'workbench', 'canvas'],
}
export const sections = [
  [
    'Basic information',
    'Category',
    'Kind',
    'Description',
    'Cover',
    'Instructions',
    'Priority',
  ],
  [
    'Audience rules',
    'Audience',
    'Users',
    'Roles',
    'Trigger',
    'TaskCode',
    'BindDays',
    'InviteDaily',
    'InviteTotal',
    'FriendPoints',
    'CodeUses',
    'Tiers',
    'Model',
    'Source',
  ],
  ['Task conditions', 'Task', 'TaskDescription', 'Period', 'Target', 'Repeat'],
  [
    'Point reward',
    'Amount',
    'Mode',
    'ClaimDays',
    'Expiry',
    'Days',
    'ExpireAt',
    'Stack',
  ],
  [
    'Limits and budget',
    'Budget',
    'DailyBudget',
    'UserDaily',
    'UserTotal',
    'Participants',
    'Daily',
    'Weekly',
    'Monthly',
    'Total',
  ],
  [
    'Schedule and display',
    'Zone',
    'Start',
    'End',
    'Position',
    'Enabled',
    'Visible',
  ],
]
export const defaults = {
  Category: 'login',
  Kind: 'checkin',
  Description: '',
  Cover: '',
  Instructions: '',
  Priority: 0,
  Audience: 'all',
  Users: [],
  Roles: [],
  Trigger: 'login',
  TaskCode: '',
  BindDays: 0,
  InviteDaily: 0,
  InviteTotal: 0,
  FriendPoints: 0,
  CodeUses: 0,
  Tiers: '',
  Model: '',
  Source: '',
  Task: '',
  TaskDescription: '',
  Period: 'daily',
  Target: 1,
  Repeat: true,
  Amount: 0,
  Mode: 'auto',
  ClaimDays: 0,
  Expiry: 'permanent',
  Days: 0,
  ExpireAt: 0,
  Stack: false,
  Budget: 0,
  DailyBudget: 0,
  UserDaily: 0,
  UserTotal: 0,
  Participants: 0,
  Daily: 0,
  Weekly: 0,
  Monthly: 0,
  Total: 0,
  Start: 0,
  End: 0,
  Position: '',
  Enabled: false,
}

export const selectClass =
  'border-input bg-background focus-visible:ring-ring/50 focus-visible:border-ring h-9 w-full min-w-0 rounded-lg border px-2 text-sm outline-none focus-visible:ring-2 disabled:opacity-50'
