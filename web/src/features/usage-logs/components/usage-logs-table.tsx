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
import { useNavigate, useSearch } from '@tanstack/react-router'
import type { ColumnDef } from '@tanstack/react-table'
import { useCallback, useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import {
  DataTablePage,
  DataTableRow,
  useDataTable,
} from '@/components/data-table'
import {
  getAdminPlans,
  getSelfSubscriptionFull,
} from '@/features/subscriptions/api'
import { useMediaQuery } from '@/hooks'
import { useLogsScope } from '@/hooks/use-admin'
import { useTableUrlState, type NavigateFn } from '@/hooks/use-table-url-state'
import { createServerError } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'
import { useAuthStore } from '@/stores/auth-store'

import {
  DEFAULT_LOGS_DATA,
  LOG_TYPE_ALL_VALUE,
  LOG_TYPE_ENUM,
} from '../constants'
import { shouldShowBillingSource } from '../lib/billing-source'
import { useColumnsByCategory } from '../lib/columns'
import { parseLogOther } from '../lib/format'
import type { UsageLogsSearch } from '../lib/search-schema'
import { fetchLogsByCategory } from '../lib/utils'
import type { LogCategory, LogsScope } from '../types'
import { CommonLogsFilterBar } from './common-logs-filter-bar'
import { TaskLogsFilterBar } from './task-logs-filter-bar'
import { UsageLogsMobileList } from './usage-logs-mobile-card'
import { useLogsViewScope, useUsageLogsContext } from './usage-logs-provider'

const logTypeRowTint: Record<number, string> = {
  [LOG_TYPE_ENUM.ERROR]: 'bg-rose-50/40 dark:bg-rose-950/20',
  [LOG_TYPE_ENUM.REFUND]: 'bg-blue-50/30 dark:bg-blue-950/15',
}

// A no-output upstream failure is tinted apart from ordinary errors.
const emptyFailureRowTint = 'bg-amber-50 dark:bg-amber-950/30'

// Warning tint for logs where a quota conversion saturated (admin-only marker).
// Takes precedence over the per-type tint since it flags a billing anomaly.
const quotaSaturationRowTint = 'bg-amber-50/60 dark:bg-amber-950/25'

function getColumnVisibilityStorageKey(
  logCategory: LogCategory,
  scope: LogsScope
): string {
  // Preserve the legacy `user` bucket for the self scope so existing column
  // preferences are not reset when the scope union is introduced.
  const scopeKey = scope === 'self' ? 'user' : scope
  return `usage-logs:${logCategory}:${scopeKey}:column-visibility`
}

// 「原价 / 折扣」两列曾经对未配模型折扣的用户默认隐藏，那份「隐藏」被写进了
// localStorage。限制取消后这两列应对所有人默认可见，但旧的存档仍会把它们藏起来
// （管理员视角尤其明显）。这里做一次一次性迁移：清掉这两列的 false 存档、其余
// 列的偏好原样保留，并用标记键保证只跑一次，之后用户自行隐藏的选择不再被回滚。
const DISCOUNT_COLUMN_IDS = ['original_price', 'discount'] as const
const DISCOUNT_VISIBILITY_MIGRATED_SUFFIX = ':discount-cols-migrated-v1'

function migrateDiscountColumnVisibility(storageKey: string): void {
  if (typeof window === 'undefined') return
  const flagKey = storageKey + DISCOUNT_VISIBILITY_MIGRATED_SUFFIX
  try {
    if (window.localStorage.getItem(flagKey)) return
    const raw = window.localStorage.getItem(storageKey)
    if (raw) {
      const parsed = JSON.parse(raw) as Record<string, unknown>
      if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
        let changed = false
        for (const id of DISCOUNT_COLUMN_IDS) {
          if (parsed[id] === false) {
            delete parsed[id]
            changed = true
          }
        }
        if (changed) {
          window.localStorage.setItem(storageKey, JSON.stringify(parsed))
        }
      }
    }
    window.localStorage.setItem(flagKey, '1')
  } catch {
    // Storage can be unavailable in private mode; defaults still apply.
  }
}

function deserializeLogTypeFilter(value: unknown): unknown[] {
  let values: unknown[] = []
  if (Array.isArray(value)) {
    values = value
  } else if (value) {
    values = [value]
  }
  return values.filter((item) => String(item) !== LOG_TYPE_ALL_VALUE)
}

interface UsageLogsTableProps {
  logCategory: LogCategory
}

export function UsageLogsTable({ logCategory }: UsageLogsTableProps) {
  const { t } = useTranslation()
  const getColumnClassName = useCallback(
    () => (logCategory === 'common' ? 'py-2' : 'py-3.5'),
    [logCategory]
  )
  const { scopeOverride } = useUsageLogsContext()
  const personalScope = useLogsScope()
  const scope = scopeOverride ?? personalScope
  const isAdmin = scope === 'admin'
  // 计费来源图标跟随 main 的视角口径（角色 + 页内 all/self 切换），与列的
  // admin 门控（scopeOverride）相互独立：超管在 /usage-logs 的个人视角同样
  // 只看自己的有效订阅。
  const { isAdminView } = useLogsViewScope()
  const userId = useAuthStore((state) => state.auth.user?.id)
  const { data: showBillingSource = false } = useQuery({
    queryKey: ['usage-log-billing-source', isAdminView, userId],
    enabled: logCategory === 'common' && userId != null,
    queryFn: async () => {
      if (isAdminView) {
        const plansResult = await getAdminPlans()
        return shouldShowBillingSource({
          isAdmin: isAdminView,
          plans: plansResult.success ? plansResult.data : undefined,
          subscriptions: undefined,
        })
      }

      const selfResult = await getSelfSubscriptionFull()
      return shouldShowBillingSource({
        isAdmin: isAdminView,
        plans: undefined,
        subscriptions: selfResult.success
          ? selfResult.data?.subscriptions
          : undefined,
      })
    },
  })
  const isMobile = useMediaQuery('(max-width: 640px)')
  const searchParams = useSearch({ strict: false }) as UsageLogsSearch
  // 表格组件同时服务 /usage-logs 与 /admin-logs 两条路由，无法绑定单一路由的
  // 严格导航类型；两条路由共用同一 search schema，运行时合并语义一致。
  const navigateSearch = useNavigate() as NavigateFn

  const {
    columnFilters,
    onColumnFiltersChange,
    pagination,
    onPaginationChange,
    ensurePageInRange,
  } = useTableUrlState({
    search: searchParams,
    navigate: navigateSearch,
    pagination: { defaultPage: 1, defaultPageSize: isMobile ? 20 : 100 },
    globalFilter: { enabled: false },
    columnFilters: [
      {
        columnId: 'created_at',
        searchKey: 'type',
        type: 'array' as const,
        deserialize: deserializeLogTypeFilter,
      },
      { columnId: 'model_name', searchKey: 'model', type: 'string' as const },
      { columnId: 'token_name', searchKey: 'token', type: 'string' as const },
      { columnId: 'group', searchKey: 'group', type: 'string' as const },
      ...(isAdmin
        ? [
            {
              columnId: 'channel',
              searchKey: 'channel',
              type: 'string' as const,
            },
            {
              columnId: 'username',
              searchKey: 'username',
              type: 'string' as const,
            },
          ]
        : []),
    ],
  })

  const { data, isLoading, isFetching } = useQuery({
    queryKey: [
      'logs',
      logCategory,
      scope,
      pagination.pageIndex + 1,
      pagination.pageSize,
      columnFilters,
      searchParams,
      t,
    ],
    queryFn: async () => {
      const result = await fetchLogsByCategory({
        logCategory,
        scope,
        page: pagination.pageIndex + 1,
        pageSize: pagination.pageSize,
        searchParams,
        columnFilters,
      })

      if (!result?.success) {
        throw createServerError(result, t('Failed to load logs'))
      }

      return result.data || DEFAULT_LOGS_DATA
    },
    placeholderData: (previousData, previousQuery) => {
      if (
        previousQuery?.queryKey[1] === logCategory &&
        previousQuery.queryKey[2] === scope
      ) {
        return previousData
      }
      return undefined
    },
  })

  const logs = data?.items || []
  const columns = useColumnsByCategory(logCategory, scope, showBillingSource)
  const isLoadingData = isLoading || (isFetching && !data)

  // 先跑一次性迁移再交给 useDataTable，确保它读到的存档已清掉旧的「隐藏」标记。
  const columnVisibilityStorageKey = useMemo(() => {
    const key = getColumnVisibilityStorageKey(logCategory, scope)
    migrateDiscountColumnVisibility(key)
    return key
  }, [logCategory, scope])

  const { table } = useDataTable({
    data: logs as Record<string, unknown>[],
    columns: columns as ColumnDef<Record<string, unknown>>[],
    columnFilters,
    columnVisibilityStorageKey,
    pagination,
    enableRowSelection: false,
    onPaginationChange,
    onColumnFiltersChange,
    manualPagination: true,
    manualFiltering: true,
    totalCount: data?.total || 0,
    ensurePageInRange,
  })

  const isCommon = logCategory === 'common'

  return (
    <DataTablePage
      table={table}
      compactPagination={isMobile && isCommon}
      columns={columns as ColumnDef<Record<string, unknown>>[]}
      isLoading={isLoadingData}
      isFetching={isFetching}
      emptyTitle={t('No Logs Found')}
      emptyDescription={t(
        'No usage logs available. Logs will appear here once API calls are made.'
      )}
      skeletonKeyPrefix='usage-log-skeleton'
      applyHeaderSize
      tableClassName={cn(
        '[&_[data-slot=table]]:text-[13px] [&_[data-slot=table]_td]:text-[13px] [&_[data-slot=table]_td_*]:text-[13px] [&_[data-slot=table]_th]:text-[13px] [&_[data-slot=table]_th_*]:text-[13px]'
      )}
      mobile={
        <UsageLogsMobileList
          table={table}
          isLoading={isLoadingData}
          logCategory={logCategory}
        />
      }
      toolbar={
        isCommon ? (
          <CommonLogsFilterBar table={table} />
        ) : (
          <TaskLogsFilterBar table={table} logCategory={logCategory} />
        )
      }
      renderRow={(row) => {
        const logType = (row.original as Record<string, unknown>).type as
          | number
          | undefined
        let tintClass =
          isCommon && logType != null ? (logTypeRowTint[logType] ?? '') : ''
        if (isCommon) {
          const other = parseLogOther(
            ((row.original as Record<string, unknown>).other as string) ?? ''
          )
          if (other?.empty_failure) {
            tintClass = emptyFailureRowTint
          }
          if (isAdmin && other?.admin_info?.quota_saturation) {
            tintClass = quotaSaturationRowTint
          }
        }

        return (
          <DataTableRow
            key={row.id}
            row={row}
            className={cn('transition-colors', tintClass)}
            getColumnClassName={getColumnClassName}
            cellRenderColumns={table.options.columns}
          />
        )
      }}
    />
  )
}
