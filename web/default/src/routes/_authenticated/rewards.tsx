import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'

import { Rewards } from '@/features/rewards'

export const Route = createFileRoute('/_authenticated/rewards')({
  validateSearch: z.object({
    tab: z
      .enum([
        'ledger',
        'history',
        'orders',
        'recharge',
        'membership',
        'payments',
      ])
      .optional(),
  }),
  component: RewardsPage,
})

// Preserve deep links to personal ledger and reward notifications.
function RewardsPage() {
  const { tab } = Route.useSearch()
  return <Rewards tab={tab} />
}
