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
import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import {
  buildDiscountRows,
  discountRowsToMap,
  MAX_PERCENT,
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
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { getPricing } from '@/features/pricing/api'

import { createDiscountTemplate, updateDiscountTemplate } from '../api'
import { parseTemplateDiscounts } from '../lib'
import type { DiscountTemplate } from '../types'

const BULK_PERCENTS = [95, 90, 85, 80, 50]

export interface DiscountTemplateEditorProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** 编辑或复制的源模板；新建时为 null。 */
  template: DiscountTemplate | null
  mode: 'create' | 'edit' | 'duplicate'
  onSuccess?: () => void
}

export function DiscountTemplateEditor(props: DiscountTemplateEditorProps) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [name, setName] = useState('')
  const [remark, setRemark] = useState('')
  const [rows, setRows] = useState<DiscountRow[]>([])
  const [isSubmitting, setIsSubmitting] = useState(false)
  const initializedRef = useRef(false)

  const pricing = useQuery({
    queryKey: ['pricing'],
    queryFn: getPricing,
    staleTime: 5 * 60 * 1000,
    enabled: props.open,
  })

  const onlineModels = useMemo(
    () =>
      (pricing.data?.data ?? [])
        .map((model) => model.model_name)
        .filter(Boolean)
        .sort((a, b) => a.localeCompare(b)),
    [pricing.data]
  )

  useEffect(() => {
    if (!props.open) {
      initializedRef.current = false
      setName('')
      setRemark('')
      setRows([])
      return
    }
    if (initializedRef.current || pricing.isLoading) return
    initializedRef.current = true
    const source = props.template
    const saved = source ? parseTemplateDiscounts(source.discounts) : {}
    setName(
      source && props.mode === 'duplicate'
        ? `${source.name} copy`
        : (source?.name ?? '')
    )
    setRemark(source?.remark ?? '')
    setRows(buildDiscountRows(onlineModels, saved))
  }, [props.open, props.template, props.mode, pricing.isLoading, onlineModels])

  const validationError = validateDiscountRows(rows, t)
  const trimmedName = name.trim()
  const discounts = discountRowsToMap(rows)
  const hasDiscount = Object.keys(discounts).length > 0
  const canSubmit =
    trimmedName !== '' && validationError === '' && hasDiscount && !isSubmitting

  const submit = async () => {
    if (!canSubmit) return
    setIsSubmitting(true)
    try {
      const payload = { name: trimmedName, discounts, remark: remark.trim() }
      const result =
        props.mode === 'edit' && props.template
          ? await updateDiscountTemplate(props.template.id, payload)
          : await createDiscountTemplate(payload)
      if (!result.success) {
        toast.error(result.message || t('Failed to save discount template'))
        return
      }
      toast.success(
        props.mode === 'edit'
          ? t('Discount template updated')
          : t('Discount template created')
      )
      props.onOpenChange(false)
      void queryClient.invalidateQueries({ queryKey: ['discount-templates'] })
      props.onSuccess?.()
    } catch (e: unknown) {
      toast.error(
        e instanceof Error ? e.message : t('Failed to save discount template')
      )
    } finally {
      setIsSubmitting(false)
    }
  }

  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <DialogContent className='sm:max-w-[600px]'>
        <DialogHeader>
          <DialogTitle>
            {props.mode === 'edit'
              ? t('Edit Discount Template')
              : t('New Discount Template')}
          </DialogTitle>
          <DialogDescription>
            {t(
              'A template is a reusable set of per-model discounts. Applying it to a user only fills in their discount values.'
            )}
          </DialogDescription>
        </DialogHeader>

        <div className='space-y-4'>
          <div className='grid gap-3 sm:grid-cols-2'>
            <div className='space-y-1.5'>
              <Label htmlFor='discount-template-name'>
                {t('Template name')}
              </Label>
              <Input
                id='discount-template-name'
                value={name}
                maxLength={64}
                placeholder={t('e.g. VIP 80%')}
                onChange={(event) => setName(event.target.value)}
              />
            </div>
            <div className='space-y-1.5'>
              <Label htmlFor='discount-template-remark'>{t('Remark')}</Label>
              <Input
                id='discount-template-remark'
                value={remark}
                maxLength={255}
                placeholder={t('Optional note')}
                onChange={(event) => setRemark(event.target.value)}
              />
            </div>
          </div>

          <div className='space-y-2'>
            <div className='text-muted-foreground text-xs'>
              {t(
                'Offline models are hidden automatically. Existing wildcard rows can be edited or deleted.'
              )}
            </div>

            <ModelDiscountRowsEditor
              rows={rows}
              onRowsChange={setRows}
              isLoading={pricing.isLoading}
              emptyTitle={t('No model discounts')}
            />

            {rows.length > 1 && (
              <div className='flex flex-wrap items-center gap-2'>
                <span className='text-muted-foreground text-xs'>
                  {t('Set all rows to')}
                </span>
                {BULK_PERCENTS.map((percent) => (
                  <Button
                    key={percent}
                    type='button'
                    variant='outline'
                    size='sm'
                    className='h-7 px-2 font-mono text-xs'
                    onClick={() =>
                      setRows((prev) =>
                        prev.map((row) => ({
                          ...row,
                          percent: String(percent),
                        }))
                      )
                    }
                  >
                    {percent}%
                  </Button>
                ))}
                <Button
                  type='button'
                  variant='ghost'
                  size='sm'
                  className='h-7 px-2 text-xs'
                  onClick={() =>
                    setRows((prev) =>
                      prev.map((row) => ({
                        ...row,
                        percent: String(MAX_PERCENT),
                      }))
                    )
                  }
                >
                  {t('Reset to list price')}
                </Button>
              </div>
            )}
          </div>

          <p className='text-muted-foreground text-xs'>
            {t(
              'Rows left at 100% are not stored. A template needs at least one discounted model.'
            )}
          </p>
          {validationError ? (
            <p className='text-destructive text-xs'>{validationError}</p>
          ) : null}
          {!hasDiscount && !validationError ? (
            <p className='text-muted-foreground text-xs'>
              {t('Lower at least one model below 100% to save this template.')}
            </p>
          ) : null}
        </div>

        <DialogFooter>
          <Button
            variant='outline'
            disabled={isSubmitting}
            onClick={() => props.onOpenChange(false)}
          >
            {t('Cancel')}
          </Button>
          <Button disabled={!canSubmit} onClick={() => void submit()}>
            {isSubmitting ? t('Saving...') : t('Confirm')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
