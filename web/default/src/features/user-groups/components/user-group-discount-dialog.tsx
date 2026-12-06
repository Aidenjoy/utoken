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
import { X } from 'lucide-react'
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
import { Combobox } from '@/components/ui/combobox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { getAllDiscountTemplates } from '@/features/discount-templates/api'
import { parseTemplateDiscounts } from '@/features/discount-templates/lib'
import { getPricing } from '@/features/pricing/api'

import { getUserGroupDiscounts, updateUserGroupDiscounts } from '../api'
import type { UserGroup } from '../types'

interface UserGroupDiscountDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  group: UserGroup | null
  onSuccess?: () => void
}

/**
 * Per-group, per-model discount editor. Saving a non-empty list overwrites
 * every member's personal model discounts; saving an empty list only clears
 * the group itself. Templates fill the rows locally before confirmation.
 */
export function UserGroupDiscountDialog({
  open,
  onOpenChange,
  group,
  onSuccess,
}: UserGroupDiscountDialogProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [rows, setRows] = useState<DiscountRow[]>([])
  const [isSubmitting, setIsSubmitting] = useState(false)
  const [templateId, setTemplateId] = useState('')
  const [templateEdited, setTemplateEdited] = useState(false)
  // 每次打开只铺一次行，避免异步数据到达时覆盖管理员已做的编辑。
  const initializedRef = useRef(false)

  const groupId = group?.id ?? 0
  const { data, isLoading } = useQuery({
    queryKey: ['user-group-discounts', groupId],
    queryFn: () => getUserGroupDiscounts(groupId),
    enabled: open && groupId > 0,
  })

  const pricing = useQuery({
    queryKey: ['pricing'],
    queryFn: getPricing,
    staleTime: 5 * 60 * 1000,
    enabled: open,
  })

  const templates = useQuery({
    queryKey: ['discount-templates', 'all'],
    queryFn: getAllDiscountTemplates,
    enabled: open,
  })

  const onlineModels = useMemo(
    () =>
      (pricing.data?.data ?? [])
        .map((model) => model.model_name)
        .filter(Boolean)
        .sort((a, b) => a.localeCompare(b)),
    [pricing.data]
  )

  const templateOptions = useMemo(
    () =>
      (templates.data?.data ?? []).map((template) => ({
        value: String(template.id),
        label: template.name,
      })),
    [templates.data]
  )

  useEffect(() => {
    if (!open) {
      initializedRef.current = false
      setRows([])
      setTemplateId('')
      setTemplateEdited(false)
      return
    }
    if (initializedRef.current) return
    if (isLoading || pricing.isLoading) return
    setRows(buildDiscountRows(onlineModels, data?.data?.discounts ?? {}))
    initializedRef.current = true
  }, [open, isLoading, pricing.isLoading, data, onlineModels])

  const applyTemplate = (nextId: string | null) => {
    const id = nextId ?? ''
    setTemplateId(id)
    setTemplateEdited(false)
    if (!id) return
    const template = (templates.data?.data ?? []).find(
      (item) => String(item.id) === id
    )
    if (!template) return
    const discounts = parseTemplateDiscounts(template.discounts)
    setRows((prev) =>
      buildDiscountRows(
        prev.map((row) => row.model),
        discounts
      )
    )
  }

  const onRowsChange = (nextRows: DiscountRow[]) => {
    setRows(nextRows)
    if (templateId) setTemplateEdited(true)
  }

  const validationError = validateDiscountRows(rows, t)
  const isValid = validationError === ''
  const appliedTemplate = (templates.data?.data ?? []).find(
    (item) => String(item.id) === templateId
  )
  let templateHint = t(
    'Pick a template to fill in the values below, or edit each model directly.'
  )
  if (appliedTemplate) {
    templateHint = templateEdited
      ? t(
          'Template {{name}} applied and edited. Nothing is saved until you confirm.',
          { name: appliedTemplate.name }
        )
      : t(
          'Template {{name}} applied to the values below. Adjust any row, then confirm to save.',
          { name: appliedTemplate.name }
        )
  }

  const submit = async () => {
    if (!group || !isValid) return
    setIsSubmitting(true)
    try {
      const result = await updateUserGroupDiscounts(
        group.id,
        discountRowsToMap(rows)
      )
      if (!result.success) {
        toast.error(result.message || t('Failed to save discounts'))
        return
      }
      toast.success(t('Discounts saved'))
      onOpenChange(false)
      void queryClient.invalidateQueries({
        queryKey: ['user-group-discounts', group.id],
      })
      void queryClient.invalidateQueries({ queryKey: ['user-groups'] })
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
      <DialogContent className='sm:max-w-[600px]'>
        <DialogHeader>
          <DialogTitle>{t('Model Discounts')}</DialogTitle>
          <DialogDescription>
            {t('Group: {{name}}', { name: group?.name ?? '' })}
          </DialogDescription>
        </DialogHeader>

        <div className='space-y-3'>
          <div className='border-border/60 bg-muted/20 space-y-2 rounded-md border p-3'>
            <div className='flex flex-col gap-2 sm:flex-row sm:items-center'>
              <span className='text-muted-foreground shrink-0 text-xs'>
                {t('Discount template')}
              </span>
              <div className='flex min-w-0 flex-1 items-center gap-2'>
                <div className='min-w-0 flex-1'>
                  <Combobox
                    options={templateOptions}
                    value={templateId}
                    onValueChange={applyTemplate}
                    placeholder={t('Apply a discount template')}
                    searchPlaceholder={t('Search templates')}
                    emptyText={t('No discount templates yet')}
                  />
                </div>
                {templateId && (
                  <Button
                    type='button'
                    variant='ghost'
                    size='icon-sm'
                    className='shrink-0'
                    onClick={() => applyTemplate('')}
                    aria-label={t('Unlink template')}
                    title={t('Unlink template')}
                  >
                    <X size={16} />
                  </Button>
                )}
              </div>
            </div>
            <p className='text-muted-foreground text-xs'>{templateHint}</p>
          </div>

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
            onRowsChange={onRowsChange}
            isLoading={isLoading}
            emptyTitle={t('No model discounts')}
            emptyDescription={t('This group is billed at the original price.')}
          />

          <div className='text-muted-foreground space-y-1 text-xs'>
            <p>
              {t(
                'Saving discounts overwrites the personal model discounts of all members.'
              )}
            </p>
            <p>
              {t(
                'Saving an empty list only clears the group discounts; members keep their applied discounts.'
              )}
            </p>
          </div>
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
            disabled={isSubmitting || !isValid || isLoading}
            onClick={() => void submit()}
          >
            {isSubmitting ? t('Saving...') : t('Confirm')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
