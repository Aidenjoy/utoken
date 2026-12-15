import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'

import { TemplateMarket } from '@/features/market'

export const Route = createFileRoute('/_authenticated/templates')({
  validateSearch: z.object({
    template: z
      .string()
      .regex(/^t[1-9][0-9]{0,18}$/)
      .optional(),
    view: z.enum(['mine', 'favorites', 'top', 'projects', 'create']).optional(),
    creator: z.coerce.number().int().positive().safe().optional(),
  }),
  component: TemplatesPage,
})

function TemplatesPage() {
  const query = Route.useSearch()
  return <TemplateMarket key={JSON.stringify(query)} {...query} />
}
