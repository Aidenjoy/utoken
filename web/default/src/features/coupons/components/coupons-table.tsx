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
import { getRouteApi } from '@tanstack/react-router'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  DISABLED_ROW_DESKTOP,
  DISABLED_ROW_MOBILE,
  DataTablePage,
  useDataTable,
} from '@/components/data-table'
import { useMediaQuery } from '@/hooks'
import { useTableUrlState } from '@/hooks/use-table-url-state'

import { getCoupons } from '../api'
import { getCouponStatusOptions } from '../constants'
import type { Coupon } from '../types'
import { useCouponsColumns } from './coupons-columns'
import { useCoupons } from './coupons-provider'

const route = getRouteApi('/_authenticated/coupons/')

export function CouponsTable() {
  const { t } = useTranslation()
  const columns = useCouponsColumns()
  const { refreshTrigger } = useCoupons()
  const isMobile = useMediaQuery('(max-width: 640px)')

  const {
    globalFilter,
    onGlobalFilterChange,
    columnFilters,
    onColumnFiltersChange,
    pagination,
    onPaginationChange,
    ensurePageInRange,
  } = useTableUrlState({
    search: route.useSearch(),
    navigate: route.useNavigate(),
    pagination: { defaultPage: 1, defaultPageSize: isMobile ? 10 : 20 },
    globalFilter: { enabled: true, key: 'filter' },
    columnFilters: [{ columnId: 'status', searchKey: 'status', type: 'array' }],
  })
  const statusFilter =
    (columnFilters.find((filter) => filter.id === 'status')?.value as
      | string[]
      | undefined) ?? []
  const statusFilterValue = statusFilter[0] ?? ''
  const userFilter = (globalFilter ?? '').trim()

  const { data, isLoading, isFetching } = useQuery({
    queryKey: [
      'coupons',
      pagination.pageIndex + 1,
      pagination.pageSize,
      userFilter,
      statusFilterValue,
      refreshTrigger,
    ],
    queryFn: async () => {
      // The search box filters by user ID; anything non-numeric matches nothing.
      if (userFilter !== '' && !/^\d+$/.test(userFilter)) {
        return { items: [], total: 0 }
      }
      const result = await getCoupons({
        p: pagination.pageIndex + 1,
        page_size: pagination.pageSize,
        user_id: userFilter ? Number(userFilter) : undefined,
        status: statusFilterValue || undefined,
      })
      if (!result.success) {
        toast.error(result.message || t('Failed to load coupons'))
        return { items: [], total: 0 }
      }
      return {
        items: result.data?.items || [],
        total: result.data?.total || 0,
      }
    },
    placeholderData: (previousData) => previousData,
  })

  const coupons = data?.items || []

  const { table } = useDataTable({
    data: coupons,
    columns,
    columnFilters,
    globalFilter,
    pagination,
    onPaginationChange,
    onGlobalFilterChange,
    onColumnFiltersChange,
    manualPagination: true,
    manualFiltering: true,
    totalCount: data?.total || 0,
    ensurePageInRange,
  })

  const couponStatusOptions = useMemo(() => getCouponStatusOptions(t), [t])

  return (
    <DataTablePage
      table={table}
      columns={columns}
      isLoading={isLoading}
      isFetching={isFetching}
      emptyTitle={t('No Coupons Found')}
      emptyDescription={t(
        'No coupons available. Grant your first coupon to get started.'
      )}
      skeletonKeyPrefix='coupons-skeleton'
      applyHeaderSize
      toolbarProps={{
        searchPlaceholder: t('Filter by user ID...'),
        filters: [
          {
            columnId: 'status',
            title: t('Status'),
            options: couponStatusOptions,
            singleSelect: true,
          },
        ],
      }}
      getRowClassName={(row, { isMobile }) => {
        const coupon: Coupon = row.original
        if (coupon.status === 'active') return undefined
        return isMobile ? DISABLED_ROW_MOBILE : DISABLED_ROW_DESKTOP
      }}
    />
  )
}
