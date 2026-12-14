import { Link } from '@tanstack/react-router'
import { Coins, Gift, Bell } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { useRewards, type Wallet } from './api'

// Keep assets and reward history accessible even while campaigns are disabled.
export function WalletLink() {
  const { t } = useTranslation()
  const { data } = useRewards<Wallet>('wallet')
  return (
    <div className='flex items-center gap-2 text-sm'>
      <Link
        to='/rewards'
        search={{ tab: 'ledger' }}
        aria-label={t('Points details')}
        className='flex items-center gap-1 rounded-full bg-amber-500/10 px-2 py-1 font-medium text-amber-800 tabular-nums dark:text-amber-300'
      >
        <Coins size={15} />
        <span className='max-w-20 truncate'>{data?.Balance ?? '—'}</span>
      </Link>
      {data?.Open && (
        <Link
          to='/rewards'
          aria-label={t('Rewards center')}
          className='flex items-center gap-1'
        >
          <Gift size={17} />
          <span className='hidden lg:inline'>{t('Rewards center')}</span>
        </Link>
      )}
      <Link
        to='/rewards'
        search={{ tab: 'history' }}
        aria-label={t('Reward updates')}
        className='relative hidden sm:block'
      >
        <Bell size={16} />
        {!!data?.Claims && (
          <span className='absolute -top-1 -right-1 size-2 rounded-full bg-orange-500' />
        )}
      </Link>
    </div>
  )
}
