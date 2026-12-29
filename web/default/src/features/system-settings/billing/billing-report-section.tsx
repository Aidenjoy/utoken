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
import { useState } from 'react'
import { useForm, type Resolver } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { z } from 'zod'

import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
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
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { formatTimestampToDate } from '@/lib/format'

import { getBillingReportTask, startBillingReportTask } from '../api'
import {
  SettingsForm,
  SettingsSwitchContent,
  SettingsSwitchItem,
} from '../components/settings-form-layout'
import { SettingsPageFormActions } from '../components/settings-page-context'
import { SettingsSection } from '../components/settings-section'
import { useResetForm } from '../hooks/use-reset-form'
import { useUpdateOption } from '../hooks/use-update-option'
import type { BillingReportTask } from '../types'
import { safeNumberFieldProps } from '../utils/numeric-field'

const RECIPIENT_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

const schema = z.object({
  enabled: z.boolean(),
  recipients: z.string().superRefine((value, ctx) => {
    const parts = value
      .split(';')
      .map((part) => part.trim())
      .filter(Boolean)
    for (const addr of parts) {
      if (!RECIPIENT_PATTERN.test(addr)) {
        ctx.addIssue({
          code: z.ZodIssueCode.custom,
          message: 'Enter a valid email or leave blank',
        })
        return
      }
    }
  }),
  sendDay: z.number().int().min(1).max(28),
  sendHour: z.number().int().min(0).max(23),
  timezone: z.string(),
})

type Values = z.infer<typeof schema>

export type BillingReportDefaults = {
  enabled: boolean
  recipients: string
  sendDay: number
  sendHour: number
  timezone: string
}

function normalizeRecipients(value: string): string {
  return value
    .split(';')
    .map((part) => part.trim())
    .filter(Boolean)
    .join('; ')
}

function taskStatusLabel(status: BillingReportTask['status']): string {
  switch (status) {
    case 'pending':
      return 'Pending'
    case 'running':
      return 'Running'
    case 'succeeded':
      return 'Succeeded'
    default:
      return 'Failed'
  }
}

/**
 * 月度账单邮件设置：收件人、发送日/时间/时区，以及手动发送入口。
 * 后端每月按自然月把账期内全部使用日志导出为 Excel 附件，正文按日志类型汇总
 * 费用、渠道实收与利润（费用 − 渠道实收），发给财务收件人。
 */
export function BillingReportSection(props: {
  defaultValues: BillingReportDefaults
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const updateOption = useUpdateOption()
  const defaults = props.defaultValues

  const form = useForm<Values>({
    resolver: zodResolver(schema) as unknown as Resolver<Values>,
    defaultValues: {
      enabled: defaults.enabled,
      recipients: defaults.recipients,
      sendDay: defaults.sendDay,
      sendHour: defaults.sendHour,
      timezone: defaults.timezone,
    },
  })
  useResetForm(form, {
    enabled: defaults.enabled,
    recipients: defaults.recipients,
    sendDay: defaults.sendDay,
    sendHour: defaults.sendHour,
    timezone: defaults.timezone,
  })

  const [sendMonth, setSendMonth] = useState('')
  const [resend, setResend] = useState(false)

  const taskQuery = useQuery({
    queryKey: ['billing-report-task'],
    queryFn: async () => {
      const res = await getBillingReportTask()
      return res.success ? (res.data ?? null) : null
    },
    refetchInterval: (query) => {
      const task = query.state.data
      if (task?.status === 'pending' || task?.status === 'running') {
        return 3000
      }
      return false
    },
  })

  const sendMutation = useMutation({
    mutationFn: async () => {
      const res = await startBillingReportTask({
        month: sendMonth.trim(),
        resend,
      })
      if (!res.success) {
        throw new Error(res.message || 'Failed to send billing report')
      }
      return res.data
    },
    onSuccess: (data) => {
      if (data?.created === false) {
        toast.info(t('A billing report task is already queued'))
      } else {
        toast.success(t('Billing report task queued'))
      }
      queryClient.invalidateQueries({ queryKey: ['billing-report-task'] })
    },
    onError: (error: Error) => {
      toast.error(error.message || t('Failed to send billing report'))
    },
  })

  const { isDirty, isSubmitting } = form.formState

  async function onSubmit(values: Values) {
    const updates: Array<{ key: string; value: string }> = []
    if (values.enabled !== defaults.enabled) {
      updates.push({
        key: 'billing_report_setting.enabled',
        value: String(values.enabled),
      })
    }
    const recipients = normalizeRecipients(values.recipients)
    if (recipients !== normalizeRecipients(defaults.recipients)) {
      updates.push({
        key: 'billing_report_setting.recipients',
        value: recipients,
      })
    }
    if (values.sendDay !== defaults.sendDay) {
      updates.push({
        key: 'billing_report_setting.send_day',
        value: String(values.sendDay),
      })
    }
    if (values.sendHour !== defaults.sendHour) {
      updates.push({
        key: 'billing_report_setting.send_hour',
        value: String(values.sendHour),
      })
    }
    if (values.timezone.trim() !== defaults.timezone.trim()) {
      updates.push({
        key: 'billing_report_setting.timezone',
        value: values.timezone.trim(),
      })
    }
    if (updates.length === 0) {
      toast.info(t('No changes to save'))
      return
    }
    for (const update of updates) {
      await updateOption.mutateAsync(update)
    }
    form.reset(values)
  }

  const latestTask = taskQuery.data ?? null
  const taskActive =
    latestTask?.status === 'pending' || latestTask?.status === 'running'

  return (
    <div className='flex flex-col gap-8'>
      <SettingsSection title={t('Monthly Billing Report')}>
        <Form {...form}>
          <SettingsForm
            onSubmit={form.handleSubmit(onSubmit)}
            autoComplete='off'
          >
            <SettingsPageFormActions
              onSave={form.handleSubmit(onSubmit)}
              isSaving={updateOption.isPending || isSubmitting}
              isSaveDisabled={!isDirty}
              saveLabel='Save billing report settings'
            />
            <FormField
              control={form.control}
              name='enabled'
              render={({ field }) => (
                <SettingsSwitchItem>
                  <SettingsSwitchContent>
                    <FormLabel>
                      {t('Send monthly billing report automatically')}
                    </FormLabel>
                    <FormDescription>
                      {t(
                        'On the configured day each month, email the previous month usage logs Excel file and type summary to the finance recipients'
                      )}
                    </FormDescription>
                  </SettingsSwitchContent>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                      disabled={updateOption.isPending || isSubmitting}
                    />
                  </FormControl>
                </SettingsSwitchItem>
              )}
            />

            <FormField
              control={form.control}
              name='recipients'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Finance recipients')}</FormLabel>
                  <FormControl>
                    <Textarea
                      rows={3}
                      placeholder='finance@example.com; billing@example.com'
                      {...field}
                    />
                  </FormControl>
                  <FormDescription>
                    {t(
                      'Separate multiple email addresses with semicolons. Used by both the scheduled and manual send.'
                    )}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <div className='grid gap-6 sm:grid-cols-3'>
              <FormField
                control={form.control}
                name='sendDay'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Send day')}</FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={1}
                        max={28}
                        {...safeNumberFieldProps(field)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t('Day of month to send (1-28)')}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='sendHour'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Send hour')}</FormLabel>
                    <FormControl>
                      <Input
                        type='number'
                        min={0}
                        max={23}
                        {...safeNumberFieldProps(field)}
                      />
                    </FormControl>
                    <FormDescription>
                      {t('Hour of day to send (0-23)')}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='timezone'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('Timezone')}</FormLabel>
                    <FormControl>
                      <Input placeholder='Asia/Shanghai' {...field} />
                    </FormControl>
                    <FormDescription>
                      {t('IANA timezone for the billing period and schedule')}
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </div>
          </SettingsForm>
        </Form>
      </SettingsSection>

      <SettingsSection title={t('Send Billing Report Now')}>
        <div className='flex flex-wrap items-end gap-3'>
          <div className='flex flex-col gap-1.5'>
            <label
              className='text-sm font-medium'
              htmlFor='billing-report-month'
            >
              {t('Billing month')}
            </label>
            <Input
              id='billing-report-month'
              className='w-40'
              placeholder={t('Last month')}
              value={sendMonth}
              onChange={(event) => setSendMonth(event.target.value)}
            />
          </div>
          <label className='flex items-center gap-2 pb-1.5 text-sm'>
            <Checkbox
              checked={resend}
              onCheckedChange={(checked) => setResend(checked === true)}
            />
            {t('Resend even if already sent')}
          </label>
          <Button
            type='button'
            size='sm'
            disabled={sendMutation.isPending || taskActive}
            onClick={() => sendMutation.mutate()}
          >
            {sendMutation.isPending || taskActive
              ? t('Sending...')
              : t('Send now')}
          </Button>
        </div>

        {latestTask && (
          <div className='text-muted-foreground flex flex-wrap items-center gap-x-4 gap-y-1 text-sm'>
            <span>
              {t('Latest result')}: {t(taskStatusLabel(latestTask.status))}
            </span>
            {latestTask.result?.month && (
              <span>
                {t('Billing month')}: {latestTask.result.month}
              </span>
            )}
            <span>
              {t('Updated at')}: {formatTimestampToDate(latestTask.updated_at)}
            </span>
            {latestTask.status === 'failed' && latestTask.error && (
              <span className='text-destructive'>{latestTask.error}</span>
            )}
            {latestTask.result?.sent === false &&
              latestTask.result?.skipped && (
                <span>{latestTask.result.skipped}</span>
              )}
          </div>
        )}
      </SettingsSection>
    </div>
  )
}
