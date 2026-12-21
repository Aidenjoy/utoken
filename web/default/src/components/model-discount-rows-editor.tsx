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
import { Search, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'

import {
  MAX_PERCENT,
  MIN_PERCENT,
  type DiscountRow,
} from './model-discount-rows'

const PERCENT_STEP = 0.1
const RATIO_PRECISION = 10000

export interface ModelDiscountRowsEditorProps {
  rows: DiscountRow[]
  onRowsChange: (rows: DiscountRow[]) => void
  isLoading?: boolean
  emptyTitle: string
  emptyDescription?: string
  className?: string
  /** 锁定全部行输入与删除（如上游折扣勾选「无折扣」时按原价整表提交） */
  disabled?: boolean
  /** 展示行尾「分时计价」勾选列（仅上游折扣页启用）；锁表时勾选一并锁定但保留已存值 */
  showOffpeak?: boolean
}

/**
 * 按模型折扣行编辑器：用户折扣、折扣模板、企业折扣共用同一套输入、校验与展示口径。
 * 模型名是固定 label 而非可选控件——一行恒对应一个模型，避免误点后整行折扣串到别的模型。
 */
export function ModelDiscountRowsEditor(props: ModelDiscountRowsEditorProps) {
  const { t } = useTranslation()
  const [search, setSearch] = useState('')

  const updateRow = (id: string, patch: Partial<DiscountRow>) => {
    props.onRowsChange(
      props.rows.map((row) => (row.id === id ? { ...row, ...patch } : row))
    )
  }

  if (props.isLoading) {
    return (
      <div className='text-muted-foreground py-8 text-center text-sm'>
        {t('Loading...')}
      </div>
    )
  }

  if (props.rows.length === 0) {
    return (
      <div className='border-border/60 bg-muted/20 text-muted-foreground rounded-md border border-dashed py-8 text-center text-sm'>
        {props.emptyTitle}
        {props.emptyDescription && (
          <div className='mt-1 text-xs'>{props.emptyDescription}</div>
        )}
      </div>
    )
  }

  // 搜索只影响展示，被过滤掉的行仍按当前值提交，避免“搜索后保存丢折扣”
  const keyword = search.trim().toLowerCase()
  const visibleRows = keyword
    ? props.rows.filter((row) => row.model.toLowerCase().includes(keyword))
    : props.rows

  return (
    <div className={props.className}>
      <div className='relative mb-2'>
        <Search
          size={16}
          className='text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 -translate-y-1/2'
        />
        <Input
          value={search}
          onChange={(event) => setSearch(event.target.value)}
          placeholder={t('Search models...')}
          className='pl-8'
          aria-label={t('Search models...')}
        />
      </div>
      <div className='text-muted-foreground mb-2 hidden items-center gap-2 px-1 text-xs sm:flex'>
        <span className='flex-1'>{t('Model name')}</span>
        <span className='w-28 text-right'>{t('Discount (%)')}</span>
        <span className='w-16 text-right'>{t('Multiplier')}</span>
        {props.showOffpeak && (
          <span className='w-28'>{t('Time-of-use pricing')}</span>
        )}
        <span className='w-8' />
      </div>
      {visibleRows.length === 0 ? (
        <div className='text-muted-foreground py-6 text-center text-sm'>
          {t('No matching model')}
        </div>
      ) : (
        <div className='max-h-[320px] space-y-2 overflow-y-auto pr-1'>
          {visibleRows.map((row) => {
            const percent = Number.parseFloat(row.percent)
            const ratio = Number.isFinite(percent) ? percent / 100 : null
            const isValidPercent = ratio != null && ratio > 0 && ratio <= 1
            // 通配行不对应任何单个在线模型，只能整行删除；在线模型行恒保留
            const isWildcard = row.model.endsWith('*')
            return (
              <div
                key={row.id}
                className='grid grid-cols-[1fr_auto] items-center gap-2 sm:flex'
              >
                <div className='col-span-2 sm:flex-1'>
                  <span className='block font-mono text-sm break-all'>
                    {row.model}
                  </span>
                </div>
                <div className='flex items-center gap-1 sm:w-28'>
                  <Input
                    type='number'
                    min={MIN_PERCENT}
                    max={MAX_PERCENT}
                    step={PERCENT_STEP}
                    value={row.percent}
                    disabled={props.disabled}
                    onChange={(event) =>
                      updateRow(row.id, { percent: event.target.value })
                    }
                    className='text-right font-mono'
                    aria-label={t('Discount (%)')}
                  />
                  <span className='text-muted-foreground text-sm'>%</span>
                </div>
                {props.showOffpeak && (
                  <label className='flex cursor-pointer items-center gap-1.5 select-none sm:w-28'>
                    <Checkbox
                      checked={row.offpeak === true}
                      disabled={props.disabled}
                      onCheckedChange={(v) =>
                        updateRow(row.id, { offpeak: v === true })
                      }
                      aria-label={t('Time-of-use pricing')}
                    />
                    <span className='text-xs leading-tight'>
                      {t('Time-of-use pricing')}
                      {row.offpeak === true && (
                        <span className='text-muted-foreground block text-[10px]'>
                          {t('Off-peak ×50%')}
                        </span>
                      )}
                    </span>
                  </label>
                )}
                <div className='flex items-center justify-end gap-2'>
                  <span className='text-muted-foreground w-16 text-right font-mono text-xs tabular-nums'>
                    {isValidPercent
                      ? `×${Math.round(ratio * RATIO_PRECISION) / RATIO_PRECISION}`
                      : '-'}
                  </span>
                  {isWildcard ? (
                    <Button
                      type='button'
                      variant='ghost'
                      size='icon-sm'
                      disabled={props.disabled}
                      className='text-destructive hover:text-destructive shrink-0'
                      onClick={() =>
                        props.onRowsChange(
                          props.rows.filter((item) => item.id !== row.id)
                        )
                      }
                      aria-label={t('Delete')}
                    >
                      <Trash2 size={16} />
                    </Button>
                  ) : (
                    <span className='w-8 shrink-0' />
                  )}
                </div>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
