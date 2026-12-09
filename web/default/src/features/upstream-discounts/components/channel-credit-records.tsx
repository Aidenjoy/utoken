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
import { ChevronDown, ChevronRight, Pencil, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { formatTimestamp } from '@/lib/format'

import { formatSignedAmount } from '../lib'
import type { ChannelDiscountView, ChannelDiscountWindowStatus } from '../types'

// 渠道优惠记录列表：两种互斥记录逐条平铺（添加几次就是几行，不合并）——
// 未优惠时间行只展示起止时间，金额行只展示带符号金额（+充值 / -作废）。
// 每行可展开修改链、编辑（追加调整记录）、删除（墓碑留痕，列表不再出现）。
// 剩余额度为渠道级实时口径，在面板汇总区展示（余额按日志顺序统一抵扣，
// 不分摊到单条记录）。

const WINDOW_STATUS_META: Record<
  ChannelDiscountWindowStatus,
  { labelKey: string; variant: 'success' | 'warning' | 'neutral' }
> = {
  none: { labelKey: 'No Window', variant: 'neutral' },
  pending: { labelKey: 'Not Started', variant: 'warning' },
  active: { labelKey: 'In Progress', variant: 'success' },
  ended: { labelKey: 'Ended', variant: 'neutral' },
}

// 迁移来源标签（v2 拆分留痕：retro_*/trial_*/rebate_*，兼容 v1 retro/trial）。
function legacyLabelKey(legacyType: string): string | null {
  if (legacyType.startsWith('trial')) return 'Migrated from trial plan'
  if (legacyType.startsWith('retro')) return 'Migrated from retro entry'
  if (legacyType.startsWith('rebate')) return 'Migrated from rebate'
  return null
}

// 调整链原值/新值是人类可读快照（窗口 / 带符号金额 / 备注 / 删除墓碑），
// 脏 JSON 原样兜底。
function formatDiscountValue(json: string, t: (key: string) => string): string {
  try {
    const value = JSON.parse(json) as {
      start_at?: number
      end_at?: number
      amount_quota?: number
      note?: string
      deleted?: boolean
    }
    if (value.deleted === true) return t('Record Deleted')
    const parts: string[] = []
    if (typeof value.start_at === 'number' && value.start_at > 0) {
      const end =
        typeof value.end_at === 'number' && value.end_at > 0
          ? formatTimestamp(value.end_at)
          : t('Present')
      parts.push(`${formatTimestamp(value.start_at)} ~ ${end}`)
    }
    if (typeof value.amount_quota === 'number' && value.amount_quota !== 0) {
      parts.push(
        formatSignedAmount(value.amount_quota, formatQuotaWithCurrency)
      )
    }
    if (typeof value.note === 'string' && value.note !== '') {
      parts.push(value.note)
    }
    return parts.length > 0 ? parts.join(' / ') : '—'
  } catch {
    return json
  }
}

export function ChannelCreditRecords(props: {
  records: ChannelDiscountView[]
  onEdit: (record: ChannelDiscountView) => void
  onDelete: (record: ChannelDiscountView) => void
}) {
  const { t } = useTranslation()
  const [expandedId, setExpandedId] = useState<number | null>(null)

  if (props.records.length === 0) {
    return <p className='text-muted-foreground text-xs'>{t('No offers yet')}</p>
  }

  return (
    <ul className='space-y-2'>
      {props.records.map((record) => {
        const expanded = expandedId === record.id
        const chain = record.adjustments ?? []
        const isWindow = record.record_type === 'window'
        const legacyLabel = legacyLabelKey(record.legacy_type)
        return (
          <li key={record.id} className='rounded-lg border p-3 text-sm'>
            <div className='flex flex-wrap items-center gap-2'>
              {isWindow ? (
                <>
                  <StatusBadge
                    label={t('No-Discount Time')}
                    variant='info'
                    size='sm'
                    copyable={false}
                  />
                  <StatusBadge
                    label={t(WINDOW_STATUS_META[record.status].labelKey)}
                    variant={WINDOW_STATUS_META[record.status].variant}
                    size='sm'
                    copyable={false}
                  />
                </>
              ) : (
                <StatusBadge
                  label={
                    record.effective_amount_quota >= 0
                      ? t('Recharge')
                      : t('Void / Clawback')
                  }
                  variant={
                    record.effective_amount_quota >= 0 ? 'success' : 'danger'
                  }
                  size='sm'
                  copyable={false}
                />
              )}
              {legacyLabel !== null && (
                <StatusBadge
                  label={t(legacyLabel)}
                  variant='info'
                  size='sm'
                  copyable={false}
                />
              )}
              <span className='text-muted-foreground text-xs'>
                {formatTimestamp(record.created_at)}
              </span>
              {record.operator_name && (
                <span className='text-muted-foreground text-xs'>
                  {record.operator_name}
                </span>
              )}
              <div className='ml-auto flex items-center gap-1'>
                {chain.length > 0 && (
                  <Button
                    variant='ghost'
                    size='sm'
                    className='h-7 px-2 text-xs'
                    onClick={() => setExpandedId(expanded ? null : record.id)}
                  >
                    {expanded ? (
                      <ChevronDown className='size-3.5' />
                    ) : (
                      <ChevronRight className='size-3.5' />
                    )}
                    {t('Adjustment History')} ({chain.length})
                  </Button>
                )}
                <Button
                  variant='ghost'
                  size='sm'
                  className='h-7 px-2 text-xs'
                  onClick={() => props.onEdit(record)}
                >
                  <Pencil className='size-3.5' />
                  {t('Edit')}
                </Button>
                <Button
                  variant='ghost'
                  size='sm'
                  className='text-destructive h-7 px-2 text-xs'
                  onClick={() => props.onDelete(record)}
                >
                  <Trash2 className='size-3.5' />
                  {t('Delete')}
                </Button>
              </div>
            </div>
            <div className='text-muted-foreground mt-1 flex flex-wrap gap-x-4 gap-y-1 text-xs'>
              {isWindow ? (
                <span>
                  {t('No-Discount Window')}:{' '}
                  {`${formatTimestamp(record.effective_start_at)} ~ ${formatTimestamp(record.effective_end_at)}`}
                </span>
              ) : (
                <span className='font-mono'>
                  {formatSignedAmount(
                    record.effective_amount_quota,
                    formatQuotaWithCurrency
                  )}
                </span>
              )}
              {record.effective_note !== '' && (
                <span>
                  {t('Note')}: {record.effective_note}
                </span>
              )}
            </div>
            {expanded && chain.length > 0 && (
              <ul className='mt-2 space-y-1 border-t pt-2'>
                {chain.map((adjustment) => (
                  <li
                    key={adjustment.id}
                    className='text-muted-foreground text-xs'
                  >
                    <span className='font-medium'>
                      {formatTimestamp(adjustment.created_at)}
                    </span>
                    {adjustment.operator_name && (
                      <span> · {adjustment.operator_name}</span>
                    )}
                    <span> · {adjustment.reason}</span>
                    <span className='block font-mono'>
                      {formatDiscountValue(adjustment.old_value, t)} →{' '}
                      {formatDiscountValue(adjustment.new_value, t)}
                    </span>
                  </li>
                ))}
              </ul>
            )}
          </li>
        )
      })}
    </ul>
  )
}
