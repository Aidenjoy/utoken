import {
  useInfiniteQuery,
  useMutation,
  useQueryClient,
} from '@tanstack/react-query'
import { Plus, RefreshCw, UserRound } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Button } from '@/components/ui/button'
import { Empty, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'

import {
  type VirtualAsset,
  deleteLibraryAsset,
  listVirtualAssets,
  reviewErrorMessage,
  reviewForbidden,
} from '../source-asset-api'
import { ASSET_GRID, SourceAssetCard } from './source-asset-card'
import { VirtualAssetDialog } from './virtual-asset-dialog'

// /pg/virtual-assets 固定每批返回至多 100 条，不提供总数。
const PAGE_SIZE = 100

// 按记录分页保留同一原件在不同渠道的审核结果，无法送审时仍可浏览和管理。
export function VirtualAssetsPanel(props: {
  userId: number
  onSubmitted: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [adding, setAdding] = useState(false)
  const [deleting, setDeleting] = useState<VirtualAsset>()
  const listKey = ['source-assets', props.userId, 'virtual']
  const query = useInfiniteQuery({
    queryKey: listKey,
    initialPageParam: 0,
    queryFn: ({ pageParam, signal }) =>
      listVirtualAssets({ start_idx: pageParam }, signal),
    getNextPageParam: (last, _, offset) =>
      last.assets.length === PAGE_SIZE ? offset + PAGE_SIZE : undefined,
    // 只刷新当前凭证下的待审素材，历史渠道的记录不再轮询。
    refetchInterval: (query) =>
      !reviewForbidden(query.state.error) &&
      query.state.data?.pages.some((page) =>
        page.assets.some(
          (item) =>
            item.channel_id > 0 && item.usable && item.status === 'pending'
        )
      )
        ? 15000
        : false,
  })
  const remove = useMutation({
    retry: false,
    mutationFn: deleteLibraryAsset,
    onSuccess: () => {
      setDeleting(undefined)
      toast.success(t('Deleted successfully'))
      void client.invalidateQueries({ queryKey: listKey })
      void client.invalidateQueries({
        queryKey: ['source-assets', props.userId, 'copies'],
      })
    },
    onError: (error) => toast.error(error.message),
  })

  if (reviewForbidden(query.error)) {
    return (
      <Empty role='alert'>
        <EmptyTitle>
          {reviewErrorMessage(query.error) || t('Access Forbidden')}
        </EmptyTitle>
        <Button variant='outline' onClick={() => void query.refetch()}>
          {t('Retry')}
        </Button>
      </Empty>
    )
  }

  // 偏移分页期间可能有新记录插入，按本地主键合并重叠页。
  const assets = new Map<string, VirtualAsset>()
  for (const page of query.data?.pages ?? []) {
    for (const item of page.assets) assets.set(item.id, item)
  }
  const reviewMessage = query.data?.pages.find(
    (page) => page.review_message
  )?.review_message

  return (
    <>
      <div className='mb-4 flex flex-wrap items-center justify-between gap-3'>
        <p
          role='status'
          className='text-muted-foreground text-sm wrap-anywhere'
        >
          {reviewMessage ||
            t(
              'Each channel reviews assets separately. Copy the approved reference for your channel.'
            )}
        </p>
        <div className='flex items-center gap-2'>
          <Button
            variant='outline'
            size='icon'
            aria-label={t('Refresh')}
            title={t('Refresh')}
            disabled={query.isFetching}
            onClick={() => {
              void query.refetch()
            }}
          >
            <RefreshCw
              aria-hidden
              className={cn(query.isFetching && 'motion-safe:animate-spin')}
            />
          </Button>
          <Button
            disabled={query.isPending || !!reviewMessage}
            onClick={() => setAdding(true)}
          >
            <Plus aria-hidden data-icon='inline-start' />
            {t('Add virtual asset')}
          </Button>
        </div>
      </div>
      {query.isPending && (
        <div role='status' aria-label={t('Loading...')} className={ASSET_GRID}>
          {Array.from({ length: 8 }, (_, i) => (
            <Skeleton key={i} className='aspect-square rounded-xl' />
          ))}
        </div>
      )}
      {query.isError && (
        <Empty role='alert'>
          <EmptyTitle>
            {reviewErrorMessage(query.error) || t('Failed to load assets')}
          </EmptyTitle>
          <Button variant='outline' onClick={() => void query.refetch()}>
            {t('Retry')}
          </Button>
        </Empty>
      )}
      {query.isSuccess && !assets.size && (
        <Empty>
          <EmptyMedia variant='icon'>
            <UserRound aria-hidden />
          </EmptyMedia>
          <EmptyTitle>{t('No assets yet')}</EmptyTitle>
        </Empty>
      )}
      {assets.size > 0 && (
        <ul className={ASSET_GRID}>
          {Array.from(assets.values(), (asset) => (
            <SourceAssetCard
              key={asset.id}
              asset={asset}
              onAction={() => setDeleting(asset)}
            />
          ))}
        </ul>
      )}
      {query.hasNextPage && (
        <div className='mt-4 flex justify-center'>
          <Button
            variant='outline'
            disabled={query.isFetching}
            onClick={() => void query.fetchNextPage()}
          >
            {query.isFetchingNextPage ? t('Loading...') : t('Load more')}
          </Button>
        </div>
      )}
      {adding && (
        <VirtualAssetDialog
          userId={props.userId}
          reviewMessage={reviewMessage}
          onClose={() => setAdding(false)}
          onSubmitted={() => {
            setAdding(false)
            props.onSubmitted()
          }}
        />
      )}
      {deleting && (
        <ConfirmDialog
          open
          destructive
          isLoading={remove.isPending}
          title={t('Delete virtual asset')}
          desc={t(
            'Delete virtual asset {{id}}? Its reference may stop working. Originals will be kept.',
            { id: deleting.asset_id || deleting.name }
          )}
          confirmText={t('Delete')}
          onOpenChange={(open) => {
            if (!open && !remove.isPending) setDeleting(undefined)
          }}
          handleConfirm={() => remove.mutate(deleting)}
        />
      )}
    </>
  )
}
