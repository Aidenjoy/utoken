import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button, buttonVariants } from '@/components/ui/button'
import {
  type Column,
  type Page,
  Pager,
  Rows,
  size,
} from '@/features/operation/canvas/RecordTable'
import { readBusiness } from '@/lib/operation-client'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

// 测试额度和真实充值共用档位名称，始终单独标识免付来源。
export function TierName(props: {
  item: { name: string; test_quota?: boolean }
}) {
  const { t } = useTranslation()
  return (
    <>
      <span className='block font-medium @3xl/list:max-w-24'>
        {props.item.name}
      </span>
      {props.item.test_quota && (
        <p className='text-muted-foreground text-xs'>{t('Test quota')}</p>
      )}
    </>
  )
}

// 请求失败与没有订阅分开处理，重试只刷新当前标签页。
export function SubscriptionError(props: { retry: () => void }) {
  const { t } = useTranslation()
  return (
    <div
      role='alert'
      className='flex flex-wrap items-center justify-center gap-3 py-4'
    >
      {t('Could not load subscription details.')}
      <Button variant='outline' onClick={() => props.retry()}>
        {t('Retry')}
      </Button>
    </div>
  )
}

// 只读列表按登录账号、类型和页码隔离。切换标签或退出后不保留旧订单。
export function SubscriptionRecords<T extends { order_id: string }>(props: {
  path: 'points/purchases' | 'orders'
  columns: Column<T>[]
  empty: string
}) {
  const { t } = useTranslation()
  const uid = useAuthStore((s) => s.auth.user?.id)
  const [page, setPage] = useState(1)
  const { data, isError, refetch } = useQuery({
    queryKey: ['canvas', uid, props.path, page],
    enabled: !!uid,
    retry: false,
    gcTime: 0,
    refetchOnWindowFocus: true,
    refetchInterval: 30000,
    queryFn: ({ signal }) =>
      readBusiness<Page<T>>(`/api/canvas/${props.path}`, {
        signal,
        params: { page, page_size: size },
        timeout: 8000,
        skipErrorHandler: true,
        skipBusinessError: true,
      }),
  })
  if (isError && !data?.total) return <SubscriptionError retry={refetch} />
  if (!data) return <p role='status'>{t('Loading...')}</p>
  if (!data.total) {
    return (
      <div className='space-y-4 py-12 text-center'>
        <p role='status'>{props.empty}</p>
        {props.path === 'points/purchases' && (
          <Link
            to='/rewards'
            search={{ tab: 'shop' }}
            className={cn(buttonVariants(), 'max-sm:min-h-10')}
          >
            {t('Top up points')}
          </Link>
        )}
      </div>
    )
  }
  return (
    <>
      {isError && <SubscriptionError retry={refetch} />}
      <Rows
        columns={props.columns}
        items={data.items}
        rowKey={(r) => r.order_id}
      />
      {data.total > size ? (
        <Pager total={data.total} page={page} turn={setPage} />
      ) : (
        <p className='text-muted-foreground border-t p-3 text-xs'>
          {t('Beijing time')} · {t('{{count}} records', { count: data.total })}
        </p>
      )}
    </>
  )
}
