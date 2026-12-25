import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { readBusiness } from '@/lib/operation-client'
import { useAuthStore } from '@/stores/auth-store'

export type CanvasMembership = {
  status: 'none' | 'active' | 'expired'
  plan_id: string
  rank?: number
  name: string
  cycle: 'none' | 'month' | 'quarter' | 'year'
  expires_at: number
  auto_renew: boolean
  concurrency: number
  storage_gb: number
  models: string[]
}

export const defaultOrder = ['free', 'member', 'recharge', 'admin'] as const
export type Category = (typeof defaultOrder)[number]
export type CanvasPanel = {
  balance: Record<Category | 'total', string>
  membership: CanvasMembership
  support: { qr_url: string; email: string }
  order: Category[]
  zone: string
  server_time: number
}

// 顶栏、明细和收银台共享同一账号的服务端快照。
export function useCanvasPanel() {
  const uid = useAuthStore((s) => s.auth.user?.id)
  return useQuery({
    queryKey: ['canvas', uid, 'points'],
    enabled: !!uid,
    retry: false,
    staleTime: 5000,
    refetchInterval: 30000,
    queryFn: ({ signal }) =>
      readBusiness<CanvasPanel>('/api/canvas/points', {
        signal,
        timeout: 8000,
        skipErrorHandler: true,
        skipBusinessError: true,
      }),
  })
}

// 日历筛选、显示与登录赠送统一按北京时间。
export function canvasTime(seconds?: number) {
  if (!seconds) return '—'
  return new Date((seconds + 8 * 3600) * 1000)
    .toISOString()
    .slice(0, 19)
    .replace('T', ' ')
}

export function formatPoints(value?: string) {
  return value ? BigInt(value).toLocaleString() : '—'
}

// 顶栏、明细和扣费顺序共用四类积分名称，人工发放与免费领取分别展示。
export function usePointLabels() {
  const { t } = useTranslation()
  return {
    free: t('Free points'),
    member: t('Membership points'),
    recharge: t('General top-up points'),
    admin: t('Admin-granted points'),
  }
}
