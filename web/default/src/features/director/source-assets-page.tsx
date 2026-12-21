import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Navigate } from '@tanstack/react-router'
import {
  ChevronLeft,
  ChevronRight,
  FolderOpen,
  Folder,
  UserRound,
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useDebounce } from '@/hooks/use-debounce'
import { api } from '@/lib/api'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import { ASSET_GRID, SourceAssetCard } from './components/source-asset-card'
import { SourceAssetManager } from './components/source-asset-manager'
import { VirtualAssetsPanel } from './components/virtual-assets-panel'
import { type SourceAsset, uploadSourceAsset } from './source-asset-api'

const PAGE_SIZE = 24

// 切换账号时清空选中的素材和文件，同时隔离列表缓存。
export function SourceAssetsPage() {
  const userId = useAuthStore((state) => state.auth.user?.id)
  if (!userId) {
    return (
      <Navigate
        to='/sign-in'
        search={{ redirect: '/director/source-assets' }}
        replace
      />
    )
  }
  return <SourceLibrary key={userId} userId={userId} />
}

// 原件与审核记录按标签加载，切换后保留原件筛选条件。
function SourceLibrary(props: { userId: number }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const fileInput = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<File>()
  const [selected, setSelected] = useState<SourceAsset>()
  const [isVirtual, setIsVirtual] = useState(false)
  const [page, setPage] = useState(1)
  const [type, setType] = useState('')
  const [search, setSearch] = useState('')
  const term = search.trim().replace(/^asset:\/\//i, '')
  const keyword = useDebounce(term, 300)
  const pendingSearch = keyword !== term
  const listKey = ['source-assets', props.userId, 'originals']
  const query = useQuery({
    queryKey: [...listKey, type, keyword, page],
    enabled: !isVirtual && !pendingSearch,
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
          skipBusinessError: true,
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
    retry: false,
    mutationFn: (file: File) => uploadSourceAsset(file),
    onError: () => toast.error(t('Upload failed')),
    onSuccess: () => {
      setFile(undefined)
      setSearch('')
      setType('')
      setPage(1)
      toast.success(t('Uploaded'))
      void client.invalidateQueries({ queryKey: listKey })
    },
  })

  // 送审成功后切换到方舟素材库，同时刷新原件关联的审核记录。
  function handleSubmitted() {
    setSelected(undefined)
    setIsVirtual(true)
    toast.success(t('Submitted'))
    void client.invalidateQueries({
      queryKey: ['source-assets', props.userId, 'virtual'],
    })
    void client.invalidateQueries({
      queryKey: ['source-assets', props.userId, 'copies'],
    })
  }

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
    <SectionPageLayout fixedContent>
      <SectionPageLayout.Title>
        {t('Source Asset Library')}
        {!isVirtual && query.data && !pendingSearch && (
          <span className='text-muted-foreground ms-2 text-sm font-normal tabular-nums'>
            {total}
          </span>
        )}
      </SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <Tabs
          className='h-full min-h-0 gap-4'
          value={isVirtual ? 'virtual' : 'originals'}
          onValueChange={(value) => setIsVirtual(value === 'virtual')}
        >
          <div className='shrink-0 overflow-x-auto border-b pb-0.5'>
            <TabsList variant='line' aria-label={t('Source Asset Library')}>
              <TabsTrigger value='originals'>
                <Folder aria-hidden />
                {t('Original assets')}
              </TabsTrigger>
              <TabsTrigger value='virtual'>
                <UserRound aria-hidden />
                {t('Ark Asset Library')}
              </TabsTrigger>
            </TabsList>
          </div>
          <TabsContent
            value='originals'
            className='min-h-0 overflow-y-auto p-1'
          >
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
              <div className='flex w-full flex-wrap items-center gap-2 sm:w-auto'>
                <InputGroup className='min-w-36 flex-1 sm:w-64'>
                  <InputGroupInput
                    type='search'
                    maxLength={191}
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
                    className={cn(
                      query.isFetching && 'motion-safe:animate-spin'
                    )}
                  />
                </Button>
                <Button
                  disabled={upload.isPending}
                  onClick={() => fileInput.current?.click()}
                >
                  <Upload aria-hidden data-icon='inline-start' />
                  {upload.isPending ? t('Uploading...') : t('Upload Asset')}
                </Button>
              </div>
            </div>
            {(query.isPending || pendingSearch) && (
              <div
                role='status'
                aria-label={t('Loading...')}
                className={ASSET_GRID}
              >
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
              <ul className={ASSET_GRID}>
                {assets.map((asset) => (
                  <SourceAssetCard
                    key={asset.id}
                    asset={asset}
                    onAction={() => setSelected(asset)}
                  />
                ))}
              </ul>
            )}
            {!isVirtual &&
              !pendingSearch &&
              query.data &&
              (pages > 1 || page > 1) && (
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
                onSubmitted={handleSubmitted}
                onClose={() => setSelected(undefined)}
                onDeleted={() => {
                  setSelected(undefined)
                  if (assets.length === 1 && page > 1) setPage(page - 1)
                  void client.invalidateQueries({ queryKey: listKey })
                }}
              />
            )}
          </TabsContent>
          <TabsContent value='virtual' className='min-h-0 overflow-y-auto p-1'>
            {isVirtual && (
              <VirtualAssetsPanel
                userId={props.userId}
                onSubmitted={handleSubmitted}
              />
            )}
          </TabsContent>
        </Tabs>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
