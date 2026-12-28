import { useQuery } from '@tanstack/react-query'

import { readBusiness } from '@/lib/operation-client'
import { useAuthStore } from '@/stores/auth-store'

export type Wallet = {
  Balance: string
  LegacyBalance?: string
  Frozen: string
  Today: string
  Granted: string
  Consumed: string
  Soon: string
  Next: number
  Open: boolean
  Unconfigured?: boolean
  Claims: number
}
export const base = '/api/operation/user/'

// Scope cached responses to the authenticated local account.
export function useRewards<T>(path: string, interval = 30000) {
  const uid = useAuthStore((s) => s.auth.user?.id)
  return useQuery({
    queryKey: ['rewards', uid, path],
    enabled: !!uid,
    retry: false,
    staleTime: 5000,
    refetchInterval: interval,
    queryFn: ({ signal }) =>
      readBusiness<T>(base + path, { signal, timeout: 8000 }),
  })
}

export type Receipt = {
  ID: string
  Amount: number
  Status: string
  Deadline: number
  ExpiresAt: number
}
export type Benefit = {
  ID: string
  Runtime: string
  Reason: string
  Today: string
  Progress: number
  Streak: number
  Calendar: string[] | null
  Last: Receipt | null
  Rule: {
    Name: string
    Description: string
    Instructions: string
    Kind: string
    Category: string
    Source: string
    Tiers: string
    Cover: string
    Task: string
    TaskDescription: string
    Model: string
    Zone: string
    Start: number
    End: number
    Target: number
    Amount: number
    Position: string
    Audience: string
    Mode: string
    Period: string
    Expiry: string
    Days: number
    ExpireAt: number
    ClaimDays: number
    InactiveDays: number
    Repeat: boolean
    Stack: boolean
    Daily: number
    Weekly: number
    Monthly: number
    Total: number
  }
}

// 活动按配置时区显示，流水沿用浏览器时区。旧浏览器无法识别新时区时显式标注 UTC。
export function instant(seconds: number, timeZone?: string) {
  if (!seconds) return '—'
  const date = new Date(seconds * 1000)
  try {
    return date.toLocaleString(undefined, { timeZone })
  } catch (error) {
    if (!(error instanceof RangeError)) throw error
    return `${date.toLocaleString(undefined, { timeZone: 'UTC' })} UTC`
  }
}
