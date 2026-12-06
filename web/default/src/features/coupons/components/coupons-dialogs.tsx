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
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { formatQuota } from '@/lib/format'

import { revokeCoupon } from '../api'
import { couponRemaining } from '../lib'
import { CouponGrantDrawer } from './coupon-grant-drawer'
import { CouponRecordsDialog } from './coupon-records-dialog'
import { useCoupons } from './coupons-provider'

export function CouponsDialogs() {
  const { t } = useTranslation()
  const { open, setOpen, currentRow, triggerRefresh } = useCoupons()
  const [isRevoking, setIsRevoking] = useState(false)

  const handleRevoke = async () => {
    if (!currentRow) return
    setIsRevoking(true)
    try {
      const result = await revokeCoupon(currentRow.id)
      if (result.success) {
        toast.success(t('Coupon revoked'))
        setOpen(null)
        triggerRefresh()
      } else {
        toast.error(result.message || t('Failed to revoke coupon'))
      }
    } finally {
      setIsRevoking(false)
    }
  }

  return (
    <>
      <CouponGrantDrawer
        open={open === 'create'}
        onOpenChange={(isOpen) => !isOpen && setOpen(null)}
        onSuccess={triggerRefresh}
      />
      <CouponRecordsDialog
        open={open === 'records'}
        onOpenChange={(isOpen) => !isOpen && setOpen(null)}
        coupon={currentRow}
      />
      <ConfirmDialog
        destructive
        open={open === 'revoke' && !!currentRow}
        onOpenChange={(isOpen) => !isOpen && setOpen(null)}
        handleConfirm={handleRevoke}
        isLoading={isRevoking}
        className='max-w-md'
        title={t('Revoke Coupon?')}
        desc={t(
          'The remaining balance of {{balance}} will become unusable immediately. This action cannot be undone.',
          {
            balance: currentRow ? formatQuota(couponRemaining(currentRow)) : '',
          }
        )}
        confirmText={t('Revoke')}
      />
    </>
  )
}
