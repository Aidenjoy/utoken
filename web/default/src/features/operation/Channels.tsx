import { zodResolver } from '@hookform/resolvers/zod'
import { useQueryClient } from '@tanstack/react-query'
import { CloudDownload, KeyRound, Save, Search, Trash2 } from 'lucide-react'
import { useRef, useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { DIRECTOR_SETTINGS_QUERY_KEY } from '@/features/director/hooks/use-director-settings'
import { AVAILABLE_MODELS_QUERY_KEY } from '@/features/model-services/use-available-models'

import { ChannelModelMappings } from './ChannelModelMappings'
import { useOperation, write } from './lib/api'
import {
  categories,
  type Category,
  type Channel,
  type ChannelForm,
  channelSchema,
} from './lib/channel'
import type { OperationRow } from './OperationDialog'
import { useOperationConfirm } from './use-operation-confirm'

// The editor resets only after the server acknowledges a new revision.
export function Channels(props: { uid: number }) {
  const { t } = useTranslation()
  const query = useOperation<Channel>('channel', props.uid)
  if (query.error) return <p role='alert'>{query.error.message}</p>
  if (!query.data) return <p>{t('Loading...')}</p>
  return (
    <ChannelEditor
      key={query.data.Revision}
      uid={props.uid}
      config={query.data}
    />
  )
}

// 三类模型共用渠道密钥。只在密码框中保留输入，不写入表单状态、确认框或缓存。
function ChannelEditor(props: { uid: number; config: Channel }) {
  const { t } = useTranslation()
  const { confirm, dialog } = useOperationConfirm()
  const config = props.config
  const client = useQueryClient()
  const key = useRef<HTMLInputElement>(null)
  const [hasInput, setHasInput] = useState(false)
  const [busy, setBusy] = useState(false)
  const [filter, setFilter] = useState('')
  const {
    register,
    control,
    handleSubmit,
    formState: { errors, isDirty, isSubmitting },
  } = useForm<ChannelForm>({
    resolver: zodResolver(channelSchema),
    defaultValues: {
      Name: config.Name,
      BaseURL: config.BaseURL,
      Enabled: config.Enabled,
      Remark: config.Remark,
      ModelMapping: Object.entries(config.ModelMapping ?? {}).map(
        ([alias, target]) => ({ alias, target })
      ),
      Reason: '',
    },
  })
  const url = useWatch({ control, name: 'BaseURL' })
  const changedURL =
    url.trim().replace(/\/+$/, '').replace(/\/v1$/, '') !== config.BaseURL
  const configured = config.HasKey || config.NeedsKey
  const keyRequired = !config.HasKey || changedURL
  const resetWarning = t(
    'Changing the URL or replacing the key clears all model lists and mappings. Fetch models again for each category.'
  )
  let keyHint = t('Enter one key for text, image and video models.')
  if (configured && changedURL) {
    keyHint = t('Enter a new key for the new URL.')
  } else if (config.NeedsKey) {
    keyHint = t(
      'Legacy keys have been removed. Enter one key for all model types.'
    )
  } else if (config.HasKey) {
    keyHint = t('Leave blank to keep the current key.')
  }
  const labels = {
    text: t('Language model'),
    image: t('Image model'),
    video: t('Video Model'),
  }
  const pending = isDirty || hasInput

  // Never pass credentials to React Query mutations or retain Axios errors.
  async function change(path: string, payload: Record<string, unknown>) {
    setBusy(true)
    try {
      const result: Channel = await write(path, {
        ...payload,
        Revision: config.Revision,
        Confirm: true,
      })
      client.setQueryData(['operation', props.uid, 'channel'], result)
      void client.invalidateQueries({
        queryKey: ['operation', props.uid, 'audit'],
      })
      // 清除旧目录后再读取，避免工作台在新请求返回前默认选中已下架的模型。
      void client.resetQueries({ queryKey: [AVAILABLE_MODELS_QUERY_KEY] })
      void client.resetQueries({ queryKey: DIRECTOR_SETTINGS_QUERY_KEY })
      toast.success(t('Saved'))
    } catch {
      // The shared HTTP client already reports the safe business error.
    } finally {
      if (key.current) key.current.value = ''
      setHasInput(false)
      setBusy(false)
    }
  }

  // 只预览密钥变更动作，确认后才将统一密钥加入渠道保存请求。
  async function save(values: ChannelForm) {
    const input = key.current
    if (!input || (keyRequired && !input.value)) return
    // 防止误粘贴的密钥出现在确认摘要或审计原因中。
    if (
      input.value &&
      [values.Name, values.BaseURL, values.Remark, values.Reason].some(
        (value) => value.includes(input.value)
      )
    ) {
      toast.error(t('Do not include the API key in other fields.'))
      return
    }
    const resets = configured && (changedURL || !!input.value)
    const rows: OperationRow[] = [
      { label: t('Channel name'), value: values.Name, before: config.Name },
      {
        label: t('Status'),
        value: values.Enabled ? t('On') : t('Off'),
        before: config.Enabled ? t('On') : t('Off'),
      },
    ]
    if (changedURL) {
      rows.push({
        label: t('Base URL'),
        value: values.BaseURL,
        before: config.BaseURL,
      })
    }
    if (input.value) {
      rows.push({ label: t('Shared API key'), value: t('Set new key') })
    }
    // 服务端按实际密钥变化决定是否重置映射，不能在换密钥时预告旧行数。
    if (!resets) {
      rows.push({
        label: t('Model mapping'),
        value: t('{{count}} items', { count: values.ModelMapping.length }),
        before: t('{{count}} items', {
          count: Object.keys(config.ModelMapping ?? {}).length,
        }),
      })
    }
    rows.push({ label: t('Reason'), value: values.Reason })
    const accepted = await confirm({
      title: t('Save channel settings?'),
      confirmLabel: t('Save changes'),
      destructive: resets,
      description: resets ? resetWarning : undefined,
      rows,
    })
    if (!accepted) return
    return change('channel', {
      ...values,
      ModelMapping: Object.fromEntries(
        values.ModelMapping.map(({ alias, target }) => [alias, target])
      ),
      Key: input.value,
    })
  }

  // 仅按指定类别同步已保存的渠道，避免覆盖未提交的修改。
  function sync(kind: Category) {
    if (pending || key.current?.value) {
      toast.error(t('Save your changes before fetching models.'))
      return
    }
    void change('channel/models', { Category: kind, Reason: 'Sync models' })
  }

  // Confirm the channel name before clearing the current configuration.
  async function clear() {
    if (!config.Name) return
    const accepted = await confirm({
      title: t('Clear channel'),
      description: t(
        'This clears the channel credentials, model lists and mappings. Enter the channel name to confirm.'
      ),
      confirmLabel: t('Clear channel'),
      destructive: true,
      rows: [{ label: t('Channel name'), value: config.Name }],
      fields: [
        {
          name: 'channel',
          label: t('Enter the channel name'),
          match: config.Name,
        },
      ],
    })
    if (!accepted) return
    return change('channel/clear', { Reason: 'Clear channel' })
  }

  const form = (
    <form
      autoComplete='off'
      className='bg-card @container rounded-xl border p-4 text-sm wrap-anywhere sm:p-5'
      onSubmit={handleSubmit(save)}
    >
      <fieldset disabled={busy || isSubmitting} className='min-w-0 space-y-5'>
        <legend className='sr-only'>{t('Channel settings')}</legend>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <h2 className='flex items-center gap-2 text-base font-semibold'>
            {t('Basic information')}
            <span className='text-muted-foreground text-xs font-normal tabular-nums'>
              v{config.Revision}
            </span>
          </h2>
          <label className='flex min-h-8 cursor-pointer items-center gap-2 font-medium'>
            <input
              type='checkbox'
              className='accent-primary size-4'
              {...register('Enabled')}
            />
            {t('Enable channel')}
          </label>
        </div>
        <div className='grid gap-4 @2xl:grid-cols-[1fr_2fr_1fr]'>
          {(
            [
              ['Name', t('Name')],
              ['BaseURL', t('Base URL')],
              ['Remark', t('Remark')],
            ] as const
          ).map(([field, label]) => (
            <label
              key={field}
              className='grid min-w-0 content-end gap-2 font-medium'
            >
              {label}
              <Input
                {...register(field)}
                required={field !== 'Remark'}
                aria-invalid={!!errors[field]}
              />
            </label>
          ))}
        </div>
        <div className='space-y-2'>
          <div className='flex flex-wrap items-center gap-2'>
            <label
              htmlFor='channel-key'
              className='flex items-center gap-1.5 font-medium'
            >
              <KeyRound aria-hidden className='text-muted-foreground size-4' />
              {t('Shared API key')}
            </label>
            <span
              id='channel-key-status'
              className='bg-muted rounded-md px-2 py-0.5 text-xs'
            >
              {config.HasKey ? t('Configured') : t('Not configured')}
            </span>
          </div>
          <Input
            id='channel-key'
            type='password'
            autoComplete='new-password'
            required={keyRequired}
            minLength={12}
            maxLength={4096}
            pattern='[!-~]+'
            ref={key}
            aria-describedby='channel-key-status channel-key-hint'
            onInput={(event) => setHasInput(!!event.currentTarget.value)}
          />
          <div
            id='channel-key-hint'
            aria-live='polite'
            className='space-y-1 text-xs leading-5'
          >
            <p className='text-muted-foreground'>{keyHint}</p>
            {configured && (changedURL || hasInput || config.NeedsKey) && (
              <p className='text-destructive'>{resetWarning}</p>
            )}
          </div>
        </div>
        <section className='space-y-3 border-y py-5'>
          <div className='flex flex-wrap items-center justify-between gap-3'>
            <h2 className='text-base font-semibold'>{t('Model catalogs')}</h2>
            <div className='relative w-full @sm:w-60'>
              <Search
                aria-hidden
                className='text-muted-foreground pointer-events-none absolute start-2.5 top-1/2 size-4 -translate-y-1/2'
              />
              <Input
                type='search'
                aria-label={t('Search')}
                className='ps-8'
                placeholder={t('Search')}
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') e.preventDefault()
                }}
              />
            </div>
          </div>
          {pending && (
            <p role='status' className='text-muted-foreground text-sm'>
              {t('Save your changes before fetching models.')}
            </p>
          )}
          <div className='grid divide-y @3xl:grid-cols-3 @3xl:divide-x @3xl:divide-y-0'>
            {categories.map((kind) => {
              const item = config.Catalogs[kind]
              const models = (item.Models ?? []).filter((id) =>
                id.toLowerCase().includes(filter.trim().toLowerCase())
              )
              return (
                <section
                  key={kind}
                  className='min-w-0 space-y-2 py-4 first:pt-0 last:pb-0 @3xl:px-4 @3xl:py-0 @3xl:first:ps-0 @3xl:last:pe-0'
                >
                  <div className='flex flex-wrap items-center justify-between gap-2'>
                    <div className='flex flex-wrap items-baseline gap-1.5'>
                      <h3 id={`channel-${kind}`} className='font-semibold'>
                        {labels[kind]}
                      </h3>
                      <span className='text-muted-foreground text-xs'>
                        {t('{{count}} items', { count: models.length })}
                      </span>
                    </div>
                    <Button
                      id={`fetch-${kind}`}
                      aria-labelledby={`fetch-${kind} channel-${kind}`}
                      type='button'
                      variant='outline'
                      size='sm'
                      disabled={pending || keyRequired || !config.Enabled}
                      onClick={() => sync(kind)}
                    >
                      <CloudDownload aria-hidden />
                      {t('Fetch models')}
                    </Button>
                  </div>
                  <p className='text-muted-foreground text-xs tabular-nums'>
                    {item.SyncedAt
                      ? `${t('Last synced')} · ${new Date(item.SyncedAt * 1000).toLocaleString()}`
                      : t('Not synced')}
                  </p>
                  {models.length > 0 && (
                    <ul
                      aria-labelledby={`channel-${kind}`}
                      className='max-h-44 overflow-auto font-mono text-xs leading-5'
                    >
                      {models.map((id) => (
                        <li
                          key={id}
                          className='hover:bg-muted rounded-sm py-1 select-all'
                        >
                          {id}
                        </li>
                      ))}
                    </ul>
                  )}
                  {!models.length && !!item.SyncedAt && (
                    <p className='text-muted-foreground text-xs'>
                      {t('No results')}
                    </p>
                  )}
                </section>
              )
            })}
          </div>
          <p className='text-muted-foreground text-xs leading-5'>
            {t('Only {{model}} is synced for video.', { model: 'Seedance' })}
          </p>
        </section>
        <ChannelModelMappings
          control={control}
          register={register}
          catalogs={config.Catalogs}
        />
        <label className='grid gap-2 border-t pt-5 font-medium'>
          {t('Reason')}
          <Input
            required
            {...register('Reason')}
            aria-invalid={!!errors.Reason}
          />
        </label>
        {Object.keys(errors).length > 0 && (
          <p role='alert' className='text-destructive'>
            {t('Check the highlighted fields.')}
          </p>
        )}
        <div className='flex flex-wrap justify-between gap-2'>
          <Button
            type='button'
            variant='destructive'
            disabled={!configured || !config.Name || pending}
            onClick={clear}
          >
            <Trash2 aria-hidden />
            {t('Clear channel')}
          </Button>
          <Button type='submit' className='ms-auto'>
            <Save aria-hidden />
            {t('Save changes')}
          </Button>
        </div>
      </fieldset>
    </form>
  )
  return (
    <>
      {form}
      {dialog}
    </>
  )
}
