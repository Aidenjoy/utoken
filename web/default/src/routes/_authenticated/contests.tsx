import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'

import { ContestPage } from '@/features/contest/ContestPage'

export const Route = createFileRoute('/_authenticated/contests')({
  validateSearch: z.object({
    contest: z
      .string()
      .regex(/^c[1-9]\d{0,18}$/)
      .optional()
      .catch(undefined),
  }),
  component: ContestsRoute,
})

function ContestsRoute() {
  const { contest } = Route.useSearch()
  return <ContestPage key={contest} id={contest?.slice(1)} />
}
