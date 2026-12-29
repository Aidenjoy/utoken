import { Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { validity, yuan } from '@/features/rewards/shop/api'
import { formatCanvasYuan } from '@/lib/canvas-money'

import { ConfigHistory } from './ConfigHistory'
import { tierDiscount, yuan as decimalYuan } from './product-form'
import { PackEditor, PlanEditor } from './ProductEditor'
import { Rows, Pager, size, type Column } from './RecordTable'
import { cycles, type Cycle, type EditorProps, type Product } from './schema'

// 服务端按每种付费方式的精确现价排序。上下架始终按档位身份同步三个周期。
export function Products(
  props: EditorProps<'products'> & { kind: Product['kind'] }
) {
  const { t } = useTranslation()
  const [editing, edit] = useState<string>()
  const [cycle, choose] = useState<Cycle>('year')
  const [filters, set] = useState<Record<string, string>>({})
  const [page, turn] = useState(1)
  const pack = props.kind === 'pack'
  const Editor = pack ? PackEditor : PlanEditor
  const titles = {
    year: t('Annual plan'),
    quarter: t('Quarterly plan'),
    month: t('Monthly plan'),
  }
  const fields = pack
    ? { name: t('Tier name') }
    : {
        name: t('Tier name'),
        tag: t('Tier tagline'),
        model: t('Eligible models'),
      }
  const rows = props.data.items.filter(
    (r) =>
      r.cycle === (pack ? 'once' : cycle) &&
      Object.entries(filters).every(([k, v]) => {
        const text = k === 'model' ? r.models.join(' ') : r[k as 'name' | 'tag']
        return text.toLowerCase().includes(v.trim().toLowerCase())
      })
  )
  const periods = { year: 12, quarter: 3, month: 1 }[cycle]
  const columns: Column<Product>[] = [
    [
      t('Tier name'),
      (r) => (
        <>
          <strong>{r.name}</strong>
          <p className='text-muted-foreground text-xs'>{r.tag}</p>
        </>
      ),
    ],
    [
      t('Offer price'),
      (r) => (
        <>
          {yuan(r.price_cents)}
          <del className='text-muted-foreground block text-xs'>
            {yuan(r.original_cents)}
          </del>
        </>
      ),
    ],
    [
      t('Discount'),
      (r) =>
        tierDiscount(
          r.price_yuan ?? decimalYuan(r.price_cents),
          r.original_yuan ?? decimalYuan(r.original_cents)
        ),
    ],
  ]
  if (pack) {
    columns.push(
      [
        t('Total points'),
        (r) => (
          <>
            {(BigInt(r.paid_points) + BigInt(r.bonus_points)).toLocaleString()}
            <p className='text-muted-foreground text-xs'>
              {t('Paid {{paid}} + bonus {{bonus}}', {
                paid: r.paid_points,
                bonus: r.bonus_points,
              })}
            </p>
          </>
        ),
      ],
      [t('Validity'), (r) => validity(r)]
    )
  } else {
    columns.push(
      [
        t('Renewal price (CNY)'),
        (r) =>
          r.renew_cents == null ? t('One-time purchase') : yuan(r.renew_cents),
      ],
      [
        t('Monthly equivalent'),
        (r) =>
          formatCanvasYuan(
            r.price_yuan ?? String(r.price_cents),
            r.price_yuan ? periods : periods * 100,
            '1',
            0
          ),
      ],
      [t('Points per period'), (r) => r.period_points],
      [
        t('Unit price'),
        (r) =>
          formatCanvasYuan(
            r.price_yuan ?? String(r.price_cents),
            String(
              BigInt(r.period_points) *
                BigInt(r.price_yuan ? periods : periods * 100)
            ),
            '1',
            3
          ),
      ],
      [
        t('Benefits'),
        (r) => (
          <>
            {r.concurrency} · {r.storage_gb} GB
            <details>
              <summary className='cursor-pointer text-xs'>
                {t('Eligible models')}
              </summary>
              {r.models.join(' · ') || '—'}
            </details>
          </>
        ),
      ]
    )
  }
  columns.push([
    t('Status'),
    (r) => (r.off_sale ? t('Off sale') : t('On sale')),
  ])
  if (props.writable) {
    columns.push([
      t('Actions'),
      (r) => (
        <div className='flex flex-wrap gap-1'>
          <Button
            variant='outline'
            disabled={editing === ''}
            aria-label={`${t('Edit')} ${r.name}`}
            onClick={() => edit(r.id)}
          >
            {t('Edit')}
          </Button>
          <Button
            variant='ghost'
            disabled={editing === ''}
            onClick={() =>
              props.confirm(
                {
                  ...props.data,
                  items: props.data.items.map((i) =>
                    i.id === r.id ? { ...i, off_sale: !r.off_sale } : i
                  ),
                },
                {
                  remove: !r.off_sale,
                  description: t(
                    'Changes apply to new purchases. Existing orders and benefits are preserved.'
                  ),
                  rows: [
                    { label: t('Tier name'), value: r.name },
                    {
                      label: t('Sale status'),
                      before: r.off_sale ? t('Off sale') : t('On sale'),
                      value: r.off_sale ? t('On sale') : t('Off sale'),
                    },
                  ],
                }
              )
            }
          >
            {r.off_sale ? t('Relist') : t('Take off sale')}
          </Button>
        </div>
      ),
    ])
  }
  return (
    <>
      <header className='flex flex-wrap items-center gap-3 border-b p-4'>
        {!pack &&
          cycles.map((k) => (
            <Button
              key={k}
              variant={cycle === k ? 'default' : 'outline'}
              aria-pressed={cycle === k}
              onClick={() => {
                choose(k)
                turn(1)
              }}
            >
              {titles[k]}
            </Button>
          ))}
        <ConfigHistory uid={props.uid} kind={props.kind} />
        {props.writable && (
          <Button
            disabled={editing === ''}
            onClick={() => {
              turn(1)
              edit('')
            }}
          >
            <Plus aria-hidden />
            {pack ? t('Add point pack') : t('Add membership tier')}
          </Button>
        )}
      </header>
      <div className='flex flex-wrap gap-2 p-4'>
        {Object.entries(fields).map(([key, label]) => (
          <Input
            className='min-w-0 flex-[1_1_10rem] sm:max-w-60'
            key={key}
            type='search'
            aria-label={label}
            placeholder={label}
            onChange={(e) => {
              set({ ...filters, [key]: e.target.value })
              turn(1)
            }}
          />
        ))}
      </div>
      {editing !== undefined && (
        <Editor {...props} id={editing} close={() => edit(undefined)} />
      )}
      <Rows
        columns={columns}
        rowKey={(r) => `${r.id}/${r.cycle}`}
        items={rows.slice((page - 1) * size, page * size)}
      />
      <Pager total={rows.length} page={page} turn={turn} />
    </>
  )
}
