import type { Benefit } from '@/features/rewards/api'
import { isCreativeWorkspace } from '@/lib/app-mode'

export type ContentKind = 'banner' | 'notice' | 'popup' | 'campaign'
export type Block = {
  key?: string
  Kind: string
  Title: string
  Image: string
  Body: string
  Button: string
  Target: string
}

export type Spec = Omit<Block, 'Kind' | 'key'> & {
  Subtitle: string
  MobileImage: string
  Page: string
  Position: string
  Category: string
  Trigger: string
  Importance: string
  ActivityID: string
  SegmentID: string
  Theme: string
  Layout: string
  Start: number
  End: number
  Priority: number
  Sort: number
  Daily: number
  Total: number
  Interval: number
  Enabled: boolean
  Pinned: boolean
  Repeat: boolean
  Exclusive: boolean
  Blocks: Block[]
}

export type Entry = {
  ID: string
  Slug: string
  Kind: ContentKind
  Revision: number
  Status: 'draft' | 'pending' | 'published' | 'paused' | 'archived'
  Spec: Spec
  Read?: boolean
  Analytics?: boolean
  Ticket?: string
  Benefit?: Benefit & { Remaining: number; Rule: { Budget: number } }
}

export type Policy = {
  Enabled: boolean
  Banner: boolean
  Popup: boolean
  Notice: boolean
  Service: boolean
  Campaign: boolean
  Analytics: boolean
  WindowHours: number
}

export type Content = {
  Rows: Entry[]
  Policy: Policy
  Revision: number
}

export type Placement = {
  Page: string
  Visit: string
}

export const contentBase = '/api/operation/content'

export function safeImage(url: string) {
  return /^\/api\/reach\/image\/[a-f0-9]{64}$/.test(url)
}

export function safeTarget(target: string) {
  if (!target || target.startsWith('/operation') || target.endsWith('/')) {
    return false
  }
  return (
    isCreativeWorkspace(target) ||
    /^\/(community\?(work=w|creator=|contest=c)|templates\?(template=t|creator=)|contests\?contest=c)[1-9][0-9]{0,18}$/.test(
      target
    ) ||
    /^\/rewards\?tab=(history|ledger|orders|membership|payments|recharge)$/.test(
      target
    )
  )
}

// The schema permits identical lines and repeated components without IDs.
// Keep keys stable when an unrelated item is moved above them.
export function occurrenceKeys() {
  const counts = new Map<string, number>()
  return (text: string) => {
    const count = (counts.get(text) ?? 0) + 1
    counts.set(text, count)
    return `${count}-${text}`
  }
}
