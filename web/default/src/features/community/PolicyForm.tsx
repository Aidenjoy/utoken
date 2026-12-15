import { zodResolver } from '@hookform/resolvers/zod'
import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { selectClass } from '@/features/operation/Editor'

import { useChange, useCommunity } from './lib/api'
import { limits } from './lib/schema'
import type { Policy, Settings } from './lib/types'
import { Notice } from './Shared'

type Switch = Exclude<
  keyof Policy,
  'Review' | 'PublishLimit' | 'CommentLimit' | 'Exempt' | 'Categories' | 'Tags'
>

function SettingsEditor({
  settings,
  boards,
  root,
}: {
  settings: Settings
  boards: boolean
  root: boolean
}) {
  const { t } = useTranslation()
  const original = settings.Policy
  const [policy, update] = useState(original)
  const [reason, explain] = useState('')
  const change = useChange(true)
  const form = useForm({
    resolver: zodResolver(limits),
    defaultValues: {
      Review: original.Review,
      PublishLimit: original.PublishLimit,
      CommentLimit: original.CommentLimit,
      Categories: original.Categories?.join(', ') || '',
      Tags: original.Tags?.join(', ') || '',
      Exempt: original.Exempt?.join(', ') || '',
    },
  })
  const switches: [Switch, string][] = boards
    ? [
        ['Boards', t('Leaderboards')],
        ['Popular', t('Popular works')],
        ['Week', t('Weekly chart')],
        ['Month', t('Monthly chart')],
        ['Leaders', t('Creator chart')],
      ]
    : [
        ['Enabled', t('Community access')],
        ['Publishing', t('Accept work submissions')],
        ['Comments', t('Public comments')],
        ['Interactions', t('Social interactions')],
        ['Templates', t('Template market')],
        ['Contests', t('Creative contests')],
        ['Recommendations', t('Recommendations and features')],
        ['Rewards', t('Creator rewards')],
        ['Notifications', t('Community notifications')],
      ]
  const submit = form.handleSubmit((values) => {
    if (
      !root ||
      !reason.trim() ||
      !window.confirm(t('Apply this policy now? Changes affect all users.'))
    ) {
      return
    }
    // Submit the exact revision displayed, preserving fields maintained on the other tab.
    change.mutate(
      {
        action: 'policy',
        body: {
          Policy: boards ? policy : { ...policy, ...values },
          Revision: settings.Revision,
          Confirm: true,
          Reason: reason.trim(),
        },
      },
      { onSuccess: () => toast.success(t('Saved')) }
    )
  })
  return (
    <form onSubmit={submit} className='bg-card space-y-4 rounded-xl border p-4'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <h3 className='font-semibold'>
          {boards ? t('Leaderboard settings') : t('Community policy')} · v
          {settings.Revision}
        </h3>
        {!root && (
          <p className='text-muted-foreground text-xs'>
            {t('Only a super administrator can edit this policy.')}
          </p>
        )}
      </div>
      <fieldset className='space-y-4' disabled={!root || change.isPending}>
        {!policy.Enabled && (
          <p role='status' className='text-muted-foreground text-xs'>
            {t(
              'Community access is off. Your settings will take effect when access is enabled.'
            )}
          </p>
        )}
        {boards && !policy.Boards && (
          <p role='status' className='text-muted-foreground text-xs'>
            {t('Individual charts stay hidden until leaderboards are enabled.')}
          </p>
        )}
        <div className='grid gap-2 sm:grid-cols-2 xl:grid-cols-3'>
          {switches.map(([name, title]) => (
            <label
              key={name}
              className='bg-muted/60 flex items-center gap-2 rounded-lg px-3 py-2'
            >
              <input
                type='checkbox'
                checked={policy[name]}
                onChange={(e) =>
                  update({ ...policy, [name]: e.target.checked })
                }
              />
              {title}
            </label>
          ))}
        </div>
        {boards ? (
          <p className='text-muted-foreground text-xs'>
            {t(
              'Work charts rank active likes across all time, 7 days or 30 days. Creators rank by unique supporters. Contest standings follow each contest’s rules.'
            )}
          </p>
        ) : (
          <>
            <div className='grid gap-3 sm:grid-cols-3'>
              <label className='grid gap-2'>
                {t('Publication review')}
                <select className={selectClass} {...form.register('Review')}>
                  <option value='pre'>{t('Review before publication')}</option>
                  <option value='post'>{t('Publish before review')}</option>
                </select>
              </label>
              <label className='grid gap-2'>
                {t('Submissions per hour')}
                <Input
                  type='number'
                  min={1}
                  max={1000}
                  required
                  {...form.register('PublishLimit', { valueAsNumber: true })}
                />
              </label>
              <label className='grid gap-2'>
                {t('Comments per hour')}
                <Input
                  type='number'
                  min={1}
                  max={1000}
                  required
                  {...form.register('CommentLimit', { valueAsNumber: true })}
                />
              </label>
            </div>
            <p className='text-muted-foreground text-xs'>
              {t(
                'Separate entries with commas or line breaks. Leave categories or tags blank to allow custom values.'
              )}
            </p>
            <div className='grid gap-3 sm:grid-cols-3'>
              <label className='grid gap-2'>
                {t('Work categories')}
                <Textarea {...form.register('Categories')} />
              </label>
              <label className='grid gap-2'>
                {t('Work tags')}
                <Textarea {...form.register('Tags')} />
              </label>
              <label className='grid gap-2'>
                {t('Review-exempt user IDs')}
                <Textarea {...form.register('Exempt')} />
              </label>
            </div>
          </>
        )}
        {root && (
          <>
            <label className='grid gap-2'>
              {t('Reason for change')}
              <Input
                maxLength={500}
                required
                value={reason}
                onChange={(e) => explain(e.target.value)}
              />
            </label>
            {Object.keys(form.formState.errors).length > 0 && (
              <p role='alert'>
                {t(
                  'Use hourly limits of 1–1000, up to 500 user IDs and up to 200 categories or tags of 32 characters each. Avoid double quotes, %, underscores and backslashes.'
                )}
              </p>
            )}
            {change.isError && (
              <p role='alert'>
                {t(
                  'Refresh the record and check the current permissions and status before trying again.'
                )}
              </p>
            )}
            <Button type='submit' disabled={!reason.trim()}>
              {t('Apply policy')}
            </Button>
          </>
        )}
      </fieldset>
    </form>
  )
}

export function PolicyForm({
  root,
  boards = false,
}: {
  root: boolean
  boards?: boolean
}) {
  const q = useCommunity<Settings>('config', true)
  if (!q.data) {
    return <Notice error={q.isError} busy={q.isLoading} retry={q.refetch} />
  }
  return (
    <SettingsEditor
      key={q.data.Revision}
      settings={q.data}
      boards={boards}
      root={root}
    />
  )
}
