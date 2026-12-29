import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { isAxiosError } from 'axios'
import {
  Bell,
  CalendarRange,
  ChevronRight,
  CirclePlus,
  Gem,
  Headset,
  ListOrdered,
  ReceiptText,
  Zap,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'

import { useRewards, type Wallet } from './api'
import {
  canvasTime,
  formatPoints,
  pointCategories,
  useCanvasPanel,
  usePointLabels,
} from './canvas-api'
import { OrderDialog, SupportDialog } from './PointDialogs'

// 入口常驻，余额按面板返回的积分分类展示。原活动的待领取提醒保留。
export function WalletLink() {
  const { t } = useTranslation()
  const { data: panel, isError, error, refetch } = useCanvasPanel()
  const { data: wallet } = useRewards<Wallet>('wallet')
  const [open, setOpen] = useState(false)
  const [dialog, setDialog] = useState<'support' | 'order'>()
  const labels = usePointLabels()
  const client = useQueryClient()
  useEffect(() => {
    const refresh = () => {
      void client.invalidateQueries({ queryKey: ['canvas'] })
      void client.invalidateQueries({ queryKey: ['rewards'] })
    }
    window.addEventListener('canvas-balance-changed', refresh)
    return () => window.removeEventListener('canvas-balance-changed', refresh)
  }, [client])
  // 仅能查看账本的历史桌面会话继续使用原授权，不提供新消费动作。
  if (isAxiosError(error) && error.response?.status === 403) {
    return (
      <Link
        to='/rewards'
        search={{ tab: 'ledger' }}
        className='flex items-center gap-1 text-sm tabular-nums'
        aria-label={t('Account ledger')}
      >
        <ReceiptText className='size-4' />
        {formatPoints(wallet?.Balance)}
      </Link>
    )
  }
  const member = panel?.membership
  const active = member?.status === 'active'
  const title = active ? member.name : t('Join membership')
  const inactiveTitle =
    member?.status === 'expired'
      ? t('Membership expired')
      : t('No active membership')
  const total = formatPoints(panel?.balance.total)
  const action =
    'hover:bg-muted flex min-h-10 w-full items-center gap-2 rounded-md px-2 text-start text-sm [&>svg]:size-4 [&>svg:last-child]:ms-auto'
  const pill =
    'bg-muted/60 hover:bg-muted inline-flex h-8 shrink-0 items-center justify-center gap-1.5 rounded-full px-2 font-medium sm:px-3'
  return (
    <div className='flex shrink-0 items-center gap-1 text-sm sm:gap-2'>
      <Link
        to='/rewards'
        search={{ tab: 'shop' }}
        aria-label={t('Points store')}
        className={pill}
      >
        <CirclePlus className='size-4 text-blue-500' />
        <span className='hidden lg:inline'>{t('Points store')}</span>
      </Link>
      <Link
        to='/rewards'
        search={{ tab: 'plans' }}
        aria-label={title}
        title={title}
        className={pill}
      >
        <Gem className='size-4 text-blue-500' />
        <span className='hidden max-w-32 truncate lg:inline'>{title}</span>
      </Link>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger
          openOnHover
          delay={130}
          closeDelay={200}
          aria-label={`${t('Available points')} ${total}`}
          className={`${pill} tabular-nums`}
        >
          <Zap className='size-4 fill-amber-400 text-amber-400' />
          <span className='shrink-0 text-xs whitespace-nowrap sm:text-sm'>
            {total}
          </span>
        </PopoverTrigger>
        <PopoverContent
          align='end'
          collisionPadding={10}
          className='max-h-[var(--available-height)] w-80 max-w-[calc(100vw-20px)] gap-3 overflow-y-auto p-4'
        >
          <PopoverTitle>{t('Personal membership')}</PopoverTitle>
          {panel && member && (
            <>
              <div className='bg-muted/60 flex items-center justify-between gap-2 rounded-lg p-3'>
                <div className='min-w-0 space-y-1'>
                  <p className='font-semibold break-words'>
                    {active ? member.name : inactiveTitle}
                  </p>
                  <p className='text-muted-foreground text-xs'>
                    {member.expires_at
                      ? `${t('Expires on')} ${canvasTime(
                          member.expires_at
                        ).slice(0, 10)}`
                      : t('Points granted every 31 days')}
                  </p>
                  {active && (
                    <p className='text-muted-foreground text-xs'>
                      {member.auto_renew
                        ? t('Auto-renewal on')
                        : t('Auto-renewal off')}
                    </p>
                  )}
                </div>
                <Link
                  to='/rewards'
                  search={{ tab: 'plans' }}
                  onClick={() => setOpen(false)}
                  className='bg-primary text-primary-foreground shrink-0 rounded-md px-3 py-2 text-xs font-medium'
                >
                  {active ? t('View plans') : title}
                </Link>
              </div>
              <dl className='space-y-2 px-2 py-1'>
                <div className='flex items-center justify-between gap-2'>
                  <dt>{t('Available points')}</dt>
                  <dd className='text-xl font-semibold break-all tabular-nums'>
                    {total}
                  </dd>
                </div>
                {pointCategories(panel.order).map((k) => (
                  <div key={k} className='flex justify-between gap-2'>
                    <dt className='text-muted-foreground'>{labels[k]}</dt>
                    <dd className='break-all tabular-nums'>
                      {formatPoints(panel.balance[k])}
                    </dd>
                  </div>
                ))}
              </dl>
              <div className='border-t pt-2'>
                <Link
                  className={action}
                  to='/rewards'
                  search={{ tab: 'points' }}
                  onClick={() => setOpen(false)}
                >
                  <ReceiptText />
                  {t('Manage points')}
                  <ChevronRight />
                </Link>
                <button
                  type='button'
                  className={action}
                  onClick={() => {
                    setOpen(false)
                    setDialog('order')
                  }}
                >
                  <ListOrdered />
                  {t('Point usage order')}
                  <ChevronRight />
                </button>
                <Link
                  className={action}
                  to='/rewards'
                  search={{ tab: 'subscriptions' }}
                  onClick={() => setOpen(false)}
                >
                  <CalendarRange aria-hidden />
                  {t('Subscription management')}
                  <ChevronRight aria-hidden />
                </Link>
                <button
                  type='button'
                  className={action}
                  onClick={() => {
                    setOpen(false)
                    setDialog('support')
                  }}
                >
                  <Headset />
                  {t('Contact support')}
                  <ChevronRight />
                </button>
              </div>
            </>
          )}
          {!panel && isError && (
            <Button variant='outline' onClick={() => void refetch()}>
              {t('Points unavailable')} · {t('Retry')}
            </Button>
          )}
          {!panel && !isError && t('Loading...')}
        </PopoverContent>
      </Popover>
      {!!wallet?.Claims && (
        <Link
          to='/rewards'
          search={{ tab: 'history' }}
          aria-label={t('Reward updates')}
          className='relative'
        >
          <Bell size={16} />
          <span className='absolute -top-1 -right-1 size-2 rounded-full bg-orange-500' />
        </Link>
      )}
      {panel && dialog === 'order' && (
        <OrderDialog panel={panel} onClose={() => setDialog(undefined)} />
      )}
      {panel && dialog === 'support' && (
        <SupportDialog
          support={panel.support}
          onClose={() => setDialog(undefined)}
        />
      )}
    </div>
  )
}
