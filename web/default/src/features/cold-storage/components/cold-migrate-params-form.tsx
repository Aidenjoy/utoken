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
import { ChevronDown } from 'lucide-react'
import { useState } from 'react'
import type { Control, UseFormReturn } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

import type { ColdMigrateParamsValues } from '../lib/schema'

type ParamsForm = UseFormReturn<ColdMigrateParamsValues>

type NumberFieldProps = {
  control: Control<ColdMigrateParamsValues>
  name: keyof ColdMigrateParamsValues
  label: string
  description?: string
  min: number
  max: number
  disabled: boolean
}

function NumberField(props: NumberFieldProps) {
  return (
    <FormField
      control={props.control}
      name={props.name}
      render={({ field }) => (
        <FormItem>
          <FormLabel>{props.label}</FormLabel>
          <FormControl>
            <Input
              type='number'
              min={props.min}
              max={props.max}
              disabled={props.disabled}
              value={typeof field.value === 'number' ? field.value : ''}
              onChange={(event) => {
                field.onChange(
                  event.target.value === ''
                    ? Number.NaN
                    : Number(event.target.value)
                )
              }}
              onBlur={field.onBlur}
              name={field.name}
              ref={field.ref}
            />
          </FormControl>
          {props.description ? (
            <FormDescription>{props.description}</FormDescription>
          ) : null}
          <FormMessage />
        </FormItem>
      )}
    />
  )
}

type ColdMigrateParamsFormProps = {
  form: ParamsForm
  disabled: boolean
}

export function ColdMigrateParamsForm(props: ColdMigrateParamsFormProps) {
  const { t } = useTranslation()
  const [advancedOpen, setAdvancedOpen] = useState(false)

  return (
    <div className='space-y-4'>
      <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-4'>
        <NumberField
          control={props.form.control}
          name='batch_size'
          label={t('Batch size (rows)')}
          min={1}
          max={1000}
          disabled={props.disabled}
        />
        <NumberField
          control={props.form.control}
          name='batch_interval_ms'
          label={t('Batch interval (ms)')}
          min={0}
          max={60000}
          disabled={props.disabled}
        />
        <NumberField
          control={props.form.control}
          name='max_rows_per_second'
          label={t('Max rows per second')}
          min={1}
          max={5000}
          disabled={props.disabled}
        />
        <NumberField
          control={props.form.control}
          name='max_batch_mb'
          label={t('Max batch size (MB)')}
          min={1}
          max={64}
          disabled={props.disabled}
        />
      </div>
      <div className='grid gap-4 sm:grid-cols-2'>
        <FormField
          control={props.form.control}
          name='window_start'
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t('Run window start')}</FormLabel>
              <FormControl>
                <Input
                  type='time'
                  disabled={props.disabled}
                  {...field}
                  value={field.value}
                />
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />
        <FormField
          control={props.form.control}
          name='window_end'
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t('Run window end')}</FormLabel>
              <FormControl>
                <Input
                  type='time'
                  disabled={props.disabled}
                  {...field}
                  value={field.value}
                />
              </FormControl>
              <FormDescription>
                {t(
                  'Start equal to end runs all day. Overnight windows like 22:00–06:00 are supported; outside the window the task waits and resumes automatically.'
                )}
              </FormDescription>
              <FormMessage />
            </FormItem>
          )}
        />
      </div>
      <Collapsible open={advancedOpen} onOpenChange={setAdvancedOpen}>
        <CollapsibleTrigger
          render={
            <Button
              type='button'
              variant='ghost'
              size='sm'
              className='text-muted-foreground px-2'
            />
          }
        >
          <ChevronDown
            data-icon='inline-start'
            className={cn(
              'size-3.5 transition-transform',
              advancedOpen && 'rotate-180'
            )}
            aria-hidden='true'
          />
          {t('Advanced protection settings')}
        </CollapsibleTrigger>
        <CollapsibleContent className='pt-3'>
          <div className='grid gap-4 sm:grid-cols-2 lg:grid-cols-3'>
            <NumberField
              control={props.form.control}
              name='source_timeout_ms'
              label={t('Source SQL timeout (ms)')}
              min={100}
              max={120000}
              disabled={props.disabled}
            />
            <NumberField
              control={props.form.control}
              name='target_timeout_ms'
              label={t('Target SQL timeout (ms)')}
              min={100}
              max={120000}
              disabled={props.disabled}
            />
            <NumberField
              control={props.form.control}
              name='slow_batch_ms'
              label={t('Slow batch threshold (ms)')}
              description={t('Slower batches halve the rate automatically.')}
              min={100}
              max={120000}
              disabled={props.disabled}
            />
            <NumberField
              control={props.form.control}
              name='max_consecutive_failures'
              label={t('Max consecutive failures')}
              description={t('Auto-pauses and keeps the checkpoint.')}
              min={1}
              max={20}
              disabled={props.disabled}
            />
            <NumberField
              control={props.form.control}
              name='max_source_threads_running'
              label={t('Max source Threads_running')}
              description={t(
                'MySQL only: above this the rate halves, above 2x it pauses. 0 disables the probe.'
              )}
              min={0}
              max={100000}
              disabled={props.disabled}
            />
          </div>
        </CollapsibleContent>
      </Collapsible>
    </div>
  )
}
