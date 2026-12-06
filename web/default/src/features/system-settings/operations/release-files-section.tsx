import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { api } from '@/lib/api'

const platforms = [
  ['desktop-macos-arm64', '桌面端 macOS（M 系列）'],
  ['desktop-macos-x64', '桌面端 macOS（Intel）'],
  ['desktop-windows', '桌面端 Windows'],
  ['android', 'Android'],
  ['ios', 'iOS'],
  ['yuncanvas-macos-arm64', 'YunCanvas macOS（M 系列）'],
  ['yuncanvas-macos-x64', 'YunCanvas macOS（Intel）'],
  ['yuncanvas-windows', 'YunCanvas Windows'],
] as const
const endpoint = '/api/v2/admin/releases'
const queryKey = ['admin', 'release-files'] as const

type ReleaseInput = {
  platform: string
  version: string
  downloadUrl: string
  fileName: string
  notes: string
  published: boolean
}
type Release = ReleaseInput & { id: string; publishedAt: string | null }
type ReleaseEdit = ReleaseInput & { id?: string }
type ApiPage = {
  success: boolean
  message: string
  data: { items: Release[]; total: number }
}
const draft: ReleaseInput = {
  platform: '',
  version: '',
  downloadUrl: '',
  fileName: '',
  notes: '',
  published: false,
}

/** Manage installation package metadata under the site's operations permissions. */
export function ReleaseFilesSection() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [platform, setPlatform] = useState('')
  const [q, setQ] = useState('')
  const [edit, setEdit] = useState<ReleaseEdit | null>(null)
  const [removing, setRemoving] = useState<Release | null>(null)
  const listing = useQuery({
    queryKey,
    queryFn: async () => {
      const { data } = await api.get<ApiPage>(endpoint)
      if (!data.success) throw new Error(data.message)
      return data.data.items
    },
  })
  const mutation = useMutation({
    mutationFn: async (
      operation: { row: ReleaseEdit } | { remove: string }
    ) => {
      if ('remove' in operation) {
        await api.delete(`${endpoint}/${encodeURIComponent(operation.remove)}`)
      } else {
        const { id, ...input } = operation.row
        const { data } = id
          ? await api.put(`${endpoint}/${encodeURIComponent(id)}`, input)
          : await api.post(endpoint, input)
        if (!data.success) throw new Error(data.message)
      }
    },
    onSuccess: async () => {
      setEdit(null)
      setRemoving(null)
      await queryClient.invalidateQueries({ queryKey })
      toast.success(t('Saved successfully'))
    },
  })
  const rows = listing.data ?? []
  const available = platforms.filter(
    ([key]) => !rows.some((row) => row.platform === key)
  )
  const visible = rows.filter(
    (row) =>
      (!platform || row.platform === platform) &&
      [row.platform, row.version, row.fileName, row.notes].some((value) =>
        value.toLowerCase().includes(q.trim().toLowerCase())
      )
  )

  return (
    <section className='space-y-4'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <p className='text-muted-foreground text-sm'>
          {t(
            'Register installation packages and manage the versions visible to clients.'
          )}
        </p>
        <Button
          disabled={
            listing.isPending || listing.isError || available.length === 0
          }
          onClick={() =>
            setEdit({ ...draft, platform: available[0]?.[0] ?? '' })
          }
        >
          {t('Add release file')}
        </Button>
      </div>
      <div className='flex flex-wrap gap-2'>
        <Input
          className='w-64'
          value={q}
          onChange={(event) => setQ(event.target.value)}
          placeholder={t('Search release files')}
          aria-label={t('Search release files')}
        />
        <select
          className='bg-background rounded-md border px-2'
          aria-label={t('Platform')}
          value={platform}
          onChange={(event) => setPlatform(event.target.value)}
        >
          <option value=''>{t('All platforms')}</option>
          {platforms.map(([id, label]) => (
            <option key={id} value={id}>
              {label}
            </option>
          ))}
        </select>
      </div>
      {listing.isError ? (
        <div role='alert' className='text-destructive text-sm'>
          {t('Failed to load release files')}{' '}
          <Button variant='outline' onClick={() => void listing.refetch()}>
            {t('Retry')}
          </Button>
        </div>
      ) : (
        <div className='rounded-md border'>
          <Table aria-busy={listing.isPending}>
            <TableHeader>
              <TableRow>
                <TableHead>{t('Platform')}</TableHead>
                <TableHead>{t('Version')}</TableHead>
                <TableHead>{t('Download URL')}</TableHead>
                <TableHead>{t('Status')}</TableHead>
                <TableHead>{t('Actions')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {!visible.length && (
                <TableRow>
                  <TableCell colSpan={5} className='py-8 text-center'>
                    {listing.isPending
                      ? t('Loading...')
                      : t('No release files')}
                  </TableCell>
                </TableRow>
              )}
              {visible.map((row) => (
                <TableRow key={row.id}>
                  <TableCell>
                    {platforms.find(([id]) => id === row.platform)?.[1] ??
                      row.platform}
                  </TableCell>
                  <TableCell>{row.version}</TableCell>
                  <TableCell>
                    <a
                      className='block max-w-xs truncate underline'
                      href={row.downloadUrl}
                      target='_blank'
                      rel='noreferrer'
                    >
                      {row.fileName || row.downloadUrl}
                    </a>
                  </TableCell>
                  <TableCell>
                    <Badge variant={row.published ? 'default' : 'secondary'}>
                      {row.published ? t('Published') : t('Draft')}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    <div className='flex gap-2'>
                      <Button
                        variant='outline'
                        size='sm'
                        onClick={() => setEdit(row)}
                      >
                        {t('Edit')}
                      </Button>
                      <Button
                        variant='ghost'
                        size='sm'
                        onClick={() => setRemoving(row)}
                      >
                        {t('Delete')}
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
      <Dialog
        open={edit !== null}
        onOpenChange={(open) => {
          if (!open && !mutation.isPending) setEdit(null)
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {edit?.id ? t('Edit release file') : t('Add release file')}
            </DialogTitle>
            <DialogDescription>
              {t('Enter an HTTP or HTTPS download URL, including OSS links.')}
            </DialogDescription>
          </DialogHeader>
          {edit && (
            <form
              className='grid gap-3'
              onSubmit={(event) => {
                event.preventDefault()
                mutation.mutate({ row: edit })
              }}
            >
              <Label htmlFor='release-platform'>{t('Platform')}</Label>
              <select
                id='release-platform'
                className='bg-background h-9 rounded-md border px-2'
                disabled={Boolean(edit.id)}
                value={edit.platform}
                onChange={(event) =>
                  setEdit({ ...edit, platform: event.target.value })
                }
              >
                {(edit.id
                  ? platforms.filter(([id]) => id === edit.platform)
                  : available
                ).map(([id, label]) => (
                  <option key={id} value={id}>
                    {label}
                  </option>
                ))}
              </select>
              <Label htmlFor='release-version'>{t('Version')}</Label>
              <Input
                id='release-version'
                value={edit.version}
                maxLength={64}
                required
                onChange={(event) =>
                  setEdit({ ...edit, version: event.target.value })
                }
              />
              <Label htmlFor='release-url'>{t('Download URL')}</Label>
              <Input
                id='release-url'
                type='url'
                value={edit.downloadUrl}
                maxLength={4096}
                required
                onChange={(event) =>
                  setEdit({ ...edit, downloadUrl: event.target.value })
                }
              />
              <Label htmlFor='release-name'>{t('File name')}</Label>
              <Input
                id='release-name'
                value={edit.fileName}
                maxLength={255}
                onChange={(event) =>
                  setEdit({ ...edit, fileName: event.target.value })
                }
              />
              <Label htmlFor='release-notes'>{t('Release notes')}</Label>
              <Textarea
                id='release-notes'
                value={edit.notes}
                maxLength={5000}
                onChange={(event) =>
                  setEdit({ ...edit, notes: event.target.value })
                }
              />
              <Label className='flex gap-2'>
                <input
                  type='checkbox'
                  checked={edit.published}
                  onChange={(event) =>
                    setEdit({ ...edit, published: event.target.checked })
                  }
                />
                {t('Published')}
              </Label>
              <DialogFooter>
                <Button type='submit' disabled={mutation.isPending}>
                  {t('Save')}
                </Button>
              </DialogFooter>
            </form>
          )}
        </DialogContent>
      </Dialog>
      <Dialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (!open && !mutation.isPending) setRemoving(null)
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t('Delete release file')}</DialogTitle>
            <DialogDescription>
              {t('Clients will stop seeing this download once it is deleted.')}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button
              variant='outline'
              disabled={mutation.isPending}
              onClick={() => setRemoving(null)}
            >
              {t('Cancel')}
            </Button>
            <Button
              variant='destructive'
              disabled={mutation.isPending}
              onClick={() =>
                removing && mutation.mutate({ remove: removing.id })
              }
            >
              {t('Delete')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </section>
  )
}
