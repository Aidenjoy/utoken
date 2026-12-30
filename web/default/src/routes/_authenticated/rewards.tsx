import { createFileRoute, Navigate } from '@tanstack/react-router'
import { z } from 'zod'

import { Rewards } from '@/features/rewards'
import { CanvasDetails } from '@/features/rewards/CanvasDetails'
import { CanvasShop } from '@/features/rewards/shop'
import { pendingCanvasTab } from '@/features/rewards/shop/pending'
import { Subscriptions } from '@/features/rewards/Subscriptions'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/_authenticated/rewards')({
  validateSearch: z.object({
    support: z.boolean().optional().catch(undefined),
    from: z.literal('wallet').optional().catch(undefined),
    tab: z
      .enum([
        'ledger',
        'history',
        'orders',
        'points',
        'shop',
        'plans',
        'subscriptions',
      ])
      .optional(),
  }),
  component: RewardsPage,
})

// 个人订阅和账单共享福利中心路由，切换账号时清除旧页的分页和选中状态。
function RewardsPage() {
  const { tab, from, support } = Route.useSearch()
  const uid = useAuthStore((s) => s.auth.user?.id)
  const pending =
    tab === 'ledger' && from === 'wallet' && uid
      ? pendingCanvasTab(uid)
      : undefined
  if (pending) {
    return <Navigate to='/rewards' search={{ tab: pending }} replace />
  }
  if (tab === 'points') return <CanvasDetails key={uid} showSupport={support} />
  if (tab === 'subscriptions') return <Subscriptions key={uid} />
  if (tab === 'plans' || tab === 'shop') {
    return <CanvasShop key={uid} tab={tab} />
  }
  return <Rewards tab={tab} />
}
