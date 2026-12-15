import { useQuery } from '@tanstack/react-query'

import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

export type Wallet = {
  Balance: string
  Frozen: string
  Today: string
  Granted: string
  Consumed: string
  Soon: string
  Next: number
  Open: boolean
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
    queryFn: async ({ signal }) => {
      const { data } = await api.get<{
        success: boolean
        data: T
        message: string
      }>(base + path, { signal, timeout: 8000 })
      if (!data.success) throw new Error(data.message)
      return data.data
    },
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
    PointScope: string
    Days: number
    ExpireAt: number
    ClaimDays: number
    InactiveDays: number
    MemberOnly?: boolean
    Threshold?: number
    Repeat: boolean
    Stack: boolean
    Daily: number
    Weekly: number
    Monthly: number
    Total: number
  }
}

// Display an absolute time in the configured zone, or browser time for ledger records.
export function instant(seconds: number, timeZone?: string) {
  return seconds
    ? new Date(seconds * 1000).toLocaleString(undefined, { timeZone })
    : '—'
}
