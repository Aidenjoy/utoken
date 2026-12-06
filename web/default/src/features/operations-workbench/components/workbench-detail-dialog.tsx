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
import { useNavigate } from '@tanstack/react-router'
import { ArrowLeft, ScrollText } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  ADMIN_MENU_ACTIONS,
  hasAdminMenuPermission,
} from '@/lib/admin-permissions'
import { formatLogQuota } from '@/lib/format'
import { useAuthStore } from '@/stores/auth-store'

import { getWorkbenchDetail } from '../api'
import { buildWorkbenchTrendSpec } from '../lib/trend'
import type {
  WorkbenchDetailTarget,
  WorkbenchRange,
  WorkbenchUserRow,
} from '../types'
import { WorkbenchChart } from './workbench-chart'
import {
  WorkbenchBreakdownList,
  WorkbenchUserList,
} from './workbench-detail-lists'
import { WorkbenchDetailSummary } from './workbench-detail-summary'

interface WorkbenchDetailDialogProps {
  target: WorkbenchDetailTarget | null
  open: boolean
  onOpenChange: (open: boolean) => void
  range: WorkbenchRange
}

export function WorkbenchDetailDialog(props: WorkbenchDetailDialogProps) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const user = useAuthStore((state) => state.auth.user)
  const [stack, setStack] = useState<WorkbenchDetailTarget[]>([])

  useEffect(() => {
    setStack(props.target ? [props.target] : [])
  }, [props.target])

  const current = stack.at(-1)
  const canViewLogs = hasAdminMenuPermission(
    user,
    ADMIN_MENU_ACTIONS.USAGE_LOGS
  )

  const { data, isLoading } = useQuery({
    queryKey: [
      'operations-workbench-detail',
      current?.kind ?? '',
      current?.id ?? 0,
      current?.key ?? '',
      props.range.start ?? 0,
      props.range.end ?? 0,
    ],
    queryFn: async () => {
      if (!current) return undefined
      const result = await getWorkbenchDetail(current, props.range)
      if (!result.success) {
        toast.error(result.message || t('Failed to load records'))
        return undefined
      }
      return result.data
    },
    enabled:
      props.open &&
      current != null &&
      (current.kind === 'model' ? current.key !== '' : current.id > 0),
  })

  const trendSpec = useMemo(
    () =>
      buildWorkbenchTrendSpec(
        data?.daily ?? [],
        {
          wallet: t('Wallet Consumption'),
          orgPool: t('Enterprise Pool Consumption'),
          coupon: t('Coupon Consumption'),
          subscription: t('Subscription Consumption'),
          upstream: t('Upstream Cost'),
          profit: t('Profit'),
        },
        formatLogQuota
      ),
    [data?.daily, t]
  )

  const drillUser = (row: WorkbenchUserRow) => {
    setStack((prev) => [
      ...prev,
      {
        kind: 'user',
        id: row.user_id,
        key: String(row.user_id),
        name: row.username || `#${row.user_id}`,
      },
    ])
  }

  let kindTitle = t('User Details')
  if (current?.kind === 'org') kindTitle = t('Enterprise Details')
  if (current?.kind === 'model') kindTitle = t('Model Details')

  const openUsageLogs = () => {
    if (!current) return
    const search: Record<string, unknown> = {}
    if (current.kind === 'model') {
      search.model = current.key
    } else if (current.kind === 'user') {
      search.username = data?.name || current.name
    }
    if (props.range.start) search.startTime = props.range.start * 1000
    if (props.range.end) search.endTime = props.range.end * 1000
    props.onOpenChange(false)
    void navigate({
      to: '/admin-logs/$section',
      params: { section: 'common' },
      search,
    })
  }

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent className='sm:max-w-3xl'>
        <DialogHeader>
          <DialogTitle>{kindTitle}</DialogTitle>
          <DialogDescription>
            {data?.name || current?.name || ''}
          </DialogDescription>
        </DialogHeader>

        <div className='max-h-[70vh] space-y-4 overflow-y-auto pr-1'>
          {stack.length > 1 && (
            <Button
              variant='ghost'
              size='xs'
              onClick={() => setStack((prev) => prev.slice(0, -1))}
            >
              <ArrowLeft />
              {t('Back')}
            </Button>
          )}

          {isLoading || !data ? (
            <p className='text-muted-foreground py-6 text-center text-sm'>
              {t('Loading...')}
            </p>
          ) : (
            <>
              <WorkbenchDetailSummary data={data} />

              {data.kind === 'user' && (
                <>
                  {(data.daily ?? []).length > 0 && (
                    <WorkbenchChart
                      spec={trendSpec}
                      chartKey={`detail-user-${data.id}-${(data.daily ?? []).length}`}
                      height='h-48'
                    />
                  )}
                  <WorkbenchBreakdownList
                    title={t('Models')}
                    rows={data.models ?? []}
                    onRowClick={(row) =>
                      setStack((prev) => [
                        ...prev,
                        { kind: 'model', id: 0, key: row.key, name: row.key },
                      ])
                    }
                  />
                </>
              )}

              {data.kind === 'org' && (
                <>
                  <WorkbenchUserList
                    title={t('Members')}
                    rows={data.members ?? []}
                    onRowClick={drillUser}
                  />
                  <WorkbenchBreakdownList
                    title={t('Models')}
                    rows={data.models ?? []}
                  />
                  <p className='text-muted-foreground text-xs'>
                    {t(
                      'Enterprise profit is pool spend minus member upstream cost; upstream cost is attributed by membership, so it includes requests that fell back to personal wallets.'
                    )}
                  </p>
                </>
              )}

              {data.kind === 'model' && (
                <>
                  <WorkbenchBreakdownList
                    title={t('Channels')}
                    rows={data.channels ?? []}
                  />
                  <WorkbenchUserList
                    title={t('Top Users')}
                    rows={data.users ?? []}
                    onRowClick={drillUser}
                  />
                </>
              )}
            </>
          )}
        </div>

        {canViewLogs && (
          <div className='flex justify-end'>
            <Button variant='outline' size='sm' onClick={openUsageLogs}>
              <ScrollText />
              {t('View Usage Logs')}
            </Button>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}
