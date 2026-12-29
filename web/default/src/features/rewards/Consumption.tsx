import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { billingSpec } from '@/features/operation/lib/billing-labels'
import { useOperationConfirm } from '@/features/operation/use-operation-confirm'
import { api } from '@/lib/api'
import { operationRequestId } from '@/lib/operation-client'
import { useAuthStore } from '@/stores/auth-store'

import { instant } from './api'

type Order = {
  ID: string
  Capability: string
  Model: string
  Spec: string
  Status: string
  Price: number
  InputPrice: number
  Unit: string
  Quantity: number
  Points: number
  Settled: number
  Returned: number
  Created: string
  Deadline: number
  Results: string[] | null
}

// Personal order history is scoped by the server session and never exposes the platform credential.
export function Consumption({ compact = false }: { compact?: boolean }) {
  const { t } = useTranslation()
  const { confirm, dialog } = useOperationConfirm()
  const client = useQueryClient()
  const uid = useAuthStore((s) => s.auth.user?.id)
  const [page, go] = useState(1)
  const q = useQuery({
    queryKey: ['rewards', uid, 'orders', page],
    queryFn: async () => {
      const { data } = await api.get('/api/billing/orders', {
        params: { page },
      })
      if (!data.success) throw new Error(data.message)
      return data.data as { Rows: Order[]; Total: number }
    },
    retry: false,
    refetchInterval: (query) =>
      query.state.data?.Rows.some(
        (o) => !['settled', 'refunded', 'review', 'unknown'].includes(o.Status)
      )
        ? 2500
        : 20000,
  })
  const statuses = q.data?.Rows.map((o) => o.ID + o.Status).join(',')
  useEffect(() => {
    if (statuses) {
      void client.invalidateQueries({ queryKey: ['rewards', uid, 'wallet'] })
    }
  }, [client, statuses, uid])
  const cancel = useMutation({
    mutationFn: async (id: string) => {
      const { data } = await api.post(
        '/api/billing/cancel',
        {
          ID: id,
          Reason: 'user cancellation',
          Confirm: true,
          RequestID: operationRequestId(),
        },
        { headers: { 'X-Operation': '1' } }
      )
      if (!data.success) throw new Error(data.message)
    },
    onError: () => {
      toast.error(t('Check the latest status before retrying.'))
    },
    onSettled: () => client.invalidateQueries({ queryKey: ['rewards'] }),
  })
  if (q.error) return <p role='alert'>{t('Records unavailable')}</p>
  if (!q.data) return <p>{t('Loading...')}</p>
  if (!q.data.Rows.length) return <p>{t('No records')}</p>
  return (
    <section className='space-y-3'>
      {dialog}
      {q.data.Rows.slice(0, compact ? 3 : 30).map((o) => (
        <article
          key={o.ID}
          className='bg-card space-y-2 rounded-xl border p-4 text-sm'
        >
          <div className='flex flex-wrap justify-between gap-3'>
            <strong>
              {o.Model} · {billingSpec(o.Capability, o.Spec)}
            </strong>
            <span className='font-medium'>{t(`Order ${o.Status}`)}</span>
          </div>
          <div className='text-muted-foreground'>
            #{o.ID} · {new Date(o.Created).toLocaleString()} · {o.Price} /{' '}
            {t(`Billing ${o.Unit}`)}
            {o.Unit === 'token' && (
              <>
                {' '}
                · {t('Billing InputPrice')} {o.InputPrice}
              </>
            )}{' '}
            · {t('Billing Quantity')} {o.Quantity}
          </div>
          <p>
            {t('Billing Points')} {o.Points} · {t('Billing Settled')}{' '}
            {o.Settled} · {t('Billing Returned')} {o.Returned}
          </p>
          {['review', 'unknown'].includes(o.Status) && (
            <p className='text-amber-700 dark:text-amber-300'>
              {t(
                'Do not resubmit. Contact support with this order number. Review due'
              )}{' '}
              {instant(o.Deadline)}
            </p>
          )}
          {o.Status === 'queued' && (
            <Button
              disabled={cancel.isPending}
              variant='outline'
              onClick={async () => {
                if (
                  await confirm({
                    title: t('Cancel queued order'),
                    confirmLabel: t('Cancel order'),
                    destructive: true,
                    rows: [
                      { label: t('Order number'), value: o.ID },
                      {
                        label: t('Ops Model'),
                        value: `${o.Model} · ${billingSpec(o.Capability, o.Spec)}`,
                      },
                      { label: t('Billing Points'), value: o.Points },
                    ],
                  })
                ) {
                  cancel.mutate(o.ID)
                }
              }}
            >
              {t('Cancel')}
            </Button>
          )}
          {o.Results?.map((url, i) =>
            ['text', 'asr'].includes(o.Capability) ? (
              <p key={o.ID} className='break-words whitespace-pre-wrap'>
                {url}
              </p>
            ) : (
              <a
                key={url}
                href={url}
                target='_blank'
                rel='noreferrer'
                className='me-3 underline'
              >
                {t('Open result')} {i + 1} ↗
              </a>
            )
          )}
        </article>
      ))}
      {!compact && (
        <div className='flex gap-2'>
          <Button disabled={page === 1} onClick={() => go(page - 1)}>
            {t('Previous')}
          </Button>
          <Button
            disabled={page * 30 >= q.data.Total}
            onClick={() => go(page + 1)}
          >
            {t('Next')}
          </Button>
        </div>
      )}
    </section>
  )
}
