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
import { Archive, Calculator, History, Plus } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { formatQuotaWithCurrency } from '@/lib/currency'

import { getChannelDiscountCreditStatus, getChannelDiscounts } from '../api'
import { shouldToastQueryError } from '../lib'
import type { ChannelDiscountView } from '../types'
import { ChannelCreditRecords } from './channel-credit-records'
import { ChannelDiscountDeleteDialog } from './channel-discount-delete-dialog'
import { ChannelDiscountDialog } from './channel-discount-dialog'
import { RecalcHistoryDialog } from './recalc-history-dialog'
import { RecalcProgress } from './recalc-progress'
import { RecalculateDialog } from './recalculate-dialog'
import { UpstreamArchiveDialog } from './upstream-archive-dialog'

const CREDIT_POLL_INTERVAL_MS = 5000

// 渠道优惠统一面板：记录清单（未优惠时间窗口 + 可选优惠金额）+ 渠道余额
// 实时汇总（总额 B / 累计应收 / 已抵扣 / 剩余 = max(0, B − 累计应收)，5s 轮询）。
// 余额按日志 id 升序统一抵扣渠道应收，不分摊到单条记录、不过期。
// 轮询出错（如后端未部署返回 404）立即停止并只提示一次，绝不循环刷屏。
export function ChannelCreditPanel(props: { channelId: number }) {
  const { t } = useTranslation()
  const [adding, setAdding] = useState(false)
  const [editing, setEditing] = useState<ChannelDiscountView | null>(null)
  const [deleting, setDeleting] = useState<ChannelDiscountView | null>(null)
  const [recalcOpen, setRecalcOpen] = useState(false)
  const [historyOpen, setHistoryOpen] = useState(false)
  const [archiveOpen, setArchiveOpen] = useState(false)
  const creditErroredRef = useRef(false)

  const { data, isLoading } = useQuery({
    queryKey: ['channel-discounts', props.channelId],
    queryFn: async () => {
      const result = await getChannelDiscounts(props.channelId)
      if (!result.success || !result.data) {
        throw new Error(result.message || t('Failed to load channel offers'))
      }
      return result.data
    },
    retry: false,
  })

  // 剩余额度实时口径：独立轻量轮询，记录清单不随之重拉。
  // 出错即停（404/网络故障不循环重试），错误只提示一次。
  const { data: liveCredit, error: creditError } = useQuery({
    queryKey: ['channel-discount-credit', props.channelId],
    queryFn: async () => {
      const result = await getChannelDiscountCreditStatus(props.channelId)
      if (!result.success || !result.data) {
        throw new Error(result.message || t('Failed to load credit status'))
      }
      return result.data
    },
    refetchInterval: (query) =>
      query.state.error != null ? false : CREDIT_POLL_INTERVAL_MS,
    retry: false,
  })

  useEffect(() => {
    const nowErrored = creditError != null
    if (shouldToastQueryError(creditErroredRef.current, nowErrored)) {
      toast.error(t('Failed to load credit status'))
    }
    creditErroredRef.current = nowErrored
  }, [creditError, t])

  const credit = liveCredit ?? data?.credit

  return (
    <div className='space-y-3'>
      <div className='flex flex-wrap items-center gap-2'>
        <h3 className='text-sm font-medium'>{t('Channel Offers')}</h3>
        <div className='ml-auto flex flex-wrap items-center gap-1'>
          <Button
            variant='outline'
            size='sm'
            className='h-7 px-2 text-xs'
            onClick={() => setAdding(true)}
          >
            <Plus className='size-3.5' />
            {t('Add Offer')}
          </Button>
          <Button
            variant='outline'
            size='sm'
            className='h-7 px-2 text-xs'
            onClick={() => setRecalcOpen(true)}
          >
            <Calculator className='size-3.5' />
            {t('Recalculate')}
          </Button>
          <Button
            variant='ghost'
            size='sm'
            className='h-7 px-2 text-xs'
            onClick={() => setHistoryOpen(true)}
          >
            <History className='size-3.5' />
            {t('Recalculation History')}
          </Button>
          <Button
            variant='ghost'
            size='sm'
            className='h-7 px-2 text-xs'
            onClick={() => setArchiveOpen(true)}
          >
            <Archive className='size-3.5' />
            {t('Historical Archive')}
          </Button>
        </div>
      </div>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Requests inside a no-discount window are receivable at 100% of the official price; other requests use the channel purchase discount. Offer amounts accumulate into a credit balance deducted from receivables in log order; the balance never expires.'
        )}
      </p>
      {credit && (
        <div className='grid grid-cols-2 gap-2 sm:grid-cols-4'>
          <div className='rounded-lg border p-2'>
            <p className='text-muted-foreground text-xs'>
              {t('Total Offer Amount')}
            </p>
            <p className='font-mono text-sm'>
              {formatQuotaWithCurrency(credit.total_quota)}
            </p>
          </div>
          <div className='rounded-lg border p-2'>
            <p className='text-muted-foreground text-xs'>
              {t('Cumulative Receivable')}
            </p>
            <p className='font-mono text-sm'>
              {formatQuotaWithCurrency(credit.receivable_total)}
            </p>
          </div>
          <div className='rounded-lg border p-2'>
            <p className='text-muted-foreground text-xs'>{t('Credit Used')}</p>
            <p className='font-mono text-sm'>
              {formatQuotaWithCurrency(credit.credit_used_total)}
            </p>
          </div>
          <div className='rounded-lg border p-2'>
            <p className='text-muted-foreground text-xs'>
              {t('Remaining Credit')}
            </p>
            <p className='font-mono text-sm'>
              {formatQuotaWithCurrency(credit.remaining_quota)}
            </p>
          </div>
        </div>
      )}
      <RecalcProgress channelId={props.channelId} />
      {isLoading ? (
        <p className='text-muted-foreground text-xs'>{t('Loading...')}</p>
      ) : (
        <ChannelCreditRecords
          records={data?.records ?? []}
          onEdit={setEditing}
          onDelete={setDeleting}
        />
      )}

      <ChannelDiscountDialog
        channelId={props.channelId}
        record={editing}
        open={adding || editing !== null}
        onOpenChange={(open) => {
          if (!open) {
            setAdding(false)
            setEditing(null)
          }
        }}
      />
      {deleting && (
        <ChannelDiscountDeleteDialog
          record={deleting}
          open={deleting !== null}
          onOpenChange={(open) => {
            if (!open) setDeleting(null)
          }}
        />
      )}
      <RecalculateDialog
        channelId={props.channelId}
        open={recalcOpen}
        onOpenChange={setRecalcOpen}
      />
      <RecalcHistoryDialog
        channelId={props.channelId}
        open={historyOpen}
        onOpenChange={setHistoryOpen}
      />
      <UpstreamArchiveDialog
        channelId={props.channelId}
        open={archiveOpen}
        onOpenChange={setArchiveOpen}
      />
    </div>
  )
}
