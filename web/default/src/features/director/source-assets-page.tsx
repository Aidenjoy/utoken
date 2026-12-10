import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'
import { copyToClipboard } from '@/lib/copy-to-clipboard'

interface ChannelCopy {
  id: number
  channel_id: number
  asset_id: string
  status: string
}

interface AssetProvider {
  id: number
  name: string
}

interface SourceAsset {
  id: number
  ref_id: string
  name: string
  source_url: string
  asset_type: 'Image' | 'Video' | 'Audio'
  channels: ChannelCopy[]
}

export function SourceAssetsPage() {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [offset, setOffset] = useState(0)
  const [file, setFile] = useState<File>()
  const [confirmDelete, setConfirmDelete] = useState<number>()
  const [channel, setChannel] = useState('')
  const pageSize = 100
  const providers = useQuery({
    queryKey: ['source-asset-providers'],
    queryFn: async () => {
      const { data } = await api.get<{ providers: AssetProvider[] }>('/pg/assets/providers')
      return data.providers
    },
  })
  const sync = useMutation({
    mutationFn: async (id: number) => {
      const { data } = await api.post<{ sync_tasks: { status: string; error?: string }[] }>(
        '/pg/source-assets/sync', { source_asset_id: id, channel_ids: [Number(channel)] }
      )
      const failure = data.sync_tasks.find((task) => task.status === 'failed')
      if (failure) throw new Error(failure.error || t('Operation failed'))
    },
    onSuccess: () => client.invalidateQueries({ queryKey: ['source-assets'] }),
    onError: (error) => toast.error(error.message),
  })
  const removeCopy = useMutation({
    mutationFn: (id: number) => api.delete('/pg/assets/' + id),
    onSuccess: () => client.invalidateQueries({ queryKey: ['source-assets'] }),
  })
  const query = useQuery({
    queryKey: ['source-assets', offset],
    refetchInterval: (result) => result.state.data?.some((asset) =>
      asset.channels?.some((copy) => copy.status === 'pending')) ? 15000 : false,
    queryFn: async () => {
      const { data } = await api.get<{ assets: SourceAsset[] }>('/pg/source-assets', {
        params: { start_idx: offset },
      })
      return data.assets
    },
  })
  const upload = useMutation({
    mutationFn: async (selected: File) => {
      const body = new FormData()
      body.append('file', selected)
      const type = selected.type.split('/')[0]
      if (type === 'image') body.append('asset_type', 'Image')
      if (type === 'video') body.append('asset_type', 'Video')
      if (type === 'audio') body.append('asset_type', 'Audio')
      await api.post('/pg/source-assets/upload', body)
    },
    onSuccess: async () => {
      setFile(undefined)
      setOffset(0)
      await client.invalidateQueries({ queryKey: ['source-assets'] })
    },
  })
  const remove = useMutation({
    mutationFn: (id: number) => api.delete('/pg/source-assets/' + id),
    onSuccess: async () => {
      setConfirmDelete(undefined)
      await client.invalidateQueries({ queryKey: ['source-assets'] })
    },
  })

  return (
    <section className='space-y-4'>
      <h1 className='text-xl font-semibold'>{t('Asset library')}</h1>
      <form className='flex flex-wrap items-center gap-2' onSubmit={(event) => {
        event.preventDefault()
        if (file) upload.mutate(file)
      }}>
        <Input key={upload.submittedAt && upload.isSuccess ? upload.submittedAt : 0} type='file' accept='image/*,video/*,audio/*'
          className='max-w-sm' aria-label={t('Upload')}
          onChange={(event) => setFile(event.target.files?.[0])} />
        <Button type='submit' disabled={!file || upload.isPending}>{t('Upload')}</Button>
      </form>
      {providers.data?.length ? (
        <label className='flex flex-wrap items-center gap-2 text-sm'>
          {t('Asset provider')}
          <select className='rounded-md border bg-background p-2' value={channel}
            onChange={(event) => setChannel(event.target.value)}>
            <option value=''>—</option>
            {providers.data.map((provider) => (
              <option key={provider.id} value={provider.id}>{provider.name}</option>
            ))}
          </select>
        </label>
      ) : null}
      {query.isPending && <p role='status'>{t('Loading...')}</p>}
      {query.isError && <p role='alert'>{t('Failed to load assets')}</p>}
      {query.data?.length === 0 && <p>{t('No assets yet')}</p>}
      <ul className='grid gap-3 sm:grid-cols-2 lg:grid-cols-3'>
        {query.data?.map((asset) => (
          <li key={asset.id} className='space-y-2 rounded-lg border p-3'>
            <a className='block truncate font-medium underline' href={asset.source_url}
              target='_blank' rel='noreferrer'>{asset.name}</a>
            {asset.asset_type === 'Image' && (
              <img className='aspect-video w-full rounded object-contain' src={asset.source_url} alt={asset.name} loading='lazy' />
            )}
            {asset.asset_type === 'Video' && (
              <video className='aspect-video w-full rounded' src={asset.source_url} controls preload='none' aria-label={asset.name} />
            )}
            {asset.asset_type === 'Audio' && (
              <audio className='w-full' src={asset.source_url} controls preload='none' aria-label={asset.name} />
            )}
            <div className='flex flex-wrap gap-2'>
              <Button variant='outline' onClick={() => {
                const reference = 'asset://' + (asset.ref_id || 'yun-' + asset.id)
                void copyToClipboard(reference).then((copied) => {
                  if (copied) toast.success(t('Copied'))
                  else toast.error(t('Operation failed'))
                })
              }}>{t('Copy')}</Button>
              {channel && <Button variant='outline' disabled={sync.isPending}
                onClick={() => sync.mutate(asset.id)}>{t('Sync asset')}</Button>}
              {confirmDelete === asset.id ? (
                <>
                  <Button variant='destructive' disabled={remove.isPending} onClick={() => remove.mutate(asset.id)}>{t('Delete')}</Button>
                  <Button variant='outline' onClick={() => setConfirmDelete(undefined)}>{t('Cancel')}</Button>
                </>
              ) : (
                <Button variant='outline' onClick={() => setConfirmDelete(asset.id)}>{t('Delete')}</Button>
              )}
            </div>
            {asset.channels?.length ? (
              <ul className='space-y-2 text-sm'>
                {asset.channels.map((copy) => (
                  <li key={copy.id} className='flex flex-wrap items-center gap-2 border-t pt-2'>
                    <span>{providers.data?.find((provider) => provider.id === copy.channel_id)?.name ?? copy.channel_id}</span>
                    <span>{copy.status === 'active' ? t('Active') : copy.status === 'failed' ? t('Failed') : t('Pending')}</span>
                    {copy.status === 'active' && <Button size='sm' variant='outline'
                      onClick={() => {
                        void copyToClipboard('asset://' + copy.asset_id).then((copied) => {
                          if (copied) toast.success(t('Copied'))
                          else toast.error(t('Operation failed'))
                        })
                      }}>{t('Copy')}</Button>}
                    {confirmDelete === -copy.id ? (
                      <>
                        <Button size='sm' variant='destructive' disabled={removeCopy.isPending}
                          onClick={() => removeCopy.mutate(copy.id, { onSuccess: () => setConfirmDelete(undefined) })}>{t('Delete')}</Button>
                        <Button size='sm' variant='outline' onClick={() => setConfirmDelete(undefined)}>{t('Cancel')}</Button>
                      </>
                    ) : <Button size='sm' variant='outline' onClick={() => setConfirmDelete(-copy.id)}>{t('Delete')}</Button>}
                  </li>
                ))}
              </ul>
            ) : null}
          </li>
        ))}
      </ul>
      <div className='flex gap-2'>
        <Button variant='outline' disabled={offset === 0 || query.isFetching}
          onClick={() => setOffset((value) => value - pageSize)}>{t('Previous')}</Button>
        <Button variant='outline' disabled={query.data?.length !== pageSize || query.isFetching}
          onClick={() => setOffset((value) => value + pageSize)}>{t('Next')}</Button>
      </div>
    </section>
  )
}
