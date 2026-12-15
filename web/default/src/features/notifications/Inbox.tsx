import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Bell, CheckCheck, MailOpen } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Switch } from '@/components/ui/switch'
import { write, type Row } from '@/features/operation/lib/api'
import { api } from '@/lib/api'
import { useAuthStore } from '@/stores/auth-store'

import { messageTypes, type InboxData } from './lib/schema'
import { Pager } from './Pager'

const categories = {
  '': 'All messages',
  points: 'Points',
  creation: 'Creation',
  commerce: 'Orders and membership',
  marketing: 'Promotions',
  system: 'System',
}

function useInbox<T>(path: string) {
  const uid = useAuthStore((s) => s.auth.user?.id)
  return useQuery({
    queryKey: ['inbox', uid, path],
    enabled: !!uid,
    refetchInterval: 30000,
    staleTime: 5000,
    retry: false,
    queryFn: async ({ signal }) => {
      const { data } = await api.get<{
        success: boolean
        data: T
        message: string
      }>(`/api/messages/${path}`, {
        signal,
        timeout: 8000,
        skipErrorHandler: true,
        skipBusinessError: true,
        disableDuplicate: true,
      })
      if (!data.success) throw new Error(data.message)
      return data.data
    },
  })
}

// Hide the entry when disabled without blocking the rest of the workspace.
export function MessageLink() {
  const { t } = useTranslation()
  const { data } = useInbox<{ Enabled: boolean; Unread: number }>('unread')
  if (!data?.Enabled) return null
  return (
    <Link
      to='/messages'
      title={t('Message center')}
      className='text-muted-foreground hover:bg-muted relative inline-flex size-8 shrink-0 items-center justify-center rounded-lg'
    >
      <Bell aria-hidden='true' className='size-4' />
      <span className='sr-only'>{t('Message center')}</span>
      {data.Unread > 0 && (
        <span className='bg-primary text-primary-foreground absolute -top-0.5 -right-1 rounded-full px-1 text-[10px] leading-4 font-semibold'>
          {data.Unread > 99 ? '99+' : data.Unread}
        </span>
      )}
    </Link>
  )
}

export function Inbox() {
  const { t } = useTranslation()
  const [index, go] = useState(0)
  const [category, select] = useState('')
  const { data, isError, isLoading } = useInbox<InboxData>(
    `list?category=${category}&page=${index}`
  )
  const client = useQueryClient()
  const mutation = useMutation({
    mutationFn: ({ action, body }: { action: string; body: Row }) =>
      write(`/api/messages/${action}`, body),
    onSuccess: () => client.invalidateQueries({ queryKey: ['inbox'] }),
    onError: (err) => toast.error(err.message),
  })
  return (
    <main className='h-full overflow-y-auto'>
      <div className='mx-auto max-w-3xl space-y-5 px-4 py-6 md:p-9'>
        <header className='flex flex-wrap items-center justify-between gap-3'>
          <h1 className='flex items-center gap-2 text-2xl font-semibold'>
            <Bell aria-hidden='true' className='size-5' />
            {t('Message center')}
            {!!data?.Unread && (
              <span
                className='bg-primary/10 text-primary rounded-full px-2 text-sm font-medium'
                aria-live='polite'
              >
                {data.Unread}
              </span>
            )}
          </h1>
          <Button
            size='sm'
            variant='outline'
            disabled={mutation.isPending || !data?.Unread}
            onClick={() => mutation.mutate({ action: 'read-all', body: {} })}
          >
            <CheckCheck aria-hidden='true' />
            {t('Mark all as read')}
          </Button>
        </header>
        <section className='bg-muted/60 flex items-center justify-between gap-5 rounded-xl p-4 text-sm'>
          <div>
            <h2 id='marketing-label' className='font-medium'>
              {t('Receive marketing messages')}
            </h2>
            <p className='text-muted-foreground mt-1 text-xs'>
              {t('Account, payment and points updates are unaffected.')}
            </p>
          </div>
          <Switch
            aria-labelledby='marketing-label'
            disabled={!data || mutation.isPending}
            checked={data?.Marketing ?? false}
            onCheckedChange={(v) =>
              mutation.mutate({ action: 'preference', body: { Marketing: v } })
            }
          />
        </section>
        <div className='flex flex-wrap gap-1'>
          {Object.entries(categories).map(([key, label]) => (
            <Button
              key={label}
              size='sm'
              variant={key === category ? 'default' : 'ghost'}
              aria-pressed={key === category}
              onClick={() => {
                select(key)
                go(0)
              }}
            >
              {t(label)}
            </Button>
          ))}
        </div>
        {isLoading && <p role='status'>{t('Loading...')}</p>}
        {isError && <p role='alert'>{t('Could not load messages')}</p>}
        {data && !data.Rows.length && (
          <div className='text-muted-foreground flex flex-col items-center gap-3 py-14 text-sm'>
            <MailOpen aria-hidden='true' className='size-8' />
            {t('No messages yet')}
          </div>
        )}
        <div className='divide-y'>
          {data?.Rows.map((r) => (
            <article key={r.ID} className='space-y-2 py-5 wrap-anywhere'>
              <div className='text-muted-foreground flex flex-wrap items-center justify-between gap-2 text-xs'>
                <span className='flex items-center gap-2'>
                  {!r.ReadAt && (
                    <span
                      aria-hidden='true'
                      className='size-2 rounded-full bg-blue-500'
                    />
                  )}
                  {t(messageTypes[r.Kind])} ·{' '}
                  {r.ReadAt ? t('Read') : t('Unread')}
                </span>
                <time dateTime={r.CreateTime}>
                  {new Date(r.CreateTime).toLocaleString()}
                </time>
              </div>
              <h2
                className={r.ReadAt ? 'text-muted-foreground' : 'font-semibold'}
              >
                {r.Title}
              </h2>
              <p className='text-sm leading-relaxed whitespace-pre-wrap'>
                {r.Body}
              </p>
              <div className='flex items-center gap-3'>
                {r.Target && /^\/[a-z0-9_-]/i.test(r.Target) && (
                  <a
                    href={r.Target}
                    className='text-primary text-sm font-medium hover:underline'
                  >
                    {t('View details')} →
                  </a>
                )}
                {!r.ReadAt && (
                  <Button
                    size='sm'
                    variant='outline'
                    disabled={mutation.isPending}
                    onClick={() =>
                      mutation.mutate({ action: 'read', body: { ID: r.ID } })
                    }
                  >
                    {t('Mark as read')}
                  </Button>
                )}
              </div>
            </article>
          ))}
        </div>
        {data && <Pager index={index} go={go} total={data.Total} />}
      </div>
    </main>
  )
}
