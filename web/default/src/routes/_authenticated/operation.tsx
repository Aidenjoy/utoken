import { createFileRoute, redirect } from '@tanstack/react-router'

import { Operations } from '@/features/operation'
import { recordStatuses } from '@/features/operation/lib/schema'
import { getSelf } from '@/lib/api'
import { canAccessOperations } from '@/lib/roles'

export const Route = createFileRoute('/_authenticated/operation')({
  validateSearch: (
    search: Record<string, unknown>
  ): { tab?: string; status?: string } => ({
    tab: typeof search.tab === 'string' ? search.tab : undefined,
    status:
      search.tab === 'rewards' &&
      typeof search.status === 'string' &&
      recordStatuses.includes(search.status)
        ? search.status
        : undefined,
  }),
  beforeLoad: async () => {
    const { data } = await getSelf()
    if (!canAccessOperations(data?.role)) {
      throw redirect({ to: '/errors/$error', params: { error: 'forbidden' } })
    }
    return { operationRole: Number(data.role) }
  },
  component: OperationPage,
})

// Always use the role revalidated by the route guard.
function OperationPage() {
  const { operationRole } = Route.useRouteContext()
  const { tab, status } = Route.useSearch()
  return (
    <Operations
      role={operationRole}
      requestedTab={tab}
      initialStatus={status}
    />
  )
}
