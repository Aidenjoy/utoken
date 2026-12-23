import { zodResolver } from '@hookform/resolvers/zod'
import { Plus } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import { selectClass } from '../lib/schema'
import { Field } from './Fields'
import { PriceEditor } from './PriceEditor'
import {
  components,
  type EditorProps,
  positiveDecimal,
  type Price,
} from './schema'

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
      className='flex flex-wrap items-start gap-3 border-b px-4 py-4 md:px-6'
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
                before: `¥${props.data.free_unit_price}`,
                value: `¥${value.free_unit_price}`,
              },
            ],
          }
        )
      )}
    >
      <div className='mr-auto max-w-xl space-y-1'>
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
      <Field
        label={t('Free point value (CNY per point)')}
        inputMode='decimal'
        error={
          errors.free_unit_price &&
          t('Enter a positive decimal of up to 40 characters.')
        }
        {...register('free_unit_price')}
      />
      <Button className='mt-6' type='submit' disabled={!isDirty}>
        {t('Save changes')}
      </Button>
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
      <div className='flex flex-wrap items-center gap-3 border-b px-4 py-4 md:px-6'>
        <Input
          type='search'
          className='max-w-sm'
          aria-label={t('Search models or specifications')}
          placeholder={t('Search models or specifications')}
          value={search}
          onChange={(e) => find(e.target.value)}
        />
        <select
          className={`${selectClass} max-w-48`}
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
        <Button className='ml-auto' onClick={() => edit({})}>
          <Plus aria-hidden />
          {t('Add pricing rule')}
        </Button>
      </div>
      {!visible.length && (
        <p className='text-muted-foreground p-8 text-center'>
          {t('No results')}
        </p>
      )}
      <ul className='divide-y'>
        {visible.map((row) => {
          const columns = components.filter((key) => row[key] !== null)
          return (
            <li
              className='hover:bg-muted/40 grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3 px-4 py-3 text-sm tabular-nums md:px-6 lg:grid-cols-[minmax(15rem,1.5fr)_minmax(8rem,.6fr)_3fr_auto]'
              key={JSON.stringify([row.model, row.spec])}
            >
              <div className='min-w-0 break-words'>
                <h3 className='font-medium'>
                  {row.model}{' '}
                  <span className='text-primary ml-1'>{row.multiplier}×</span>
                </h3>
                <div className='text-muted-foreground text-xs'>
                  {row.spec || t('Generic')}
                  <span className='lg:hidden'> · {units[row.unit]}</span>
                </div>
              </div>
              <span className='text-muted-foreground max-lg:hidden'>
                {units[row.unit]}
              </span>
              <dl className='grid grid-cols-2 gap-3 [overflow-wrap:anywhere] max-lg:col-span-2 xl:grid-cols-4'>
                {!columns.length && (
                  <div>
                    <dt className='sr-only'>{t('Base prices (CNY)')}</dt>
                    <dd>{t('Unpriced')}</dd>
                  </div>
                )}
                {columns.map((column) => (
                  <div key={column}>
                    <dt className='text-muted-foreground text-xs'>
                      {labels[column]}
                    </dt>
                    <dd>¥{row[column]}</dd>
                  </div>
                ))}
              </dl>
              <Button
                variant='outline'
                className='justify-self-start max-lg:col-start-2 max-lg:row-start-1'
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
