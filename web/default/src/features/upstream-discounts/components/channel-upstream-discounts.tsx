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
  MAX_PERCENT,
  validateDiscountRows,
  type DiscountRow,
} from '@/components/model-discount-rows'
import { ModelDiscountRowsEditor } from '@/components/model-discount-rows-editor'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'

import { getUpstreamDiscounts, saveUpstreamDiscounts } from '../api'

const route = getRouteApi('/_authenticated/upstream-discounts/$channelId')

const BULK_PERCENTS = [95, 90, 85, 80, 50]

// 单渠道进货折扣编辑：行清单 = 渠道在线模型 ∪ 已配置折扣键；未勾选「无折扣」时
// 停在 100% 的行不提交（缺失键 = 未配置折扣 = 日志不记录上游金额）；勾选「无折扣」
// 则整表按全价 1.0 提交，渠道算「已配置」且按原价记录上游成本。保存后后端广播
// 渠道缓存失效，计费热路径立即使用新折扣。
export function ChannelUpstreamDiscounts() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { channelId } = route.useParams()
  const id = Number(channelId)
  const validId = Number.isInteger(id) && id > 0

  const [rows, setRows] = useState<DiscountRow[]>([])
  const [noDiscount, setNoDiscount] = useState(false)
  const rowsBeforeNoDiscountRef = useRef<DiscountRow[] | null>(null)
  const [isSubmitting, setIsSubmitting] = useState(false)
  const initializedRef = useRef(false)

  const { data, isLoading } = useQuery({
    queryKey: ['upstream-discounts', id],
    queryFn: async () => {
      const result = await getUpstreamDiscounts(id)
      if (!result.success || !result.data) {
        throw new Error(
          result.message || t('Failed to load upstream discounts')
        )
      }
      return result.data
    },
    enabled: validId,
    retry: false,
  })

  useEffect(() => {
    if (initializedRef.current || !data) return
    initializedRef.current = true
    setRows(buildDiscountRows(data.models, data.discounts))
    // 已存记录全为全价 1.0 = 显式「无折扣」配置，回显勾选。
    setNoDiscount(isNoDiscountMap(data.discounts))
  }, [data])

  const toggleNoDiscount = (checked: boolean) => {
    setNoDiscount(checked)
    if (checked) {
      // 锁定前快照行值，取消勾选时恢复，避免误勾丢已编辑的折扣。
      rowsBeforeNoDiscountRef.current = rows
      setRows((prev) =>
        prev.map((row) => ({ ...row, percent: String(MAX_PERCENT) }))
      )
    } else if (rowsBeforeNoDiscountRef.current) {
      setRows(rowsBeforeNoDiscountRef.current)
      rowsBeforeNoDiscountRef.current = null
    }
  }

  const validationError = validateDiscountRows(rows, t)
  const canSave =
    initializedRef.current && validationError === '' && !isSubmitting

  const submit = async () => {
    if (!canSave) return
    setIsSubmitting(true)
    try {
      // 勾选「无折扣」：整表按全价 1.0 提交（后端 (0,1] 校验接受 1.0），
      // 渠道从此算「已配置」，计费按官方价 100% 快照上游成本。
      const discounts = noDiscount
        ? Object.fromEntries(rows.map((row) => [row.model.trim(), 1]))
        : discountRowsToMap(rows)
      const result = await saveUpstreamDiscounts(id, discounts)
      if (!result.success) {
        toast.error(result.message || t('Failed to save upstream discounts'))
        return
      }
      toast.success(t('Upstream discounts saved'))
      void queryClient.invalidateQueries({
        queryKey: ['upstream-discounts', id],
      })
      // 列表页的「已配置/未配置」标签依赖 status 集合，保存/清空后同步失效。
      void queryClient.invalidateQueries({
        queryKey: ['upstream-discounts-status'],
      })
    } catch (e: unknown) {
      toast.error(
        e instanceof Error ? e.message : t('Failed to save upstream discounts')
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
          {t('Upstream Discounts')}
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
          ? `${t('Upstream Discounts')} · ${data.channel_name}`
          : t('Upstream Discounts')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Actions>{backToList}</SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='max-w-3xl space-y-4'>
          {!noDiscount && (
            <p className='text-muted-foreground text-xs'>
              {t(
                'Purchase price = official model price × upstream discount. Rows left at 100% are not stored and no upstream cost is recorded for them.'
              )}
            </p>
          )}

          <ModelDiscountRowsEditor
            rows={rows}
            onRowsChange={setRows}
            isLoading={isLoading}
            disabled={noDiscount}
            emptyTitle={t('No models on this channel')}
          />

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
                  disabled={noDiscount}
                  className='h-7 px-2 font-mono text-xs'
                  onClick={() =>
                    setRows((prev) =>
                      prev.map((row) => ({ ...row, percent: String(percent) }))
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
                disabled={noDiscount}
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
              onCheckedChange={(v) => toggleNoDiscount(v === true)}
              className='mt-0.5'
            />
            <span>
              {t('No discount (100% list price)')}
              <span className='text-muted-foreground block text-xs'>
                {t(
                  'Mark this channel as configured with no discount: upstream cost is recorded at 100% of the official price.'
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
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
