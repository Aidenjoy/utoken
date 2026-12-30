import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import {
  ArrowLeft,
  ArrowRight,
  Download,
  Headset,
  ListOrdered,
  Zap,
} from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'
import { formatCanvasYuan } from '@/lib/canvas-money'
import { readBusiness } from '@/lib/operation-client'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import {
  canvasTime,
  formatPoints,
  pointCategories,
  useCanvasPanel,
  usePointLabels,
} from './canvas-api'
import { OrderDialog, SupportDialog } from './PointDialogs'

type Tab = 'earned' | 'spent' | 'expired'
type Detail = {
  id: string
  time: number
  batch_id: string
  points: string
  detail: string
  expires_at?: number
  effective_at?: number
  original_points?: string
  source?: string
  point_source?: string
  action?: 'debit' | 'refund'
  task_id?: string
  task_type?: string
  task_detail?: string
  model?: string
  project?: string
  record_id?: string
  original_id?: string
}
type Charge = {
  status: 'frozen' | 'settled' | 'partial' | 'refunded' | 'review'
  charged_points: string
  returned_points: string
  estimate: {
    points: string
    multiplier: string
    amount: string
    exact_amount?: string
  }
  actual?: { amount: string; exact_amount?: string }
}
const pageSize = 20

// 明细中一次生成可拆成多批，在任务层核对冻结、实扣和退回。
function ChargeDialog({
  task,
  onClose,
}: {
  task: string
  onClose: () => void
}) {
  const { t } = useTranslation()
  const uid = useAuthStore((s) => s.auth.user?.id)
  const query = useQuery({
    queryKey: ['canvas', uid, 'charge', task],
    queryFn: ({ signal }) =>
      readBusiness<Charge>(
        `/api/canvas/points/charges/${encodeURIComponent(task)}`,
        { signal, skipErrorHandler: true }
      ),
    retry: false,
    refetchInterval: (q) => (q.state.data?.status === 'frozen' ? 5000 : false),
  })
  const charge = query.data
  let amount = '—'
  if (charge?.actual) {
    amount = formatCanvasYuan(
      charge.actual.exact_amount ?? charge.actual.amount,
      1,
      '1',
      8
    )
  } else if (charge?.status === 'settled') {
    amount = formatCanvasYuan(
      charge.estimate.exact_amount ?? charge.estimate.amount,
      1,
      '1',
      8
    )
  } else if (charge?.status === 'refunded') amount = '¥0.00000000'
  const state = {
    frozen: t('Pending settlement'),
    settled: t('Settled'),
    partial: t('Partially returned'),
    refunded: t('Refunded'),
    review: t('Under review'),
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('Task settlement')}</DialogTitle>
        </DialogHeader>
        <p className='text-muted-foreground break-all'>{task}</p>
        {charge && (
          <dl className='space-y-3 text-sm'>
            {[
              [t('Status'), state[charge.status]],
              [t('Precharged points'), formatPoints(charge.estimate.points)],
              [t('Multiplier'), `${charge.estimate.multiplier}×`],
              [t('Charged points'), formatPoints(charge.charged_points)],
              [t('Returned points'), formatPoints(charge.returned_points)],
              [t('Base cost of actual usage'), amount],
            ].map(([label, value]) => (
              <div key={label} className='flex justify-between gap-2'>
                <dt>{label}</dt>
                <dd className='break-all tabular-nums'>{value}</dd>
              </div>
            ))}
          </dl>
        )}
        {!charge && query.isError && (
          <Button variant='outline' onClick={() => void query.refetch()}>
            {t('Retry')}
          </Button>
        )}
        {!charge && !query.isError && t('Loading...')}
      </DialogContent>
    </Dialog>
  )
}

// 日期控件按北京时间自然日解释。后端上界为开区间，导出与列表使用同一份筛选。
function Records({ tab }: { tab: Tab }) {
  const { t } = useTranslation()
  const uid = useAuthStore((s) => s.auth.user?.id)
  const [page, setPage] = useState(1)
  const [from, setFrom] = useState('')
  const [end, setEnd] = useState('')
  const [kind, setKind] = useState('')
  const [source, setSource] = useState('')
  const [model, setModel] = useState('')
  const [downloading, setDownloading] = useState(false)
  const [task, setTask] = useState('')
  const invalid = !!from && !!end && from > end
  const expired = tab === 'expired'
  const filters = {
    tab,
    from: from ? Date.parse(`${from}T00:00:00+08:00`) / 1000 : undefined,
    until: end ? Date.parse(`${end}T00:00:00+08:00`) / 1000 + 86400 : undefined,
    model: model.trim() || undefined,
    task_type: kind || undefined,
    source: source || undefined,
  }
  const query = useQuery({
    queryKey: ['canvas', uid, 'details', filters, page],
    enabled: !!uid && !invalid,
    retry: false,
    queryFn: ({ signal }) =>
      readBusiness<{ items: Detail[]; total: number }>(
        '/api/canvas/points/details',
        {
          signal,
          params: { ...filters, page, page_size: pageSize },
          skipErrorHandler: true,
        }
      ),
  })
  // 过期记录的任务摘要是新增导出列，旧客户端未传参数时仍获得原列序。
  async function download() {
    setDownloading(true)
    try {
      const { data } = await api.get<Blob>('/api/canvas/points/export', {
        params: expired ? { ...filters, include_task_detail: true } : filters,
        responseType: 'blob',
        skipErrorHandler: true,
      })
      if (!data.type.includes('csv')) throw new Error()
      const a = document.createElement('a')
      a.href = URL.createObjectURL(data)
      a.download = `canvas-${tab}.csv`
      a.click()
      window.setTimeout(() => URL.revokeObjectURL(a.href), 1000)
    } catch {
      toast.error(t('Export failed'))
    } finally {
      setDownloading(false)
    }
  }
  const sources: Record<string, string> = {
    login: t('Daily login'),
    register: t('Registration gift'),
    member: t('Membership'),
    recharge: t('Points top-up'),
    admin: t('Admin-granted points'),
  }
  const tasks: Record<string, string> = {
    image: t('Image generation'),
    video: t('Video generation'),
    text: t('Text'),
    audio: t('Audio'),
  }
  if (tab === 'spent') tasks.adjustment = t('Point adjustment')
  const data = query.data
  const total = data?.total ?? 0
  const pages = Math.max(1, Math.ceil(total / pageSize))
  return (
    <section className='space-y-4 pt-4'>
      <div className='flex flex-wrap items-center gap-2 max-sm:[&_:is(input,button,select)]:min-h-11'>
        <Input
          type='date'
          aria-label={t('Start date')}
          min='1970-01-02'
          max={end || '9999-12-31'}
          className='w-39 min-w-0 max-sm:basis-[calc(50%-1rem)]'
          value={from}
          onChange={(e) => {
            setFrom(e.target.value)
            setPage(1)
          }}
        />
        <span className='text-muted-foreground'>–</span>
        <Input
          type='date'
          aria-label={t('End date')}
          min={from || '1970-01-02'}
          max='9999-12-31'
          className='w-39 min-w-0 max-sm:basis-[calc(50%-1rem)]'
          value={end}
          onChange={(e) => {
            setEnd(e.target.value)
            setPage(1)
          }}
        />
        {tab !== 'earned' && (
          <select
            aria-label={t('Task type')}
            className='bg-background h-9 rounded-md border px-2 text-sm'
            value={kind}
            onChange={(e) => {
              setKind(e.target.value)
              setPage(1)
            }}
          >
            <option value=''>{t('All task types')}</option>
            {Object.entries(tasks).map(([value, name]) => (
              <option key={value} value={value}>
                {name}
              </option>
            ))}
          </select>
        )}
        {expired && (
          <select
            aria-label={t('Source')}
            className='bg-background h-9 rounded-md border px-2 text-sm'
            value={source}
            onChange={(e) => {
              setSource(e.target.value)
              setPage(1)
            }}
          >
            <option value=''>{t('All sources')}</option>
            {Object.entries(sources).map(([value, name]) => (
              <option key={value} value={value}>
                {name}
              </option>
            ))}
          </select>
        )}
        {tab !== 'earned' && (
          <Input
            type='search'
            placeholder={t('Exact model name')}
            aria-label={t('Model')}
            value={model}
            maxLength={256}
            className='w-44'
            onChange={(e) => {
              setModel(e.target.value)
              setPage(1)
            }}
          />
        )}
        <Button
          variant='ghost'
          onClick={() => {
            setPage(1)
            setFrom('')
            setEnd('')
            setModel('')
            setKind('')
            setSource('')
          }}
        >
          {t('Reset')}
        </Button>
        <Button
          className='ms-auto'
          variant='outline'
          disabled={invalid || downloading || !total}
          onClick={() => void download()}
        >
          <Download />
          {t('Download details')}
        </Button>
      </div>
      {invalid && (
        <p role='alert'>{t('End date must be on or after start date')}</p>
      )}
      {!invalid && query.isError && (
        <div role='alert' className='py-10 text-center'>
          {t('Points unavailable')}{' '}
          <Button variant='outline' onClick={() => void query.refetch()}>
            {t('Retry')}
          </Button>
        </div>
      )}
      {!invalid && !query.isError && !data && (
        <p role='status'>{t('Loading...')}</p>
      )}
      {!invalid && !query.isError && data && (
        <>
          <PointRecordsTable
            tab={tab}
            items={data.items ?? []}
            tasks={tasks}
            sources={sources}
            setTask={setTask}
          />
          {!data.items?.length && (
            <p className='text-muted-foreground py-12 text-center text-sm'>
              {t('No data')}
            </p>
          )}
          <div className='text-muted-foreground flex flex-wrap items-center justify-between gap-2 border-t pt-3 text-xs tabular-nums'>
            <span>
              {t('Beijing time')} · {t('Total')} {total}
            </span>
            <div className='flex items-center gap-3'>
              <Button
                variant='outline'
                size='icon'
                aria-label={t('Previous page')}
                disabled={page <= 1}
                onClick={() => setPage(page - 1)}
              >
                <ArrowLeft />
              </Button>
              {page} / {pages}
              <Button
                variant='outline'
                size='icon'
                aria-label={t('Next page')}
                disabled={page >= pages}
                onClick={() => setPage(page + 1)}
              >
                <ArrowRight />
              </Button>
            </div>
          </div>
        </>
      )}
      {task && <ChargeDialog task={task} onClose={() => setTask('')} />}
    </section>
  )
}

// 到期清零没有任务信息，只有过期退回显示关联任务。各列和表头按同一规则扩展。
function PointRecordsTable({
  tab,
  items,
  tasks,
  sources,
  setTask,
}: {
  tab: Tab
  items: Detail[]
  tasks: Record<string, string>
  sources: Record<string, string>
  setTask: (id: string) => void
}) {
  const { t } = useTranslation()
  const spent = tab === 'spent'
  const expired = tab === 'expired'
  // 只翻译图片工作台写入的完整模块标识，保留其他项目名称的原文。
  const workbenchProjects = new Map([
    ['try-on', t('Model Styling')],
    ['viral-hero', t('Viral Hero Image')],
    ['viral-design', t('Viral Design')],
  ])
  const headings = spent
    ? [
        t('Spent at'),
        t('Task type'),
        t('Project name'),
        t('Task details'),
        t('Task ID'),
        t('Points spent'),
      ]
    : [
        expired ? t('Expired at') : t('Received at'),
        t('Source'),
        t('Grant details'),
        t('Effective at'),
        expired ? t('Original points') : t('Expires at'),
        ...(expired
          ? [t('Task type'), t('Project name'), t('Task details'), t('Task ID')]
          : []),
        expired ? t('Expired points') : t('Points received'),
      ]
  return (
    <table className='w-full table-fixed text-start text-sm max-lg:block'>
      <thead className='bg-muted/50 text-muted-foreground max-lg:sr-only'>
        <tr>
          {headings.map((h, i) => (
            <th
              key={h}
              scope='col'
              className={`px-3 py-3 text-start font-medium ${
                i === headings.length - 1 ? 'w-[13%] text-end' : ''
              }`}
            >
              {h}
            </th>
          ))}
        </tr>
      </thead>
      <tbody className='divide-y max-lg:block'>
        {items.map((d) => {
          const id = d.task_id ?? ''
          // 历史任务仍可查账，已下线的类型归入其他，无关联任务时保留空值。
          const taskType = d.task_type ? (tasks[d.task_type] ?? t('Other')) : ''
          const project =
            d.task_type === 'image' && d.project
              ? (workbenchProjects.get(d.project) ?? d.project)
              : d.project
          const expiresAt =
            d.source === 'login' && d.point_source !== 'test' && d.expires_at
              ? d.expires_at - 1
              : d.expires_at
          const expiry = expiresAt ? canvasTime(expiresAt) : t('Ops permanent')
          const summary = spent ? d.detail : d.task_detail
          const taskDetails = (d.model || summary) && (
            <div key='spec'>
              {d.model}
              {summary && <p>{summary}</p>}
            </div>
          )
          const cells = spent
            ? [
                canvasTime(d.time),
                taskType,
                project,
                taskDetails,
                /^yh_[0-9]+$/.test(id) ? (
                  <button
                    type='button'
                    key='task'
                    className='text-primary break-all underline underline-offset-4'
                    onClick={() => setTask(id)}
                  >
                    {id}
                  </button>
                ) : (
                  id
                ),
                d.action === 'refund'
                  ? `${t('Refunded')} +${formatPoints(d.points)}`
                  : formatPoints(d.points),
              ]
            : [
                canvasTime(d.time),
                d.source ? (sources[d.source] ?? t('Other')) : '',
                d.detail || (d.source === 'admin' && t('Manual adjustment')),
                canvasTime(d.effective_at),
                expired ? formatPoints(d.original_points) : expiry,
                ...(expired ? [taskType, project, taskDetails, d.task_id] : []),
                formatPoints(d.points),
              ]
          return (
            <tr key={d.id} className='align-top max-lg:block max-lg:py-3'>
              {cells.map((value, i) => (
                <td
                  key={headings[i]}
                  className={`px-3 py-4 wrap-anywhere tabular-nums max-lg:flex max-lg:justify-between max-lg:gap-4 max-lg:px-0 max-lg:py-1 max-lg:text-end ${
                    i === headings.length - 1 ? 'text-end font-semibold' : ''
                  }`}
                >
                  <span className='text-muted-foreground shrink-0 lg:hidden'>
                    {headings[i]}
                  </span>
                  <div className='min-w-0'>
                    {value || '—'}
                    {i === 2 && (
                      <p className='text-muted-foreground mt-1 text-xs'>
                        {t('Batch ID')} · {d.batch_id}
                      </p>
                    )}
                    {spent && i === 3 && (
                      <p className='text-muted-foreground mt-1 text-xs'>
                        {t('Expires at')} · {expiry}
                      </p>
                    )}
                    {spent && i === 4 && (
                      <p className='text-muted-foreground mt-1 text-xs'>
                        {t('Record ID')} · {d.record_id}
                        {d.original_id && (
                          <>
                            <br />
                            {t('Original record')} · {d.original_id}
                          </>
                        )}
                      </p>
                    )}
                  </div>
                </td>
              ))}
            </tr>
          )
        })}
      </tbody>
    </table>
  )
}

// 积分合计与各分项来自同一次快照，人工发放按服务端返回的类别展示。
export function CanvasDetails(props: { showSupport?: boolean }) {
  const { t } = useTranslation()
  const navigate = useNavigate({ from: '/rewards' })
  const [tab, setTab] = useState<Tab>('earned')
  const [orderOpen, setOrderOpen] = useState(false)
  const { data: panel, isError, refetch } = useCanvasPanel()
  const names = usePointLabels()
  const categories = pointCategories(panel?.order ?? [])
  const hasAdmin = categories.includes('admin')
  const titles = {
    earned: t('Received'),
    spent: t('Spent'),
    expired: t('Expired'),
  }

  // 客服开关同步到当前地址，避免开关一次后留下重复的积分明细历史记录。
  function setSupportOpen(open: boolean) {
    setOrderOpen(false)
    void navigate({
      search: (prev) => ({ ...prev, support: open || undefined }),
      replace: true,
      resetScroll: false,
    })
  }

  return (
    <main className='h-full w-full overflow-y-auto'>
      <div className='mx-auto max-w-7xl space-y-6 p-4 sm:p-7 lg:p-9'>
        <div className='flex flex-wrap items-center justify-between gap-3'>
          <h1 className='text-2xl font-semibold'>{t('Points details')}</h1>
          <Link
            className='text-muted-foreground hover:text-foreground text-sm underline-offset-4 hover:underline'
            to='/rewards'
            search={{ tab: 'ledger' }}
          >
            {t('All balances and account history')} →
          </Link>
        </div>
        {panel && (
          <section className='bg-card rounded-xl border p-4 sm:p-6'>
            <div className='flex flex-wrap items-center justify-between gap-2 border-b pb-4'>
              <div className='min-w-0'>
                <h2 className='text-muted-foreground text-sm'>
                  {t('Current account balance')}
                </h2>
                <p className='mt-1 flex items-center gap-2 text-2xl font-semibold break-all tabular-nums'>
                  <Zap
                    aria-hidden='true'
                    className='size-5 shrink-0 fill-amber-400 text-amber-400'
                  />
                  {formatPoints(panel.balance.total)}
                </p>
              </div>
              <div className='flex flex-wrap gap-1'>
                <Button
                  size='sm'
                  variant='ghost'
                  onClick={() => setOrderOpen(true)}
                >
                  <ListOrdered />
                  {t('Point usage order')}
                </Button>
                <Button
                  size='sm'
                  variant='ghost'
                  onClick={() => setSupportOpen(true)}
                >
                  <Headset />
                  {t('Contact support')}
                </Button>
              </div>
            </div>
            <dl
              className={cn(
                'grid gap-x-2 gap-y-3 pt-5 sm:gap-x-5',
                hasAdmin ? 'grid-cols-2 sm:grid-cols-4' : 'grid-cols-3'
              )}
            >
              {categories.map((k) => (
                <div
                  key={k}
                  className='row-span-2 grid min-w-0 grid-rows-subgrid gap-1'
                >
                  <dt className='text-muted-foreground self-end text-xs wrap-anywhere sm:text-sm'>
                    {names[k]}
                  </dt>
                  <dd className='text-base font-semibold break-all tabular-nums sm:text-xl'>
                    {formatPoints(panel.balance[k])}
                  </dd>
                </div>
              ))}
            </dl>
          </section>
        )}
        {!panel && isError && (
          <Button onClick={() => void refetch()}>
            {t('Points unavailable')} · {t('Retry')}
          </Button>
        )}
        {!panel && !isError && t('Loading...')}
        <div>
          <div className='flex gap-6 border-b text-sm font-medium'>
            {(['earned', 'spent', 'expired'] as const).map((k) => (
              <button
                type='button'
                key={k}
                aria-pressed={tab === k}
                className='text-muted-foreground hover:text-foreground aria-pressed:border-primary aria-pressed:text-foreground min-h-10 border-b-2 border-transparent px-1'
                onClick={() => setTab(k)}
              >
                {titles[k]}
              </button>
            ))}
          </div>
          <Records key={tab} tab={tab} />
        </div>
      </div>
      {panel && orderOpen && !props.showSupport && (
        <OrderDialog panel={panel} onClose={() => setOrderOpen(false)} />
      )}
      {panel && props.showSupport && (
        <SupportDialog
          support={panel.support}
          onClose={() => setSupportOpen(false)}
        />
      )}
    </main>
  )
}
