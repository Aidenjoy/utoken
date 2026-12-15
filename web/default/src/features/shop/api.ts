import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { type Row, write } from '@/features/operation/lib/api'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

export type Rule = {
  Kind: 'member' | 'recharge'
  Name: string
  Description: string
  Currency: string
  Scope: string
  BonusScope: string
  Price: number
  Points: number
  Bonus: number
  PointDays: number
  BonusDays: number
  Level: string
  Badge: string
  Cycle: string
  Grant: string
  Days: number
  Interval: number
  Jobs: number
  Rate: number
  Models: string[] | null
  Activities: string[] | null
  Visible: boolean
  First: boolean
  Start: number
  End: number
  Stock: number
  Limit: number
  Sort: number
  Users: number[] | null
}

export type Product = {
  ID: string
  Code: string
  Revision: number
  Status: string
  Rule: { Data: Rule }
  CreateTime: string
  CreateBy: string
}

export type Settings = {
  Sandbox: boolean
  Revision: number
  Policy: {
    Visible: boolean
    Recharge: boolean
    Membership: boolean
    Channel: boolean
    Categories: string[] | null
    Timeout: number
  }
}

export type List<T> = { Rows: T[]; Total: number }

const prefix = (admin?: number) =>
  admin ? '/api/operation/shop/' : '/api/shop/'

// Keep personal receipts and operator views isolated, including during account changes.
export function useShop<T>(path: string, admin?: number) {
  const uid = useAuthStore((s) => s.auth.user?.id)
  return useQuery({
    queryKey: [admin ? 'operation' : 'rewards', uid, 'shop', path],
    enabled: !!uid,
    retry: false,
    refetchInterval: !admin && path.startsWith('orders') ? 15000 : false,
    queryFn: async ({ signal }) => {
      const { data } = await api.get<{
        success: boolean
        message: string
        data: T
      }>(prefix(admin) + path, { signal, timeout: 10000 })
      if (!data.success) throw new Error(data.message)
      return data.data
    },
  })
}

type Command = {
  action: string
  body: Row
  label: string
  detail: string
  done?: () => void
}

// Retry the same intent with its original key after an ambiguous network failure.
export function useShopAction(admin?: number) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const last = useRef({ intent: '', key: '' })
  const mutation = useMutation({
    mutationFn: ({ action, body }: Command) =>
      write(prefix(admin) + action, body),
    onSuccess: (_, command) => {
      last.current = { intent: '', key: '' }
      command.done?.()
      toast.success(t('Saved'))
    },
    onError: (error) =>
      toast.error(
        error.message || t('Check the latest status before retrying.')
      ),
    onSettled: () =>
      client.invalidateQueries({ queryKey: [admin ? 'operation' : 'rewards'] }),
  })
  function run(command: Command) {
    if (mutation.isPending) return
    const { action, label, detail, body } = command
    const ask = admin || action === 'refund'
    const reason = String(
      body.Reason ?? (ask ? (window.prompt(t('Reason')) ?? '') : action)
    ).trim()
    if (
      !reason ||
      !window.confirm(
        [label, detail, ask ? reason : '', t('Confirm this operation?')]
          .filter(Boolean)
          .join('\n')
      )
    ) {
      return
    }
    const intent = JSON.stringify([action, body, reason])
    if (last.current.intent !== intent) {
      last.current = { intent, key: crypto.randomUUID() }
    }
    mutation.mutate({
      ...command,
      body: {
        ...body,
        Reason: reason,
        Confirm: true,
        RequestID: last.current.key,
      },
    })
  }
  return { run, busy: mutation.isPending }
}

// Format integer fen without floating-point currency calculations.
export function money(fen: number | string) {
  const value = String(fen)
  const digits = value.replace(/^-/, '').padStart(3, '0')
  return `${(value.startsWith('-') ? '-¥' : '¥') + digits.slice(0, -2)}.${digits.slice(-2)}`
}
