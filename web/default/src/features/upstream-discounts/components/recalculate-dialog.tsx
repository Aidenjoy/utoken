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
import { useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

import { recalculateUpstreamCost } from '../api'
import { datetimeLocalToTimestamp } from '../lib'

// 重新计算数据：按新口径重算历史日志的上游实付快照——落在测试计划/补录
// 优惠窗口内的行记 0，窗口外按渠道当前折扣重算（只改上游成本口径，不动
// 下游计费与日志原始内容）。后端分批限流，单次触达上限返回 has_more + 游标，
// 这里带 after_id 自动续跑直至扫完；可随时停止，重跑幂等。

interface RecalcProgress {
  processed: number
  updated: number
  tasksUpdated: number
  statsUpdated: number
}

export function RecalculateDialog({
  channelId,
  open,
  onOpenChange,
}: {
  channelId: number
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [startAt, setStartAt] = useState('')
  const [endAt, setEndAt] = useState('')
  const [running, setRunning] = useState(false)
  const [progress, setProgress] = useState<RecalcProgress | null>(null)
  const stopRequested = useRef(false)

  const startTs = datetimeLocalToTimestamp(startAt)
  const endTs = datetimeLocalToTimestamp(endAt)
  const rangeValid = startTs === 0 || endTs === 0 || endTs >= startTs

  const openWithDefaults = (next: boolean) => {
    if (!next && running) return // 运行中不允许直接关闭，先停止
    if (next) {
      setStartAt('')
      setEndAt('')
      setProgress(null)
      stopRequested.current = false
    }
    onOpenChange(next)
  }

  const run = async () => {
    if (running || !rangeValid) return
    setRunning(true)
    stopRequested.current = false
    const totals: RecalcProgress = {
      processed: 0,
      updated: 0,
      tasksUpdated: 0,
      statsUpdated: 0,
    }
    setProgress({ ...totals })
    let cursor = 0
    let stopped = false
    try {
      for (;;) {
        const result = await recalculateUpstreamCost({
          channel_id: channelId,
          start_at: startTs,
          end_at: endTs,
          after_id: cursor,
        })
        if (!result.success || !result.data) {
          toast.error(result.message || t('Failed to recalculate'))
          return
        }
        totals.processed += result.data.processed
        totals.updated += result.data.updated
        totals.tasksUpdated += result.data.tasks_updated
        totals.statsUpdated += result.data.stats_updated
        setProgress({ ...totals })
        if (!result.data.has_more) break
        cursor = result.data.last_id
        if (stopRequested.current) {
          stopped = true
          break
        }
      }
      if (stopped) {
        toast.info(t('Recalculation stopped'))
      } else {
        toast.success(t('Recalculation finished'))
      }
      void queryClient.invalidateQueries({ queryKey: ['logs'] })
      void queryClient.invalidateQueries({ queryKey: ['usage-logs-stats'] })
    } catch (e: unknown) {
      toast.error(e instanceof Error ? e.message : t('Failed to recalculate'))
    } finally {
      setRunning(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={openWithDefaults}>
      <DialogContent className='sm:max-w-[460px]'>
        <DialogHeader>
          <DialogTitle>{t('Recalculate Data')}</DialogTitle>
          <DialogDescription>
            {t(
              'Recalculate upstream cost snapshots in usage and task logs: rows inside trial or retro credit windows become 0, other rows use the current channel discounts. Only upstream cost fields change; user billing amounts and raw log content are never touched.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='space-y-4'>
          <div className='grid grid-cols-2 gap-2'>
            <div className='space-y-2'>
              <Label htmlFor='recalc-start'>{t('Start At')}</Label>
              <Input
                id='recalc-start'
                type='datetime-local'
                value={startAt}
                disabled={running}
                onChange={(e) => setStartAt(e.target.value)}
              />
            </div>
            <div className='space-y-2'>
              <Label htmlFor='recalc-end'>{t('End At')}</Label>
              <Input
                id='recalc-end'
                type='datetime-local'
                value={endAt}
                disabled={running}
                onChange={(e) => setEndAt(e.target.value)}
              />
            </div>
          </div>
          <p className='text-muted-foreground text-xs'>
            {t('Leave empty to cover all history')}
          </p>
          {!rangeValid && (
            <p className='text-destructive text-xs'>
              {t('End time must not be earlier than start time')}
            </p>
          )}
          {progress && (
            <div className='text-muted-foreground grid grid-cols-2 gap-x-4 gap-y-1 rounded-lg border p-3 text-xs'>
              <span>
                {t('Processed')}: {progress.processed}
              </span>
              <span>
                {t('Logs Updated')}: {progress.updated}
              </span>
              <span>
                {t('Tasks Updated')}: {progress.tasksUpdated}
              </span>
              <span>
                {t('Stats Updated')}: {progress.statsUpdated}
              </span>
            </div>
          )}
        </div>
        <DialogFooter>
          <Button
            variant='outline'
            onClick={() => onOpenChange(false)}
            disabled={running}
          >
            {t('Cancel')}
          </Button>
          {running ? (
            <Button
              variant='destructive'
              onClick={() => {
                stopRequested.current = true
              }}
            >
              {t('Stop')}
            </Button>
          ) : (
            <Button onClick={() => void run()} disabled={!rangeValid}>
              {t('Start Recalculation')}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
