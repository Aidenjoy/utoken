import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useOperationConfirm } from '@/features/operation/use-operation-confirm'
import { operationRequestId, write } from '@/lib/operation-client'

import { base, useRewards } from './api'

type Offer = {
  Name: string
  Code: string
  Count: number
  Amount: number
  Friend: number
  Trigger: string
  Tiers: string
  Days: number
  Task: string
}
type Summary = {
  Redeemed: number
  Bind: boolean
  Offers: Offer[] | null
  Redeem: boolean
  Invited: number
  Valid: number
  Paid: number
}
type History = {
  Total: number
  Usernames?: Record<string, string>
  Rows: {
    ID: string
    UserID: number
    Hint: string
    Amount: number
    Expected: number
    Paid: number
    Status: string
    RewardStatus: string
    CreateTime: string
  }[]
}

// Keep invitation attribution in this tab until the signed-in user confirms binding.
export function Growth() {
  const { t } = useTranslation()
  const { confirm, dialog } = useOperationConfirm()
  const client = useQueryClient()
  const summary = useRewards<Summary>('growth', 10000)
  const [invite, setInvite] = useState(
    () => sessionStorage.getItem('yh-invite') ?? ''
  )
  const [code, setCode] = useState('')
  const [busy, lock] = useState(false)
  const [request, setRequest] = useState(() => operationRequestId())
  const [page, go] = useState(1)
  const [history, choose] = useState('invites')
  const records = useRewards<History>(`${history}?page=${page}`, 10000)
  const data = summary.data
  async function submit(bind: boolean) {
    if (busy) return
    lock(true)
    try {
      if (bind) {
        await write(`${base}bind`, { Code: invite.trim() })
        sessionStorage.removeItem('yh-invite')
        setInvite('')
      } else {
        const body = { Code: code.trim(), RequestID: request }
        const check = await write(`${base}check`, body, true)
        if (
          !(await confirm({
            title: t('Confirm redemption'),
            confirmLabel: t('Confirm redemption'),
            rows: [{ label: t('Ops Amount'), value: `+${check.Amount}` }],
          }))
        ) {
          return
        }
        await write(
          `${base}redeem`,
          { ...body, Revision: check.Revision },
          true
        )
        setRequest(operationRequestId())
        setCode('')
        choose('redeemed')
        go(1)
      }
      await client.invalidateQueries({ queryKey: ['rewards'] })
      toast.success(t('Saved'))
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      lock(false)
    }
  }
  if (!data) {
    return summary.error ? <p role='alert'>{t('Records unavailable')}</p> : null
  }
  if (
    !data.Offers?.length &&
    !data.Redeemed &&
    !data.Bind &&
    !data.Redeem &&
    !data.Invited &&
    !data.Paid &&
    !records.data?.Total &&
    history === 'invites'
  ) {
    return null
  }
  return (
    <section className='space-y-4'>
      {dialog}
      {data.Offers?.map((o) => (
        <article
          key={o.Code}
          className='bg-card space-y-3 rounded-xl border p-5'
        >
          <h2 className='text-lg font-semibold'>{o.Name}</h2>
          <p>
            {t(`Ops ${o.Trigger}`)} {o.Task} · {o.Days} {t('Days')} ·{' '}
            {t('Ops Amount')} +{o.Amount} · {t('Ops FriendPoints')} +{o.Friend}
          </p>
          {o.Tiers && (
            <p>
              {t('Ops Tiers')} {o.Tiers} · {t('Growth Valid')} {o.Count}
            </p>
          )}
          <code className='block break-all'>{o.Code}</code>
          <Button
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(
                  `${location.origin}/sign-in?redirect=%2Frewards&invite=${
                    o.Code
                  }`
                )
                toast.success(t('Copied'))
              } catch {
                toast.error(t('Copy failed'))
              }
            }}
          >
            {t('Copy invitation link')}
          </Button>
        </article>
      ))}
      <div className='grid gap-3 sm:grid-cols-2'>
        {data.Bind && (
          <div className='flex gap-2'>
            <Input
              aria-label={t('Invitation code')}
              placeholder={t('Invitation code')}
              value={invite}
              onChange={(e) => setInvite(e.target.value)}
            />
            <Button
              disabled={busy || !invite}
              onClick={() => void submit(true)}
            >
              {t('Bind invitation')}
            </Button>
          </div>
        )}
        {data.Redeem && (
          <div className='flex gap-2'>
            <Input
              autoComplete='off'
              aria-label={t('Redemption code')}
              placeholder={t('Redemption code')}
              value={code}
              onChange={(e) => {
                setCode(e.target.value)
                setRequest(operationRequestId())
              }}
            />
            <Button disabled={busy || !code} onClick={() => void submit(false)}>
              {t('Confirm redemption')}
            </Button>
          </div>
        )}
      </div>
      <p>
        {t('Growth Invited')} {data.Invited} · {t('Growth Valid')} {data.Valid}{' '}
        · {t('Growth Paid')} {data.Paid}
      </p>
      {['invites', 'redeemed'].map((k) => (
        <Button
          key={k}
          variant={history === k ? 'default' : 'ghost'}
          onClick={() => {
            choose(k)
            go(1)
          }}
        >
          {t(`Growth ${k}`)}
        </Button>
      ))}
      {records.error && <p role='alert'>{t('Records unavailable')}</p>}
      {records.data?.Rows?.map((r) => (
        <p className='bg-card rounded-lg border p-3 break-all' key={r.ID}>
          {new Date(r.CreateTime).toLocaleDateString()} ·{' '}
          {history === 'invites' ? (
            <>
              {records.data?.Usernames?.[r.UserID] || t('Unknown user')} ·{' '}
              {t(`Growth ${r.Status}`)} · {t('Growth Expected')} {r.Expected} ·{' '}
              {t('Growth Paid')} {r.Paid}{' '}
              {r.RewardStatus &&
                t(`Ops ${r.RewardStatus}`, { defaultValue: r.RewardStatus })}
            </>
          ) : (
            <>
              ***{r.Hint} +{r.Amount}
            </>
          )}
        </p>
      ))}
      {records.data && records.data.Total > 50 && (
        <div>
          <Button disabled={page === 1} onClick={() => go(page - 1)}>
            {t('Previous')}
          </Button>{' '}
          {page}{' '}
          <Button
            disabled={page * 50 >= records.data.Total}
            onClick={() => go(page + 1)}
          >
            {t('Next')}
          </Button>
        </div>
      )}
    </section>
  )
}
