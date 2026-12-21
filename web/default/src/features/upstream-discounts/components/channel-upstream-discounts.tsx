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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { ArrowLeft } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout'
import {
  buildDiscountRows,
  discountRowsToMap,
  isNoDiscountMap,
  isTrialDiscountMap,
  MAX_PERCENT,
  validateDiscountRows,
  type DiscountRow,
} from '@/components/model-discount-rows'
import { ModelDiscountRowsEditor } from '@/components/model-discount-rows-editor'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'

import {
  getUpstreamDiscounts,
  getUpstreamHolidays,
  saveUpstreamDiscounts,
} from '../api'
import { ChannelCreditPanel } from './channel-credit-panel'

const route = getRouteApi('/_authenticated/upstream-discounts/$channelId')

const BULK_PERCENTS = [95, 90, 85, 80, 50]

// 当前北京年份（UTC+8）：节假日未配置提示按忙闲判定的时区口径取年。
function beijingYear(): number {
  return new Date(Date.now() + 8 * 3600 * 1000).getUTCFullYear()
}

// 单渠道折扣页：上方「渠道优惠」统一面板（未优惠时间窗口 + 优惠金额余额），
// 下方进货折扣编辑。行清单 = 渠道在线模型 ∪ 已配置折扣键；未勾选任何开关时
// 停在 100% 的行不提交（缺失键 = 未配置折扣 = 日志不记录渠道金额）。
// 「无折扣」整表按全价 1.0 提交（已配置，按原价记渠道应收）；「测试渠道」整表按
// 0 提交（已配置，渠道应收 0，下游计费不变），两开关互斥。保存后后端广播渠道
// 缓存失效，计费热路径立即使用新折扣。
export function ChannelUpstreamDiscounts() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { channelId } = route.useParams()
  const id = Number(channelId)
  const validId = Number.isInteger(id) && id > 0

  const [rows, setRows] = useState<DiscountRow[]>([])
  const [noDiscount, setNoDiscount] = useState(false)
  const [trialChannel, setTrialChannel] = useState(false)
  const rowsBeforeLockRef = useRef<DiscountRow[] | null>(null)
  const [isSubmitting, setIsSubmitting] = useState(false)
  const initializedRef = useRef(false)

  const { data, isLoading } = useQuery({
    queryKey: ['upstream-discounts', id],
    queryFn: async () => {
      const result = await getUpstreamDiscounts(id)
      if (!result.success || !result.data) {
        throw new Error(result.message || t('Failed to load channel discounts'))
      }
      return result.data
    },
    enabled: validId,
    retry: false,
  })

  useEffect(() => {
    if (initializedRef.current || !data) return
    initializedRef.current = true
    // 已存记录全为全价 1.0 = 显式「无折扣」；全为 0 = 显式「测试渠道」。
    const trial = isTrialDiscountMap(data.discounts)
    setNoDiscount(isNoDiscountMap(data.discounts))
    setTrialChannel(trial)
    const built = buildDiscountRows(data.models, data.discounts)
    const offpeakSet = new Set(data.offpeak_models ?? [])
    // buildDiscountRows 把 0 显示为原价 100，测试渠道回显需强制 0%。
    setRows(
      built.map((row) => ({
        ...row,
        percent: trial ? '0' : row.percent,
        offpeak: offpeakSet.has(row.model),
      }))
    )
  }, [data])

  // 节假日日历：已勾选分时的渠道若当年未配置，提示按纯周一~五判定。
  const { data: holidayData } = useQuery({
    queryKey: ['upstream-holidays'],
    queryFn: async () => {
      const result = await getUpstreamHolidays()
      if (!result.success || !result.data) {
        throw new Error(result.message || t('Failed to load holiday calendar'))
      }
      return result.data
    },
    enabled: validId,
    retry: false,
  })
  const hasOffpeak = rows.some((row) => row.offpeak === true)
  const year = beijingYear()
  const holidayMissing =
    hasOffpeak &&
    holidayData != null &&
    holidayData.calendar[String(year)] == null

  // 无折扣/测试渠道互斥锁定：勾选时快照行值并整表置 100%/0%，
  // 取消勾选恢复快照，避免误勾丢已编辑的折扣。
  const applyLock = (lock: 'none' | 'noDiscount' | 'trial') => {
    if (lock !== 'none' && rowsBeforeLockRef.current === null) {
      rowsBeforeLockRef.current = rows
    }
    setNoDiscount(lock === 'noDiscount')
    setTrialChannel(lock === 'trial')
    if (lock === 'none') {
      if (rowsBeforeLockRef.current) {
        setRows(rowsBeforeLockRef.current)
        rowsBeforeLockRef.current = null
      } else if (trialChannel) {
        // 回显的测试渠道（无会话内快照）取消勾选：0% 低于行校验下限，
        // 恢复原价 100% 默认，避免卡在不可保存状态。
        setRows((prev) =>
          prev.map((row) => ({ ...row, percent: String(MAX_PERCENT) }))
        )
      }
      return
    }
    const percent = lock === 'trial' ? '0' : String(MAX_PERCENT)
    setRows((prev) => prev.map((row) => ({ ...row, percent })))
  }

  // 测试渠道行恒 0%，低于行校验下限是预期语义，跳过逐行校验。
  const validationError = trialChannel ? '' : validateDiscountRows(rows, t)
  const canSave =
    initializedRef.current && validationError === '' && !isSubmitting

  const submit = async () => {
    if (!canSave) return
    setIsSubmitting(true)
    try {
      // 勾选「无折扣」整表按全价 1.0 提交；勾选「测试渠道」整表按 0 提交
      // （后端 [0,1] 校验接受两端），渠道都算「已配置」：前者按原价、后者按 0
      // 快照渠道应收，下游计费均不受影响。
      let discounts: Record<string, number>
      if (trialChannel) {
        discounts = Object.fromEntries(rows.map((row) => [row.model.trim(), 0]))
      } else if (noDiscount) {
        discounts = Object.fromEntries(rows.map((row) => [row.model.trim(), 1]))
      } else {
        discounts = discountRowsToMap(rows)
      }
      // 分时勾选随折扣一并提交；锁表（无折扣/测试渠道）时保留已存勾选。
      const offpeakModels = rows
        .filter((row) => row.offpeak === true)
        .map((row) => row.model.trim())
      const result = await saveUpstreamDiscounts(id, discounts, offpeakModels)
      if (!result.success) {
        toast.error(result.message || t('Failed to save channel discounts'))
        return
      }
      toast.success(t('Channel discounts saved'))
      void queryClient.invalidateQueries({
        queryKey: ['upstream-discounts', id],
      })
      // 列表页的「已配置/未配置」标签依赖 status 集合，保存/清空后同步失效。
      void queryClient.invalidateQueries({
        queryKey: ['upstream-discounts-status'],
      })
    } catch (e: unknown) {
      toast.error(
        e instanceof Error ? e.message : t('Failed to save channel discounts')
      )
    } finally {
      setIsSubmitting(false)
    }
  }

  const backToList = (
    <Button
      variant='outline'
      size='sm'
      onClick={() => void navigate({ to: '/upstream-discounts' })}
    >
      <ArrowLeft className='size-4' />
      {t('Back to list')}
    </Button>
  )

  if (!validId) {
    return (
      <SectionPageLayout>
        <SectionPageLayout.Title>
          {t('Channel Discounts')}
        </SectionPageLayout.Title>
        <SectionPageLayout.Actions>{backToList}</SectionPageLayout.Actions>
        <SectionPageLayout.Content>
          <p className='text-muted-foreground text-sm'>
            {t('Channel not found')}
          </p>
        </SectionPageLayout.Content>
      </SectionPageLayout>
    )
  }

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {data
          ? `${t('Channel Discounts')} · ${data.channel_name}`
          : t('Channel Discounts')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Actions>{backToList}</SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='max-w-3xl space-y-4'>
          {data && <ChannelCreditPanel channelId={id} />}

          <div className='space-y-4 border-t pt-4'>
            {!noDiscount && !trialChannel && (
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Purchase price = official model price × channel discount. Rows left at 100% are not stored and no channel cost is recorded for them.'
                )}
              </p>
            )}

            <ModelDiscountRowsEditor
              rows={rows}
              onRowsChange={setRows}
              isLoading={isLoading}
              disabled={noDiscount || trialChannel}
              showOffpeak
              emptyTitle={t('No models on this channel')}
            />

            {hasOffpeak && (
              <p className='text-muted-foreground text-xs'>
                {t(
                  'Time-of-use models are billed at 50% of the peak price during off-peak hours (Beijing time). Peak: weekdays 9:00–12:00 and 14:00–18:00, excluding public holidays; make-up workdays count as weekdays.'
                )}
              </p>
            )}
            {holidayMissing && (
              <p className='text-warning text-xs'>
                {t(
                  'Public holidays for {{year}} are not configured; peak hours are determined by weekdays only. Maintain them in the holiday calendar on the channel discounts list page.',
                  { year }
                )}
              </p>
            )}

            {rows.length > 1 && (
              <div className='flex flex-wrap items-center gap-2'>
                <span className='text-muted-foreground text-xs'>
                  {t('Set all rows to')}
                </span>
                {BULK_PERCENTS.map((percent) => (
                  <Button
                    key={percent}
                    type='button'
                    variant='outline'
                    size='sm'
                    disabled={noDiscount || trialChannel}
                    className='h-7 px-2 font-mono text-xs'
                    onClick={() =>
                      setRows((prev) =>
                        prev.map((row) => ({
                          ...row,
                          percent: String(percent),
                        }))
                      )
                    }
                  >
                    {percent}%
                  </Button>
                ))}
                <Button
                  type='button'
                  variant='ghost'
                  size='sm'
                  disabled={noDiscount || trialChannel}
                  className='h-7 px-2 text-xs'
                  onClick={() =>
                    setRows((prev) =>
                      prev.map((row) => ({
                        ...row,
                        percent: String(MAX_PERCENT),
                      }))
                    )
                  }
                >
                  {t('Reset to list price')}
                </Button>
              </div>
            )}

            <label className='flex cursor-pointer items-start gap-2 text-sm select-none'>
              <Checkbox
                checked={noDiscount}
                disabled={rows.length === 0}
                onCheckedChange={(v) =>
                  applyLock(v === true ? 'noDiscount' : 'none')
                }
                className='mt-0.5'
              />
              <span>
                {t('No discount (100% list price)')}
                <span className='text-muted-foreground block text-xs'>
                  {t(
                    'Mark this channel as configured with no discount: channel receivable is recorded at 100% of the official price.'
                  )}
                </span>
              </span>
            </label>

            <label className='flex cursor-pointer items-start gap-2 text-sm select-none'>
              <Checkbox
                checked={trialChannel}
                disabled={rows.length === 0}
                onCheckedChange={(v) =>
                  applyLock(v === true ? 'trial' : 'none')
                }
                className='mt-0.5'
              />
              <span>
                {t('Test channel (0 channel cost)')}
                <span className='text-muted-foreground block text-xs'>
                  {t(
                    'Mark this channel as a test channel: channel receivable is recorded as 0 and downstream user billing is unchanged.'
                  )}
                </span>
              </span>
            </label>

            {validationError ? (
              <p className='text-destructive text-xs'>{validationError}</p>
            ) : null}

            <div className='flex items-center gap-2'>
              <Button disabled={!canSave} onClick={() => void submit()}>
                {isSubmitting ? t('Saving...') : t('Save')}
              </Button>
            </div>
          </div>
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
