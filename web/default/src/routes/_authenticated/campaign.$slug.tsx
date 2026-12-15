import { createFileRoute, Link } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { useReach } from '@/features/reach/api'
import { Campaign } from '@/features/reach/Campaign'
import { Exposure } from '@/features/reach/Exposure'
import type { Entry } from '@/features/reach/types'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/_authenticated/campaign/$slug')({
  component: CampaignPage,
})

function CampaignPage() {
  const { slug } = Route.useParams()
  const uid = useAuthStore((s) => s.auth.user?.id)
  return <Page key={`${uid}-${slug}`} slug={slug} />
}

function Page({ slug }: { slug: string }) {
  const { t } = useTranslation()
  const [placement] = useState(() => ({
    Page: 'campaign',
    Visit: crypto.randomUUID(),
  }))
  const q = useReach<Entry>(
    `/campaign/${encodeURIComponent(slug)}?visit=${placement.Visit}`,
    /^[a-z0-9][a-z0-9-]{0,59}$/.test(slug)
  )
  const refresh = q.refetch
  const pending = q.data?.Benefit?.Last?.Status === 'ready'
  useEffect(() => {
    if (!pending) return
    const timer = window.setInterval(() => void refresh(), 2500)
    return () => window.clearInterval(timer)
  }, [pending, refresh])
  return (
    <main className='bg-muted/20 h-full overflow-y-auto p-3'>
      <Link
        to='/rewards'
        className='text-primary mx-auto block max-w-5xl px-3 pt-2 text-sm font-medium'
      >
        ← {t('Rewards center')}
      </Link>
      {q.isLoading && <p className='p-8 text-center'>{t('Loading...')}</p>}
      {q.data && (
        <Exposure key={q.data.Revision} item={q.data} placement={placement}>
          <Campaign item={q.data} />
        </Exposure>
      )}
      {!q.data && !q.isLoading && (
        <p role='alert' className='p-8 text-center'>
          {t('Campaign unavailable')}
        </p>
      )}
    </main>
  )
}
