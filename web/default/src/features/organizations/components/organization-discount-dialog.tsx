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
import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  buildDiscountRows,
  discountRowsToMap,
  validateDiscountRows,
  type DiscountRow,
} from '@/components/model-discount-rows'
import { ModelDiscountRowsEditor } from '@/components/model-discount-rows-editor'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import type { Organization } from '@/features/organization/types'
import { usePricingData } from '@/features/pricing/hooks/use-pricing-data'

import { updateAdminOrganizationModelDiscounts } from '../api'

interface OrganizationDiscountDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  organization: Organization | null
  onSuccess?: () => void
}

/**
 * Enterprise-wide, per-model discount editor (system administrator). Unlike
 * the agent console there is no floor: an admin may set any discount in
 * (0, 100]. Saving is a whole-table replacement — the server overwrites every
 * member's personal discount to match, and a model omitted from the payload
 * reverts to list price for the whole enterprise.
 */
export function OrganizationDiscountDialog({
  open,
  onOpenChange,
  organization,
  onSuccess,
}: OrganizationDiscountDialogProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [rows, setRows] = useState<DiscountRow[]>([])
  const [isSubmitting, setIsSubmitting] = useState(false)
  // 每次打开只铺一次行：模型定价是异步查询，若每次数据到达都重建行，
  // 会覆盖管理员在加载间隙已做的编辑。
  const initializedRef = useRef(false)

  const pricing = usePricingData({ enabled: open })

  const onlineModels = useMemo(
    () =>
      pricing.models
        .map((model) => model.model_name)
        .filter(Boolean)
        .sort((a, b) => a.localeCompare(b)),
    [pricing.models]
  )

  // 打开即铺满全部在线模型、默认原价 100%，已存折扣回显覆盖对应行——与用户级折扣
  // 编辑器 / 代理商端企业折扣编辑器同一口径，管理员只需下调想打折的模型。
  useEffect(() => {
    if (!open) {
      initializedRef.current = false
      setRows([])
      return
    }
    if (initializedRef.current || pricing.isLoading) return
    setRows(
      buildDiscountRows(onlineModels, organization?.model_discounts ?? {})
    )
    initializedRef.current = true
  }, [open, pricing.isLoading, organization, onlineModels])

  const validationError = validateDiscountRows(rows, t)
  const isValid = validationError === ''

  const submit = async () => {
    if (!organization || !isValid) return
    setIsSubmitting(true)
    try {
      const result = await updateAdminOrganizationModelDiscounts(
        organization.id,
        discountRowsToMap(rows)
      )
      if (!result.success) {
        toast.error(result.message || t('Failed to save discounts'))
        return
      }
      toast.success(t('Discounts saved'))
      onOpenChange(false)
      void queryClient.invalidateQueries({
        queryKey: ['admin-organizations'],
      })
      onSuccess?.()
    } catch (e: unknown) {
      toast.error(
        e instanceof Error ? e.message : t('Failed to save discounts')
      )
    } finally {
      setIsSubmitting(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className='sm:max-w-[560px]'>
        <DialogHeader>
          <DialogTitle>{t('Model Discounts')}</DialogTitle>
          <DialogDescription>
            {t('Enterprise: {{name}}', {
              name: organization?.display_name || organization?.name || '',
            })}
          </DialogDescription>
        </DialogHeader>

        <div className='space-y-3'>
          <div className='text-muted-foreground space-y-1 text-xs'>
            <div>
              {t(
                'Offline models are hidden automatically. Existing wildcard rows can be edited or deleted.'
              )}
            </div>
            <div>
              {t(
                'All models start at list price (100%). Lower a row to discount it; rows left at 100% are not saved.'
              )}
            </div>
          </div>

          <ModelDiscountRowsEditor
            rows={rows}
            onRowsChange={setRows}
            isLoading={pricing.isLoading}
            emptyTitle={t('No model discounts')}
            emptyDescription={t(
              'Every member is billed at the original price.'
            )}
          />

          <p className='text-muted-foreground text-xs'>
            {t(
              'Saving overwrites every member’s personal discount for these models. Subscription deductions and top-up bonuses are not discounted.'
            )}
          </p>
          {validationError ? (
            <p className='text-destructive text-xs'>{validationError}</p>
          ) : null}
        </div>

        <DialogFooter>
          <Button
            variant='outline'
            disabled={isSubmitting}
            onClick={() => onOpenChange(false)}
          >
            {t('Cancel')}
          </Button>
          <Button
            disabled={isSubmitting || !isValid || pricing.isLoading}
            onClick={() => void submit()}
          >
            {isSubmitting ? t('Saving...') : t('Confirm')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
