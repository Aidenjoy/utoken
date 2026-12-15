import { createFileRoute } from '@tanstack/react-router'

import { Canvas } from '@/features/canvas'

export const Route = createFileRoute('/_authenticated/canvas')({
  component: Canvas,
})
