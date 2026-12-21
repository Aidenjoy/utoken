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
import {
  ArrowRightLeft,
  Loader2,
  Pause,
  Play,
  RefreshCw,
  RotateCcw,
  Trash2,
  XCircle,
} from 'lucide-react'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ErrorState } from '@/components/error-state'
import { Alert, AlertDescription } from '@/components/ui/alert'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { Form } from '@/components/ui/form'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'

import {
  controlColdMigration,
  getColdMigrationStatus,
  startColdMigration,
  startColdMigrationPurge,
} from '../api'
import {
  DEFAULT_MIGRATE_PARAMS,
  coldMigrateParamsSchema,
  migrateParamsToPayload,
  type ColdMigrateParamsValues,
} from '../lib/schema'
import { ColdMigrateParamsForm } from './cold-migrate-params-form'
import { ColdMigrateProgress } from './cold-migrate-progress'
import { ColdMigratePurgeDialog } from './cold-migrate-purge-dialog'

const ACTIVE_POLL_INTERVAL_MS = 2000

export function ColdMigrationPanel() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [cancelOpen, setCancelOpen] = useState(false)
  const [purgeOpen, setPurgeOpen] = useState(false)

  const statusQuery = useQuery({
    queryKey: ['cold-storage', 'migration-status'],
    queryFn: async () => {
      const res = await getColdMigrationStatus()
      if (!res.success || !res.data) {
        throw new Error(
          res.message || t('We could not load the migration status.')
        )
      }
      return res.data
    },
    retry: false,
    refetchInterval: (query) =>
      query.state.data?.active ? ACTIVE_POLL_INTERVAL_MS : false,
  })

  const form = useForm<ColdMigrateParamsValues>({
    resolver: zodResolver(coldMigrateParamsSchema),
    defaultValues: DEFAULT_MIGRATE_PARAMS,
  })

  const data = statusQuery.data
  const active = data?.active ?? null
  const latest = data?.latest ?? null
  const shown = active ?? latest
  const configured = !!data && data.config_source !== 'none'
  const canPurge =
    !active &&
    latest?.status === 'succeeded' &&
    latest?.result?.phase === 'completed'
  const resumable =
    !!latest &&
    latest.payload?.mode !== 'purge' &&
    latest.result?.phase !== 'completed' &&
    latest.status === 'succeeded'

  const invalidate = () => {
    void queryClient.invalidateQueries({
      queryKey: ['cold-storage', 'migration-status'],
    })
  }

  const parsedPayload = () => {
    const parsed = coldMigrateParamsSchema.safeParse(form.getValues())
    if (!parsed.success) {
      throw new Error(t('Please fix the form errors first'))
    }
    return migrateParamsToPayload(parsed.data)
  }

  const startMutation = useMutation({
    mutationFn: async (restart: boolean) => {
      const res = await startColdMigration(parsedPayload(), restart)
      if (!res.success) {
        throw new Error(res.message || t('Start failed'))
      }
      return res.data
    },
    onSuccess: () => {
      toast.success(t('Migration task submitted'))
      invalidate()
    },
    onError: (error) => {
      toast.error(error instanceof Error ? error.message : t('Start failed'))
    },
  })

  const controlMutation = useMutation({
    mutationFn: async (action: 'pause' | 'cancel') => {
      const res = await controlColdMigration(action)
      if (!res.success) {
        throw new Error(res.message || t('Operation failed'))
      }
      return res.data
    },
    onSuccess: (_data, action) => {
      toast.success(
        action === 'pause'
          ? t('Pause request sent; the task stops after the current batch')
          : t('Cancel request sent; the checkpoint is kept')
      )
      setCancelOpen(false)
      invalidate()
    },
    onError: (error) => {
      toast.error(
        error instanceof Error ? error.message : t('Operation failed')
      )
    },
  })

  const purgeMutation = useMutation({
    mutationFn: async (confirmText: string) => {
      const res = await startColdMigrationPurge(parsedPayload(), confirmText)
      if (!res.success) {
        throw new Error(res.message || t('Start failed'))
      }
      return res.data
    },
    onSuccess: () => {
      toast.success(t('Purge task submitted'))
      setPurgeOpen(false)
      invalidate()
    },
    onError: (error) => {
      toast.error(error instanceof Error ? error.message : t('Start failed'))
    },
  })

  const busy =
    startMutation.isPending ||
    controlMutation.isPending ||
    purgeMutation.isPending
  const refreshing = statusQuery.isFetching && !statusQuery.isLoading

  return (
    <section className='bg-card overflow-hidden rounded-lg border shadow-xs'>
      <div className='flex flex-col gap-3 border-b px-4 py-3 sm:flex-row sm:items-center sm:justify-between sm:px-5'>
        <div className='flex items-center gap-2'>
          <span className='bg-muted text-muted-foreground inline-flex size-7 items-center justify-center rounded-md'>
            <ArrowRightLeft className='size-4' aria-hidden='true' />
          </span>
          <div className='min-w-0'>
            <h3 className='text-sm font-semibold'>
              {t('Cold Data Migration')}
            </h3>
            <p className='text-muted-foreground mt-0.5 text-xs'>
              {t(
                'Move archived log bodies to the external cold database with rate limiting, load protection and checkpoint resume.'
              )}
            </p>
          </div>
        </div>
        <div className='flex shrink-0 items-center gap-3'>
          {data?.archive_active ? (
            <span className='inline-flex items-center gap-1.5 text-xs text-amber-600 dark:text-amber-400'>
              <span
                className='size-1.5 rounded-full bg-amber-500'
                aria-hidden='true'
              />
              {t('Log archive task is running; migration waits for the lock')}
            </span>
          ) : null}
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={() => void statusQuery.refetch()}
            disabled={statusQuery.isFetching}
            aria-label={t('Refresh')}
          >
            <RefreshCw
              data-icon='inline-start'
              className={cn('size-3.5', refreshing && 'animate-spin')}
              aria-hidden='true'
            />
            {refreshing ? t('Refreshing...') : t('Refresh')}
          </Button>
        </div>
      </div>

      {statusQuery.isLoading && (
        <div className='space-y-2 p-4 sm:p-5'>
          <Skeleton className='h-9 w-full rounded-md' />
          <Skeleton className='h-9 w-full rounded-md' />
          <Skeleton className='h-9 w-full rounded-md' />
          <Skeleton className='h-9 w-full rounded-md' />
        </div>
      )}
      {statusQuery.isError && (
        <ErrorState
          title={t('We could not load the migration status.')}
          description={
            statusQuery.error instanceof Error
              ? statusQuery.error.message
              : undefined
          }
          onRetry={() => {
            void statusQuery.refetch()
          }}
          className='min-h-[260px]'
        />
      )}
      {!statusQuery.isLoading && !statusQuery.isError && (
        <div className='space-y-4 p-4 sm:p-5'>
          {!configured ? (
            <Alert>
              <AlertDescription>
                {t('Configure the external cold database before migrating.')}
              </AlertDescription>
            </Alert>
          ) : null}

          {shown ? (
            <ColdMigrateProgress task={shown} active={!!active} />
          ) : null}

          {active ? (
            <div className='flex flex-wrap items-center gap-2'>
              <Button
                type='button'
                variant='outline'
                disabled={busy}
                onClick={() => controlMutation.mutate('pause')}
              >
                {controlMutation.isPending ? (
                  <Loader2
                    data-icon='inline-start'
                    className='size-3.5 animate-spin'
                    aria-hidden='true'
                  />
                ) : (
                  <Pause
                    data-icon='inline-start'
                    className='size-3.5'
                    aria-hidden='true'
                  />
                )}
                {t('Pause')}
              </Button>
              <Button
                type='button'
                variant='outline'
                className='text-destructive'
                disabled={busy}
                onClick={() => setCancelOpen(true)}
              >
                <XCircle
                  data-icon='inline-start'
                  className='size-3.5'
                  aria-hidden='true'
                />
                {t('Cancel task')}
              </Button>
              <span className='text-muted-foreground text-xs'>
                {t(
                  'The task finishes the current batch, then stops and keeps its checkpoint.'
                )}
              </span>
            </div>
          ) : (
            <Form {...form}>
              <form
                className='space-y-4'
                onSubmit={form.handleSubmit(() => {
                  startMutation.mutate(false)
                })}
              >
                <ColdMigrateParamsForm
                  form={form}
                  disabled={busy || !configured}
                />
                <div className='flex flex-wrap items-center gap-2'>
                  <Button type='submit' disabled={busy || !configured}>
                    {startMutation.isPending ? (
                      <Loader2
                        data-icon='inline-start'
                        className='size-3.5 animate-spin'
                        aria-hidden='true'
                      />
                    ) : (
                      <Play
                        data-icon='inline-start'
                        className='size-3.5'
                        aria-hidden='true'
                      />
                    )}
                    {resumable
                      ? t('Resume from checkpoint')
                      : t('Start migration')}
                  </Button>
                  <Button
                    type='button'
                    variant='outline'
                    disabled={busy || !configured}
                    onClick={() => startMutation.mutate(true)}
                  >
                    <RotateCcw
                      data-icon='inline-start'
                      className='size-3.5'
                      aria-hidden='true'
                    />
                    {t('Re-run from start')}
                  </Button>
                  <span className='text-muted-foreground text-xs'>
                    {t(
                      'Writes are idempotent: re-runs only fill gaps and never overwrite existing rows.'
                    )}
                  </span>
                </div>
              </form>
            </Form>
          )}

          <div className='rounded-md border border-dashed p-3'>
            <div className='flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between'>
              <div>
                <h4 className='text-sm font-medium'>
                  {t('Delete migrated local rows')}
                </h4>
                <p className='text-muted-foreground mt-0.5 text-xs'>
                  {t(
                    'Optional cleanup after a completed migration. Only rows verified identical in the external cold database are deleted; off by default.'
                  )}
                </p>
              </div>
              <Button
                type='button'
                variant='outline'
                className='text-destructive shrink-0'
                disabled={!canPurge || busy}
                onClick={() => setPurgeOpen(true)}
              >
                <Trash2
                  data-icon='inline-start'
                  className='size-3.5'
                  aria-hidden='true'
                />
                {t('Delete local rows')}
              </Button>
            </div>
            {!canPurge ? (
              <p className='text-muted-foreground mt-2 text-xs'>
                {t('Available after a migration or purge run completes.')}
              </p>
            ) : null}
          </div>
        </div>
      )}

      <AlertDialog open={cancelOpen} onOpenChange={setCancelOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {t('Cancel the migration task?')}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {t(
                'The task stops after the current batch. Migrated rows stay in the external cold database and the checkpoint is kept, so you can resume later.'
              )}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={controlMutation.isPending}>
              {t('Keep running')}
            </AlertDialogCancel>
            <AlertDialogAction
              disabled={controlMutation.isPending}
              onClick={(event) => {
                event.preventDefault()
                controlMutation.mutate('cancel')
              }}
            >
              {t('Cancel task')}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <ColdMigratePurgeDialog
        open={purgeOpen}
        pending={purgeMutation.isPending}
        onOpenChange={setPurgeOpen}
        onConfirm={(confirmText) => purgeMutation.mutate(confirmText)}
      />
    </section>
  )
}
