import {
  useInfiniteQuery,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { Download, ListChecks, RefreshCw, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from '@/components/ui/sheet'
import { canvasTime } from '@/features/rewards/canvas-api'
import { api } from '@/lib/api'
import {
  readBusiness,
  write,
  type BusinessResponse,
} from '@/lib/operation-client'

import { useOperationConfirm } from '../use-operation-confirm'
import type { Page } from './RecordTable'

export type ExportScope =
  | { kind: 'accounts' | 'usage' }
  | { kind: 'batches' | 'flows'; account_id: number }

type Task = {
  id: string
  account_id: number
  account_username?: string
  username: string
  file_name: string
  status: 'pending' | 'running' | 'completed' | 'expired' | 'failed'
  created_at: number
  expires_at: number
  row_count: number
  file_size: number
}

// 创建时只发送列表当前已应用的条件，任务列表按操作人和业务类型隔离，与所在页码无关。
export function ExportTasks(props: {
  uid: number
  scope: ExportScope
  params: Record<string, string | undefined>
  disabled: boolean
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const client = useQueryClient()
  const { kind } = props.scope
  const endpoint = `/api/operation/canvas/exports/${kind}`
  const queryKey = ['operation', props.uid, endpoint]
  const create = useMutation({
    mutationFn: async () => {
      const account =
        'account_id' in props.scope ? props.scope.account_id : undefined
      const { data } = await api.post<BusinessResponse<Task>>(
        endpoint,
        {},
        {
          params: { ...props.params, account_id: account },
          headers: { 'X-Operation': '1' },
          skipErrorHandler: true,
          skipBusinessError: true,
          timeout: 15000,
        }
      )
      if (!data.success) throw new Error(data.message)
    },
    onSuccess: () => {
      toast.success(t('Export queued'))
      void client.invalidateQueries({ queryKey })
      setOpen(true)
    },
    onError: (error) => {
      if (isAxiosError(error) && error.response?.status === 409) {
        toast.info(
          t(
            'An export of this type is already in progress. No new task was created.'
          )
        )
        void client.invalidateQueries({ queryKey })
        setOpen(true)
        return
      }
      toast.error(t('Request failed'))
    },
    retry: false,
  })
  const title = {
    accounts: t('User balances'),
    batches: t('Point batches'),
    flows: t('Point ledger'),
    usage: t('Usage logs'),
  }[kind]
  return (
    <div className='ms-auto flex flex-wrap gap-2 max-sm:[&_button]:min-h-11'>
      <Button
        type='button'
        variant='outline'
        disabled={props.disabled || create.isPending}
        onClick={() => create.mutate()}
      >
        <Download aria-hidden />
        {create.isPending ? t('Processing') : t('Export')}
      </Button>
      <Sheet open={open} onOpenChange={setOpen}>
        <SheetTrigger render={<Button type='button' variant='outline' />}>
          <ListChecks aria-hidden />
          {t('Export tasks')}
        </SheetTrigger>
        <SheetContent className='w-full gap-0 sm:max-w-[30rem]'>
          <SheetHeader className='gap-1 pe-12'>
            <SheetTitle>
              {t('Export tasks')} · {title}
              {'account_id' in props.scope && ` · ${t('All users')}`}
            </SheetTitle>
            <SheetDescription>
              {t(
                'CSV exports use the applied filters. Download links are valid for 24 hours.'
              )}
            </SheetDescription>
          </SheetHeader>
          {open && (
            <TaskList
              endpoint={endpoint}
              queryKey={queryKey}
              accountId={
                'account_id' in props.scope ? props.scope.account_id : undefined
              }
            />
          )}
        </SheetContent>
      </Sheet>
    </div>
  )
}

// 仅在打开抽屉时加载历史，任务结束后停止高频刷新，已过期的文件不能再次下载。
function TaskList(props: {
  endpoint: string
  queryKey: (number | string)[]
  accountId?: number
}) {
  const { t } = useTranslation()
  const review = useOperationConfirm()
  const query = useInfiniteQuery({
    queryKey: props.queryKey,
    initialPageParam: 1,
    queryFn: ({ signal, pageParam }) =>
      readBusiness<Page<Task>>(props.endpoint, {
        params: { page: pageParam, page_size: 20 },
        signal,
        skipErrorHandler: true,
        timeout: 10000,
      }),
    getNextPageParam: (last, pages) =>
      pages.length * 20 < last.total ? pages.length + 1 : undefined,
    refetchInterval: ({ state }) => {
      if (state.error) return false
      const tasks = state.data?.pages.flatMap((page) => page.items) ?? []
      if (tasks.some((r) => r.status === 'pending' || r.status === 'running')) {
        return 2000
      }
      return tasks.some((r) => r.status === 'completed') ? 60000 : false
    },
    gcTime: 0,
    staleTime: 0,
    retry: false,
  })
  const remove = useMutation({
    mutationFn: (task: Task) =>
      write(`${props.endpoint}/${task.id}/delete`, {}, true),
    onSuccess: () => {
      toast.success(t('Export deleted'))
      void query.refetch()
    },
    onError: () => toast.error(t('Failed to delete')),
    retry: false,
  })
  const download = useMutation({
    mutationFn: async (task: Task) => {
      const { data } = await api.get<Blob>(
        `${props.endpoint}/${task.id}/download`,
        {
          responseType: 'blob',
          skipErrorHandler: true,
          timeout: 120000,
        }
      )
      if (!data.type.includes('csv')) throw new Error()
      const link = document.createElement('a')
      link.href = URL.createObjectURL(data)
      link.download = task.file_name
      link.click()
      window.setTimeout(() => URL.revokeObjectURL(link.href), 1000)
    },
    onError: () => {
      toast.error(t('Download failed. Check the task status and try again.'))
      void query.refetch()
    },
    retry: false,
  })
  const labels = {
    pending: t('Queued'),
    running: t('Processing'),
    completed: t('Completed'),
    expired: t('Link expired'),
    failed: t('Failed'),
  }
  const total = query.data?.pages[0]?.total
  const denied =
    isAxiosError(query.error) &&
    [401, 403].includes(query.error.response?.status ?? 0)
  return (
    <>
      <div className='flex items-center justify-between border-b px-4 pb-2'>
        <span className='text-muted-foreground text-sm' aria-live='polite'>
          {total == null || denied
            ? ''
            : t('{{count}} records', { count: total })}
        </span>
        <Button
          type='button'
          size='sm'
          variant='ghost'
          disabled={query.isFetching}
          onClick={() => void query.refetch()}
        >
          <RefreshCw aria-hidden />
          {query.isError ? t('Retry') : t('Refresh')}
        </Button>
      </div>
      <div className='min-h-0 flex-1 divide-y overflow-y-auto overscroll-contain px-4 text-sm'>
        {query.isLoading && (
          <p role='status' className='py-6'>
            {t('Loading...')}
          </p>
        )}
        {query.isError && (
          <p role='alert' className='text-destructive py-6'>
            {t('Request failed')}
          </p>
        )}
        {!query.isError && total === 0 && (
          <p className='text-muted-foreground py-6 text-center'>
            {t('No exports yet')}
          </p>
        )}
        {!denied &&
          query.data?.pages
            .flatMap((page) => page.items)
            .map((task) => {
              const busy =
                task.status === 'pending' || task.status === 'running'
              const ready = task.status === 'completed'
              const bytes = task.file_size
              const fileSize =
                bytes < 1024 ** 2
                  ? `${(bytes / 1024).toFixed(1)} KB`
                  : `${(bytes / 1024 ** 2).toFixed(1)} MB`
              return (
                <article
                  key={task.id}
                  className='space-y-2 py-4 wrap-anywhere tabular-nums'
                >
                  <div className='text-muted-foreground flex flex-wrap items-center gap-x-3 gap-y-1 text-xs'>
                    <strong
                      role='status'
                      className='text-foreground data-[status=completed]:text-success data-[status=failed]:text-destructive data-[status=expired]:text-muted-foreground'
                      data-status={task.status}
                    >
                      {labels[task.status]}
                    </strong>
                    <span>{canvasTime(task.created_at)}</span>
                    {task.account_id > 0 && (
                      <span
                        className='text-foreground data-[current=true]:bg-muted data-[current=true]:font-semibold'
                        data-current={task.account_id === props.accountId}
                      >
                        {task.account_username
                          ? `${t('User')} ${task.account_username}`
                          : `${t('User ID')} ${task.account_id}`}
                      </span>
                    )}
                    <span>
                      {t('Ops ActorID')} {task.username}
                    </span>
                  </div>
                  <p className='font-medium'>{task.file_name}</p>
                  {task.status === 'failed' && (
                    <p className='text-muted-foreground text-sm'>
                      {t('Check the filters in the list, then export again.')}
                    </p>
                  )}
                  {(ready || task.status === 'expired') && (
                    <div className='text-muted-foreground flex flex-wrap gap-x-3 gap-y-1 text-xs'>
                      <span>
                        {t('Rows')} {task.row_count.toLocaleString()}
                      </span>
                      <span>
                        {t('File size')} {fileSize}
                      </span>
                      <span>
                        {t('Link expires')} {canvasTime(task.expires_at)}
                      </span>
                    </div>
                  )}
                  {!busy && (
                    <div className='flex gap-2'>
                      {ready && (
                        <Button
                          type='button'
                          size='sm'
                          variant='outline'
                          aria-label={`${t('Download')} ${task.file_name}`}
                          disabled={download.isPending}
                          onClick={() => download.mutate(task)}
                        >
                          <Download aria-hidden />
                          {download.isPending &&
                          download.variables.id === task.id
                            ? t('Processing')
                            : t('Download')}
                        </Button>
                      )}
                      <Button
                        type='button'
                        size='sm'
                        variant='ghost'
                        aria-label={`${t('Delete')} ${task.file_name}`}
                        className='text-destructive'
                        disabled={remove.isPending || download.isPending}
                        onClick={async () => {
                          if (
                            await review.confirm({
                              title: t('Delete this export?'),
                              description: task.file_name,
                              destructive: true,
                              confirmLabel: t('Delete'),
                            })
                          ) {
                            remove.mutate(task)
                          }
                        }}
                      >
                        <Trash2 aria-hidden />
                        {t('Delete')}
                      </Button>
                    </div>
                  )}
                </article>
              )
            })}
        {!query.isError && query.hasNextPage && (
          <Button
            type='button'
            className='my-4 w-full'
            variant='outline'
            disabled={query.isFetching}
            onClick={() => void query.fetchNextPage()}
          >
            {t('Load more')}
          </Button>
        )}
      </div>
      {review.dialog}
    </>
  )
}
