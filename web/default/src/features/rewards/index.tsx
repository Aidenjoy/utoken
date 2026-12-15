import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Sparkles } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import { Activities } from './Activities'
import { useRewards, type Wallet } from './api'
import { Consumption } from './Consumption'
import { Growth } from './Growth'
import { Shop } from './Shop'
import { Statement } from './Statement'

// Render account totals independently from the selected activity or history view.
export function Rewards({
  tab,
}: {
  tab?: 'ledger' | 'history' | 'orders' | 'recharge' | 'membership' | 'payments'
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { data: w, isError } = useRewards<Wallet>('wallet')
  return (
    <main className='h-full overflow-y-auto'>
      <div className='mx-auto max-w-6xl space-y-6 px-4 py-6 md:p-9'>
        <div className='flex items-center justify-between'>
          <h1 className='flex items-center gap-2 text-2xl font-bold'>
            <Sparkles className='text-amber-500' />
            {t('Rewards center')}
          </h1>
          <Button
            variant='outline'
            size='sm'
            onClick={() =>
              void client.invalidateQueries({ queryKey: ['rewards'] })
            }
          >
            {t('Refresh')}
          </Button>
        </div>
        {isError && <p role='alert'>{t('Points unavailable')}</p>}
        {w ? (
          <section className='relative overflow-hidden rounded-2xl bg-gradient-to-br from-indigo-950 via-indigo-900 to-violet-800 p-6 text-white shadow-sm'>
            <p className='text-sm text-indigo-100'>{t('Available points')}</p>
            <div className='my-2 flex items-center gap-4'>
              <strong className='text-4xl break-all tabular-nums'>
                {w.Balance}
              </strong>
              <Link
                to='/rewards'
                search={{ tab: 'ledger' }}
                className='shrink-0 rounded-full bg-white/15 px-3 py-1 text-xs'
              >
                {t('Points details')} →
              </Link>
            </div>
            <p className='text-xs text-indigo-100'>
              {t('Points apply only to confirmed points orders.')}
            </p>
            <dl className='mt-6 grid grid-cols-2 gap-4 border-t border-white/20 pt-4 sm:grid-cols-3 lg:grid-cols-6'>
              {[
                [t('Frozen points'), w.Frozen],
                [t('Earned today'), w.Today],
                [t('Total earned'), w.Granted],
                [t('Total debited'), w.Consumed],
                [t('Expiring in 7 days'), w.Soon],
                [
                  t('Next expiry'),
                  w.Next ? new Date(w.Next * 1000).toLocaleString() : '—',
                ],
              ].map(([label, value]) => (
                <div key={label}>
                  <dt className='text-xs text-indigo-100'>{label}</dt>
                  <dd className='mt-1 text-sm font-semibold break-words'>
                    {value}
                  </dd>
                </div>
              ))}
            </dl>
          </section>
        ) : (
          !isError && <p>{t('Loading...')}</p>
        )}
        <nav className='flex flex-wrap gap-4 border-b text-sm font-medium'>
          {(
            [
              undefined,
              'ledger',
              'history',
              'orders',
              'recharge',
              'membership',
              'payments',
            ] as const
          ).map((item, i) => (
            <Link
              key={item ?? 'activities'}
              to='/rewards'
              search={{ tab: item }}
              aria-current={tab === item ? 'page' : undefined}
              className={
                tab === item
                  ? 'border-primary border-b-2 pb-3'
                  : 'text-muted-foreground pb-3'
              }
            >
              {
                [
                  t('Activities'),
                  t('Points details'),
                  t('Reward updates'),
                  t('My orders'),
                  t('Top up points'),
                  t('Membership center'),
                  t('Payment orders'),
                ][i]
              }
            </Link>
          ))}
        </nav>
        {tab === 'orders' && <Consumption />}
        {tab && ['recharge', 'membership', 'payments'].includes(tab) && (
          <Shop tab={tab} />
        )}
        {(!tab || tab === 'history' || tab === 'ledger') &&
          (tab ? (
            <Statement key={tab} history={tab === 'history'} />
          ) : (
            <>
              <Growth />
              <Activities />
            </>
          ))}
      </div>
    </main>
  )
}
