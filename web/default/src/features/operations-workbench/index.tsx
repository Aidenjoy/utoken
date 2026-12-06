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
import { TriangleAlert } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  ADMIN_MENU_ACTIONS,
  hasAdminMenuPermission,
} from '@/lib/admin-permissions'
import { useAuthStore } from '@/stores/auth-store'

import {
  getOperationsWorkbench,
  getWorkbenchBreakdown,
  getWorkbenchPromotion,
} from './api'
import { WorkbenchBreakdownTable } from './components/workbench-breakdown-table'
import { WorkbenchDetailDialog } from './components/workbench-detail-dialog'
import { WorkbenchDistributionCharts } from './components/workbench-distribution-charts'
import {
  WorkbenchFilterBar,
  type WorkbenchRangeDraft,
} from './components/workbench-filter-bar'
import { WorkbenchPromotion } from './components/workbench-promotion'
import { WorkbenchStatCards } from './components/workbench-stat-cards'
import { WorkbenchTrendChart } from './components/workbench-trend-chart'
import { WorkbenchUserTable } from './components/workbench-user-table'
import type {
  WorkbenchBreakdownDim,
  WorkbenchDetailTarget,
  WorkbenchRange,
  WorkbenchTab,
} from './types'

function toRange(draft: WorkbenchRangeDraft): WorkbenchRange {
  return {
    start: draft.start ? Math.floor(draft.start.getTime() / 1000) : undefined,
    end: draft.end ? Math.floor(draft.end.getTime() / 1000) : undefined,
  }
}

const TAB_DIMS: Partial<Record<WorkbenchTab, WorkbenchBreakdownDim>> = {
  orgs: 'org',
  models: 'model',
  channels: 'channel',
}

export function OperationsWorkbench() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const user = useAuthStore((state) => state.auth.user)
  // 默认全时段：不传 start/end，后端按无界聚合。
  const [draft, setDraft] = useState<WorkbenchRangeDraft>({})
  const [applied, setApplied] = useState<WorkbenchRangeDraft>({})
  const [tab, setTab] = useState<WorkbenchTab>('overview')
  const [detailTarget, setDetailTarget] =
    useState<WorkbenchDetailTarget | null>(null)
  const [detailOpen, setDetailOpen] = useState(false)

  const range = useMemo(() => toRange(applied), [applied])
  const dim = TAB_DIMS[tab]

  const overview = useQuery({
    queryKey: ['operations-workbench', range.start ?? 0, range.end ?? 0],
    queryFn: async () => {
      const result = await getOperationsWorkbench(range)
      if (!result.success) {
        toast.error(result.message || t('Failed to load records'))
        return undefined
      }
      return result.data
    },
    enabled: tab === 'overview' || tab === 'users',
    placeholderData: (previous) => previous,
  })

  const breakdown = useQuery({
    queryKey: [
      'operations-workbench-breakdown',
      dim ?? '',
      range.start ?? 0,
      range.end ?? 0,
    ],
    queryFn: async () => {
      if (!dim) return undefined
      const result = await getWorkbenchBreakdown(dim, range)
      if (!result.success) {
        toast.error(result.message || t('Failed to load records'))
        return undefined
      }
      return result.data
    },
    enabled: dim != null,
    placeholderData: (previous) => previous,
  })

  const promotion = useQuery({
    queryKey: [
      'operations-workbench-promotion',
      range.start ?? 0,
      range.end ?? 0,
    ],
    queryFn: async () => {
      const result = await getWorkbenchPromotion(range)
      if (!result.success) {
        toast.error(result.message || t('Failed to load records'))
        return undefined
      }
      return result.data
    },
    enabled: tab === 'promotion',
    placeholderData: (previous) => previous,
  })

  const openDetail = (target: WorkbenchDetailTarget) => {
    setDetailTarget(target)
    setDetailOpen(true)
  }

  const exportDisabled =
    overview.data?.data_export_enabled === false ||
    breakdown.data?.data_export_enabled === false ||
    promotion.data?.data_export_enabled === false

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {t('Operations Workbench')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='space-y-3'>
          <WorkbenchFilterBar
            draft={draft}
            onDraftChange={setDraft}
            onQuery={() => setApplied(draft)}
            onReset={() => {
              setDraft({})
              setApplied({})
            }}
          />

          {exportDisabled && (
            <div className='bg-warning/10 text-warning flex items-start gap-2 rounded-xl border px-3 py-2 text-xs'>
              <TriangleAlert className='size-4 shrink-0' aria-hidden='true' />
              <span>
                {t(
                  'Data export is disabled, so dashboard aggregates are frozen and may lag behind live traffic.'
                )}
              </span>
            </div>
          )}

          <Tabs
            value={tab}
            onValueChange={(value) => setTab(value as WorkbenchTab)}
          >
            <TabsList>
              <TabsTrigger value='overview'>{t('Overview')}</TabsTrigger>
              <TabsTrigger value='users'>{t('Users')}</TabsTrigger>
              <TabsTrigger value='orgs'>{t('Enterprise')}</TabsTrigger>
              <TabsTrigger value='models'>{t('Models')}</TabsTrigger>
              <TabsTrigger value='channels'>{t('Channels')}</TabsTrigger>
              <TabsTrigger value='promotion'>
                {t('Growth & Campaigns')}
              </TabsTrigger>
            </TabsList>
          </Tabs>

          {tab === 'overview' && (
            <div className='space-y-3'>
              <WorkbenchStatCards
                totals={overview.data?.totals}
                loading={overview.isLoading}
                onNavigate={setTab}
              />
              <WorkbenchTrendChart
                points={overview.data?.daily ?? []}
                truncated={overview.data?.daily_truncated}
                loading={overview.isLoading}
              />
              <WorkbenchDistributionCharts
                hourly={overview.data?.hourly ?? []}
                group={overview.data?.group ?? []}
                loading={overview.isLoading}
              />
            </div>
          )}

          {tab === 'users' && (
            <WorkbenchUserTable
              rows={overview.data?.per_user ?? []}
              total={overview.data?.per_user_total ?? 0}
              loading={overview.isLoading}
              fetching={overview.isFetching}
              onSelect={(row) =>
                openDetail({
                  kind: 'user',
                  id: row.user_id,
                  key: String(row.user_id),
                  name: row.username,
                })
              }
            />
          )}

          {dim != null && (
            <WorkbenchBreakdownTable
              dim={dim}
              rows={breakdown.data?.rows ?? []}
              total={breakdown.data?.total ?? 0}
              loading={breakdown.isLoading}
              fetching={breakdown.isFetching}
              onSelect={(row) =>
                openDetail(
                  dim === 'org'
                    ? {
                        kind: 'org',
                        id: row.id,
                        key: String(row.id),
                        name: row.key,
                      }
                    : { kind: 'model', id: 0, key: row.key, name: row.key }
                )
              }
              onOpenChannelBilling={() => {
                if (
                  !hasAdminMenuPermission(
                    user,
                    ADMIN_MENU_ACTIONS.CHANNEL_BILLING
                  )
                ) {
                  toast.error(t("You don't have necessary permission"))
                  return
                }
                void navigate({ to: '/channel-billing' })
              }}
            />
          )}

          {tab === 'promotion' && (
            <WorkbenchPromotion
              data={promotion.data}
              loading={promotion.isLoading}
            />
          )}

          <WorkbenchDetailDialog
            target={detailTarget}
            open={detailOpen}
            onOpenChange={setDetailOpen}
            range={range}
          />
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
