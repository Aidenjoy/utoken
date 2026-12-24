import { ArrowDown, ArrowUp, Plus } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'

import { yuan } from './product-form'
import { PackEditor, PlanEditor } from './ProductEditor'
import { cycles, type EditorProps, type Product } from './schema'

// 会员按等级、积分包按后台顺序展示。整档下架仅关闭销售，保留价格及权益供再次上架。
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
  const cyclesByName = {
    year: t('Annual plan'),
    quarter: t('Quarterly plan'),
    month: t('Monthly plan'),
  }
  const columns = pack
    ? [t('Total points'), t('Current price (CNY)'), t('Validity in years')]
    : cycles.map((cycle) => cyclesByName[cycle])
  // 只交换相邻积分包占用的位置，不移动穿插在同一版本中的会员记录。
  function movePack(from: number, to: number) {
    const row = rows[from]
    const adjacent = rows[to]
    if (!pack || !row || !adjacent) return
    const next = [...items]
    next[items.indexOf(row)] = adjacent
    next[items.indexOf(adjacent)] = row
    props.confirm(
      { ...props.data, items: next },
      {
        description: t('Display order'),
        rows: [
          { label: `${row.name} · ${row.id}`, before: from + 1, value: to + 1 },
          {
            label: `${adjacent.name} · ${adjacent.id}`,
            before: to + 1,
            value: from + 1,
          },
        ],
      }
    )
  }

  return (
    <>
      <header className='flex flex-wrap items-center justify-between gap-3 border-b p-4 @xl:p-5'>
        <div className='min-w-0 flex-[1_1_20rem] space-y-1'>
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
        <Button
          size='lg'
          className='max-w-full whitespace-normal max-sm:min-h-11'
          onClick={() => edit('')}
        >
          <Plus aria-hidden />
          {pack ? t('Add point pack') : t('Add membership tier')}
        </Button>
      </header>
      {!rows.length && (
        <p className='text-muted-foreground p-8 text-center'>
          {t('No results')}
        </p>
      )}
      {!!rows.length && (
        <table className='block w-full text-start text-sm tabular-nums @3xl:table @3xl:table-fixed'>
          <thead className='bg-muted/60 text-muted-foreground text-xs @max-3xl:sr-only'>
            <tr className='[&>th]:py-2.5 [&>th]:font-medium'>
              <th scope='col' className='w-[22%] ps-5 pe-2 text-start'>
                {t('Tier name')}
              </th>
              {columns.map((title) => (
                <th scope='col' key={title} className='px-2 text-start'>
                  {title}
                </th>
              ))}
              <th scope='col' className='w-[24%] ps-2 pe-5 text-end'>
                {t('Actions')}
              </th>
            </tr>
          </thead>
          <tbody className='block divide-y @3xl:table-row-group'>
            {rows.map((row, index) => {
              const tier = items.filter((item) => item.id === row.id)
              const offSale = tier.every((item) => item.off_sale)
              const editLabel = offSale ? t('Relist') : t('Edit')
              return (
                <tr
                  key={row.id}
                  className='hover:bg-muted/40 grid grid-cols-3 gap-3 p-4 wrap-anywhere transition-colors @xl:px-5 @3xl:table-row @3xl:[&>td]:py-3 @3xl:[&>td:not(:last-child)]:px-2'
                >
                  <th
                    scope='row'
                    className='col-span-3 text-start font-medium @3xl:py-3 @3xl:ps-5 @3xl:pe-2'
                  >
                    {row.name}
                    {pack && row.tag && (
                      <span className='text-muted-foreground ms-2 text-xs font-normal'>
                        {row.tag}
                      </span>
                    )}
                    {offSale && (
                      <span className='bg-muted text-muted-foreground ms-2 inline-block rounded px-1.5 py-0.5 text-xs'>
                        {t('Off sale')}
                      </span>
                    )}
                    <span className='text-muted-foreground mt-0.5 block text-xs font-normal'>
                      {row.id}
                      {!pack && ` · ${t('Rank')} ${row.rank}`}
                    </span>
                  </th>
                  {pack ? (
                    <>
                      <td>
                        <span className='text-muted-foreground block text-xs @3xl:hidden'>
                          {columns[0]}
                        </span>
                        <span className='font-medium'>
                          {(
                            Number(row.paid_points) + Number(row.bonus_points)
                          ).toLocaleString()}
                        </span>
                        <span className='text-muted-foreground mt-0.5 block text-xs'>
                          {t('Paid {{paid}} + bonus {{bonus}}', {
                            paid: row.paid_points,
                            bonus: row.bonus_points,
                          })}
                        </span>
                      </td>
                      <td>
                        <span className='text-muted-foreground block text-xs @3xl:hidden'>
                          {columns[1]}
                        </span>
                        <span className='font-medium'>
                          ¥{yuan(row.price_cents)}
                        </span>
                        {row.original_cents !== row.price_cents && (
                          <del className='text-muted-foreground mt-0.5 block text-xs'>
                            ¥{yuan(row.original_cents)}
                          </del>
                        )}
                      </td>
                      <td>
                        <span className='text-muted-foreground block text-xs @3xl:hidden'>
                          {columns[2]}
                        </span>
                        {row.valid_years}
                      </td>
                    </>
                  ) : (
                    cycles.map((cycle) => {
                      const item = tier.find((p) => p.cycle === cycle)
                      if (!item) return <td key={cycle}>—</td>
                      return (
                        <td key={cycle}>
                          <span className='text-muted-foreground block text-xs @3xl:hidden'>
                            {cyclesByName[cycle]}
                          </span>
                          {item.off_sale ? (
                            <span className='text-muted-foreground text-xs'>
                              {t('Off sale')}
                            </span>
                          ) : (
                            <span className='font-medium'>
                              ¥{yuan(item.price_cents)}
                            </span>
                          )}
                          <span className='text-muted-foreground mt-0.5 block text-xs'>
                            {t('{{points}} pts per period', {
                              points: item.period_points,
                            })}
                          </span>
                          {item.tag && (
                            <span className='text-muted-foreground block text-xs'>
                              {item.tag}
                            </span>
                          )}
                        </td>
                      )
                    })
                  )}
                  <td className='col-span-3 @3xl:ps-2 @3xl:pe-5'>
                    <div className='flex flex-wrap items-center justify-end gap-2'>
                      {pack && (
                        <div className='me-auto flex gap-1 @3xl:me-0'>
                          <Button
                            variant='ghost'
                            size='icon'
                            className='max-sm:size-11'
                            aria-label={`${t('Move up')} ${row.name}`}
                            title={t('Move up')}
                            disabled={index === 0}
                            onClick={() => movePack(index, index - 1)}
                          >
                            <ArrowUp aria-hidden />
                          </Button>
                          <Button
                            variant='ghost'
                            size='icon'
                            className='max-sm:size-11'
                            aria-label={`${t('Move down')} ${row.name}`}
                            title={t('Move down')}
                            disabled={index === rows.length - 1}
                            onClick={() => movePack(index, index + 1)}
                          >
                            <ArrowDown aria-hidden />
                          </Button>
                        </div>
                      )}
                      <Button
                        variant='outline'
                        className='max-w-full max-sm:min-h-11'
                        aria-label={`${editLabel} ${row.name}`}
                        onClick={() => edit(row.id)}
                      >
                        {editLabel}
                      </Button>
                      {!offSale && (
                        <Button
                          variant='ghost'
                          aria-label={`${t('Take off sale')} ${row.name}`}
                          className='text-destructive hover:text-destructive hover:bg-destructive/10 h-auto min-h-8 max-w-full whitespace-normal max-sm:min-h-11'
                          onClick={() =>
                            props.confirm(
                              {
                                ...props.data,
                                items: items.map((item) =>
                                  item.id === row.id
                                    ? { ...item, off_sale: true }
                                    : item
                                ),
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
                                        value: cycles
                                          .filter((cycle) =>
                                            tier.some(
                                              (item) =>
                                                item.cycle === cycle &&
                                                !item.off_sale
                                            )
                                          )
                                          .map((cycle) => cyclesByName[cycle])
                                          .join(' / '),
                                      },
                                ],
                              }
                            )
                          }
                        >
                          {t('Take off sale')}
                        </Button>
                      )}
                    </div>
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      )}
      {editing !== undefined && (
        <Editor {...props} id={editing} close={() => edit(undefined)} />
      )}
    </>
  )
}
