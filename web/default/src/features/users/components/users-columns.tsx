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

import { BadgeCell } from '@/components/data-table'
import { GroupBadge } from '@/components/group-badge'
import { LongText } from '@/components/long-text'
import { StatusBadge } from '@/components/status-badge'
import { TableId } from '@/components/table-id'
import { Checkbox } from '@/components/ui/checkbox'
import { Progress } from '@/components/ui/progress'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { toIntlLocale } from '@/i18n/languages'
import { formatModelDiscount } from '@/lib/discount'
import { formatQuota, formatTimestamp } from '@/lib/format'
import { cn } from '@/lib/utils'

import {
  USER_STATUS,
  USER_STATUSES,
  USER_ROLES,
  getUserIdentityTag,
  isUserDeleted,
} from '../constants'
import type { User } from '../types'
import { DataTableRowActions } from './data-table-row-actions'
import { useUsers } from './users-provider'

function getQuotaProgressColor(percentage: number): string {
  if (percentage <= 10) return '[&_[data-slot=progress-indicator]]:bg-rose-500'
  if (percentage <= 30) return '[&_[data-slot=progress-indicator]]:bg-amber-500'
  return '[&_[data-slot=progress-indicator]]:bg-emerald-500'
}

export function useUsersColumns(): ColumnDef<User>[] {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const { readOnly } = useUsers()

  // 列定义必须稳定：每次渲染重建会让表格实例与列宽边界一起重算。
  return useMemo(() => {
    const columns: ColumnDef<User>[] = [
      {
        id: 'select',
        header: ({ table }) => (
          <Checkbox
            checked={table.getIsAllPageRowsSelected()}
            indeterminate={table.getIsSomePageRowsSelected()}
            onCheckedChange={(value) =>
              table.toggleAllPageRowsSelected(!!value)
            }
            aria-label='Select all'
            className='translate-y-[2px]'
          />
        ),
        cell: ({ row }) => (
          <Checkbox
            checked={row.getIsSelected()}
            onCheckedChange={(value) => row.toggleSelected(!!value)}
            aria-label='Select row'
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
              className='w-[60px] text-sm'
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

          // 三行竖排：用户名 / 昵称 / 备注。备注曾以徽章挤在用户名右侧，
          // 长备注被截断到不可读；独占一行后截断也有悬停全文兜底。
          return (
            <div className='flex min-w-[160px] flex-col gap-1'>
              <LongText className='max-w-[180px] font-medium'>
                {username}
              </LongText>
              {displayName && displayName !== username && (
                <LongText className='text-muted-foreground max-w-[180px] text-xs'>
                  {displayName}
                </LongText>
              )}
              {remark && (
                <LongText className='max-w-[180px] text-xs text-emerald-600 dark:text-emerald-400'>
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
                  variant={statusConfig.variant}
                  copyable={false}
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
        header: t('Quota'),
        cell: ({ row }) => {
          const user = row.original
          const isOrgMember = (user.org_id ?? 0) > 0
          const orgLimit = user.org_quota_limit ?? 0
          const orgUsed = user.org_quota_used ?? 0
          const orgCapped = isOrgMember && orgLimit > 0
          const orgRemaining = orgCapped ? Math.max(0, orgLimit - orgUsed) : 0
          // used_quota 是用户终生总消费（含企业代付部分的镜像记录，与
          // org_members.quota_used 相等），个人钱包消费需减去企业已用与券消耗，
          // 否则个人总额会被企业消费虚增（没充过钱的成员会显示成 +¥4.21）。
          // 总额口径保持含券：walletTotal 把券消耗加回，仅在 tooltip 拆分展示。
          const couponUsed = user.coupon_quota_used ?? 0
          const walletUsed = Math.max(
            0,
            user.used_quota - (isOrgMember ? orgUsed : 0) - couponUsed
          )
          const walletRemaining = user.quota
          const walletTotal = walletUsed + couponUsed + walletRemaining
          // 企业成员按"企业子额度 + 个人钱包"合并口径展示，与非企业用户
          // "前面剩余、后面总额"的规则一致；总额位用"企业额度+个人额度"
          // 展示构成（如 ¥200+¥100，个人钱包为 0 时即 ¥100+¥0）。
          const used = user.used_quota
          const remaining = walletRemaining + (orgCapped ? orgRemaining : 0)
          const total = walletTotal + (orgCapped ? orgLimit : 0)
          const percentage = total > 0 ? (remaining / total) * 100 : 0
          let totalLabel = formatQuota(total)
          if (isOrgMember) {
            if (orgCapped) {
              totalLabel = `${formatQuota(orgLimit)}+${formatQuota(walletTotal)}`
            } else if (walletTotal > 0) {
              totalLabel = `${t('Unlimited')}+${formatQuota(walletTotal)}`
            } else {
              totalLabel = t('Unlimited')
            }
          }

          if (!isOrgMember && total === 0) {
            return (
              <StatusBadge
                label={t('No Quota')}
                variant='neutral'
                copyable={false}
                className='-ml-1.5'
              />
            )
          }

          return (
            <Tooltip>
              <TooltipTrigger
                render={<div className='w-[150px] cursor-help space-y-1' />}
              >
                <div className='flex justify-between text-xs'>
                  <span className='font-medium tabular-nums'>
                    {formatQuota(remaining)}
                  </span>
                  <span className='text-muted-foreground tabular-nums'>
                    {totalLabel}
                  </span>
                </div>
                <Progress
                  value={percentage}
                  className={cn('h-1.5', getQuotaProgressColor(percentage))}
                />
              </TooltipTrigger>
              <TooltipContent>
                <div className='space-y-1 text-xs'>
                  <div>
                    {t('Used:')} {formatQuota(used)}
                  </div>
                  {couponUsed > 0 && (
                    <>
                      <div>
                        {t('Wallet')}: {formatQuota(walletUsed)}
                      </div>
                      <div>
                        {t('Coupon')}: {formatQuota(couponUsed)}
                      </div>
                    </>
                  )}
                  <div>
                    {t('Remaining:')} {formatQuota(remaining)}
                  </div>
                  <div>
                    {t('Total:')} {totalLabel}
                  </div>
                  <div>
                    {t('Percentage:')} {percentage.toFixed(1)}%
                  </div>
                </div>
              </TooltipContent>
            </Tooltip>
          )
        },
        size: 170,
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
          return <StatusBadge label={agent} variant='purple' copyable={false} />
        },
        enableSorting: false,
        size: 160,
        meta: { mobileHidden: true },
      },
      {
        id: 'identity',
        accessorKey: 'identity_tag',
        header: t('Identity'),
        cell: ({ row }) => {
          // 身份标签决定该用户的测试额度在资金看板里算内部成本还是营销成本。
          const tag = getUserIdentityTag(row.original.identity_tag)
          return (
            <StatusBadge
              label={t(tag.labelKey)}
              variant={tag.variant}
              copyable={false}
            />
          )
        },
        enableSorting: false,
        size: 140,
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
        header: t('Group'),
        cell: ({ row }) => {
          const group = row.getValue('group') as string
          return (
            <BadgeCell>
              <GroupBadge group={group} />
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

          return (
            <div className='flex max-w-full min-w-0 flex-wrap items-center gap-1 overflow-hidden'>
              <Tooltip>
                <TooltipTrigger
                  render={
                    <StatusBadge
                      label={`${t('Invited')}: ${affCount}`}
                      variant='neutral'
                      copyable={false}
                      className='cursor-help'
                    />
                  }
                />
                <TooltipContent>
                  <p className='text-xs'>{t('Number of users invited')}</p>
                </TooltipContent>
              </Tooltip>
              <Tooltip>
                <TooltipTrigger
                  render={
                    <StatusBadge
                      label={`${t('Revenue')}: ${formatQuota(affHistoryQuota)}`}
                      variant='neutral'
                      copyable={false}
                      className='cursor-help'
                    />
                  }
                />
                <TooltipContent>
                  <p className='text-xs'>{t('Total invitation revenue')}</p>
                </TooltipContent>
              </Tooltip>
              {inviterId > 0 && (
                <Tooltip>
                  <TooltipTrigger
                    render={
                      <StatusBadge
                        label={`${t('Inviter')}: ${inviterId}`}
                        variant='neutral'
                        copyable={false}
                        className='cursor-help'
                      />
                    }
                  />
                  <TooltipContent>
                    <p className='text-xs'>
                      {t('Invited by user ID')} {inviterId}
                    </p>
                  </TooltipContent>
                </Tooltip>
              )}
              {inviterId === 0 && (
                <StatusBadge
                  label={t('No Inviter')}
                  variant='neutral'
                  copyable={false}
                />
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
        header: t('Created At'),
        cell: ({ row }) => {
          const ts = row.getValue('created_at') as number | undefined
          return (
            <span className='text-muted-foreground text-sm'>
              {ts ? formatTimestamp(ts) : '-'}
            </span>
          )
        },
        size: 180,
        meta: { mobileHidden: true },
      },
      {
        accessorKey: 'last_login_at',
        header: t('Last Login'),
        cell: ({ row }) => {
          const ts = row.getValue('last_login_at') as number | undefined
          return (
            <span className='text-muted-foreground text-sm'>
              {ts ? formatTimestamp(ts) : '-'}
            </span>
          )
        },
        size: 180,
        meta: { mobileHidden: true },
      },
      {
        id: 'actions',
        header: () => t('Actions'),
        cell: ({ row }) => <DataTableRowActions row={row} />,
        meta: { pinned: 'right' as const },
      },
    ]
    // 只读入口（运营工作台）去掉勾选与操作列，仅保留列表信息。
    return columns.filter(
      (column) =>
        !readOnly || (column.id !== 'select' && column.id !== 'actions')
    )
  }, [t, locale, readOnly])
}
