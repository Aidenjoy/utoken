import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { type Row, write } from '@/features/operation/lib/api'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

export const kinds = [
  'image',
  'video',
  'commerce',
  'holiday',
  'model',
  'workflow',
]
export const periods = [
  'Start',
  'End',
  'VoteStart',
  'VoteEnd',
  'ReviewStart',
  'ReviewEnd',
  'AnnounceAt',
] as const
export type Period = (typeof periods)[number]
type Award = {
  Name: string
  Places: number
  ActivityID: string
  Points: number
  Expiry: string
  Days: number
  ExpireAt: number
  Scope: string
  Revision: number
}
export type Rule = Record<Period, number> & {
  Name: string
  Description: string
  Rules: string
  Kind: string
  Media: string
  Model: string
  Category: string
  CoverID: string
  SegmentID: string
  Entries: number
  DailyVotes: number
  VoteWeight: number
  Judges: number[] | null
  WithdrawOnJudgeBlock: boolean
  Criteria: { Name: string; Weight: number }[] | null
  Awards: Award[] | null
  Budget: number
}
export type Contest = {
  ID: string
  Revision: number
  Status: string
  State: string
  Rule: Rule
  CanEnter: boolean
  CanVote: boolean
  CanScore: boolean
  Ranked: boolean
  Reserved: number
  Pending: number
}
export type Entry = {
  ID: string
  WorkID: string
  Title: string
  Kind: string
  Place: number
  Votes: number
  Reviews: number
  Total: number
  Mine: boolean
  Voted: boolean
  Scored: boolean
  Excluded: boolean
  Jury?: { JudgeID: number; Scores: number[]; Weighted: number }[]
  Award: string
  RewardState: string
  RewardID: string
}
export type Page = { Rows: Contest[]; Items: Entry[] }
type Intent = { action: string; body: Row }

export const contests = '/api/contests'
export const management = '/api/operation/contests'

// Timed voting and review controls are always recomputed on the server.
export function useContest(id?: string) {
  const uid = useAuthStore((s) => s.auth.user?.id)
  return useQuery({
    queryKey: ['contest', uid, id ?? ''],
    enabled: !!uid,
    refetchInterval: id ? 15000 : 60000,
    retry: false,
    queryFn: async ({ signal }) => {
      const { data } = await api.get<{
        success: boolean
        data: Page
        message: string
      }>(id ? `${contests}/${id}` : contests, {
        signal,
        disableDuplicate: true,
        skipBusinessError: true,
      })
      if (!data.success) throw new Error(data.message)
      return data.data
    },
  })
}

export function useContestAction(admin = false, onSaved?: () => void) {
  const { t } = useTranslation()
  const client = useQueryClient()
  return useMutation({
    retry: false,
    mutationFn: ({ action, body }: Intent) =>
      write(`${admin ? management : contests}/${action}`, {
        ...body,
        Confirm: true,
      }),
    onError: (error) => toast.error(error.message),
    onSuccess: () => {
      toast.success(t('Saved'))
      onSaved?.()
    },
    onSettled: () =>
      Promise.all(
        ['contest', 'operation', 'rewards', 'community'].map((key) =>
          client.invalidateQueries({ queryKey: [key] })
        )
      ),
  })
}
