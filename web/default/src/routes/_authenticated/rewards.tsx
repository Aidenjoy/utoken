import { createFileRoute, Navigate } from '@tanstack/react-router'
import { z } from 'zod'

import { Rewards } from '@/features/rewards'
import { CanvasDetails } from '@/features/rewards/CanvasDetails'
import { CanvasShop } from '@/features/rewards/shop'
import { pendingCanvasTab } from '@/features/rewards/shop/pending'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/_authenticated/rewards')({
  validateSearch: z.object({
    from: z.literal('wallet').optional().catch(undefined),
    tab: z
      .enum(['ledger', 'history', 'orders', 'points', 'shop', 'plans'])
      .optional(),
  }),
  component: RewardsPage,
})

// Preserve deep links to personal ledger and reward notifications.
function RewardsPage() {
  const { tab, from } = Route.useSearch()
  const uid = useAuthStore((s) => s.auth.user?.id)
  const pending =
    tab === 'ledger' && from === 'wallet' && uid
      ? pendingCanvasTab(uid)
      : undefined
  if (pending) {
    return <Navigate to='/rewards' search={{ tab: pending }} replace />
  }
  if (tab === 'points') return <CanvasDetails key={uid} />
  if (tab === 'plans' || tab === 'shop') {
    return <CanvasShop key={uid} tab={tab} />
  }
  return <Rewards tab={tab} />
}
