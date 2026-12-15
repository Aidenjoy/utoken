import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  type List,
  money,
  type Product,
  type Settings,
  useShop,
  useShopAction,
} from '@/features/shop/api'
import { History } from '@/features/shop/History'
import { Offer, Pager } from '@/features/shop/Offer'

// Closing the catalog must not hide prior orders, refunds or purchased benefits.
export function Shop({ tab }: { tab: string }) {
  const { t } = useTranslation()
  const settings = useShop<Settings>('settings')
  const sandbox = !!settings.data?.Sandbox
  const member = tab === 'membership'
  const pay = tab === 'payments'
  const policy = settings.data?.Policy
  const open =
    sandbox &&
    policy?.Visible &&
    policy.Channel &&
    policy.Categories?.includes(member ? 'member' : 'recharge') &&
    (member ? policy.Membership : policy.Recharge)
  return (
    <section className='space-y-5'>
      {sandbox && (
        <p className='rounded-lg border border-amber-500/40 bg-amber-500/10 px-4 py-3 text-sm'>
          {t('Test payments only. No money will be collected.')}
        </p>
      )}
      {settings.error && <p role='alert'>{t('Records unavailable')}</p>}
      {!pay && settings.data && !open && (
        <p className='text-muted-foreground text-sm'>
          {t('Sales are currently closed.')}
        </p>
      )}
      {member && (
        <p className='text-muted-foreground text-sm'>
          {t(
            'Fixed term only. Renewals of the same level start when your current term ends.'
          )}
        </p>
      )}
      {!pay && open && <Catalog key={tab} member={member} />}
      <History
        key={tab}
        member={member}
        sandbox={sandbox && policy?.Channel}
        recharge={tab === 'recharge'}
      />
    </section>
  )
}

// Create a pending order first. Only the server can confirm payment or delivery.
function Catalog({ member }: { member: boolean }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const [page, go] = useState(1)
  const q = useShop<List<Product>>(
    `products?kind=${member ? 'member' : 'recharge'}&page=${page}`
  )
  const { run, busy } = useShopAction()
  if (q.error) return <p role='alert'>{t('Records unavailable')}</p>
  if (!q.data) return <p>{t('Loading...')}</p>
  if (!q.data.Total) return <p>{t('No offers available')}</p>
  return (
    <>
      <div className='grid gap-4 md:grid-cols-2 xl:grid-cols-3'>
        {q.data.Rows.map((p) => {
          const rule = p.Rule.Data
          return (
            <article
              key={p.ID}
              className='bg-card flex min-w-0 flex-col gap-4 rounded-xl border p-5 text-sm shadow-sm'
            >
              <Offer rule={rule} />
              <Button
                className='mt-auto'
                disabled={busy}
                onClick={() =>
                  run({
                    action: 'buy',
                    body: { ID: p.ID, Revision: p.Revision },
                    label: t('Create order'),
                    detail: [
                      rule.Name,
                      money(rule.Price),
                      t('Test payments only. No money will be collected.'),
                    ].join(' · '),
                    done: () =>
                      void navigate({
                        to: '/rewards',
                        search: { tab: 'payments' },
                      }),
                  })
                }
              >
                {t('Create order')}
              </Button>
            </article>
          )
        })}
      </div>
      <Pager page={page} total={q.data.Total} go={go} />
    </>
  )
}
