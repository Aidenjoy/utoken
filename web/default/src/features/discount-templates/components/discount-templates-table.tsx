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
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { DataTablePage, useDataTable } from '@/components/data-table'
import { useMediaQuery } from '@/hooks'
import { useTableUrlState } from '@/hooks/use-table-url-state'

import { getDiscountTemplates } from '../api'
import { useDiscountTemplatesColumns } from './discount-templates-columns'
import { useDiscountTemplates } from './discount-templates-provider'

const route = getRouteApi('/_authenticated/discount-templates/')

export function DiscountTemplatesTable() {
  const { t } = useTranslation()
  const columns = useDiscountTemplatesColumns()
  const { refreshTrigger } = useDiscountTemplates()
  const isMobile = useMediaQuery('(max-width: 640px)')

  const {
    globalFilter,
    onGlobalFilterChange,
    pagination,
    onPaginationChange,
    ensurePageInRange,
  } = useTableUrlState({
    search: route.useSearch(),
    navigate: route.useNavigate(),
    pagination: { defaultPage: 1, defaultPageSize: isMobile ? 10 : 20 },
    globalFilter: { enabled: true, key: 'filter' },
  })
  const keyword = (globalFilter ?? '').trim()

  const { data, isLoading, isFetching } = useQuery({
    queryKey: [
      'discount-templates',
      pagination.pageIndex + 1,
      pagination.pageSize,
      keyword,
      refreshTrigger,
    ],
    queryFn: async () => {
      const result = await getDiscountTemplates({
        p: pagination.pageIndex + 1,
        page_size: pagination.pageSize,
        keyword: keyword || undefined,
      })
      if (!result.success) {
        toast.error(result.message || t('Failed to load discount templates'))
        return { items: [], total: 0 }
      }
      return {
        items: result.data?.items || [],
        total: result.data?.total || 0,
      }
    },
    placeholderData: (previousData) => previousData,
  })

  const { table } = useDataTable({
    data: data?.items || [],
    columns,
    globalFilter,
    pagination,
    onPaginationChange,
    onGlobalFilterChange,
    manualPagination: true,
    manualFiltering: true,
    totalCount: data?.total || 0,
    ensurePageInRange,
  })

  return (
    <DataTablePage
      table={table}
      columns={columns}
      isLoading={isLoading}
      isFetching={isFetching}
      emptyTitle={t('No Discount Templates Found')}
      emptyDescription={t(
        'Create a template once, then apply it to any user from their model discount editor.'
      )}
      skeletonKeyPrefix='discount-templates-skeleton'
      applyHeaderSize
      toolbarProps={{
        searchPlaceholder: t('Filter by template name...'),
      }}
    />
  )
}
