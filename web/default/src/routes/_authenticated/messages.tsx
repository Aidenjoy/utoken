import { createFileRoute } from '@tanstack/react-router'

import { Inbox } from '@/features/notifications/Inbox'

export const Route = createFileRoute('/_authenticated/messages')({
  component: Inbox,
})
