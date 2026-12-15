import { createFileRoute } from '@tanstack/react-router'

import { Community } from '@/features/community/Community'
import { navigation } from '@/features/community/lib/schema'

export const Route = createFileRoute('/_authenticated/community')({
  validateSearch: navigation,
  component: CommunityPage,
})

// Single-letter prefixes keep 64-bit IDs intact when the router parses search.
function CommunityPage() {
  const query = Route.useSearch()
  return <Community query={query} />
}
