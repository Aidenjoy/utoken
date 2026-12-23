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
import { Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { decodeModelRef } from '@/features/model-services/api'
import { readBusiness } from '@/lib/operation-client'
import { useAuthStore } from '@/stores/auth-store'

import { TRY_ON_COUNTS } from '../constants'
import type { ChipOption } from '../types'
import { ImagePointEstimate, type RateSheet } from './image-point-estimate'

interface GenerateBarProps {
  modelOptions: ChipOption[]
  imageModel: string
  onModelChange: (value: string) => void
  count: number
  onCountChange: (value: number) => void
  loading: boolean
  disabled?: boolean
  /** Batch mode fixes one output per input image, so hide the count pick. */
  countHidden?: boolean
  /** Overrides the default button copy for non-generation actions. */
  generateLabel?: string
  onGenerate: () => void
}

/** Bottom action bar: image model, output count and the generate button. */
export function GenerateBar(props: GenerateBarProps) {
  const { t } = useTranslation()
  // 只给已授权目录中的选项补充倍率，不在客户端按模型名推导可用能力。
  const uid = useAuthStore((s) => s.auth.user?.id)
  const rates = useQuery({
    queryKey: ['canvas', uid, 'rates'],
    enabled: !!uid,
    staleTime: 30000,
    retry: false,
    queryFn: ({ signal }) =>
      readBusiness<RateSheet>('/api/canvas/points/rates', {
        signal,
        timeout: 8000,
        skipErrorHandler: true,
        skipBusinessError: true,
      }),
  })
  const enabled = rates.data?.billing_enabled
  const selected = decodeModelRef(props.imageModel)?.model
  const byModel = (name?: string) =>
    rates.data?.items.filter((item) => item.model === name) ?? []
  const active = byModel(selected)
  const options = enabled
    ? props.modelOptions.map((option) => {
        const items = byModel(decodeModelRef(option.value)?.model)
        const label = items
          .map((r) =>
            [r.spec, r.priced ? `${r.multiplier}×` : t('Pricing unavailable')]
              .filter(Boolean)
              .join(' ')
          )
          .join(' · ')
        return {
          ...option,
          label: `${option.label} · ${label || t('Pricing unavailable')}`,
        }
      })
    : props.modelOptions
  const hasSelection = props.modelOptions.some(
    (option) => option.value === props.imageModel
  )
  const countOptions = TRY_ON_COUNTS.map((count) => ({
    label: String(count),
    value: String(count),
  }))

  return (
    <section className='border-border bg-card flex flex-wrap items-center gap-2 rounded-lg border p-3'>
      <span className='text-sm font-medium'>{t('Image model')}</span>
      <Select
        disabled={props.loading || !props.modelOptions.length}
        items={enabled && active.length > 1 ? props.modelOptions : options}
        value={hasSelection ? props.imageModel : null}
        onValueChange={(value) => props.onModelChange(value ?? '')}
      >
        <SelectTrigger
          className='w-72 max-w-full'
          aria-label={t('Image model')}
        >
          <SelectValue
            className={enabled ? 'block! min-w-0 truncate' : undefined}
            placeholder={
              props.modelOptions.length
                ? t('Select an image model')
                : t('No model found.')
            }
          />
        </SelectTrigger>
        <SelectContent alignItemWithTrigger={false}>
          <SelectGroup>
            {options.map((option) => (
              <SelectItem
                key={option.value}
                value={option.value}
                className={
                  enabled
                    ? '*:data-[slot=select-item-text]:min-w-0 *:data-[slot=select-item-text]:wrap-anywhere *:data-[slot=select-item-text]:whitespace-normal'
                    : undefined
                }
              >
                {option.label}
              </SelectItem>
            ))}
          </SelectGroup>
        </SelectContent>
      </Select>
      {props.countHidden ? null : (
        <Select
          disabled={props.loading}
          items={countOptions}
          value={String(props.count)}
          onValueChange={(value) =>
            props.onCountChange(Number(value ?? props.count))
          }
        >
          <SelectTrigger className='w-24' aria-label={t('Generation count')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent alignItemWithTrigger={false}>
            <SelectGroup>
              {countOptions.map((option) => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectGroup>
          </SelectContent>
        </Select>
      )}
      {enabled && hasSelection && (
        <ImagePointEstimate key={props.imageModel} rates={active} />
      )}
      {rates.isError && (
        <Button size='sm' variant='ghost' onClick={() => void rates.refetch()}>
          {t('Pricing could not be loaded')} · {t('Retry')}
        </Button>
      )}
      <Button
        className='ml-auto'
        disabled={props.loading || props.disabled || !hasSelection}
        onClick={props.onGenerate}
      >
        {props.loading ? <Loader2 className='size-4 animate-spin' /> : null}
        {props.generateLabel ?? t('Generate images')}
      </Button>
    </section>
  )
}
