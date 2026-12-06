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
import type { ColumnDef } from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { DataTablePage, useDataTable } from '@/components/data-table'
import { StatusBadge } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { getChannels, searchChannels } from '@/features/channels/api'
import type { Channel } from '@/features/channels/types'
import { useMediaQuery } from '@/hooks'
import { useTableUrlState } from '@/hooks/use-table-url-state'

const route = getRouteApi('/_authenticated/upstream-discounts/')

// 渠道进货折扣列表：复用渠道列表接口（MaskedJSON 掩码保证折扣列不外泄），
// 行内「配置」进入单渠道模型折扣编辑页。
export function UpstreamDiscountsTable() {
  const { t } = useTranslation()
  const navigate = route.useNavigate()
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
      'upstream-discount-channels',
      pagination.pageIndex + 1,
      pagination.pageSize,
      keyword,
    ],
    queryFn: async () => {
      const result = keyword
        ? await searchChannels({
            keyword,
            p: pagination.pageIndex + 1,
            page_size: pagination.pageSize,
          })
        : await getChannels({
            p: pagination.pageIndex + 1,
            page_size: pagination.pageSize,
            id_sort: true,
          })
      if (!result.success) {
        toast.error(result.message || t('Failed to load channels'))
        return { items: [] as Channel[], total: 0 }
      }
      return {
        items: result.data?.items || [],
        total: result.data?.total || 0,
      }
    },
    placeholderData: (previousData) => previousData,
  })

  const columns: ColumnDef<Channel>[] = [
    {
      accessorKey: 'name',
      header: t('Channel'),
      cell: ({ row }) => (
        <div className='flex min-w-0 flex-col gap-0.5'>
          <span className='truncate text-sm font-medium'>
            {row.original.name}
          </span>
          <span className='text-muted-foreground/60 font-mono text-xs'>
            #{row.original.id}
          </span>
        </div>
      ),
    },
    {
      accessorKey: 'group',
      header: t('Group'),
      cell: ({ row }) => (
        <span className='text-muted-foreground max-w-[160px] truncate text-xs'>
          {row.original.group || '-'}
        </span>
      ),
    },
    {
      id: 'model_count',
      header: t('Models'),
      accessorFn: (row) =>
        row.models.split(',').filter((name) => name.trim() !== '').length,
      cell: ({ row }) => (
        <span className='font-mono text-xs tabular-nums'>
          {row.getValue('model_count')}
        </span>
      ),
    },
    {
      accessorKey: 'status',
      header: t('Status'),
      cell: ({ row }) => {
        const enabled = row.original.status === 1
        return (
          <StatusBadge
            label={enabled ? t('Enabled') : t('Disabled')}
            variant={enabled ? 'success' : 'neutral'}
            size='sm'
            copyable={false}
          />
        )
      },
    },
    {
      id: 'actions',
      header: t('Actions'),
      cell: ({ row }) => (
        <Button
          variant='outline'
          size='sm'
          onClick={() =>
            void navigate({
              to: '/upstream-discounts/$channelId',
              params: { channelId: String(row.original.id) },
            })
          }
        >
          {t('Configure')}
        </Button>
      ),
      size: 100,
    },
  ]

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
      emptyTitle={t('No Channels Found')}
      emptyDescription={t(
        'Upstream discounts are configured per channel. Create a channel first.'
      )}
      skeletonKeyPrefix='upstream-discounts-skeleton'
      applyHeaderSize
      toolbarProps={{
        searchPlaceholder: t('Search channels...'),
      }}
    />
  )
}