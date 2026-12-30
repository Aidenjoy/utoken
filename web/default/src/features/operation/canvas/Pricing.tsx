import { zodResolver } from '@hookform/resolvers/zod'
import { Plus, Pencil, MoreHorizontal } from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { formatCanvasYuan } from '@/lib/canvas-money'

import { selectClass } from '../lib/schema'
import { Field } from './Fields'
import { useModeLabels } from './labels'
import { dictionaryValues, type Permissions } from './permissions'
import { PriceEditor } from './PriceEditor'
import { priceMode } from './pricing-model'
import { Pager, Rows, size } from './RecordTable'
import { type EditorProps, freeUnitPrice, type Price, modes } from './schema'

const freePrice = z.object({ free_unit_price: freeUnitPrice })

// 每批免费积分在发放时锁定单价和折扣。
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
              'The new rate applies only to free points granted after this change.'
            ),
            rows: [
              {
                label: t('Free point value (CNY per point)'),
                before: formatCanvasYuan(props.data.free_unit_price, 1, '1', 8),
                value: formatCanvasYuan(value.free_unit_price, 1, '1', 8),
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
          {t(
            'The new rate applies only to free points granted after this change.'
          )}
        </p>
      </div>
      <div className='grid w-full min-w-0 items-end gap-2 @xs:grid-cols-[minmax(0,1fr)_auto] @3xl:w-auto'>
        <Field
          label={t('Free point value (CNY per point)')}
          required
          inputMode='decimal'
          disabled={!props.writable}
          error={
            errors.free_unit_price &&
            t(
              'The rate must remain positive after rounding to 8 decimal places and fit within 40 characters.'
            )
          }
          {...register('free_unit_price')}
        />
        <Button
          variant='outline'
          size='lg'
          className='max-sm:min-h-11'
          type='submit'
          disabled={!props.writable || !isDirty}
        >
          {t('Save changes')}
        </Button>
      </div>
    </form>
  )
}

// 先按模型归并全部规格，再筛选和分页。保存使用原始版本，不截断其他页。
export function Pricing(
  props: EditorProps<'pricing'> & { permissions: Permissions }
) {
  const { t } = useTranslation()
  const [editing, setEditing] = useState<{ model: string; revision: number }>()
  const [page, turn] = useState(1)
  const [filters, set] = useState<Record<string, string>>({})
  const titles = useModeLabels(props.permissions)
  const rows = [...new Map(props.data.items.map((i) => [i.model, i])).values()]
  const choices: Record<string, string[]> = {
    tags: dictionaryValues(props.permissions, 'Model Tag'),
    billing: dictionaryValues(props.permissions, 'Billing Method'),
    multiplier: [...new Set(rows.map((i) => i.multiplier))],
    mode: [...modes],
  }
  const labels: Record<string, string> = {
    tags: t('Tags'),
    billing: t('Billing method'),
    multiplier: t('Price multiplier'),
    mode: t('Pricing mode'),
  }
  const filterLabels: Record<string, string> = {
    ...labels,
    multiplier: t('Multiplier'),
    mode: t('Mode'),
  }
  const filtered = rows.filter(
    (row) =>
      row.model
        .toLowerCase()
        .includes((filters.model ?? '').trim().toLowerCase()) &&
      (!filters.tags || row.tags?.includes(filters.tags)) &&
      (!filters.billing || row.billing_method === filters.billing) &&
      (!filters.multiplier || row.multiplier === filters.multiplier) &&
      (!filters.mode || priceMode(row) === filters.mode)
  )
  // 发布后关闭旧版抽屉，保留列表搜索条件。删除最后一条记录时退到前一页。
  const current = Math.min(page, Math.max(1, Math.ceil(filtered.length / size)))
  function edit(model: string) {
    setEditing({ model, revision: props.data.revision })
  }
  function update(k: string, v: string) {
    turn(1)
    set({ ...filters, [k]: v })
  }
  function remove(row: Price) {
    props.confirm(
      {
        ...props.data,
        replace: true,
        items: props.data.items.filter((i) => i.model !== row.model),
      },
      {
        deleteModel: true,
        description: t('Remove this model and all of its pricing rules?'),
        rows: [{ label: t('Model ID'), value: row.model }],
      }
    )
  }
  return (
    <>
      <FreePrice key={props.data.revision} {...props} />
      <div className='grid grid-cols-2 items-center gap-2 border-b p-4 @xl:grid-cols-4 @4xl:grid-cols-[minmax(0,1.5fr)_repeat(4,minmax(0,1fr))_auto]'>
        <Input
          type='search'
          className='col-span-2 h-9 @4xl:col-span-1'
          placeholder={t('Search models...')}
          aria-label={t('Search models...')}
          value={filters.model ?? ''}
          onChange={(e) => update('model', e.target.value)}
        />
        {Object.entries(choices).map(([key, options]) => (
          <select
            className={selectClass}
            key={key}
            aria-label={labels[key]}
            value={filters[key] ?? ''}
            onChange={(e) => update(key, e.target.value)}
          >
            <option value=''>+ {filterLabels[key]}</option>
            {options.map((v) => (
              <option key={v} value={v}>
                {key === 'mode' ? titles[v as keyof typeof titles] : v}
              </option>
            ))}
          </select>
        ))}
        <div className='col-span-2 flex flex-wrap justify-end gap-2 @4xl:col-span-1'>
          <Button
            variant='outline'
            size='lg'
            onClick={() => {
              set({})
              turn(1)
            }}
          >
            {t('Reset')}
          </Button>
          {props.writable && (
            <Button size='lg' onClick={() => edit('')}>
              <Plus aria-hidden />
              {t('Add model')}
            </Button>
          )}
        </div>
      </div>
      <Rows
        rowKey={(r) => r.model}
        items={filtered.slice((current - 1) * size, current * size)}
        empty={t('No models')}
        columns={[
          [
            t('Model name'),
            (r) => <strong className='font-medium'>{r.model}</strong>,
          ],
          [t('Tags'), (r) => r.tags?.join(' · ')],
          [t('Billing method'), (r) => r.billing_method],
          [t('Price multiplier'), (r) => `${r.multiplier}×`],
          [t('Pricing mode'), (r) => titles[priceMode(r)]],
          [
            t('Actions'),
            (r) => (
              <div className='flex gap-2'>
                <Button
                  variant='outline'
                  aria-label={`${props.writable ? t('Edit') : t('Details')} ${r.model}`}
                  onClick={() => edit(r.model)}
                >
                  {props.writable ? <Pencil aria-hidden /> : t('Details')}
                </Button>
                {props.writable && (
                  <DropdownMenu>
                    <DropdownMenuTrigger
                      render={
                        <Button
                          variant='ghost'
                          size='icon'
                          aria-label={`${t('More actions')} ${r.model}`}
                        />
                      }
                    >
                      <MoreHorizontal aria-hidden />
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align='end'>
                      <DropdownMenuItem
                        variant='destructive'
                        onClick={() => remove(r)}
                      >
                        {t('Delete')}
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                )}
              </div>
            ),
          ],
        ]}
      />
      <Pager total={filtered.length} page={current} turn={turn} />
      {editing?.revision === props.data.revision && (
        <PriceEditor
          {...props}
          model={editing.model}
          close={() => setEditing(undefined)}
        />
      )}
    </>
  )
}
