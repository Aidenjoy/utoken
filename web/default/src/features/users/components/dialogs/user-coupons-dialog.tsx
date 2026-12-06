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
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Ban, Plus, ScrollText } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  DataTableRowActionMenu,
  StaticDataTable,
} from '@/components/data-table'
import {
  sideDrawerContentClassName,
  sideDrawerFormClassName,
  sideDrawerHeaderClassName,
} from '@/components/drawer-layout'
import { StatusBadge } from '@/components/status-badge'
import { TableId } from '@/components/table-id'
import { Button } from '@/components/ui/button'
import {
  DropdownMenuItem,
  DropdownMenuShortcut,
} from '@/components/ui/dropdown-menu'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { getCoupons, revokeCoupon } from '@/features/coupons/api'
import { CouponGrantDrawer } from '@/features/coupons/components/coupon-grant-drawer'
import { CouponRecordsDialog } from '@/features/coupons/components/coupon-records-dialog'
import { COUPON_STATUSES } from '@/features/coupons/constants'
import {
  couponRemaining,
  isCouponExpired,
  parseCouponModels,
} from '@/features/coupons/lib'
import type { Coupon } from '@/features/coupons/types'
import { formatQuota, formatTimestampToDate } from '@/lib/format'

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  user: { id: number; username?: string } | null
  onSuccess?: () => void
}

export function UserCouponsDialog(props: Props) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [grantOpen, setGrantOpen] = useState(false)
  const [revokeTarget, setRevokeTarget] = useState<Coupon | null>(null)
  const [recordsTarget, setRecordsTarget] = useState<Coupon | null>(null)
  const [isRevoking, setIsRevoking] = useState(false)

  const userId = props.user?.id ?? 0
  const { data, isLoading } = useQuery({
    queryKey: ['user-coupons', userId],
    queryFn: async () => {
      const result = await getCoupons({ user_id: userId, p: 1, page_size: 100 })
      if (!result.success) {
        toast.error(result.message || t('Failed to load coupons'))
        return []
      }
      return result.data?.items ?? []
    },
    enabled: props.open && userId > 0,
  })
  const coupons = data ?? []

  const refresh = () => {
    void queryClient.invalidateQueries({ queryKey: ['user-coupons', userId] })
    void queryClient.invalidateQueries({ queryKey: ['coupons'] })
    props.onSuccess?.()
  }

  const handleRevoke = async () => {
    if (!revokeTarget) return
    setIsRevoking(true)
    try {
      const result = await revokeCoupon(revokeTarget.id)
      if (result.success) {
        toast.success(t('Coupon revoked'))
        refresh()
      } else {
        toast.error(result.message || t('Failed to revoke coupon'))
      }
    } finally {
      setIsRevoking(false)
      setRevokeTarget(null)
    }
  }

  return (
    <>
      <Sheet open={props.open} onOpenChange={props.onOpenChange}>
        <SheetContent className={sideDrawerContentClassName('sm:max-w-2xl')}>
          <SheetHeader className={sideDrawerHeaderClassName()}>
            <SheetTitle>{t('User Coupon Management')}</SheetTitle>
            <SheetDescription>
              {props.user?.username || '-'} (ID: {props.user?.id || '-'})
            </SheetDescription>
          </SheetHeader>

          <div className={sideDrawerFormClassName()}>
            <div className='flex justify-end'>
              <Button onClick={() => setGrantOpen(true)}>
                <Plus className='mr-1 h-4 w-4' />
                {t('Grant Coupon')}
              </Button>
            </div>

            <StaticDataTable
              data={isLoading ? [] : coupons}
              getRowKey={(coupon) => coupon.id}
              emptyClassName={isLoading ? 'py-8' : 'text-muted-foreground py-8'}
              emptyContent={isLoading ? t('Loading...') : t('No coupons')}
              columns={[
                {
                  id: 'id',
                  header: t('ID'),
                  cell: (coupon) => <TableId value={coupon.id} />,
                },
                {
                  id: 'status',
                  header: t('Status'),
                  cell: (coupon) => {
                    if (isCouponExpired(coupon)) {
                      return (
                        <StatusBadge
                          label={t('Expired')}
                          variant='warning'
                          copyable={false}
                        />
                      )
                    }
                    const config = COUPON_STATUSES[coupon.status]
                    return config ? (
                      <StatusBadge
                        label={t(config.labelKey)}
                        variant={config.variant}
                        copyable={false}
                      />
                    ) : null
                  },
                },
                {
                  id: 'balance',
                  header: t('Balance'),
                  cell: (coupon) => (
                    <div className='text-sm'>
                      <div className='font-medium'>
                        {formatQuota(couponRemaining(coupon))}
                      </div>
                      <div className='text-muted-foreground text-xs'>
                        {t('Total {{value}}', {
                          value: formatQuota(coupon.amount_total),
                        })}
                      </div>
                    </div>
                  ),
                },
                {
                  id: 'models',
                  header: t('Applicable Models'),
                  cell: (coupon) => {
                    const models = parseCouponModels(coupon.models)
                    return (
                      <span
                        className='block max-w-[160px] truncate text-sm'
                        title={models.join(', ')}
                      >
                        {models.length === 0
                          ? t('All models')
                          : models.join(', ')}
                      </span>
                    )
                  },
                },
                {
                  id: 'expires_at',
                  header: t('Expires'),
                  cell: (coupon) => (
                    <span className='font-mono text-xs'>
                      {formatTimestampToDate(coupon.expires_at)}
                    </span>
                  ),
                },
                {
                  id: 'actions',
                  header: t('Actions'),
                  className: 'text-right',
                  cellClassName: 'text-right',
                  cell: (coupon) => (
                    <DataTableRowActionMenu ariaLabel={t('Actions')}>
                      <DropdownMenuItem
                        onClick={() => setRecordsTarget(coupon)}
                      >
                        {t('Deduction Records')}
                        <DropdownMenuShortcut>
                          <ScrollText size={16} />
                        </DropdownMenuShortcut>
                      </DropdownMenuItem>
                      {coupon.status === 'active' && (
                        <DropdownMenuItem
                          variant='destructive'
                          onClick={() => setRevokeTarget(coupon)}
                        >
                          {t('Revoke')}
                          <DropdownMenuShortcut>
                            <Ban size={16} />
                          </DropdownMenuShortcut>
                        </DropdownMenuItem>
                      )}
                    </DataTableRowActionMenu>
                  ),
                },
              ]}
            />
          </div>
        </SheetContent>
      </Sheet>

      <CouponGrantDrawer
        open={grantOpen}
        onOpenChange={setGrantOpen}
        fixedUser={
          props.user
            ? { id: props.user.id, username: props.user.username || '' }
            : null
        }
        onSuccess={refresh}
      />

      <CouponRecordsDialog
        open={!!recordsTarget}
        onOpenChange={(open) => !open && setRecordsTarget(null)}
        coupon={recordsTarget}
      />

      <ConfirmDialog
        destructive
        open={!!revokeTarget}
        onOpenChange={(open) => !open && setRevokeTarget(null)}
        handleConfirm={handleRevoke}
        isLoading={isRevoking}
        className='max-w-md'
        title={t('Revoke Coupon?')}
        desc={t(
          'The remaining balance of {{balance}} will become unusable immediately. This action cannot be undone.',
          {
            balance: revokeTarget
              ? formatQuota(couponRemaining(revokeTarget))
              : '',
          }
        )}
        confirmText={t('Revoke')}
      />
    </>
  )
}
