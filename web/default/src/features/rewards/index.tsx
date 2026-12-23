import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Sparkles } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import { Activities } from './Activities'
import { useRewards, type Wallet } from './api'
import { Consumption } from './Consumption'
import { Growth } from './Growth'
import { Statement } from './Statement'

// Render account totals independently from the selected activity or history view.
export function Rewards({ tab }: { tab?: 'ledger' | 'history' | 'orders' }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const { data: w, isError } = useRewards<Wallet>('wallet')
  return (
    <main className='h-full w-full overflow-y-auto'>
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
          <section className='bg-card rounded-lg border p-5'>
            <p className='text-sm text-muted-foreground'>{t('Account balance including historical points')}</p>
            <div className='my-2 flex items-center gap-4'>
              <strong className='text-2xl break-all tabular-nums'>
                {w.Balance}
              </strong>
              <Link
                to='/rewards'
                search={{ tab: 'points' }}
                className='text-primary shrink-0 text-sm hover:underline'
              >
                {t('Points details')} →
              </Link>
            </div>
            <p className='text-xs text-muted-foreground'>
              {t('Frozen points')} · {w.Frozen}
            </p>
            <dl className='mt-6 grid grid-cols-2 gap-4 border-t pt-4 sm:grid-cols-5'>
              {[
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
                  <dt className='text-xs text-muted-foreground'>{label}</dt>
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
          {([undefined, 'ledger', 'history', 'orders'] as const).map(
            (item, i) => (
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
                    t('Account ledger'),
                    t('Reward updates'),
                    t('Consumption and refunds'),
                  ][i]
                }
              </Link>
            )
          )}
        </nav>
        {!tab && w?.Unconfigured && <p>{t('No activities available')}</p>}
        {!tab && w && !w.Unconfigured && (
          <>
            <Growth />
            <Activities />
          </>
        )}
        {tab === 'orders' && <Consumption />}
        {(tab === 'ledger' || tab === 'history') && (
          <Statement key={tab} history={tab === 'history'} />
        )}
      </div>
    </main>
  )
}
