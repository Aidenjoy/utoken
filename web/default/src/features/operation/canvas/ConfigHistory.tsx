import { useQuery } from '@tanstack/react-query'
import { History, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { readBusiness } from '@/lib/operation-client'

import type { Page } from '../lib/api'
import { auditAction, fieldLabel, fieldValue } from '../lib/review'
import { BenefitChanges, RecordDetails } from '../RecordDetails'
import { OperationTable } from '../Records'
import { base, RecordDialog } from './RecordTable'

// 配置历史与编辑表单分离，只在打开时按当前模块查询。详情沿用后台审计的脱敏和前后值对比。
export function ConfigHistory(props: {
  uid: number
  kind: 'benefits' | 'pack' | 'plan'
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [page, turn] = useState(1)
  const [all, setAll] = useState(false)
  const [raw, setRaw] = useState(false)
  const benefits = props.kind === 'benefits'
  const scope = benefits ? 'benefits' : 'products'
  const title = {
    benefits: t('Gifts and support'),
    pack: t('Point packs'),
    plan: t('Membership tiers'),
  }[props.kind]
  const query = useQuery({
    queryKey: ['operation', props.uid, 'audit', props.kind, page],
    queryFn: ({ signal }) =>
      readBusiness<Page>(`${base}${scope}/audit`, {
        signal,
        params: { page, kind: benefits ? undefined : props.kind },
        skipErrorHandler: true,
        timeout: 10000,
      }),
    enabled: open,
    // 同一编辑页可能连续保存多次，重开时始终拉取最新记录。
    staleTime: 0,
    gcTime: 0,
    retry: false,
  })
  const names = query.data?.Usernames
  return (
    <>
      <Button
        type='button'
        variant='outline'
        className='ms-auto max-sm:min-h-11'
        onClick={() => {
          turn(1)
          setAll(false)
          setRaw(false)
          setOpen(true)
        }}
      >
        <History aria-hidden />
        {t('Operation logs')}
      </Button>
      {open && (
        <RecordDialog
          title={`${title} · ${t('Operation logs')}`}
          close={() => setOpen(false)}
        >
          <div className='flex flex-wrap items-center justify-end gap-x-5 gap-y-1 text-sm'>
            {benefits && (
              <>
                <label className='flex min-h-9 items-center gap-2'>
                  <input
                    type='checkbox'
                    checked={all}
                    onChange={(e) => setAll(e.target.checked)}
                  />
                  {t('View all')}
                </label>
                <label className='flex min-h-9 items-center gap-2'>
                  <input
                    type='checkbox'
                    checked={raw}
                    onChange={(e) => setRaw(e.target.checked)}
                  />
                  {t('Original values')}
                </label>
              </>
            )}
            <Button
              type='button'
              variant='outline'
              disabled={query.isFetching}
              onClick={() => void query.refetch()}
            >
              <RefreshCw aria-hidden />
              {t('Refresh')}
            </Button>
          </div>
          {query.isLoading && <p role='status'>{t('Loading...')}</p>}
          {query.isError && <p role='alert'>{t('Request failed')}</p>}
          {query.data && !query.isError && (
            <OperationTable
              rows={query.data.Rows ?? []}
              fields={
                benefits
                  ? ['CreateTime', 'ActorID', 'Action', 'Details']
                  : ['CreateTime', 'ActorID', 'Action', 'Object', 'Details']
              }
              heading={(key) => {
                if (key === 'CreateTime') return t('Operation time')
                if (key === 'Details') return t('Before / after')
                return fieldLabel(key)
              }}
              cell={(key, row) => {
                if (key === 'Details') {
                  if (benefits) {
                    return <BenefitChanges row={row} all={all} raw={raw} />
                  }
                  return (
                    <RecordDetails
                      row={row}
                      audit
                      names={names}
                      moduleTitle={title}
                    />
                  )
                }
                if (benefits) {
                  const value = fieldValue(key, row[key], undefined, names)
                  const secondary = {
                    CreateTime: `${fieldLabel('RequestID')} · ${fieldValue('RequestID', row.RequestID)}`,
                    ActorID: fieldValue('ActorRole', row.ActorRole),
                    Action: raw
                      ? String(row.Object)
                      : fieldValue('Object', row.Object),
                  }[key]
                  return (
                    <div className='space-y-1 wrap-anywhere whitespace-normal'>
                      <div>
                        {key === 'Action' ? (
                          <>
                            {raw ? String(row.Action) : t('Edit')} ·{' '}
                            {fieldValue('Result', row.Result)}
                          </>
                        ) : (
                          value
                        )}
                      </div>
                      <div className='text-muted-foreground text-xs'>
                        {secondary}
                      </div>
                    </div>
                  )
                }
                if (key === 'Action') {
                  return auditAction(String(row.Action), true)
                }
                return fieldValue(key, row[key], undefined, names)
              }}
              total={query.data.Total}
              page={page}
              turn={turn}
            />
          )}
        </RecordDialog>
      )}
    </>
  )
}
