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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Database, Loader2, PlugZap, Save } from 'lucide-react'
import { useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ErrorState } from '@/components/error-state'
import { Badge } from '@/components/ui/badge'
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
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'

import {
  getColdStorageConfig,
  saveColdStorageConfig,
  testColdStorageConnection,
} from '../api'
import {
  EMPTY_CONFIG_FORM,
  coldStorageConfigSchema,
  type ColdStorageConfigFormValues,
} from '../lib/schema'
import type {
  ColdStorageConfigInput,
  ColdStorageConfigSource,
} from '../types'

const SOURCE_LABEL: Record<ColdStorageConfigSource, string> = {
  config: 'Source: page config',
  env: 'Source: environment variable',
  none: 'Not configured',
}

export function ColdStorageConfigPanel() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()

  const configQuery = useQuery({
    queryKey: ['cold-storage', 'config'],
    queryFn: async () => {
      const res = await getColdStorageConfig()
      if (!res.success || !res.data) {
        throw new Error(
          res.message || t('We could not load the cold storage configuration.')
        )
      }
      return res.data
    },
    staleTime: 30 * 1000,
    retry: false,
  })

  const form = useForm<
    ColdStorageConfigInput,
    unknown,
    ColdStorageConfigFormValues
  >({
    resolver: zodResolver(coldStorageConfigSchema),
    defaultValues: EMPTY_CONFIG_FORM,
  })

  const config = configQuery.data
  useEffect(() => {
    if (!config) return
    form.reset({
      enabled: config.enabled,
      host: config.host,
      port: config.port || 3306,
      username: config.username,
      password: '',
      database_name: config.database_name,
    })
  }, [config, form])

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['cold-storage'] })
  }

  const testMutation = useMutation({
    mutationFn: async (input: ColdStorageConfigInput) => {
      const res = await testColdStorageConnection(input)
      if (!res.success) {
        throw new Error(res.message || t('Connection test failed'))
      }
      return res.data
    },
    onSuccess: (data) => {
      toast.success(
        t('Connection succeeded ({{latency}} ms)', {
          latency: data?.latency_ms ?? 0,
        })
      )
    },
    onError: (error) => {
      toast.error(
        error instanceof Error ? error.message : t('Connection test failed')
      )
    },
  })

  const saveMutation = useMutation({
    mutationFn: async (input: ColdStorageConfigInput) => {
      const res = await saveColdStorageConfig(input)
      if (!res.success) {
        throw new Error(res.message || t('Save failed'))
      }
      return res.data
    },
    onSuccess: () => {
      toast.success(t('Cold storage configuration saved and applied'))
      form.setValue('password', '')
      invalidate()
    },
    onError: (error) => {
      toast.error(error instanceof Error ? error.message : t('Save failed'))
    },
  })

  const parsedValues = () => {
    const parsed = coldStorageConfigSchema.safeParse(form.getValues())
    if (!parsed.success) {
      toast.error(t('Please fix the form errors first'))
      return null
    }
    return parsed.data
  }

  const busy = testMutation.isPending || saveMutation.isPending

  return (
    <section className='bg-card overflow-hidden rounded-lg border shadow-xs'>
      <div className='flex flex-col gap-3 border-b px-4 py-3 sm:flex-row sm:items-center sm:justify-between sm:px-5'>
        <div className='flex items-center gap-2'>
          <span className='bg-muted text-muted-foreground inline-flex size-7 items-center justify-center rounded-md'>
            <Database className='size-4' aria-hidden='true' />
          </span>
          <div className='min-w-0'>
            <h3 className='text-sm font-semibold'>
              {t('External Cold Database')}
            </h3>
            <p className='text-muted-foreground mt-0.5 text-xs'>
              {t(
                'Saved settings apply immediately to log detail fallback queries on every node.'
              )}
            </p>
          </div>
        </div>
        {config ? (
          <div className='flex shrink-0 items-center gap-2'>
            <Badge variant='outline'>{t(SOURCE_LABEL[config.source])}</Badge>
            <span className='text-muted-foreground inline-flex items-center gap-1.5 text-xs'>
              <span
                className={cn(
                  'size-1.5 rounded-full',
                  config.external_ready
                    ? 'bg-emerald-500'
                    : 'bg-muted-foreground/40'
                )}
                aria-hidden='true'
              />
              {config.external_ready
                ? t('Fallback connection ready')
                : t('Fallback connection unavailable')}
            </span>
          </div>
        ) : null}
      </div>

      {configQuery.isLoading && (
        <div className='space-y-3 p-4 sm:p-5'>
          <Skeleton className='h-9 w-full rounded-md' />
          <Skeleton className='h-9 w-full rounded-md' />
          <Skeleton className='h-9 w-full rounded-md' />
        </div>
      )}
      {configQuery.isError && (
        <ErrorState
          title={t('We could not load the cold storage configuration.')}
          description={
            configQuery.error instanceof Error
              ? configQuery.error.message
              : undefined
          }
          onRetry={() => {
            void configQuery.refetch()
          }}
          className='min-h-[200px]'
        />
      )}
      {!configQuery.isLoading && !configQuery.isError && (
        <Form {...form}>
          <form
            className='space-y-4 p-4 sm:p-5'
            onSubmit={form.handleSubmit((values) => {
              saveMutation.mutate(values)
            })}
          >
            <FormField
              control={form.control}
              name='enabled'
              render={({ field }) => (
                <FormItem className='flex items-center justify-between gap-4 rounded-md border px-3 py-2'>
                  <div>
                    <FormLabel>{t('Enable external cold database')}</FormLabel>
                    <FormDescription>
                      {t(
                        'When enabled, the page config takes priority over LOG_BODY_ARCHIVE_SQL_DSN.'
                      )}
                    </FormDescription>
                  </div>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                      disabled={busy}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
            <div className='grid gap-4 sm:grid-cols-2'>
              <FormField
                control={form.control}
                name='host'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Host')}</FormLabel>
                    <FormControl>
                      <Input
                        placeholder='127.0.0.1'
                        autoComplete='off'
                        disabled={busy}
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='port'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Port')}</FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={1}
                        max={65535}
                        disabled={busy}
                        value={field.value ?? ''}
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
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='username'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Username')}</FormLabel>
                    <FormControl>
                      <Input autoComplete='off' disabled={busy} {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='password'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Password')}</FormLabel>
                    <FormControl>
                      <Input
                        type='password'
                        autoComplete='new-password'
                        disabled={busy}
                        placeholder={
                          config?.password_set
                            ? t('Saved (leave blank to keep)')
                            : t('Required to enable')
                        }
                        {...field}
                      />
                    </FormControl>
                    <FormDescription>
                      {t('Encrypted at rest; never shown again after saving.')}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='database_name'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Database name')}</FormLabel>
                    <FormControl>
                      <Input
                        placeholder='new_api_cold'
                        autoComplete='off'
                        disabled={busy}
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </div>
            <div className='flex flex-wrap items-center gap-2'>
              <Button
                type='button'
                variant='outline'
                disabled={busy}
                onClick={() => {
                  const values = parsedValues()
                  if (values) testMutation.mutate(values)
                }}
              >
                {testMutation.isPending ? (
                  <Loader2
                    data-icon='inline-start'
                    className='size-3.5 animate-spin'
                    aria-hidden='true'
                  />
                ) : (
                  <PlugZap
                    data-icon='inline-start'
                    className='size-3.5'
                    aria-hidden='true'
                  />
                )}
                {t('Test connection')}
              </Button>
              <Button type='submit' disabled={busy}>
                {saveMutation.isPending ? (
                  <Loader2
                    data-icon='inline-start'
                    className='size-3.5 animate-spin'
                    aria-hidden='true'
                  />
                ) : (
                  <Save
                    data-icon='inline-start'
                    className='size-3.5'
                    aria-hidden='true'
                  />
                )}
                {t('Save and apply')}
              </Button>
            </div>
          </form>
        </Form>
      )}
    </section>
  )
}