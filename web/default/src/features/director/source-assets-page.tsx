import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ChevronLeft,
  ChevronRight,
  FolderOpen,
  RefreshCw,
  Search,
  Upload,
} from 'lucide-react'
import { useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { PageFooterPortal, SectionPageLayout } from '@/components/layout'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Empty, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import {
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
} from '@/components/ui/input-group'
import { Skeleton } from '@/components/ui/skeleton'
import { useDebounce } from '@/hooks/use-debounce'
import { api } from '@/lib/api'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import {
  SourceAssetCard,
  type SourceAsset,
} from './components/source-asset-card'
import { SourceAssetManager } from './components/source-asset-manager'

const PAGE_SIZE = 24
const GRID =
  'grid grid-cols-[repeat(auto-fill,minmax(min(100%,15rem),1fr))] gap-4'

// 切换账号时清空选中的素材和文件，同时隔离列表缓存。
export function SourceAssetsPage() {
  const userId = useAuthStore((state) => state.auth.user?.id)
  if (!userId) return null
  return <SourceLibrary key={userId} userId={userId} />
}

// 列表只查询原件，渠道副本和同步操作由单条素材的管理弹窗按需加载。
function SourceLibrary(props: { userId: number }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const fileInput = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<File>()
  const [selected, setSelected] = useState<SourceAsset>()
  const [page, setPage] = useState(1)
  const [type, setType] = useState('')
  const [search, setSearch] = useState('')
  const term = search.trim().replace(/^asset:\/\//i, '')
  const keyword = useDebounce(term, 300)
  const pendingSearch = keyword !== term
  const listKey = ['source-assets', props.userId, 'originals']
  const query = useQuery({
    queryKey: [...listKey, type, keyword, page],
    enabled: !pendingSearch,
    queryFn: async ({ signal }) => {
      const { data } = await api.get<{ assets: SourceAsset[]; total: number }>(
        '/pg/source-assets',
        {
          params: {
            view: 'originals',
            start_idx: (page - 1) * PAGE_SIZE,
            asset_type: type,
            keyword,
          },
          signal,
          skipErrorHandler: true,
          disableDuplicate: true,
        }
      )
      if (!Array.isArray(data?.assets) || typeof data.total !== 'number') {
        throw new Error(t('Failed to load assets'))
      }
      return data
    },
  })
  const upload = useMutation({
    mutationFn: async (file: File) => {
      const body = new FormData()
      body.append('file', file)
      const media = file.type.split('/')[0]
      if (media === 'image') body.append('asset_type', 'Image')
      if (media === 'video') body.append('asset_type', 'Video')
      if (media === 'audio') body.append('asset_type', 'Audio')
      const { data } = await api.post<SourceAsset>(
        '/pg/source-assets/upload',
        body
      )
      if (!data?.id) throw new Error(t('Upload failed'))
    },
    onSuccess: () => {
      setFile(undefined)
      setSearch('')
      setType('')
      setPage(1)
      toast.success(t('Uploaded'))
      void client.invalidateQueries({ queryKey: listKey })
    },
  })

  const assets = query.data?.assets ?? []
  const total = query.data?.total ?? 0
  const pages = Math.max(1, Math.ceil(total / PAGE_SIZE))
  const filters = [
    { value: '', label: t('All') },
    { value: 'Image', label: t('Image') },
    { value: 'Video', label: t('Video') },
    { value: 'Audio', label: t('Audio') },
  ]

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {t('Source Asset Library')}
        {query.data && !pendingSearch && (
          <span className='text-muted-foreground ms-2 text-sm font-normal tabular-nums'>
            {total}
          </span>
        )}
      </SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        <Button
          variant='outline'
          size='icon'
          aria-label={t('Refresh')}
          title={t('Refresh')}
          disabled={query.isFetching || pendingSearch}
          onClick={() => void query.refetch()}
        >
          <RefreshCw
            aria-hidden
            className={cn(query.isFetching && 'motion-safe:animate-spin')}
          />
        </Button>
        <Button
          disabled={upload.isPending}
          onClick={() => fileInput.current?.click()}
        >
          <Upload aria-hidden data-icon='inline-start' />
          {upload.isPending ? t('Uploading...') : t('Upload Asset')}
        </Button>
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <input
          ref={fileInput}
          hidden
          type='file'
          accept='image/*,video/*,audio/*'
          onChange={(event) => {
            const file = event.currentTarget.files?.[0]
            event.currentTarget.value = ''
            setFile(file)
          }}
        />
        {file && (
          <Dialog
            open
            onOpenChange={(open) => {
              if (!open && !upload.isPending) setFile(undefined)
            }}
          >
            <DialogContent showCloseButton={!upload.isPending}>
              <DialogHeader>
                <DialogTitle>{t('Upload Asset')}</DialogTitle>
                <DialogDescription className='wrap-anywhere'>
                  {file.name}
                </DialogDescription>
              </DialogHeader>
              <DialogFooter>
                <Button
                  variant='outline'
                  disabled={upload.isPending}
                  onClick={() => setFile(undefined)}
                >
                  {t('Cancel')}
                </Button>
                <Button
                  disabled={upload.isPending}
                  onClick={() => upload.mutate(file)}
                >
                  {upload.isPending ? t('Uploading...') : t('Upload')}
                </Button>
              </DialogFooter>
            </DialogContent>
          </Dialog>
        )}
        <div className='mb-4 flex flex-wrap items-center justify-between gap-3'>
          <div className='bg-muted flex max-w-full gap-1 overflow-x-auto rounded-lg p-1'>
            {filters.map((filter) => (
              <Button
                key={filter.value}
                size='sm'
                aria-pressed={type === filter.value}
                variant={type === filter.value ? 'outline' : 'ghost'}
                onClick={() => {
                  setType(filter.value)
                  setPage(1)
                }}
              >
                {filter.label}
              </Button>
            ))}
          </div>
          <InputGroup className='w-full sm:w-72'>
            <InputGroupInput
              type='search'
              value={search}
              placeholder={t('Search by name or reference ID')}
              aria-label={t('Search by name or reference ID')}
              onChange={(event) => {
                setSearch(event.target.value)
                setPage(1)
              }}
            />
            <InputGroupAddon>
              <Search aria-hidden />
            </InputGroupAddon>
          </InputGroup>
        </div>
        {(query.isPending || pendingSearch) && (
          <div role='status' aria-label={t('Loading...')} className={GRID}>
            {Array.from({ length: 8 }, (_, i) => (
              <Skeleton key={i} className='aspect-square rounded-xl' />
            ))}
          </div>
        )}
        {!pendingSearch && query.isError && (
          <Empty role='alert'>
            <EmptyTitle>{t('Failed to load assets')}</EmptyTitle>
            <Button variant='outline' onClick={() => void query.refetch()}>
              {t('Retry')}
            </Button>
          </Empty>
        )}
        {!pendingSearch && query.isSuccess && assets.length === 0 && (
          <Empty>
            <EmptyMedia variant='icon'>
              <FolderOpen aria-hidden />
            </EmptyMedia>
            <EmptyTitle>
              {type || keyword ? t('No results found') : t('No assets yet')}
            </EmptyTitle>
            {(type || keyword || page > 1) && (
              <Button
                variant='outline'
                onClick={() => {
                  setType('')
                  setSearch('')
                  setPage(1)
                }}
              >
                {t('Clear filters')}
              </Button>
            )}
          </Empty>
        )}
        {!pendingSearch && assets.length > 0 && (
          <ul className={GRID}>
            {assets.map((asset) => (
              <SourceAssetCard
                key={asset.id}
                asset={asset}
                onManage={setSelected}
              />
            ))}
          </ul>
        )}
        {!pendingSearch && query.data && (pages > 1 || page > 1) && (
          <PageFooterPortal>
            <div className='flex items-center justify-center gap-3'>
              <Button
                size='icon'
                variant='outline'
                disabled={page <= 1}
                aria-label={t('Previous page')}
                onClick={() => setPage(page - 1)}
              >
                <ChevronLeft aria-hidden />
              </Button>
              <span className='text-sm tabular-nums' aria-live='polite'>
                {page} / {pages}
              </span>
              <Button
                size='icon'
                variant='outline'
                disabled={page >= pages}
                aria-label={t('Next page')}
                onClick={() => setPage(page + 1)}
              >
                <ChevronRight aria-hidden />
              </Button>
            </div>
          </PageFooterPortal>
        )}
        {selected && (
          <SourceAssetManager
            asset={selected}
            userId={props.userId}
            onClose={() => setSelected(undefined)}
            onDeleted={() => {
              setSelected(undefined)
              if (assets.length === 1 && page > 1) setPage(page - 1)
              void client.invalidateQueries({ queryKey: listKey })
            }}
          />
        )}
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
