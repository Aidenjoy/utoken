/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useQuery } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import {
  Download,
  FileSpreadsheet,
  Play,
  TriangleAlert,
  Upload,
} from 'lucide-react'
import { useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  DataTablePage,
  TruncatedCell,
  useDataTable,
} from '@/components/data-table'
import { SectionPageLayout } from '@/components/layout'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { BillingStatCards } from '@/features/billing/components/stat-cards'
import { CompactDateTimeRangePicker } from '@/features/usage-logs/components/compact-date-time-range-picker'
import { formatLocalCurrencyAmount } from '@/lib/currency'
import { formatNumber } from '@/lib/format'

import {
  downloadUpstreamReconTemplate,
  exportUpstreamRecon,
  fetchUpstreamReconChannels,
  runUpstreamRecon,
} from './api'
import {
  filterReconDetails,
  formatReconTimeDiff,
  RECON_ISSUE_KEYS,
  RECON_ISSUE_ORDER,
  type ReconStatusFilter,
} from './lib/recon'
import type {
  UpstreamReconDetail,
  UpstreamReconResult,
  UpstreamReconRunParams,
} from './types'

const MAX_FILE_SIZE = 10 * 1024 * 1024
const ACCEPTED_EXTENSIONS = ['.xlsx', '.xls', '.csv']

function getDefaultRange(): { start: Date; end: Date } {
  const end = new Date()
  const start = new Date(end.getTime() - 6 * 24 * 60 * 60 * 1000)
  start.setHours(0, 0, 0, 0)
  return { start, end }
}

function formatReconAmount(value: number): string {
  return formatLocalCurrencyAmount(value, { digitsSmall: 6, digitsLarge: 4 })
}

/**
 * 上游对账（运营工作台）：选渠道 + 时间范围 → 下载模板 → 上传上游账单 →
 * 按 request_id 与本地消费日志逐条比对，输出汇总与异常明细，可导出全量。
 */
export function UpstreamRecon() {
  const { t } = useTranslation()
  const fileInputRef = useRef<HTMLInputElement>(null)

  const [channelId, setChannelId] = useState('')
  const [range, setRange] = useState(getDefaultRange)
  const [timeTolerance, setTimeTolerance] = useState('2')
  const [costTolerance, setCostTolerance] = useState('0.0001')
  const [file, setFile] = useState<File | null>(null)
  const [running, setRunning] = useState(false)
  const [exporting, setExporting] = useState(false)
  const [result, setResult] = useState<UpstreamReconResult | null>(null)
  // 导出必须复用「产生当前结果」的那份文件与参数，避免用户中途换文件后口径漂移。
  const [lastRun, setLastRun] = useState<{
    params: UpstreamReconRunParams
    file: File
  } | null>(null)
  const [statusFilter, setStatusFilter] = useState<ReconStatusFilter>('all')
  const [issueFilter, setIssueFilter] = useState('all')

  const { data: channelOptions = [] } = useQuery({
    queryKey: ['upstream-recon-channel-options'],
    queryFn: async () => {
      const res = await fetchUpstreamReconChannels()
      return (res.data ?? []).map((channel) => ({
        label: `${channel.name} (#${channel.id})`,
        value: String(channel.id),
      }))
    },
    staleTime: 5 * 60 * 1000,
  })

  const handlePickFile = (picked: File | null) => {
    if (!picked) return
    const lower = picked.name.toLowerCase()
    if (!ACCEPTED_EXTENSIONS.some((ext) => lower.endsWith(ext))) {
      toast.error(t('Only .xlsx / .xls / .csv files are supported'))
      return
    }
    if (picked.size > MAX_FILE_SIZE) {
      toast.error(t('File exceeds the 10MB limit'))
      return
    }
    setFile(picked)
  }

  const handleRun = async () => {
    if (!channelId) {
      toast.error(t('Please select a channel'))
      return
    }
    if (!range.start || !range.end) {
      toast.error(t('Please select a time range'))
      return
    }
    if (!file) {
      toast.error(t('Please select a bill file'))
      return
    }
    const minutes = timeTolerance.trim() === '' ? 2 : Number(timeTolerance)
    if (!Number.isInteger(minutes) || minutes < 0 || minutes > 1440) {
      toast.error(t('Time tolerance must be an integer between 0 and 1440'))
      return
    }
    const cost = costTolerance.trim() === '' ? 0.0001 : Number(costTolerance)
    if (!Number.isFinite(cost) || cost < 0 || cost > 100) {
      toast.error(t('Cost tolerance must be a number between 0 and 100'))
      return
    }
    const params: UpstreamReconRunParams = {
      channelId: Number(channelId),
      start: Math.floor(range.start.getTime() / 1000),
      end: Math.floor(range.end.getTime() / 1000),
      timeToleranceMinutes: minutes,
      costTolerance: cost,
    }
    setRunning(true)
    try {
      const res = await runUpstreamRecon(params, file)
      if (!res.success || !res.data) {
        toast.error(res.message || t('Reconciliation failed'))
        return
      }
      setResult(res.data)
      setLastRun({ params, file })
      setStatusFilter('all')
      setIssueFilter('all')
    } catch {
      toast.error(t('Reconciliation failed'))
    } finally {
      setRunning(false)
    }
  }

  const handleExport = async () => {
    if (!lastRun) return
    setExporting(true)
    try {
      await exportUpstreamRecon(lastRun.params, lastRun.file)
    } catch (error) {
      toast.error(
        error instanceof Error && error.message
          ? error.message
          : t('Export failed')
      )
    } finally {
      setExporting(false)
    }
  }

  const handleTemplate = async () => {
    try {
      await downloadUpstreamReconTemplate()
    } catch {
      toast.error(t('Download failed'))
    }
  }

  const summary = result?.summary
  const anomalyTotal = summary
    ? summary.anomaly_rows +
      summary.local_only_rows +
      (summary.issue_counts.upstream_only ?? 0)
    : 0

  const filteredDetails = useMemo(
    () => filterReconDetails(result?.details ?? [], statusFilter, issueFilter),
    [result, statusFilter, issueFilter]
  )

  const columns = useMemo<ColumnDef<UpstreamReconDetail>[]>(
    () => [
      {
        accessorKey: 'request_id',
        header: t('Request ID'),
        cell: ({ row }) => (
          <div className='flex min-w-[180px] flex-col gap-0.5'>
            <TruncatedCell cellClassName='font-mono text-xs'>
              {row.original.request_id}
            </TruncatedCell>
            <span className='text-muted-foreground text-xs'>
              {row.original.source === 'upstream'
                ? t('Upstream bill row')
                : t('Local log row')}
            </span>
          </div>
        ),
        size: 220,
      },
      {
        accessorKey: 'status',
        header: t('Status'),
        cell: ({ row }) => (
          <div className='flex min-w-[150px] flex-wrap items-center gap-1'>
            {row.original.status === 'ok' ? (
              <Badge variant='secondary' className='text-emerald-600'>
                {t('OK')}
              </Badge>
            ) : (
              (row.original.issues ?? []).map((issue) => (
                <Badge key={issue} variant='outline' className='text-rose-500'>
                  {t(RECON_ISSUE_KEYS[issue] ?? issue)}
                </Badge>
              ))
            )}
          </div>
        ),
        size: 200,
      },
      {
        id: 'upstream_cost',
        header: t('Upstream Cost'),
        cell: ({ row }) => (
          <span className='font-mono text-xs tabular-nums'>
            {row.original.upstream
              ? formatReconAmount(row.original.upstream.cost)
              : '—'}
          </span>
        ),
        size: 120,
      },
      {
        id: 'local_cost',
        header: t('Local Cost'),
        cell: ({ row }) => {
          const local = row.original.local
          if (!local) return <span className='text-muted-foreground'>—</span>
          if (!local.cost_known) {
            return (
              <span className='text-muted-foreground text-xs'>
                {t('No Local Upstream Cost')}
              </span>
            )
          }
          return (
            <span className='font-mono text-xs tabular-nums'>
              {formatReconAmount(local.cost)}
            </span>
          )
        },
        size: 130,
      },
      {
        id: 'cost_diff',
        header: t('Cost Diff'),
        cell: ({ row }) =>
          row.original.cost_diff_known ? (
            <span className='font-mono text-xs tabular-nums'>
              {formatReconAmount(row.original.cost_diff)}
            </span>
          ) : (
            <span className='text-muted-foreground'>—</span>
          ),
        size: 110,
      },
      {
        id: 'time_diff',
        header: t('Time Diff'),
        cell: ({ row }) =>
          row.original.time_diff_known ? (
            <span className='font-mono text-xs tabular-nums'>
              {formatReconTimeDiff(row.original.time_diff_seconds)}
            </span>
          ) : (
            <span className='text-muted-foreground'>—</span>
          ),
        size: 90,
      },
      {
        accessorKey: 'note',
        header: t('Note'),
        cell: ({ row }) => (
          <TruncatedCell cellClassName='text-muted-foreground text-xs'>
            {row.original.note || '—'}
          </TruncatedCell>
        ),
        size: 260,
      },
    ],
    [t]
  )

  const { table } = useDataTable({
    data: filteredDetails,
    columns,
    initialPagination: { pageIndex: 0, pageSize: 20 },
    autoResetPageIndex: true,
  })

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {t('Upstream Reconciliation')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='space-y-3'>
          <div className='border-border/60 bg-card rounded-xl border p-3 shadow-xs'>
            <div className='flex flex-wrap items-center gap-2'>
              <Select
                value={channelId}
                onValueChange={(value) => setChannelId(value ?? '')}
              >
                <SelectTrigger className='w-[240px]'>
                  <SelectValue placeholder={t('Select channel')} />
                </SelectTrigger>
                <SelectContent alignItemWithTrigger={false}>
                  {channelOptions.map((option) => (
                    <SelectItem key={option.value} value={option.value}>
                      {option.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>

              <CompactDateTimeRangePicker
                start={range.start}
                end={range.end}
                onChange={({ start, end }) =>
                  setRange((current) => ({
                    start: start ?? current.start,
                    end: end ?? current.end,
                  }))
                }
              />

              <label className='flex items-center gap-1.5 text-xs'>
                <span className='text-muted-foreground whitespace-nowrap'>
                  {t('Time Tolerance (min)')}
                </span>
                <Input
                  className='h-8 w-[70px]'
                  inputMode='numeric'
                  value={timeTolerance}
                  onChange={(event) => setTimeTolerance(event.target.value)}
                />
              </label>
              <label className='flex items-center gap-1.5 text-xs'>
                <span className='text-muted-foreground whitespace-nowrap'>
                  {t('Cost Tolerance')}
                </span>
                <Input
                  className='h-8 w-[90px]'
                  inputMode='decimal'
                  value={costTolerance}
                  onChange={(event) => setCostTolerance(event.target.value)}
                />
              </label>

              <div className='ml-auto flex items-center gap-2'>
                <Button variant='outline' size='sm' onClick={handleTemplate}>
                  <Download />
                  {t('Download Template')}
                </Button>
                <Button
                  size='sm'
                  onClick={handleRun}
                  disabled={running || !channelId || !file}
                >
                  <Play />
                  {running ? t('Reconciling...') : t('Start Reconciliation')}
                </Button>
              </div>
            </div>

            <div className='mt-2 flex flex-wrap items-center gap-2'>
              <input
                ref={fileInputRef}
                type='file'
                accept='.xlsx,.xls,.csv'
                className='hidden'
                onChange={(event) => {
                  handlePickFile(event.target.files?.[0] ?? null)
                  event.target.value = ''
                }}
              />
              <Button
                variant='outline'
                size='sm'
                onClick={() => fileInputRef.current?.click()}
              >
                <Upload />
                {t('Select Bill File')}
              </Button>
              {file ? (
                <span className='text-muted-foreground flex items-center gap-1.5 text-xs'>
                  <FileSpreadsheet className='size-4' />
                  {file.name} ({(file.size / 1024 / 1024).toFixed(2)} MB)
                </span>
              ) : (
                <span className='text-muted-foreground text-xs'>
                  {t('Supports .xlsx / .xls / .csv, up to 10MB and 50000 rows')}
                </span>
              )}
            </div>
            <p className='text-muted-foreground mt-2 text-xs'>
              {t(
                'Match upstream bill rows to local consumption logs by request_id. Tokens must match exactly; time and cost use the tolerances above.'
              )}
            </p>
          </div>

          {summary && (
            <>
              <BillingStatCards
                items={[
                  {
                    label: t('Bill Rows'),
                    value: formatNumber(summary.upload_rows),
                    accent: 'bg-slate-400/70',
                  },
                  {
                    label: t('Matched Rows'),
                    value: formatNumber(summary.matched_rows),
                    accent: 'bg-sky-500/70',
                  },
                  {
                    label: t('OK Rows'),
                    value: formatNumber(summary.ok_rows),
                    accent: 'bg-emerald-500/70',
                  },
                  {
                    label: t('Anomaly Rows'),
                    value: formatNumber(anomalyTotal),
                    accent: 'bg-rose-500/65',
                  },
                  {
                    label: t('Upstream Cost Total'),
                    value: formatReconAmount(summary.upstream_cost_total),
                    accent: 'bg-violet-500/70',
                  },
                  {
                    label: t('Cost Diff Total'),
                    value: formatReconAmount(summary.cost_diff_total),
                    accent: 'bg-amber-500/70',
                  },
                ]}
              />

              <div className='flex flex-wrap items-center gap-1.5'>
                {RECON_ISSUE_ORDER.filter(
                  (code) => (summary.issue_counts[code] ?? 0) > 0
                ).map((code) => (
                  <button
                    key={code}
                    type='button'
                    onClick={() =>
                      setIssueFilter((current) =>
                        current === code ? 'all' : code
                      )
                    }
                    className={`rounded-full border px-2.5 py-1 text-xs transition-colors ${
                      issueFilter === code
                        ? 'border-rose-400 bg-rose-500/10 text-rose-500'
                        : 'border-border text-muted-foreground hover:bg-muted/50'
                    }`}
                  >
                    {t(RECON_ISSUE_KEYS[code])} ·{' '}
                    {formatNumber(summary.issue_counts[code] ?? 0)}
                  </button>
                ))}
                <span className='text-muted-foreground ml-auto text-xs'>
                  {t(
                    'Local cost = upstream paid quota ÷ {{unit}} × {{rate}} (display currency)',
                    {
                      unit: formatNumber(summary.quota_per_unit),
                      rate: summary.currency_rate,
                    }
                  )}
                </span>
              </div>

              {summary.invalid_rows > 0 && (
                <div className='bg-warning/10 text-warning rounded-xl border px-3 py-2 text-xs'>
                  <div className='flex items-center gap-2 font-medium'>
                    <TriangleAlert className='size-4' />
                    {t('{{count}} invalid rows were skipped', {
                      count: summary.invalid_rows,
                    })}
                    {result?.file_issues_truncated &&
                      ` (${t('list truncated, see export')})`}
                  </div>
                  <ul className='mt-1 space-y-0.5'>
                    {(result?.file_issues ?? []).slice(0, 10).map((issue) => (
                      <li key={issue.row}>
                        {t('Row {{row}}', { row: issue.row })}: {issue.reason}
                      </li>
                    ))}
                  </ul>
                </div>
              )}

              {result?.details_truncated && (
                <p className='text-muted-foreground text-xs'>
                  {t('Details are truncated; export for the full result.')}
                </p>
              )}

              <DataTablePage
                table={table}
                columns={columns}
                isLoading={false}
                isFetching={running}
                fixedHeight={false}
                paginationInFooter={false}
                emptyTitle={t('No Records Found')}
                emptyDescription={t('No rows for the current filter.')}
                skeletonKeyPrefix='upstream-recon-skeleton'
                toolbarProps={{
                  hideViewOptions: true,
                  preActions: (
                    <div className='flex items-center gap-2'>
                      <Select
                        value={statusFilter}
                        onValueChange={(value) =>
                          setStatusFilter(value as ReconStatusFilter)
                        }
                      >
                        <SelectTrigger className='h-8 w-[110px]'>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent alignItemWithTrigger={false}>
                          <SelectItem value='all'>{t('All')}</SelectItem>
                          <SelectItem value='ok'>{t('OK')}</SelectItem>
                          <SelectItem value='anomaly'>
                            {t('Anomalies')}
                          </SelectItem>
                        </SelectContent>
                      </Select>
                      <Select
                        value={issueFilter}
                        onValueChange={(value) => setIssueFilter(value ?? 'all')}
                      >
                        <SelectTrigger className='h-8 w-[170px]'>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent alignItemWithTrigger={false}>
                          <SelectItem value='all'>
                            {t('All Issue Types')}
                          </SelectItem>
                          {RECON_ISSUE_ORDER.map((code) => (
                            <SelectItem key={code} value={code}>
                              {t(RECON_ISSUE_KEYS[code])}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <Button
                        variant='outline'
                        size='sm'
                        onClick={handleExport}
                        disabled={exporting || !lastRun}
                      >
                        <Download />
                        {exporting ? t('Exporting...') : t('Export Result')}
                      </Button>
                    </div>
                  ),
                }}
              />
            </>
          )}
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
