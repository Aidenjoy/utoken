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
import { Download, Plus, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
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
import {
  NativeSelect,
  NativeSelectOption,
} from '@/components/ui/native-select'

import { getUpstreamHolidays, saveUpstreamHolidays } from '../api'
import type { UpstreamHolidayCalendar } from '../types'

// 节假日日历维护（分时计价用）：按年份维护放假日期（全天空闲）与调休
// 补班日期（周末但按工作日判定高峰）。默认手动录入；「一键导入」从公开
// 数据集 NateScarlet/holiday-cn 拉取当年数据填入编辑器，人工核对后再保存。
// 两列表皆空保存 = 删除该年份配置（回到纯周一~五判定）。

// 当前北京年份（UTC+8），与后端忙闲判定的时区口径一致。
function beijingYear(): number {
  return new Date(Date.now() + 8 * 3600 * 1000).getUTCFullYear()
}

// YYYY-MM-DD 且为真实日历日（new Date 回读比对，拒绝 2026-02-30 之类）。
function isValidDate(value: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false
  const parsed = new Date(`${value}T00:00:00Z`)
  return (
    !Number.isNaN(parsed.getTime()) &&
    parsed.toISOString().slice(0, 10) === value
  )
}

interface HolidayCnDay {
  name: string
  date: string
  isOffDay: boolean
}

// 导入源：jsDelivr CDN 优先、GitHub raw 兜底；15s 超时避免挂死。
async function fetchHolidayCnYear(year: number): Promise<HolidayCnDay[]> {
  const urls = [
    `https://cdn.jsdelivr.net/gh/NateScarlet/holiday-cn@master/${year}.json`,
    `https://raw.githubusercontent.com/NateScarlet/holiday-cn/master/${year}.json`,
  ]
  let lastError: unknown = null
  for (const url of urls) {
    const controller = new AbortController()
    const timer = setTimeout(() => controller.abort(), 15_000)
    try {
      const res = await fetch(url, { signal: controller.signal })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const data = (await res.json()) as { days?: HolidayCnDay[] }
      if (!Array.isArray(data.days)) throw new Error('invalid payload')
      return data.days
    } catch (e: unknown) {
      lastError = e
    } finally {
      clearTimeout(timer)
    }
  }
  throw lastError instanceof Error ? lastError : new Error('fetch failed')
}

// 单组日期列表编辑器：date 输入 + 添加 + 可删除日期芯片。
function DateListEditor(props: {
  id: string
  label: string
  dates: string[]
  onAdd: (date: string) => void
  onRemove: (date: string) => void
  disabled?: boolean
}) {
  const { t } = useTranslation()
  const [input, setInput] = useState('')
  return (
    <div className='space-y-2'>
      <Label htmlFor={props.id}>
        {props.label}
        <span className='text-muted-foreground ml-1 font-mono text-xs'>
          ({props.dates.length})
        </span>
      </Label>
      <div className='flex items-center gap-1.5'>
        <Input
          id={props.id}
          type='date'
          value={input}
          disabled={props.disabled}
          onChange={(e) => setInput(e.target.value)}
          className='font-mono'
        />
        <Button
          type='button'
          variant='outline'
          size='icon'
          disabled={props.disabled || input === ''}
          onClick={() => {
            props.onAdd(input)
            setInput('')
          }}
          aria-label={t('Add')}
        >
          <Plus className='size-4' />
        </Button>
      </div>
      <div className='border-border/60 bg-muted/20 max-h-48 min-h-16 space-y-1 overflow-y-auto rounded-md border p-2'>
        {props.dates.length === 0 ? (
          <p className='text-muted-foreground py-2 text-center text-xs'>
            {t('No dates')}
          </p>
        ) : (
          props.dates.map((date) => (
            <div
              key={date}
              className='bg-background flex items-center justify-between rounded px-2 py-1'
            >
              <span className='font-mono text-xs'>{date}</span>
              <Button
                type='button'
                variant='ghost'
                size='icon-sm'
                disabled={props.disabled}
                className='text-muted-foreground hover:text-destructive size-5'
                onClick={() => props.onRemove(date)}
                aria-label={t('Delete')}
              >
                <X className='size-3' />
              </Button>
            </div>
          ))
        )}
      </div>
    </div>
  )
}

export function UpstreamHolidayDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [year, setYear] = useState(beijingYear())
  const [holidays, setHolidays] = useState<string[]>([])
  const [workdays, setWorkdays] = useState<string[]>([])
  const [error, setError] = useState('')
  const [importing, setImporting] = useState(false)
  const [submitting, setSubmitting] = useState(false)

  const { data, isLoading } = useQuery({
    queryKey: ['upstream-holidays'],
    queryFn: async () => {
      const result = await getUpstreamHolidays()
      if (!result.success || !result.data) {
        throw new Error(result.message || t('Failed to load holiday calendar'))
      }
      return result.data
    },
    enabled: props.open,
    retry: false,
  })
  const calendar: UpstreamHolidayCalendar = data?.calendar ?? {}

  const echoYear = (target: number, source: UpstreamHolidayCalendar) => {
    const entry = source[String(target)]
    setHolidays(entry?.holidays ?? [])
    setWorkdays(entry?.workdays ?? [])
    setError('')
  }

  // 受控打开由父组件翻转 open 触发，回显必须在 open 置真的 effect 里完成；
  // 每次打开只回显一次，避免查询刷新覆盖用户未保存的编辑。
  const echoedRef = useRef(false)
  useEffect(() => {
    if (!props.open) {
      echoedRef.current = false
      return
    }
    if (echoedRef.current || !data) return
    echoedRef.current = true
    const current = beijingYear()
    setYear(current)
    echoYear(current, data.calendar ?? {})
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [props.open, data])

  const yearOptions = (() => {
    const current = beijingYear()
    const years = new Set<number>()
    for (let y = current - 2; y <= current + 2; y += 1) years.add(y)
    for (const key of Object.keys(calendar)) {
      const parsed = Number.parseInt(key, 10)
      if (Number.isInteger(parsed)) years.add(parsed)
    }
    return [...years].sort((a, b) => a - b)
  })()

  const addDate = (kind: 'holidays' | 'workdays', raw: string) => {
    const date = raw.trim()
    if (!isValidDate(date)) {
      setError(t('Invalid date format (YYYY-MM-DD)'))
      return
    }
    if (Number(date.slice(0, 4)) !== year) {
      setError(t('Date {{date}} does not belong to {{year}}', { date, year }))
      return
    }
    const own = kind === 'holidays' ? holidays : workdays
    const other = kind === 'holidays' ? workdays : holidays
    if (own.includes(date)) {
      setError(t('Date {{date}} is already in the list', { date }))
      return
    }
    if (other.includes(date)) {
      setError(
        t('Date {{date}} cannot be both a holiday and a make-up workday', {
          date,
        })
      )
      return
    }
    const next = [...own, date].sort()
    if (kind === 'holidays') setHolidays(next)
    else setWorkdays(next)
    setError('')
  }

  const removeDate = (kind: 'holidays' | 'workdays', date: string) => {
    if (kind === 'holidays') {
      setHolidays((prev) => prev.filter((d) => d !== date))
    } else {
      setWorkdays((prev) => prev.filter((d) => d !== date))
    }
    setError('')
  }

  // 一键导入：填入编辑器供人工核对，不直接保存；网络失败不影响手动录入。
  const importYear = async () => {
    setImporting(true)
    try {
      const days = await fetchHolidayCnYear(year)
      const importedHolidays = new Set<string>()
      const importedWorkdays = new Set<string>()
      for (const day of days) {
        if (typeof day.date !== 'string' || !isValidDate(day.date)) continue
        if (Number(day.date.slice(0, 4)) !== year) continue
        if (day.isOffDay) importedHolidays.add(day.date)
        else importedWorkdays.add(day.date)
      }
      setHolidays([...importedHolidays].sort())
      setWorkdays([...importedWorkdays].sort())
      setError('')
      toast.success(
        t(
          'Imported {{holidays}} holidays and {{workdays}} make-up workdays for {{year}}. Review and save.',
          {
            holidays: importedHolidays.size,
            workdays: importedWorkdays.size,
            year,
          }
        )
      )
    } catch {
      toast.error(
        t('Failed to import holiday data; you can enter dates manually.')
      )
    } finally {
      setImporting(false)
    }
  }

  const yearConfigured = calendar[String(year)] != null
  const bothEmpty = holidays.length === 0 && workdays.length === 0
  const canSave = !submitting && !importing && !isLoading

  const submit = async () => {
    if (!canSave) return
    setSubmitting(true)
    try {
      const result = await saveUpstreamHolidays({ year, holidays, workdays })
      if (!result.success) {
        toast.error(result.message || t('Failed to save holiday calendar'))
        return
      }
      toast.success(t('Holiday calendar saved'))
      props.onOpenChange(false)
      void queryClient.invalidateQueries({ queryKey: ['upstream-holidays'] })
    } catch (e: unknown) {
      toast.error(
        e instanceof Error ? e.message : t('Failed to save holiday calendar')
      )
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent className='sm:max-w-[560px]'>
        <DialogHeader>
          <DialogTitle>{t('Holiday Calendar')}</DialogTitle>
          <DialogDescription>
            {t(
              'Maintain public holidays (off-peak all day) and make-up workdays (weekend days treated as weekdays) for time-of-use pricing. All dates are Beijing time.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='space-y-4'>
          <div className='flex items-end gap-2'>
            <div className='space-y-2'>
              <Label htmlFor='upstream-holiday-year'>{t('Year')}</Label>
              <NativeSelect
                id='upstream-holiday-year'
                value={String(year)}
                disabled={submitting || importing}
                onChange={(e) => {
                  const next = Number(e.target.value)
                  setYear(next)
                  echoYear(next, calendar)
                }}
              >
                {yearOptions.map((option) => (
                  <NativeSelectOption key={option} value={String(option)}>
                    {option}
                    {calendar[String(option)] != null ? '' : ` · ${t('Not Configured')}`}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </div>
            <Button
              type='button'
              variant='outline'
              disabled={importing || submitting}
              onClick={() => void importYear()}
            >
              <Download className='size-4' />
              {importing ? t('Importing...') : t('One-click import')}
            </Button>
          </div>
          <div className='grid gap-4 sm:grid-cols-2'>
            <DateListEditor
              id='upstream-holiday-holidays'
              label={t('Public Holidays')}
              dates={holidays}
              disabled={submitting || importing}
              onAdd={(date) => addDate('holidays', date)}
              onRemove={(date) => removeDate('holidays', date)}
            />
            <DateListEditor
              id='upstream-holiday-workdays'
              label={t('Make-up Workdays')}
              dates={workdays}
              disabled={submitting || importing}
              onAdd={(date) => addDate('workdays', date)}
              onRemove={(date) => removeDate('workdays', date)}
            />
          </div>
          {error !== '' && <p className='text-destructive text-xs'>{error}</p>}
          {yearConfigured && bothEmpty && (
            <p className='text-warning text-xs'>
              {t(
                'Saving with both lists empty removes the configuration for {{year}}; peak hours fall back to weekdays only.',
                { year }
              )}
            </p>
          )}
        </div>
        <DialogFooter>
          <Button
            variant='outline'
            onClick={() => props.onOpenChange(false)}
            disabled={submitting}
          >
            {t('Cancel')}
          </Button>
          <Button onClick={() => void submit()} disabled={!canSave}>
            {submitting ? t('Saving...') : t('Save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}