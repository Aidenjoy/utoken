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
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm, type Resolver } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Slider } from '@/components/ui/slider'
import { DiscountedPrice } from '@/features/pricing/components/discounted-price'
import { formatBillingCurrencyFromUSD } from '@/lib/currency'
import { cn } from '@/lib/utils'

import { SettingsForm } from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useUpdateOption } from '../hooks/use-update-option'

const createSchema = (t: (key: string) => string) =>
  z.object({
    percent: z.coerce
      .number()
      .min(0.1, t('Discount percent must be between 0.1 and 100'))
      .max(100, t('Discount percent must be between 0.1 and 100')),
  })

type Values = z.infer<ReturnType<typeof createSchema>>

const PRESET_PERCENTS = [100, 95, 90, 85, 80, 70, 50]

/** Sample per-1M-token prices (USD) used only for the live preview. */
const PREVIEW_ROWS = [
  { labelKey: 'Input', usd: 5 },
  { labelKey: 'Output', usd: 25 },
  { labelKey: 'Cached', usd: 0.5 },
]

const formatPreviewPrice = (usd: number) =>
  formatBillingCurrencyFromUSD(usd, { abbreviate: false })

export function PublicDiscountSection(props: {
  defaultValues: { publicDiscount: number }
}) {
  const { t } = useTranslation()
  const updateOption = useUpdateOption()

  const form = useForm<Values>({
    resolver: zodResolver(createSchema(t)) as unknown as Resolver<Values>,
    defaultValues: {
      percent: Math.round(props.defaultValues.publicDiscount * 10000) / 100,
    },
  })

  const { isDirty, isSubmitting } = form.formState
  const percent = form.watch('percent')
  const previewRatio =
    Number.isFinite(percent) && percent > 0 && percent <= 100
      ? percent / 100
      : 1
  const sliderPercent = Number.isFinite(percent)
    ? Math.min(100, Math.max(1, percent))
    : 100
  const isSaving = updateOption.isPending || isSubmitting

  async function onSubmit(values: Values) {
    const ratio = Math.round((values.percent / 100) * 10000) / 10000
    if (ratio === props.defaultValues.publicDiscount) {
      toast.info(t('No changes to save'))
      return
    }
    await updateOption.mutateAsync({
      key: 'billing_setting.public_discount',
      value: String(ratio),
    })
    form.reset(values)
  }

  return (
    <SettingsSection title={t('Public Model Discount')}>
      <Form {...form}>
        <SettingsForm onSubmit={form.handleSubmit(onSubmit)} autoComplete='off'>
          <SettingsPageFormActions
            onSave={form.handleSubmit(onSubmit)}
            onReset={() => form.reset()}
            isSaving={isSaving}
            isSaveDisabled={!isDirty}
            isResetDisabled={!isDirty}
            saveLabel='Save public discount'
          />

          <div className='grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]'>
            <FormField
              control={form.control}
              name='percent'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Discount percent')}</FormLabel>
                  <FormControl>
                    <div className='flex items-center gap-4'>
                      <div className='relative w-28 shrink-0'>
                        <Input
                          type='number'
                          min={0.1}
                          max={100}
                          step={0.1}
                          className='pr-7'
                          disabled={isSaving}
                          {...field}
                        />
                        <span className='text-muted-foreground pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-sm'>
                          %
                        </span>
                      </div>
                      <Slider
                        className='min-w-24 flex-1'
                        min={1}
                        max={100}
                        step={1}
                        value={[sliderPercent]}
                        disabled={isSaving}
                        aria-label={t('Discount percent')}
                        onValueChange={(value) =>
                          field.onChange(
                            Array.isArray(value) ? value[0] : value
                          )
                        }
                      />
                    </div>
                  </FormControl>
                  <FormDescription>
                    {t(
                      '100% means no public discount. Below 100%, users are charged that percentage of the original price.'
                    )}
                  </FormDescription>
                  <FormMessage />

                  <div className='flex flex-wrap gap-1.5 pt-1'>
                    {PRESET_PERCENTS.map((preset) => (
                      <Button
                        key={preset}
                        type='button'
                        size='sm'
                        variant='outline'
                        disabled={isSaving}
                        aria-pressed={Math.abs(percent - preset) < 0.001}
                        onClick={() => field.onChange(preset)}
                        className={cn(
                          'h-7 rounded-full px-3 text-xs tabular-nums',
                          Math.abs(percent - preset) < 0.001 &&
                            'border-primary/60 bg-primary/10 text-primary'
                        )}
                      >
                        {preset}%
                      </Button>
                    ))}
                  </div>
                </FormItem>
              )}
            />

            <div className='bg-muted/20 h-fit rounded-lg border p-4'>
              <div className='flex items-baseline justify-between gap-2'>
                <span className='text-sm font-medium'>{t('Preview')}</span>
                <span className='text-muted-foreground text-xs'>
                  {t('Per 1M tokens')}
                </span>
              </div>
              <div className='mt-3 space-y-2.5'>
                {PREVIEW_ROWS.map((row, index) => (
                  <div
                    key={row.labelKey}
                    className='flex items-baseline justify-between gap-3'
                  >
                    <span className='text-muted-foreground text-sm'>
                      {t(row.labelKey)}
                    </span>
                    <span className='font-mono text-sm font-semibold tabular-nums'>
                      <DiscountedPrice
                        ratio={previewRatio}
                        original={formatPreviewPrice(row.usd)}
                        discounted={formatPreviewPrice(row.usd * previewRatio)}
                        showBadge={index === 0}
                      />
                    </span>
                  </div>
                ))}
              </div>
              <p className='text-muted-foreground mt-3 text-xs leading-relaxed'>
                {previewRatio < 1
                  ? t(
                      'Applies to every model for users without a personal discount for that model.'
                    )
                  : t('No public discount is applied at 100%.')}
              </p>
            </div>
          </div>

          <p className='text-muted-foreground text-sm leading-relaxed'>
            {t(
              'A personal per-model discount always takes priority over the public discount.'
            )}
          </p>
        </SettingsForm>
      </Form>
    </SettingsSection>
  )
}
