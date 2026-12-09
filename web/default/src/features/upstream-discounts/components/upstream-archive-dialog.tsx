/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { formatTimestamp } from '@/lib/format'

import { getUpstreamTrialData } from '../api'
import { formatUpstreamDiscountPercent } from '../lib'

// 历史档案（只读）：旧测试计划 / 转正与补录记录 / 上游返利。功能已统一为
// 「渠道优惠」，这里仅保留历史数据查询，不提供任何写入口。
export function UpstreamArchiveDialog(props: {
  channelId: number
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const { data, isLoading } = useQuery({
    queryKey: ['upstream-trial', props.channelId],
    queryFn: async () => {
      const result = await getUpstreamTrialData(props.channelId)
      if (!result.success || !result.data) {
        throw new Error(
          result.message || t('Failed to load historical archive')
        )
      }
      return result.data
    },
    enabled: props.open,
    retry: false,
  })

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent className='sm:max-w-[640px]'>
        <DialogHeader>
          <DialogTitle>{t('Historical Archive')}</DialogTitle>
          <DialogDescription>
            {t(
              'Read-only legacy data: trial plans, graduation/retro records and upstream rebates. New offers are managed in the unified channel offer list.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='max-h-[480px] space-y-4 overflow-y-auto text-sm'>
          {isLoading && (
            <p className='text-muted-foreground text-xs'>{t('Loading...')}</p>
          )}
          {data && (
            <>
              <section className='space-y-2'>
                <h4 className='font-medium'>{t('Trial Plans')}</h4>
                {data.plans.length === 0 ? (
                  <p className='text-muted-foreground text-xs'>
                    {t('No trial plans')}
                  </p>
                ) : (
                  <ul className='space-y-1'>
                    {data.plans.map((plan) => (
                      <li
                        key={plan.id}
                        className='text-muted-foreground rounded border p-2 text-xs'
                      >
                        <span className='font-mono'>
                          {plan.model_name === ''
                            ? t('All Models')
                            : plan.model_name}
                        </span>
                        <span>
                          {' · '}
                          {plan.status === 'graduated'
                            ? t('Graduated')
                            : t('Testing')}
                        </span>
                        <span>
                          {' · '}
                          {t('Quota Limit')}:{' '}
                          {formatQuotaWithCurrency(plan.quota_limit)}
                        </span>
                        <span>
                          {' · '}
                          {t('Quota Used')}:{' '}
                          {formatQuotaWithCurrency(plan.quota_used)}
                        </span>
                        {plan.expire_at > 0 && (
                          <span>
                            {' · '}
                            {t('Expire At')}: {formatTimestamp(plan.expire_at)}
                          </span>
                        )}
                        <span>
                          {' · '}
                          {t('Graduate Discount')}:{' '}
                          {formatUpstreamDiscountPercent(
                            plan.graduate_discount
                          )}
                        </span>
                      </li>
                    ))}
                  </ul>
                )}
              </section>
              <section className='space-y-2'>
                <h4 className='font-medium'>{t('Graduation Records')}</h4>
                {data.graduations.length === 0 ? (
                  <p className='text-muted-foreground text-xs'>
                    {t('No graduation records')}
                  </p>
                ) : (
                  <ul className='space-y-1'>
                    {data.graduations.map((record) => (
                      <li
                        key={record.id}
                        className='text-muted-foreground rounded border p-2 text-xs'
                      >
                        <span className='font-mono'>
                          {record.model_name === ''
                            ? t('All Models')
                            : record.model_name}
                        </span>
                        <span> · {record.trigger}</span>
                        {record.deleted && (
                          <StatusBadge
                            label={t('Record Deleted')}
                            variant='danger'
                            size='sm'
                            copyable={false}
                          />
                        )}
                        <span>
                          {' · '}
                          {t('Discount After')}:{' '}
                          {formatUpstreamDiscountPercent(
                            record.effective_discount_after
                          )}
                        </span>
                        {record.effective_credit_quota > 0 && (
                          <span>
                            {' · '}
                            {t('Credit Amount')}:{' '}
                            {formatQuotaWithCurrency(
                              record.effective_credit_quota
                            )}
                          </span>
                        )}
                        <span>
                          {' · '}
                          {formatTimestamp(record.created_at)}
                        </span>
                        {record.operator_name && (
                          <span> · {record.operator_name}</span>
                        )}
                      </li>
                    ))}
                  </ul>
                )}
              </section>
              <section className='space-y-2'>
                <h4 className='font-medium'>{t('Upstream Rebates')}</h4>
                {data.rebates.length === 0 ? (
                  <p className='text-muted-foreground text-xs'>
                    {t('No rebates')}
                  </p>
                ) : (
                  <ul className='space-y-1'>
                    {data.rebates.map((rebate) => (
                      <li
                        key={rebate.id}
                        className='text-muted-foreground rounded border p-2 text-xs'
                      >
                        <span>
                          {t('Credit Amount')}:{' '}
                          {formatQuotaWithCurrency(rebate.amount_quota)}
                        </span>
                        {rebate.start_at > 0 && (
                          <span>
                            {' · '}
                            {formatTimestamp(rebate.start_at)} ~{' '}
                            {rebate.end_at > 0
                              ? formatTimestamp(rebate.end_at)
                              : t('Present')}
                          </span>
                        )}
                        <span> · {rebate.reason}</span>
                        <span>
                          {' · '}
                          {formatTimestamp(rebate.created_at)}
                        </span>
                        {rebate.operator_name && (
                          <span> · {rebate.operator_name}</span>
                        )}
                      </li>
                    ))}
                  </ul>
                )}
              </section>
            </>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
