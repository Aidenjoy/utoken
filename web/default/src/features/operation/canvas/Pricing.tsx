import { zodResolver } from '@hookform/resolvers/zod'
import { Plus, Search } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { formatCanvasYuan } from '@/lib/canvas-money'

import { selectClass } from '../lib/schema'
import { Field } from './Fields'
import { PriceEditor } from './PriceEditor'
import {
  components,
  type EditorProps,
  positiveDecimal,
  type Price,
} from './schema'

const pricingRow =
  'grid-cols-[minmax(0,1fr)_auto] items-center gap-3 px-4 @xl:px-5 @3xl:grid-cols-[minmax(0,1.4fr)_minmax(0,.7fr)_minmax(0,2.4fr)_5rem]'

const freePrice = z.object({ free_unit_price: positiveDecimal })

// 免费积分按本组单价计费，已成交的充值与会员批次沿用各自实付单价。
function FreePrice(props: EditorProps<'pricing'>) {
  const { t } = useTranslation()
  const {
    register,
    handleSubmit,
    formState: { errors, isDirty },
  } = useForm({
    resolver: zodResolver(freePrice),
    defaultValues: { free_unit_price: props.data.free_unit_price },
  })
  return (
    <form
      noValidate
      className='flex flex-wrap items-center gap-4 border-b p-4 @xl:p-5'
      onSubmit={handleSubmit((value) =>
        props.confirm(
          { ...props.data, ...value },
          {
            description: t(
              'New pricing only applies to tasks started after publishing.'
            ),
            rows: [
              {
                label: t('Free point value (CNY per point)'),
                currency: 'CNY',
                before: props.data.free_unit_price,
                value: value.free_unit_price,
              },
            ],
          }
        )
      )}
    >
      <div className='min-w-0 flex-[1_1_20rem] space-y-1'>
        <h2 className='font-semibold'>
          {t('Model pricing')}{' '}
          <span className='text-muted-foreground text-xs font-normal'>
            v{props.data.revision}
          </span>
        </h2>
        <p className='text-muted-foreground text-sm'>
          {t('New pricing only applies to tasks started after publishing.')}
        </p>
      </div>
      <div className='grid w-full min-w-0 items-end gap-2 @xs:grid-cols-[minmax(0,1fr)_auto] @3xl:w-auto'>
        <Field
          label={t('Free point value (CNY per point)')}
          inputMode='decimal'
          error={
            errors.free_unit_price &&
            t('Enter a positive decimal of up to 40 characters.')
          }
          {...register('free_unit_price')}
        />
        <Button
          variant='outline'
          size='lg'
          className='max-sm:min-h-11'
          type='submit'
          disabled={!isDirty}
        >
          {t('Save changes')}
        </Button>
      </div>
    </form>
  )
}

// 计价行来自服务端同步目录。筛选只改变可见行，提交时使用原始完整列表。
export function Pricing(props: EditorProps<'pricing'>) {
  const { t } = useTranslation()
  const { items } = props.data
  const [search, find] = useState('')
  const [unit, filter] = useState('')
  const [editing, edit] = useState<{ row?: Price }>()
  const units = {
    million_tokens: t('Per million tokens'),
    second: t('Per second'),
    image: t('Per image'),
  }
  const labels = {
    input: t('Input'),
    output: t('Output'),
    cache_read: t('Cache read'),
    cache_write: t('Cache write'),
    video_with_input: t('With video input'),
    video_without_input: t('Without video input'),
  }
  const keyword = search.toLowerCase().trim()
  const visible = items.filter((row) => {
    if (
      keyword &&
      !`${row.model} ${row.spec}`.toLowerCase().includes(keyword)
    ) {
      return false
    }
    if (unit === 'missing') return components.every((key) => row[key] === null)
    return !unit || row.unit === unit
  })
  return (
    <>
      <FreePrice {...props} />
      <div className='flex flex-wrap items-center gap-3 border-b px-4 py-3 @xl:px-5'>
        <div className='relative min-w-0 basis-full @2xl:max-w-sm @2xl:flex-[1_1_12rem]'>
          <Search
            aria-hidden
            className='text-muted-foreground pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2'
          />
          <Input
            type='search'
            className='h-9 ps-9 max-sm:h-11'
            aria-label={t('Search models or specifications')}
            placeholder={t('Search models or specifications')}
            value={search}
            onChange={(e) => find(e.target.value)}
          />
        </div>
        <select
          className={`${selectClass} max-w-48 flex-[1_1_9rem] max-sm:h-11`}
          aria-label={t('Filter by pricing unit')}
          value={unit}
          onChange={(e) => filter(e.target.value)}
        >
          <option value=''>{t('All units')}</option>
          {Object.entries(units).map(([key, title]) => (
            <option key={key} value={key}>
              {title}
            </option>
          ))}
          <option value='missing'>{t('Unpriced')}</option>
        </select>
        <span
          className='text-muted-foreground text-sm tabular-nums'
          role='status'
        >
          {visible.length} / {items.length}
        </span>
        <Button
          className='ms-auto max-w-full whitespace-normal max-sm:min-h-11 @max-md:w-full'
          size='lg'
          onClick={() => edit({})}
        >
          <Plus aria-hidden />
          {t('Add pricing rule')}
        </Button>
      </div>
      {!visible.length && (
        <p className='text-muted-foreground p-8 text-center'>
          {t('No results')}
        </p>
      )}
      {!!visible.length && (
        <div
          aria-hidden
          className={`${pricingRow} bg-muted/60 text-muted-foreground hidden py-2.5 text-xs font-medium @3xl:grid`}
        >
          <span>
            {t('Model ID')} / {t('Specification')}
          </span>
          <span>{t('Pricing unit')}</span>
          <span>{t('Base prices (CNY)')}</span>
          <span className='text-end'>{t('Actions')}</span>
        </div>
      )}
      <ul className='divide-y'>
        {visible.map((row) => {
          const columns = components.filter((key) => row[key] !== null)
          return (
            <li
              className={`${pricingRow} hover:bg-muted/40 grid py-3 text-sm wrap-anywhere tabular-nums transition-colors`}
              key={JSON.stringify([row.model, row.spec])}
            >
              <div className='min-w-0'>
                <h3 className='font-medium'>
                  {row.model}{' '}
                  <span className='bg-muted ms-1 inline-block max-w-full rounded px-1.5 py-0.5 text-xs'>
                    <span className='sr-only'>{t('Price multiplier')} </span>
                    {row.multiplier}×
                  </span>
                </h3>
                <div className='text-muted-foreground mt-0.5 text-xs'>
                  {row.spec || t('Generic')}
                  <span className='@3xl:hidden'> · {units[row.unit]}</span>
                </div>
              </div>
              <span className='text-muted-foreground @max-3xl:hidden'>
                {units[row.unit]}
              </span>
              <dl className='grid grid-cols-2 gap-x-3 gap-y-2 @max-3xl:col-span-2 @md:@max-3xl:grid-cols-4 @5xl:grid-cols-4'>
                {!columns.length && (
                  <div>
                    <dt className='sr-only'>{t('Base prices (CNY)')}</dt>
                    <dd className='text-muted-foreground'>{t('Unpriced')}</dd>
                  </div>
                )}
                {columns.map((column) => (
                  <div key={column}>
                    <dt className='text-muted-foreground text-xs'>
                      {labels[column]}
                    </dt>
                    <dd
                      className='wrap-anywhere tabular-nums'
                      title={row[column] ?? undefined}
                    >
                      {formatCanvasYuan(row[column] ?? '')}
                    </dd>
                  </div>
                ))}
              </dl>
              <Button
                variant='outline'
                className='max-w-full justify-self-end max-sm:min-h-11 @max-3xl:col-start-2 @max-3xl:row-start-1'
                aria-label={`${t('Edit')} ${row.model} · ${row.spec || t('Generic')}`}
                onClick={() => edit({ row })}
              >
                {t('Edit')}
              </Button>
            </li>
          )
        })}
      </ul>
      {editing && (
        <PriceEditor
          {...props}
          item={editing.row}
          close={() => edit(undefined)}
        />
      )}
    </>
  )
}
