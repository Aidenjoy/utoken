import { useQuery } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, Search } from 'lucide-react'
import { type ReactNode, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { readBusiness } from '@/lib/operation-client'
import { cn } from '@/lib/utils'

import { selectClass } from '../lib/schema'
import { ExportTasks, type ExportScope } from './ExportTasks'

export type Filter = {
  key: string
  title: string
  choices?: Record<string, string>
  time?: boolean
  numericId?: boolean
}
export type Column<T> = [
  string,
  (row: T, index: number) => ReactNode,
  'sticky'?,
]
export type Page<T> = { items: T[]; total: number }
export const base = '/api/operation/canvas/'
export const size = 20
const maxNumericId = 9223372036854775807n

// 分页条对齐后台默认的 20 行，筛选条件变化后回到第一页。
export function Pager(props: {
  total: number
  page: number
  turn: (page: number) => void
}) {
  const { t } = useTranslation()
  const pages = Math.max(1, Math.ceil(props.total / size))
  return (
    <footer className='text-muted-foreground flex flex-wrap items-center justify-end gap-3 border-t p-3 text-sm tabular-nums'>
      <span className='me-auto'>
        {t('{{count}} records', { count: props.total })}
      </span>
      <Button
        size='icon'
        variant='outline'
        className='max-sm:size-11'
        aria-label={t('Previous page')}
        disabled={props.page <= 1}
        onClick={() => props.turn(props.page - 1)}
      >
        <ChevronLeft aria-hidden />
      </Button>
      <span>
        {props.page} / {pages}
      </span>
      <Button
        size='icon'
        variant='outline'
        className='max-sm:size-11'
        aria-label={t('Next page')}
        disabled={props.page >= pages}
        onClick={() => props.turn(props.page + 1)}
      >
        <ChevronRight aria-hidden />
      </Button>
    </footer>
  )
}

// 桌面按列对齐，容器不足时逐项显示同一行的字段名与数值。
export function Rows<T>(props: {
  columns: Column<T>[]
  items: T[]
  rowKey?: (row: T) => string | number
  empty?: string
}) {
  const { t } = useTranslation()
  if (!props.items.length) {
    return (
      <p
        role='status'
        className='text-muted-foreground p-10 text-center text-sm'
      >
        {props.empty ?? t('No results')}
      </p>
    )
  }
  // 同一秒可能有相同会籍变更，按相同业务键的出现次数区分。
  const seen = new Map<string | number, number>()
  const keys = props.items.map((item) => {
    const row = item as { id?: string | number; user_id?: number }
    const key =
      props.rowKey?.(item) ?? row.id ?? row.user_id ?? JSON.stringify(item)
    const count = seen.get(key) ?? 0
    seen.set(key, count + 1)
    return `${key}:${count}`
  })
  return (
    <div className='@container/list min-w-0 overflow-x-auto'>
      <table className='block w-full text-start text-sm tabular-nums @3xl/list:table'>
        <thead className='bg-muted/60 text-muted-foreground text-xs @max-3xl/list:sr-only'>
          <tr>
            {props.columns.map(([title, , sticky]) => (
              <th
                key={title}
                scope='col'
                className={cn(
                  'px-3 py-3 text-start font-medium whitespace-nowrap',
                  sticky &&
                    '@3xl/list:bg-muted @3xl/list:sticky @3xl/list:end-0'
                )}
              >
                {title}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className='block divide-y @3xl/list:table-row-group'>
          {props.items.map((item, i) => (
            <tr
              key={keys[i]}
              className='hover:bg-muted/40 grid gap-2 p-4 @3xl/list:table-row'
            >
              {props.columns.map(([title, cell, sticky]) => (
                <td
                  key={title}
                  className={cn(
                    'grid grid-cols-[minmax(0,35%)_minmax(0,1fr)] items-baseline gap-3 wrap-anywhere @3xl/list:table-cell @3xl/list:px-3 @3xl/list:py-3',
                    sticky &&
                      '@3xl/list:bg-card @3xl/list:sticky @3xl/list:end-0'
                  )}
                >
                  <span className='text-muted-foreground text-xs @3xl/list:hidden'>
                    {title}
                  </span>
                  <div className='min-w-0 @3xl/list:w-max @3xl/list:max-w-[22rem]'>
                    {cell(item, i)}
                  </div>
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

// 查询和导出只用已提交的筛选条件，数字 ID 按字符串传递，草稿和分页位置不改变导出范围。
export function RecordTable<T>(props: {
  uid: number
  path: string
  columns: Column<T>[] | ((items: T[]) => Column<T>[])
  filters: Filter[]
  wideFilters?: boolean
  exportScope?: ExportScope
  empty?: string
  initial?: Record<string, string | undefined>
  actions?: (rows: T[]) => ReactNode
  onFilter?: (key: string, value: string) => void
  onPage?: () => void
}) {
  const { t } = useTranslation()
  const [page, turn] = useState(1)
  const [params, apply] = useState<Record<string, string | undefined>>(
    props.initial ?? {}
  )
  const [error, setError] = useState<'time' | 'id'>()
  const [unapplied, setUnapplied] = useState(false)
  const { data, isLoading, isError, refetch } = useQuery({
    queryKey: ['operation', props.uid, props.path, params, page],
    queryFn: ({ signal }) =>
      readBusiness<Page<T>>(base + props.path, {
        params: { ...params, page, page_size: size },
        signal,
        skipBusinessError: true,
        skipErrorHandler: true,
        timeout: 10000,
      }),
    retry: false,
    gcTime: 0,
    staleTime: 0,
  })
  return (
    <section className='bg-card min-w-0 overflow-hidden rounded-xl border'>
      <form
        className='flex flex-wrap items-end gap-3 border-b p-4 text-sm max-sm:[&_input]:text-base'
        onChange={() => {
          if (props.exportScope) setUnapplied(true)
        }}
        onSubmit={(e) => {
          e.preventDefault()
          const form = new FormData(e.currentTarget)
          const values: Record<string, string> = {}
          for (const { key, time, numericId } of props.filters) {
            const v = String(form.get(key) ?? '').trim()
            if (!v) continue
            if (
              numericId &&
              (!/^[1-9]\d{0,18}$/.test(v) || BigInt(v) > maxNumericId)
            ) {
              setError('id')
              return
            }
            values[key] = time ? String(Date.parse(`${v}+08:00`) / 1000) : v
          }
          const invalid =
            Number(values.from ?? values.start_time) >
              Number(values.until ?? values.end_time) ||
            (!!values.from && values.from === values.until)
          setError(invalid ? 'time' : undefined)
          if (invalid) return
          setUnapplied(false)
          turn(1)
          apply(values)
          props.onPage?.()
        }}
        onReset={() => {
          turn(1)
          apply(props.initial ?? {})
          setError(undefined)
          setUnapplied(false)
          props.onPage?.()
          props.onFilter?.('', '')
        }}
      >
        {props.filters.map(({ key, title, choices, time, numericId }) => (
          <label
            key={key}
            className={cn(
              'grid min-w-0 gap-1.5 max-sm:has-[input[type=datetime-local]]:basis-full',
              props.wideFilters
                ? 'flex-[1_1_13rem] lg:basis-[calc(25%-0.75rem)]'
                : 'flex-[1_1_10rem] sm:max-w-60'
            )}
          >
            <span className='text-muted-foreground text-xs'>{title}</span>
            {choices ? (
              <select
                name={key}
                className={`${selectClass} w-full max-sm:h-11`}
                onChange={(e) => props.onFilter?.(key, e.target.value)}
              >
                <option value=''>{t('All')}</option>
                {Object.entries(choices).map(([value, label]) => (
                  <option key={value} value={value}>
                    {label}
                  </option>
                ))}
              </select>
            ) : (
              <Input
                defaultValue={props.initial?.[key]}
                className='h-9 w-full max-sm:h-11'
                name={key}
                type={time ? 'datetime-local' : 'search'}
                inputMode={numericId ? 'numeric' : undefined}
                aria-invalid={numericId && error === 'id'}
                step={time ? 1 : undefined}
              />
            )}
          </label>
        ))}
        <div className='flex flex-wrap gap-2 max-sm:[&_button]:min-h-11'>
          <Button type='submit' disabled={isLoading}>
            <Search aria-hidden />
            {t('Search')}
          </Button>
          <Button type='reset' variant='outline'>
            {t('Reset')}
          </Button>
        </div>
        {props.exportScope && (
          <ExportTasks
            uid={props.uid}
            scope={props.exportScope}
            params={params}
            disabled={
              unapplied || !!error || isLoading || isError || !data?.total
            }
          />
        )}
        {unapplied && !error && (
          <p role='status' className='text-muted-foreground w-full'>
            {t('Apply your filters with Search before exporting.')}
          </p>
        )}
        {error && (
          <p role='alert' className='text-destructive w-full'>
            {error === 'id'
              ? t('Enter a whole number from {{min}} to {{max}}.', {
                  min: 1,
                  max: maxNumericId.toString(),
                })
              : t('Start time must precede end time.')}
          </p>
        )}
      </form>
      {isLoading && (
        <p role='status' className='p-6 text-sm'>
          {t('Loading...')}
        </p>
      )}
      {isError && (
        <p
          role='alert'
          className='text-destructive flex items-center gap-3 p-4 text-sm'
        >
          {t('Request failed')}
          <Button variant='outline' onClick={() => void refetch()}>
            {t('Retry')}
          </Button>
        </p>
      )}
      {!isError && data && (
        <>
          {props.actions?.(data.items ?? [])}
          <Rows
            columns={
              typeof props.columns === 'function'
                ? props.columns(data.items ?? [])
                : props.columns
            }
            items={data.items ?? []}
            empty={props.empty}
          />
          <Pager
            total={data.total}
            page={page}
            turn={(n) => {
              props.onPage?.()
              turn(n)
            }}
          />
        </>
      )}
    </section>
  )
}

// 详情弹窗独立滚动，关闭后保留上层的查询和页码。
export function RecordDialog(props: {
  title: string
  children: ReactNode
  close: () => void
}) {
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) props.close()
      }}
    >
      <DialogContent
        aria-describedby={undefined}
        className='flex max-h-[94dvh] min-w-0 flex-col p-0 sm:max-w-[min(74rem,94vw)]'
      >
        <DialogHeader className='border-b p-4 pe-12'>
          <DialogTitle className='wrap-anywhere'>{props.title}</DialogTitle>
        </DialogHeader>
        <div className='min-h-0 space-y-4 overflow-y-auto overscroll-contain px-4 pb-4'>
          {props.children}
        </div>
      </DialogContent>
    </Dialog>
  )
}
