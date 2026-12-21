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
import { useTranslation } from 'react-i18next'

import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Progress } from '@/components/ui/progress'
import { cn } from '@/lib/utils'

import { minutesToTime } from '../lib/schema'
import type { ColdMigratePhase, ColdMigrateTask } from '../types'

const PHASE_LABEL: Record<ColdMigratePhase, string> = {
  running: 'Running',
  waiting_window: 'Waiting for run window',
  paused: 'Paused',
  cancelled: 'Cancelled',
  completed: 'Completed',
}

const PHASE_CLASS: Record<ColdMigratePhase, string> = {
  running: 'bg-sky-50 text-sky-700 dark:bg-sky-500/15 dark:text-sky-300',
  waiting_window:
    'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300',
  paused: 'bg-amber-50 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300',
  cancelled: '',
  completed:
    'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300',
}

const REASON_LABEL: Record<string, string> = {
  admin: 'Stopped by administrator',
  error_protection: 'Auto-paused by error protection',
  source_load_protection: 'Auto-paused by source load protection',
  outside_time_window: 'Outside the run window',
}

type ColdMigrateProgressProps = {
  task: ColdMigrateTask
  active: boolean
}

export function ColdMigrateProgress(props: ColdMigrateProgressProps) {
  const { t } = useTranslation()
  const state = props.task.state
  const result = props.task.result
  const payload = props.task.payload
  const failed = props.task.status === 'failed'
  const phase: ColdMigratePhase = props.active
    ? (state?.phase ?? 'running')
    : (result?.phase ?? 'paused')
  const isPurge = payload?.mode === 'purge' || state?.mode === 'purge'
  const progress = state?.progress ?? (phase === 'completed' ? 100 : 0)
  const windowStart = payload?.window_start_minute ?? 0
  const windowEnd = payload?.window_end_minute ?? 0
  const windowLabel =
    windowStart === windowEnd
      ? t('All day')
      : `${minutesToTime(windowStart)}–${minutesToTime(windowEnd)}`
  const reason = result?.reason
    ? t(REASON_LABEL[result.reason] ?? result.reason)
    : ''
  const lastError = state?.last_error || result?.last_error || props.task.error

  const stats: { label: string; value: string }[] = isPurge
    ? [
        { label: t('Purged rows'), value: String(state?.purged_rows ?? 0) },
        {
          label: t('Kept rows (mismatch)'),
          value: String(state?.purge_kept_rows ?? 0),
        },
        {
          label: t('Checkpoint'),
          value: `${state?.cursor ?? 0} / ${payload?.purge_max_id ?? 0}`,
        },
      ]
    : [
        { label: t('Migrated rows'), value: String(state?.migrated_rows ?? 0) },
        {
          label: t('Current rate'),
          value: t('{{rate}} rows/s', { rate: state?.effective_rate ?? 0 }),
        },
        {
          label: t('Remaining (est.)'),
          value: String(state?.remaining_rows ?? 0),
        },
        {
          label: t('Checkpoint'),
          value: `${state?.cursor ?? 0} / ${state?.source_max_id ?? 0}`,
        },
        {
          label: t('Throttle events'),
          value: String(state?.throttle_events ?? 0),
        },
      ]

  return (
    <div className='space-y-3 rounded-md border p-3'>
      <div className='flex flex-wrap items-center gap-2'>
        {failed ? (
          <Badge variant='destructive'>{t('Failed')}</Badge>
        ) : (
          <Badge
            variant={phase === 'cancelled' ? 'outline' : 'secondary'}
            className={cn(PHASE_CLASS[phase])}
          >
            {t(PHASE_LABEL[phase])}
          </Badge>
        )}
        <span className='text-muted-foreground text-xs'>
          {isPurge ? t('Local purge') : t('Migration')} · {t('Run window')}:{' '}
          {windowLabel}
        </span>
        {reason ? (
          <span className='text-muted-foreground text-xs'>· {reason}</span>
        ) : null}
        <span className='text-muted-foreground ml-auto text-xs tabular-nums'>
          {progress}%
        </span>
      </div>
      <Progress value={progress} className='h-2' />
      <dl className='grid grid-cols-2 gap-x-4 gap-y-2 sm:grid-cols-3 lg:grid-cols-5'>
        {stats.map((stat) => (
          <div key={stat.label}>
            <dt className='text-muted-foreground text-xs'>{stat.label}</dt>
            <dd className='text-sm font-medium tabular-nums'>{stat.value}</dd>
          </div>
        ))}
      </dl>
      {lastError ? (
        <Alert variant='destructive'>
          <AlertDescription className='text-xs break-all'>
            {lastError}
          </AlertDescription>
        </Alert>
      ) : null}
    </div>
  )
}
