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
import { Search, Undo2 } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { DiscountBadge } from '@/features/pricing/components/discounted-price'
import { usePricingData } from '@/features/pricing/hooks/use-pricing-data'
import { sanitizeDiscountRatio } from '@/features/pricing/lib/effective-discount'
import type { PricingModel } from '@/features/pricing/types'
import { getLobeIcon } from '@/lib/lobe-icon'
import { cn } from '@/lib/utils'

import { SettingsForm } from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'

const isValidPercent = (percent: number) =>
  Number.isFinite(percent) && percent >= 0.1 && percent <= 100

const initialPercentOf = (model: PricingModel) =>
  Math.round(sanitizeDiscountRatio(model.site_discount) * 10000) / 100

/** 网站折扣按模型配置：列出全部已定价模型，逐行设置折扣百分比，默认 100%（原价）。 */
export function PublicDiscountSection(props: { legacyDiscount: number }) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()
  const { models, isLoading } = usePricingData()

  const [search, setSearch] = useState('')
  const [onlyDiscounted, setOnlyDiscounted] = useState(false)
  // 只记录被修改的行；未修改的行回落到当前生效折扣（含旧版全站折扣回落）。
  const [edits, setEdits] = useState<Record<string, number>>({})
  const [bulkPercent, setBulkPercent] = useState('')

  const sortedModels = useMemo(
    () => [...models].sort((a, b) => a.model_name.localeCompare(b.model_name)),
    [models]
  )

  const currentPercentOf = (model: PricingModel) =>
    edits[model.model_name] ?? initialPercentOf(model)

  const filteredModels = useMemo(() => {
    const query = search.trim().toLowerCase()
    return sortedModels.filter((model) => {
      if (query && !model.model_name.toLowerCase().includes(query)) return false
      if (onlyDiscounted) {
        const percent = edits[model.model_name] ?? initialPercentOf(model)
        if (!isValidPercent(percent) || percent >= 100) return false
      }
      return true
    })
  }, [sortedModels, search, onlyDiscounted, edits])

  const isDirty = sortedModels.some(
    (model) =>
      edits[model.model_name] !== undefined &&
      edits[model.model_name] !== initialPercentOf(model)
  )
  const hasInvalid = sortedModels.some(
    (model) => !isValidPercent(currentPercentOf(model))
  )
  const discountedCount = sortedModels.filter((model) => {
    const percent = currentPercentOf(model)
    return isValidPercent(percent) && percent < 100
  }).length
  const isSaving = updateOption.isPending

  async function handleSave() {
    if (!isDirty || hasInvalid) return
    const discounts: Record<string, number> = {}
    for (const model of sortedModels) {
      discounts[model.model_name] =
        Math.round((currentPercentOf(model) / 100) * 10000) / 10000
    }
    await updateOption.mutateAsync({
      key: 'billing_setting.public_model_discounts',
      value: JSON.stringify(discounts),
    })
    // 旧版全站统一折扣退役为 1，避免后续新增模型回落到旧值。
    if (props.legacyDiscount < 1) {
      await updateOption.mutateAsync({
        key: 'billing_setting.public_discount',
        value: '1',
      })
    }
    setEdits({})
  }

  function applyBulkPercent() {
    const percent = Number(bulkPercent)
    if (!isValidPercent(percent) || filteredModels.length === 0) return
    setEdits((prev) => {
      const next = { ...prev }
      for (const model of filteredModels) {
        next[model.model_name] = percent
      }
      return next
    })
  }

  function setRowPercent(modelName: string, raw: string) {
    setEdits((prev) => ({
      ...prev,
      [modelName]: raw === '' ? Number.NaN : Number(raw),
    }))
  }

  function revertRow(modelName: string) {
    setEdits((prev) => {
      const next = { ...prev }
      delete next[modelName]
      return next
    })
  }

  return (
    <SettingsSection title={t('Site Discount')}>
      <SettingsForm
        onSubmit={(event) => {
          event.preventDefault()
          void handleSave()
        }}
        autoComplete='off'
      >
        <SettingsPageFormActions
          onSave={() => void handleSave()}
          onReset={() => setEdits({})}
          isSaving={isSaving}
          isSaveDisabled={!isDirty || hasInvalid}
          isResetDisabled={!isDirty}
          saveLabel='Save public discount'
        />

        <p className='text-muted-foreground text-sm leading-relaxed'>
          {t(
            'Each model can have its own site discount. 100% means no discount.'
          )}
        </p>

        <div className='flex flex-wrap items-center gap-2'>
          <div className='relative min-w-48 flex-1'>
            <Search className='text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2' />
            <Input
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder={t('Search models')}
              className='pl-8'
              disabled={isSaving}
            />
          </div>
          <Button
            type='button'
            size='sm'
            variant='outline'
            aria-pressed={onlyDiscounted}
            disabled={isSaving}
            onClick={() => setOnlyDiscounted((value) => !value)}
            className={cn(
              'rounded-full',
              onlyDiscounted && 'border-primary/60 bg-primary/10 text-primary'
            )}
          >
            {t('Only discounted')}
          </Button>
          <span className='text-muted-foreground text-xs tabular-nums'>
            {t('{{count}} models', { count: sortedModels.length })}
            {' · '}
            {t('{{count}} discounted', { count: discountedCount })}
          </span>
        </div>

        <div className='flex flex-wrap items-center gap-2'>
          <Input
            type='number'
            min={0.1}
            max={100}
            step={0.1}
            value={bulkPercent}
            onChange={(event) => setBulkPercent(event.target.value)}
            placeholder='100'
            aria-label={t('Bulk discount percent')}
            className='w-24'
            disabled={isSaving}
          />
          <span className='text-muted-foreground text-sm'>%</span>
          <Button
            type='button'
            size='sm'
            variant='outline'
            disabled={
              isSaving ||
              !isValidPercent(Number(bulkPercent)) ||
              filteredModels.length === 0
            }
            onClick={applyBulkPercent}
          >
            {t('Apply to listed models')}
          </Button>
        </div>

        <div className='overflow-hidden rounded-lg border'>
          <div className='bg-muted/45 text-muted-foreground grid grid-cols-[minmax(0,1fr)_10rem] items-center gap-3 border-b px-4 py-2 text-xs font-medium'>
            <span>{t('Model')}</span>
            <span>{t('Discount percent')}</span>
          </div>
          <div className='max-h-[32rem] overflow-y-auto'>
            {isLoading && (
              <div className='space-y-2 p-4'>
                {Array.from({ length: 6 }, (_, index) => (
                  <Skeleton key={index} className='h-9 w-full' />
                ))}
              </div>
            )}
            {!isLoading && filteredModels.length === 0 && (
              <p className='text-muted-foreground px-4 py-10 text-center text-sm'>
                {sortedModels.length === 0
                  ? t('No Models Found')
                  : t('No models match your current filters.')}
              </p>
            )}
            {!isLoading &&
              filteredModels.map((model) => {
                const percent = currentPercentOf(model)
                const valid = isValidPercent(percent)
                const iconKey = model.icon || model.vendor_icon
                return (
                  <div
                    key={model.model_name}
                    className='hover:bg-muted/30 grid grid-cols-[minmax(0,1fr)_10rem] items-center gap-3 border-b px-4 py-2 last:border-b-0'
                  >
                    <div className='flex min-w-0 items-center gap-2'>
                      {iconKey && getLobeIcon(iconKey, 16)}
                      <span className='truncate font-mono text-sm'>
                        {model.model_name}
                      </span>
                      <DiscountBadge
                        ratio={valid ? percent / 100 : 1}
                        className='shrink-0'
                      />
                    </div>
                    <div className='flex items-center gap-1'>
                      <div className='relative w-24'>
                        <Input
                          type='number'
                          min={0.1}
                          max={100}
                          step={0.1}
                          value={Number.isFinite(percent) ? percent : ''}
                          onChange={(event) =>
                            setRowPercent(model.model_name, event.target.value)
                          }
                          aria-label={t('Discount percent')}
                          aria-invalid={!valid}
                          disabled={isSaving}
                          className={cn('pr-7', !valid && 'border-destructive')}
                        />
                        <span className='text-muted-foreground pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-sm'>
                          %
                        </span>
                      </div>
                      {edits[model.model_name] !== undefined && (
                        <Button
                          type='button'
                          variant='ghost'
                          size='icon'
                          className='size-7 shrink-0'
                          title={t('Revert change')}
                          aria-label={t('Revert change')}
                          disabled={isSaving}
                          onClick={() => revertRow(model.model_name)}
                        >
                          <Undo2 className='size-3.5' />
                        </Button>
                      )}
                    </div>
                  </div>
                )
              })}
          </div>
        </div>

        <p className='text-muted-foreground text-sm leading-relaxed'>
          {t(
            'A personal per-model discount always takes priority over the public discount.'
          )}
        </p>
      </SettingsForm>
    </SettingsSection>
  )
}
