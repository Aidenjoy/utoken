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
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { formatTimestamp } from '@/lib/format'

import { getChannelTopups } from '../api'
import { TOPUP_AMOUNT_FORMAT } from '../lib'
import type { ChannelTopup } from '../types'
import { ChannelTopupDeleteDialog } from './channel-topup-delete-dialog'
import { ChannelTopupFormDialog } from './channel-topup-form-dialog'

// 单渠道上游充值记录弹窗：逐条平铺（充值时间倒序）+ 渠道累计金额与笔数，
// 行内可编辑 / 删除，顶部新增。记录仅作档案，不参与任何计费口径。
export function ChannelTopupsDialog(props: {
  channelId: number
  channelName: string
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const [adding, setAdding] = useState(false)
  const [editing, setEditing] = useState<ChannelTopup | null>(null)
  const [deleting, setDeleting] = useState<ChannelTopup | null>(null)

  const { data, isLoading, isError } = useQuery({
    queryKey: ['channel-topups', props.channelId],
    queryFn: async () => {
      const result = await getChannelTopups(props.channelId)
      if (!result.success || !result.data) {
        throw new Error(result.message || t('Failed to load top-up records'))
      }
      return result.data
    },
    enabled: props.open,
    retry: false,
    // 弹窗每次打开都拉最新快照。
    staleTime: 0,
  })

  const records = data?.records ?? []

  // 加载中 / 加载失败 / 空列表三选一（不用嵌套三元）。
  let emptyState: ReactNode = null
  if (isLoading) {
    emptyState = (
      <p className='text-muted-foreground text-xs'>{t('Loading...')}</p>
    )
  } else if (isError) {
    emptyState = (
      <p className='text-destructive text-xs'>
        {t('Failed to load top-up records')}
      </p>
    )
  } else if (records.length === 0) {
    emptyState = (
      <p className='text-muted-foreground text-xs'>
        {t('No top-up records yet')}
      </p>
    )
  }

  return (
    <>
      <Dialog open={props.open} onOpenChange={props.onOpenChange}>
        <DialogContent className='sm:max-w-[640px]'>
          <DialogHeader>
            <DialogTitle>
              {`${t('Top-up Records')} · ${props.channelName}`}
            </DialogTitle>
            <DialogDescription>
              {t(
                'Top-up records are for reference only and are not used in any billing calculation.'
              )}
            </DialogDescription>
          </DialogHeader>
          <div className='space-y-3'>
            <div className='flex flex-wrap items-center gap-x-4 gap-y-2'>
              {data && (
                <div className='text-muted-foreground flex flex-wrap gap-x-4 text-xs'>
                  <span>
                    {t('Total Top-ups')}:{' '}
                    <span className='font-mono'>
                      {formatQuotaWithCurrency(
                        data.total_quota,
                        TOPUP_AMOUNT_FORMAT
                      )}
                    </span>
                  </span>
                  <span>
                    {t('Top-up Count')}:{' '}
                    <span className='font-mono'>{data.count}</span>
                  </span>
                </div>
              )}
              <Button
                size='sm'
                className='ml-auto h-7 px-2 text-xs'
                onClick={() => setAdding(true)}
              >
                <Plus className='size-3.5' />
                {t('Add Top-up')}
              </Button>
            </div>

            {emptyState}

            {records.length > 0 && (
              <ul className='max-h-[50vh] space-y-2 overflow-y-auto'>
                {records.map((record) => (
                  <li key={record.id} className='rounded-lg border p-3 text-sm'>
                    <div className='flex flex-wrap items-center gap-2'>
                      <span className='font-mono'>
                        {formatQuotaWithCurrency(
                          record.amount_quota,
                          TOPUP_AMOUNT_FORMAT
                        )}
                      </span>
                      <span className='text-muted-foreground text-xs'>
                        {formatTimestamp(record.topped_up_at)}
                      </span>
                      {record.operator_name !== '' && (
                        <span className='text-muted-foreground text-xs'>
                          {record.operator_name}
                        </span>
                      )}
                      <div className='ml-auto flex items-center gap-1'>
                        <Button
                          variant='ghost'
                          size='sm'
                          className='h-7 px-2 text-xs'
                          onClick={() => setEditing(record)}
                        >
                          <Pencil className='size-3.5' />
                          {t('Edit')}
                        </Button>
                        <Button
                          variant='ghost'
                          size='sm'
                          className='text-destructive h-7 px-2 text-xs'
                          onClick={() => setDeleting(record)}
                        >
                          <Trash2 className='size-3.5' />
                          {t('Delete')}
                        </Button>
                      </div>
                    </div>
                    {record.note !== '' && (
                      <p className='text-muted-foreground mt-1 text-xs whitespace-pre-wrap'>
                        {record.note}
                      </p>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </div>
          <DialogFooter>
            <Button variant='outline' onClick={() => props.onOpenChange(false)}>
              {t('Close')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ChannelTopupFormDialog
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
        <ChannelTopupDeleteDialog
          record={deleting}
          open={deleting !== null}
          onOpenChange={(open) => {
            if (!open) setDeleting(null)
          }}
        />
      )}
    </>
  )
}
