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
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { StaticDataTable } from '@/components/data-table'
import {
  sideDrawerContentClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { formatQuota, formatTimestampToDate } from '@/lib/format'

import { getCouponRecords } from '../api'
import { couponRemaining } from '../lib'
import type { Coupon } from '../types'

const PAGE_SIZE = 20

interface CouponRecordsDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  coupon: Coupon | null
}

export function CouponRecordsDialog({
  open,
  onOpenChange,
  coupon,
}: CouponRecordsDialogProps) {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)

  useEffect(() => {
    if (open) setPage(1)
  }, [open, coupon?.id])

  const { data, isLoading } = useQuery({
    queryKey: ['coupon-records', coupon?.id, page],
    queryFn: async () => {
      const result = await getCouponRecords(coupon?.id ?? 0, {
        p: page,
        page_size: PAGE_SIZE,
      })
      if (!result.success) {
        return { items: [], total: 0 }
      }
      return {
        items: result.data?.items ?? [],
        total: result.data?.total ?? 0,
      }
    },
    enabled: open && !!coupon?.id,
    placeholderData: (previousData) => previousData,
  })

  const records = data?.items ?? []
  const total = data?.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className={sideDrawerContentClassName('sm:max-w-2xl')}>
        <SheetHeader className={sideDrawerHeaderClassName()}>
          <SheetTitle>{t('Deduction Records')}</SheetTitle>
          <SheetDescription>
            {coupon
              ? t('Coupon #{{id}} · Balance {{balance}} / {{total}}', {
                  id: coupon.id,
                  balance: formatQuota(couponRemaining(coupon)),
                  total: formatQuota(coupon.amount_total),
                })
              : ''}
          </SheetDescription>
        </SheetHeader>

        <div className={sideDrawerFormClassName()}>
          <StaticDataTable
            data={isLoading ? [] : records}
            getRowKey={(record) => record.id}
            emptyClassName={isLoading ? 'py-8' : 'text-muted-foreground py-8'}
            emptyContent={
              isLoading ? t('Loading...') : t('No deduction records')
            }
            columns={[
              {
                id: 'request_id',
                header: t('Request ID'),
                cell: (record) => (
                  <span
                    className='block max-w-[180px] truncate font-mono text-xs'
                    title={record.request_id}
                  >
                    {record.request_id || '-'}
                  </span>
                ),
              },
              {
                id: 'pre_consumed',
                header: t('Pre-consumed'),
                cell: (record) => (
                  <span className='font-mono text-sm'>
                    {formatQuota(record.pre_consumed)}
                  </span>
                ),
              },
              {
                id: 'post_delta',
                header: t('Settlement Delta'),
                cell: (record) => (
                  <span className='font-mono text-sm'>
                    {record.post_delta > 0 ? '+' : ''}
                    {formatQuota(record.post_delta)}
                  </span>
                ),
              },
              {
                id: 'status',
                header: t('Status'),
                cell: (record) => (
                  <StatusBadge
                    label={
                      record.status === 'refunded'
                        ? t('Refunded')
                        : t('Consumed')
                    }
                    variant={
                      record.status === 'refunded' ? 'neutral' : 'success'
                    }
                    copyable={false}
                  />
                ),
              },
              {
                id: 'created_at',
                header: t('Created'),
                cell: (record) => (
                  <span className='font-mono text-xs'>
                    {formatTimestampToDate(record.created_at)}
                  </span>
                ),
              },
            ]}
          />

          {total > PAGE_SIZE && (
            <div className='flex items-center justify-end gap-2'>
              <span className='text-muted-foreground text-sm'>
                {t('Page {{page}} of {{total}}', {
                  page,
                  total: totalPages,
                })}
              </span>
              <Button
                variant='outline'
                size='icon-sm'
                disabled={page <= 1}
                onClick={() => setPage((prev) => prev - 1)}
                aria-label={t('Previous page')}
              >
                <ChevronLeft size={16} />
              </Button>
              <Button
                variant='outline'
                size='icon-sm'
                disabled={page >= totalPages}
                onClick={() => setPage((prev) => prev + 1)}
                aria-label={t('Next page')}
              >
                <ChevronRight size={16} />
              </Button>
            </div>
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}
