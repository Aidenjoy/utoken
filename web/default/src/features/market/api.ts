import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useRef } from 'react'

import { write } from '@/features/operation/lib/api'

export type TemplateNode = {
  Key: string
  After: string
  Model: string
  Capability: string
  CanvasMode: string
  Spec: string
  Unit: string
  Code: string
  Quantity: number
  UseParentText: boolean
  Hint: string
  Prompt: string
}
export type Source = { Source: string; SourceID: string; Nodes: TemplateNode[] }
export type Spec = {
  Title: string
  Description: string
  CoverID: string
  Category: string
  Nodes: TemplateNode[]
}
export type Template = Spec & {
  ID: string
  UserID: number
  Version: number
  Revision: number
  Source?: string
  SourceID?: string
  Status: string
  MemberOnly: boolean
  Quality: boolean
  Approved: boolean
  Favorite: boolean
  Uses: number
  Estimate?: number
}
export type Workspace = Spec & {
  ID: string
  TemplateID: string
  Version: number
  Revision: number
}
export type List = {
  Rows: Template[]
  Total: number
  Boards: boolean
  Publishing: boolean
  Interactions: boolean
}
export const base = '/api/market'
export const adminBase = '/api/operation/market'
export const selectStyle = 'min-w-0 rounded-lg border bg-background p-2 text-sm'
type Change = { action: string; body: Record<string, unknown> }

// Reuse an uncertain request ID on network retries. Model execution uses its own signed, immutable quote.
export function useMarketChange<T>(admin = false) {
  const client = useQueryClient()
  const prior = useRef<{ key: string; id: string } | null>(null)
  return useMutation({
    retry: false,
    mutationFn: async (input: Change) => {
      const key = JSON.stringify(input)
      if (prior.current?.key !== key) {
        prior.current = { key, id: crypto.randomUUID() }
      }
      const result: T = await write(
        `${admin ? adminBase : base}/${input.action}`,
        { ...input.body, RequestID: prior.current.id, Confirm: true }
      )
      prior.current = null
      return result
    },
    onSuccess: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey: ['community'] }),
        client.invalidateQueries({ queryKey: ['operation'] }),
      ])
    },
  })
}
