import { Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import { yuan } from './product-form'
import { PackEditor, PlanEditor } from './ProductEditor'
import { cycles, type EditorProps, type Product } from './schema'

// 会员按档位列出三周期价格，下架时从新版本整档移除，服务端保留历史版本。
export function Products(
  props: EditorProps<'products'> & { kind: Product['kind'] }
) {
  const { t } = useTranslation()
  const [editing, edit] = useState<string>()
  const pack = props.kind === 'pack'
  const Editor = pack ? PackEditor : PlanEditor
  const { items } = props.data
  const rows = items.filter((item) => item.cycle === (pack ? 'once' : 'year'))
  if (!pack) rows.sort((a, b) => a.rank - b.rank)
  return (
    <>
      <header className='flex flex-wrap items-start justify-between gap-3 border-b p-4 md:px-6'>
        <div className='space-y-1'>
          <h2 className='font-semibold'>
            {pack ? t('Point packs') : t('Membership tiers')}
            <span className='text-muted-foreground ml-2 text-xs font-normal'>
              v{props.data.revision}
            </span>
          </h2>
          <p className='text-muted-foreground text-sm'>
            {t(
              'Changes apply to new purchases. Existing orders and benefits are preserved.'
            )}
          </p>
        </div>
        <Button onClick={() => edit('')}>
          <Plus aria-hidden />
          {pack ? t('Add point pack') : t('Add membership tier')}
        </Button>
      </header>
      {!rows.length && (
        <p className='text-muted-foreground p-8 text-center'>
          {t('No results')}
        </p>
      )}
      <ul className='divide-y'>
        {rows.map((row) => (
          <li
            key={row.id}
            className='hover:bg-muted/40 grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3 px-4 py-4 text-sm tabular-nums md:px-6 lg:grid-cols-[minmax(10rem,1fr)_3fr_auto] lg:gap-4'
          >
            <div className='min-w-0 break-words'>
              <h3 className='font-medium'>{row.name}</h3>
              <span className='text-muted-foreground text-xs break-all'>
                {row.id}
                {!pack && ` · ${t('Rank')} ${row.rank}`}
              </span>
            </div>
            {pack ? (
              <PackDetails item={row} />
            ) : (
              <PlanDetails rows={items.filter((item) => item.id === row.id)} />
            )}
            <div className='flex flex-wrap gap-2 max-lg:col-start-2 max-lg:row-start-1'>
              <Button variant='outline' onClick={() => edit(row.id)}>
                {t('Edit')}
              </Button>
              <Button
                variant='ghost'
                className='text-destructive'
                onClick={() =>
                  props.confirm(
                    {
                      ...props.data,
                      items: items.filter((item) => item.id !== row.id),
                    },
                    {
                      remove: true,
                      description: t(
                        'Remove {{name}} from sale for all users. Existing orders and benefits will remain valid.',
                        { name: row.name }
                      ),
                      rows: [
                        { label: t('Tier ID'), value: row.id },
                        pack
                          ? {
                              label: t('Current price (CNY)'),
                              value: `¥${yuan(row.price_cents)}`,
                            }
                          : {
                              label: t('Billing cycle'),
                              value: [
                                t('Annual plan'),
                                t('Quarterly plan'),
                                t('Monthly plan'),
                              ].join(' / '),
                            },
                      ],
                    }
                  )
                }
              >
                {t('Take off sale')}
              </Button>
            </div>
          </li>
        ))}
      </ul>
      {editing !== undefined && (
        <Editor {...props} id={editing} close={() => edit(undefined)} />
      )}
    </>
  )
}

// 显示充、赠、到账与划线价，合计仅供管理员核对。
function PackDetails({ item }: { item: Product }) {
  const { t } = useTranslation()
  return (
    <dl className='grid grid-cols-[1.4fr_1fr_.9fr] gap-2 [overflow-wrap:anywhere] max-lg:col-span-2 sm:grid-cols-3 sm:gap-3'>
      <div>
        <dt className='text-muted-foreground text-xs'>{t('Total points')}</dt>
        <dd className='font-medium'>
          {(
            Number(item.paid_points) + Number(item.bonus_points)
          ).toLocaleString()}
        </dd>
        <dd className='text-muted-foreground text-xs'>
          {t('Paid {{paid}} + bonus {{bonus}}', {
            paid: item.paid_points,
            bonus: item.bonus_points,
          })}
        </dd>
      </div>
      <div>
        <dt className='text-muted-foreground text-xs'>
          {t('Current price (CNY)')}
        </dt>
        <dd>¥{yuan(item.price_cents)}</dd>
        {item.original_cents !== item.price_cents && (
          <dd className='text-muted-foreground text-xs'>
            <del>¥{yuan(item.original_cents)}</del>
          </dd>
        )}
      </div>
      <div>
        <dt className='text-muted-foreground text-xs'>
          {t('Validity in years')}
        </dt>
        <dd>{item.valid_years}</dd>
      </div>
    </dl>
  )
}

// 周期可有不同权益，列表不使用年付数据代替其他周期。
function PlanDetails({ rows }: { rows: Product[] }) {
  const { t } = useTranslation()
  const titles = {
    year: t('Annual plan'),
    quarter: t('Quarterly plan'),
    month: t('Monthly plan'),
  }
  return (
    <dl className='grid grid-cols-3 gap-2 [overflow-wrap:anywhere] max-lg:col-span-2 sm:gap-3'>
      {cycles.map((cycle) => {
        const item = rows.find((p) => p.cycle === cycle)
        if (!item) return null
        return (
          <div key={cycle}>
            <dt className='text-muted-foreground text-xs'>
              {titles[cycle]} · {item.tag}
            </dt>
            <dd>¥{yuan(item.price_cents)}</dd>
            <dd className='text-muted-foreground text-xs'>
              {t('{{points}} pts per period', { points: item.period_points })}
            </dd>
          </div>
        )
      })}
    </dl>
  )
}
