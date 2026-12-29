import { useQuery } from '@tanstack/react-query'
import { History, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { readBusiness } from '@/lib/operation-client'

import type { Page } from '../lib/api'
import { auditAction, fieldLabel, fieldValue } from '../lib/review'
import { RecordDetails } from '../RecordDetails'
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
          <div className='flex justify-end'>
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
              fields={['CreateTime', 'ActorID', 'Action', 'Object', 'Details']}
              heading={(key) => {
                if (key === 'CreateTime') return t('Operation time')
                if (key === 'Details') return t('Before / after')
                return fieldLabel(key)
              }}
              cell={(key, row) => {
                if (key === 'Details') {
                  return (
                    <RecordDetails
                      row={row}
                      audit
                      names={names}
                      moduleTitle={title}
                    />
                  )
                }
                if (key === 'Action') {
                  return benefits
                    ? t('Edit')
                    : auditAction(String(row.Action), true)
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
