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
import type { ColumnDef } from '@tanstack/react-table'
import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'

import { ActivityTimeCell } from '@/components/activity-time-cell'
import { BadgeCell } from '@/components/data-table'
import { GroupBadge } from '@/components/group-badge'
import { LongText } from '@/components/long-text'
import { StatusBadge } from '@/components/status-badge'
import { TableId } from '@/components/table-id'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { toIntlLocale } from '@/i18n/languages'
import { formatQuotaWithCurrency, getCurrencyDisplay } from '@/lib/currency'
import { formatModelDiscount } from '@/lib/discount'
import { formatQuota } from '@/lib/format'
import { useSystemConfigStore } from '@/stores/system-config-store'

import {
  USER_STATUS,
  USER_STATUSES,
  USER_ROLES,
  isUserDeleted,
} from '../constants'
import type { User } from '../types'
import { DataTableRowActions } from './data-table-row-actions'
import { UserQuotaCell } from './user-quota-cell'
import { useUsersOptional } from './users-provider'

// 单元格里的金额一律不带货币符号（单位只出现在表头），企业成员的合并总额
// 沿用同一口径，避免同一格里 $ / ¥ 混排。
function formatQuotaAmount(value: number): string {
  return formatQuotaWithCurrency(value, { showSymbol: false })
}

export function useUsersColumns(): ColumnDef<User>[] {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const currencyConfig = useSystemConfigStore((state) => state.config.currency)
  const { meta: currency } = getCurrencyDisplay()
  const quotaUnit = currency.kind === 'tokens' ? t('Tokens') : currency.symbol
  // 只读入口（运营工作台）去掉勾选与操作列，仅保留列表信息。列定义也允许在
  // Provider 之外独立渲染（例如单独校验列布局），此时按完整能力处理。
  const users = useUsersOptional()
  const readOnly = users?.readOnly ?? false

  const columns = useMemo<ColumnDef<User>[]>(() => {
    const allColumns: ColumnDef<User>[] = [
      {
        id: 'select',
        header: ({ table }) => (
          <Checkbox
            checked={table.getIsAllPageRowsSelected()}
            indeterminate={table.getIsSomePageRowsSelected()}
            onCheckedChange={(value) =>
              table.toggleAllPageRowsSelected(!!value)
            }
            aria-label={t('Select all')}
            className='translate-y-[2px]'
          />
        ),
        cell: ({ row }) => (
          <Checkbox
            checked={row.getIsSelected()}
            onCheckedChange={(value) => row.toggleSelected(!!value)}
            aria-label={t('Select row')}
            className='translate-y-[2px]'
          />
        ),
        enableSorting: false,
        enableHiding: false,
        size: 40,
      },
      {
        accessorKey: 'id',
        header: t('ID'),
        cell: ({ row }) => {
          return (
            <TableId
              value={row.getValue('id') as number}
              className='w-[60px] [font-family:inherit] text-sm'
            />
          )
        },
        size: 80,
        meta: { mobileOrder: 10 },
      },
      {
        accessorKey: 'username',
        header: t('Username'),
        cell: ({ row }) => {
          const username = row.getValue('username') as string
          const displayName = row.original.display_name
          const remark = row.original.remark

          // fork 定制：用户名 / 昵称 / 备注三行竖排。备注曾以徽章挤在用户名
          // 右侧，长备注被截断到不可读；独占一行后截断也有悬停全文兜底。
          return (
            <div className='flex min-w-[160px] flex-col gap-1'>
              <LongText className='max-w-[180px] text-sm font-medium'>
                {username}
              </LongText>
              {displayName && displayName !== username && (
                <LongText
                  data-table-text='secondary'
                  className='text-muted-foreground max-w-[180px]'
                >
                  {displayName}
                </LongText>
              )}
              {remark && (
                <LongText
                  data-table-text='secondary'
                  className='max-w-[180px] text-emerald-600 dark:text-emerald-400'
                >
                  {remark}
                </LongText>
              )}
            </div>
          )
        },
        enableHiding: false,
        size: 220,
        meta: { mobileTitle: true },
      },
      {
        accessorKey: 'status',
        header: t('Status'),
        cell: ({ row }) => {
          const user = row.original
          const requestCount = user.request_count

          const statusConfig = isUserDeleted(user)
            ? USER_STATUSES[USER_STATUS.DELETED]
            : USER_STATUSES[user.status as keyof typeof USER_STATUSES]

          if (!statusConfig) {
            return null
          }

          return (
            <Tooltip>
              <TooltipTrigger render={<div className='-ml-1.5 cursor-help' />}>
                <StatusBadge
                  label={t(statusConfig.labelKey)}
                  variant={
                    isUserDeleted(user) ? 'neutral' : statusConfig.variant
                  }
                  copyable={false}
                  className='font-normal'
                />
              </TooltipTrigger>
              <TooltipContent>
                <p className='text-xs'>
                  {t('Requests:')} {requestCount.toLocaleString()}
                </p>
              </TooltipContent>
            </Tooltip>
          )
        },
        filterFn: (row, id, value) => {
          return value.includes(String(row.getValue(id)))
        },
        enableSorting: false,
        size: 120,
        meta: { mobileBadge: true },
      },
      {
        id: 'quota',
        accessorKey: 'quota',
        header: `${t('Available Balance')} (${quotaUnit})`,
        cell: ({ row }) => {
          const user = row.original
          const isOrgMember = (user.org_id ?? 0) > 0
          if (!isOrgMember) {
            return (
              <UserQuotaCell remaining={user.quota} used={user.used_quota} />
            )
          }

          // fork 契约：企业成员按“企业子额度 + 个人钱包”合并口径展示，并在
          // 明细里拆出钱包/优惠券。used_quota 是终生总消费（含企业代付部分
          // 的镜像记录），个人钱包消费需减去企业已用与券消耗，否则个人总额
          // 会被企业消费虚增。
          const orgLimit = user.org_quota_limit ?? 0
          const orgUsed = user.org_quota_used ?? 0
          const orgCapped = orgLimit > 0
          const orgRemaining = orgCapped ? Math.max(0, orgLimit - orgUsed) : 0
          const couponUsed = user.coupon_quota_used ?? 0
          const walletUsed = Math.max(0, user.used_quota - orgUsed - couponUsed)
          const walletTotal = walletUsed + couponUsed + user.quota
          const remaining = user.quota + orgRemaining
          const total = walletTotal + (orgCapped ? orgLimit : 0)

          // 总额位用“企业额度+个人额度”展示构成（个人钱包为 0 时即
          // ¥100+¥0）；企业未设上限时即“无限制”。
          let totalLabel = formatQuotaAmount(total)
          if (orgCapped) {
            totalLabel = `${formatQuotaAmount(orgLimit)}+${formatQuotaAmount(walletTotal)}`
          } else if (walletTotal > 0) {
            totalLabel = `${t('Unlimited')}+${formatQuotaAmount(walletTotal)}`
          } else {
            totalLabel = t('Unlimited')
          }

          const extraDetails: { label: string; value: string }[] = [
            { label: t('Wallet'), value: formatQuotaAmount(walletUsed) },
          ]
          if (couponUsed > 0) {
            extraDetails.push({
              label: t('Coupon'),
              value: formatQuotaAmount(couponUsed),
            })
          }
          if (orgCapped) {
            extraDetails.push({ label: t('Total'), value: totalLabel })
            if (total > 0) {
              extraDetails.push({
                label: t('Remaining percentage'),
                value: `${((remaining / total) * 100).toFixed(1)}%`,
              })
            }
          }

          return (
            <UserQuotaCell
              remaining={remaining}
              used={user.used_quota}
              totalLabel={totalLabel}
              emptyLabel={orgCapped ? undefined : t('Unlimited')}
              extraDetails={extraDetails}
            />
          )
        },
        size: 180,
        minSize: 160,
        meta: { mobileOrder: 40 },
      },
      {
        id: 'model_discount_status',
        header: t('Discount Status'),
        cell: ({ row }) => {
          // 口径同个人资料：只列真正改变价格的折扣（倍率 < 1），排序以免换序。
          let parsed: Record<string, number> = {}
          try {
            parsed = JSON.parse(row.original.model_discounts || '{}') as Record<
              string,
              number
            >
          } catch {
            parsed = {}
          }
          const entries = Object.entries(parsed)
            .filter(([, ratio]) => ratio > 0 && ratio < 1)
            .sort(([a], [b]) => a.localeCompare(b))
          if (entries.length === 0) {
            return (
              <StatusBadge
                label={t('No discount')}
                variant='neutral'
                copyable={false}
                className='font-normal'
              />
            )
          }
          return (
            <Tooltip>
              <TooltipTrigger render={<span className='cursor-help' />}>
                <StatusBadge
                  label={t('{{total}} discounted', { total: entries.length })}
                  variant='success'
                  copyable={false}
                  className='font-normal'
                />
              </TooltipTrigger>
              <TooltipContent side='bottom' className='max-w-xs'>
                <ul className='space-y-0.5'>
                  {entries.map(([model, ratio]) => (
                    <li key={model} className='flex items-center gap-2'>
                      <span className='font-mono'>{model}</span>
                      <span className='text-background/70 ml-auto font-mono tabular-nums'>
                        {formatModelDiscount(ratio, locale)}
                      </span>
                    </li>
                  ))}
                </ul>
              </TooltipContent>
            </Tooltip>
          )
        },
        enableSorting: false,
        size: 120,
        meta: { mobileHidden: true },
      },
      {
        id: 'agent',
        accessorKey: 'agent_username',
        header: t('Agent'),
        cell: ({ row }) => {
          // 归属代理商决定该用户能调用哪些模型，因此列在这里而不只是备注信息。
          const agent = row.original.agent_username
          if (!agent) {
            return <span className='text-muted-foreground text-sm'>-</span>
          }
          return (
            <StatusBadge
              label={agent}
              variant='purple'
              copyable={false}
              className='font-normal'
            />
          )
        },
        enableSorting: false,
        size: 160,
        meta: { mobileHidden: true },
      },
      {
        accessorKey: 'org_name',
        header: t('Organization'),
        cell: ({ row }) => {
          const orgName = row.getValue('org_name') as string
          if (!orgName) {
            return <span className='text-muted-foreground text-sm'>-</span>
          }
          return <span className='text-sm'>{orgName}</span>
        },
        enableSorting: false,
        size: 140,
        meta: { mobileOrder: 25 },
      },
      {
        accessorKey: 'role',
        header: t('Role'),
        cell: ({ row }) => {
          const roleValue = row.getValue('role') as number
          const roleConfig = USER_ROLES[roleValue as keyof typeof USER_ROLES]

          if (!roleConfig) {
            return null
          }

          return (
            <div className='flex items-center gap-x-2'>
              {roleConfig.icon && (
                <roleConfig.icon size={16} className='text-muted-foreground' />
              )}
              <span className='text-sm'>{t(roleConfig.labelKey)}</span>
            </div>
          )
        },
        filterFn: (row, id, value) => {
          return value.includes(String(row.getValue(id)))
        },
        enableSorting: false,
        size: 120,
        meta: { mobileOrder: 20 },
      },
      {
        accessorKey: 'group',
        header: t('User Group'),
        cell: ({ row }) => {
          const group = row.getValue('group') as string
          return (
            <BadgeCell>
              <GroupBadge group={group} className='font-normal' />
            </BadgeCell>
          )
        },
        filterFn: (row, id, value) => {
          const group = String(
            row.getValue(id) || t('User Group')
          ).toLowerCase()
          const searchValue = String(value).toLowerCase()
          return group.includes(searchValue)
        },
        size: 140,
        meta: { mobileOrder: 30 },
      },
      {
        id: 'invite_info',
        header: t('Invite Info'),
        cell: ({ row }) => {
          const user = row.original
          const affCount = user.aff_count || 0
          const affHistoryQuota = user.aff_history_quota || 0
          const inviterId = user.inviter_id || 0

          if (affCount === 0 && affHistoryQuota === 0 && inviterId === 0) {
            return <span className='text-muted-foreground text-sm'>—</span>
          }

          return (
            <div
              data-table-text='secondary'
              className='min-w-0 space-y-1 text-xs font-normal'
            >
              {(affCount > 0 || affHistoryQuota !== 0) && (
                <LongText>
                  {t('Invited {{count}} users', { count: affCount })} ·{' '}
                  {t('Earnings')}:{' '}
                  <span className='tabular-nums'>
                    {formatQuota(affHistoryQuota)}
                  </span>
                </LongText>
              )}
              {inviterId > 0 && (
                <LongText className='text-muted-foreground'>
                  {t('Inviter ID: {{id}}', { id: inviterId })}
                </LongText>
              )}
            </div>
          )
        },
        size: 240,
        enableSorting: false,
        meta: { mobileHidden: true },
      },
      {
        accessorKey: 'created_at',
        header: t('Time'),
        cell: ({ row }) => (
          <ActivityTimeCell
            createdAt={row.original.created_at ?? 0}
            lastAt={row.original.last_login_at ?? 0}
            lastLabel={t('Last Login')}
            format='absolute'
          />
        ),
        size: 260,
        minSize: 240,
        meta: { mobileHidden: true },
      },
      {
        id: 'actions',
        header: () => t('Actions'),
        cell: ({ row }) => <DataTableRowActions row={row} />,
        meta: { pinned: 'right' as const },
      },
    ]

    return readOnly
      ? allColumns.filter(
          (column) => column.id !== 'select' && column.id !== 'actions'
        )
      : allColumns
    // formatQuota reads the currency configuration from the store.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [t, quotaUnit, currencyConfig, locale, readOnly])

  return columns
}
