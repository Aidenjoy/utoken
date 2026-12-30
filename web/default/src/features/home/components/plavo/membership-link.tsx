import { Link } from '@tanstack/react-router'
import { ArrowRight, Sparkles } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { useAuthStore } from '@/stores/auth-store'

import { PlavoDialog } from './plavo-dialog'

/** 访客先看订阅期数和升档规则，实际在售档位、额度和报价由登录后的会员页提供。 */
export function MembershipLink(props: { className: string }) {
  const { t } = useTranslation()
  const signedIn = useAuthStore((s) => Boolean(s.auth.user))
  const label = (
    <>
      <Sparkles className='size-3.5 text-[#00D2FF]' aria-hidden />
      {t('Membership plans')}
    </>
  )
  if (signedIn) {
    return (
      <Link to='/rewards' search={{ tab: 'plans' }} className={props.className}>
        {label}
      </Link>
    )
  }

  return (
    <PlavoDialog
      title={t('Membership plans')}
      trigger={
        <button type='button' className={props.className}>
          {label}
        </button>
      }
    >
      <p className='mt-2 text-sm text-zinc-300'>
        {t('Each period lasts 31 days.')}
      </p>
      <table className='my-5 w-full table-fixed text-center text-sm'>
        <caption className='mb-2 text-left text-xs text-zinc-400'>
          {t('Periods per subscription')}
        </caption>
        <thead>
          <tr className='bg-white/5 text-zinc-300'>
            <th scope='col' className='p-2 font-medium'>
              {t('Monthly plan')}
            </th>
            <th scope='col' className='p-2 font-medium'>
              {t('Quarterly plan')}
            </th>
            <th scope='col' className='p-2 font-medium'>
              {t('Annual plan')}
            </th>
          </tr>
        </thead>
        <tbody>
          <tr className='border-b border-white/10 text-lg font-semibold tabular-nums'>
            <td className='py-2'>1</td>
            <td>3</td>
            <td>12</td>
          </tr>
        </tbody>
      </table>
      <ul className='list-disc space-y-1.5 pl-5 text-sm leading-relaxed text-zinc-300'>
        <li>
          {t(
            'If your plan includes points, you receive them each period. Extra points from upgrades expire when the current period ends.'
          )}
        </li>
        <li>
          {t(
            'Points, concurrent tasks, cloud storage and available models vary by plan.'
          )}
        </li>
        <li>
          {t('Active members can only upgrade within the same billing cycle.')}
        </li>
      </ul>
      <div className='mt-6 flex justify-end'>
        <Link
          to='/sign-in'
          search={{ redirect: '/rewards?tab=plans' }}
          className='plavo-btn plavo-btn--primary plavo-btn--sm'
        >
          {t('Sign in to compare prices and allowances')}
          <ArrowRight className='size-4 shrink-0' aria-hidden />
        </Link>
      </div>
    </PlavoDialog>
  )
}
