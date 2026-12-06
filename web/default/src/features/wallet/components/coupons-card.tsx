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
import { TicketPercent } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'
import { Card, CardContent } from '@/components/ui/card'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { getSelfCoupons } from '@/features/coupons/api'
import { COUPON_STATUSES } from '@/features/coupons/constants'
import {
  couponRemaining,
  isCouponExpired,
  parseCouponModels,
} from '@/features/coupons/lib'
import { formatQuota, formatTimestampToDate } from '@/lib/format'

export function CouponsCard() {
  const { t } = useTranslation()
  const { data } = useQuery({
    queryKey: ['self-coupons'],
    queryFn: async () => {
      const result = await getSelfCoupons()
      return result.success ? (result.data ?? []) : []
    },
    staleTime: 60 * 1000,
  })

  const coupons = [...(data ?? [])].sort((a, b) => {
    const aUsable = a.status === 'active' && !isCouponExpired(a)
    const bUsable = b.status === 'active' && !isCouponExpired(b)
    if (aUsable !== bUsable) return aUsable ? -1 : 1
    return a.expires_at - b.expires_at
  })

  if (coupons.length === 0) return null

  return (
    <Card data-card-hover='false' className='bg-muted/20 py-0'>
      <CardContent className='p-3 sm:p-4'>
        <div className='flex min-w-0 items-center gap-2.5'>
          <div className='bg-background flex size-8 shrink-0 items-center justify-center rounded-lg border'>
            <TicketPercent className='text-muted-foreground size-4' />
          </div>
          <div className='min-w-0'>
            <h3 className='truncate text-sm font-semibold'>{t('Coupons')}</h3>
            <p className='text-muted-foreground line-clamp-1 text-xs'>
              {t(
                'Coupons are used before your balance and expire on their due date.'
              )}
            </p>
          </div>
        </div>

        <div className='mt-3 max-h-[280px] space-y-2 overflow-y-auto pr-1'>
          {coupons.map((coupon) => {
            const models = parseCouponModels(coupon.models)
            const expired = isCouponExpired(coupon)
            const config = COUPON_STATUSES[coupon.status]
            return (
              <div
                key={coupon.id}
                className='bg-background/70 flex flex-wrap items-center gap-x-4 gap-y-1 rounded-lg border px-3 py-2'
              >
                <div className='min-w-[120px]'>
                  <div className='text-sm font-semibold tabular-nums'>
                    {formatQuota(couponRemaining(coupon))}
                  </div>
                  <div className='text-muted-foreground text-xs'>
                    {t('Total {{value}}', {
                      value: formatQuota(coupon.amount_total),
                    })}
                  </div>
                </div>
                <div className='min-w-0 flex-1'>
                  {models.length === 0 ? (
                    <span className='text-muted-foreground text-xs'>
                      {t('All models')}
                    </span>
                  ) : (
                    <Tooltip>
                      <TooltipTrigger
                        render={
                          <span className='block max-w-[260px] truncate text-xs'>
                            {models.join(', ')}
                          </span>
                        }
                      />
                      <TooltipContent>
                        <div className='max-w-[320px] text-xs break-all'>
                          {models.join(', ')}
                        </div>
                      </TooltipContent>
                    </Tooltip>
                  )}
                  {coupon.remark ? (
                    <div
                      className='text-muted-foreground max-w-[260px] truncate text-xs'
                      title={coupon.remark}
                    >
                      {coupon.remark}
                    </div>
                  ) : null}
                </div>
                <div
                  className={`font-mono text-xs ${expired ? 'text-destructive' : 'text-muted-foreground'}`}
                >
                  {t('Expires {{date}}', {
                    date: formatTimestampToDate(coupon.expires_at),
                  })}
                </div>
                {expired && (
                  <StatusBadge
                    label={t('Expired')}
                    variant='warning'
                    copyable={false}
                  />
                )}
                {!expired && config && (
                  <StatusBadge
                    label={t(config.labelKey)}
                    variant={config.variant}
                    copyable={false}
                  />
                )}
              </div>
            )
          })}
        </div>
      </CardContent>
    </Card>
  )
}
