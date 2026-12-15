import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import { instant, type Receipt } from './api'
import type { Participation } from './use-participation'

// Paid is the only successful settlement state.
export function RewardStatus({
  reward,
  mutation,
  label,
}: {
  reward: Receipt
  mutation: Participation
  label?: string
}) {
  const { t } = useTranslation()
  return (
    <div
      className='flex flex-wrap items-center gap-2 text-sm'
      aria-live='polite'
    >
      <span className='bg-muted rounded-lg px-2 py-1 font-medium'>
        {t(`Ops ${reward.Status}`)} · {reward.Amount}
      </span>
      {reward.Status === 'claim' && (
        <>
          {!!reward.Deadline && (
            <small>
              {t('Claim by')} {instant(reward.Deadline)}
            </small>
          )}
          <Button
            size='sm'
            disabled={mutation.isPending}
            onClick={() => mutation.mutate({ action: 'claim', id: reward.ID })}
          >
            {label || t('Claim points')}
          </Button>
        </>
      )}
      {reward.Status === 'failed' && (
        <small className='text-destructive'>
          {t('Delivery failed. Check reward updates later.')}
        </small>
      )}
    </div>
  )
}
