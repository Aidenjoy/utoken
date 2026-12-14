import { createFileRoute, redirect } from '@tanstack/react-router'

import { Operations } from '@/features/operation'
import { getSelf } from '@/lib/api'

export const Route = createFileRoute('/_authenticated/operation')({
  beforeLoad: async () => {
    const { data } = await getSelf()
    if (![5, 10, 100].includes(data?.role)) {
      throw redirect({ to: '/errors/$error', params: { error: 'forbidden' } })
    }
    return { operationRole: Number(data.role) }
  },
  component: OperationPage,
})

// Always use the role revalidated by the route guard.
function OperationPage() {
  const { operationRole } = Route.useRouteContext()
  return <Operations role={operationRole} />
}
