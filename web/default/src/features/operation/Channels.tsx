import { zodResolver } from '@hookform/resolvers/zod'
import { useQueryClient } from '@tanstack/react-query'
import { useRef, useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { DIRECTOR_SETTINGS_QUERY_KEY } from '@/features/director/hooks/use-director-settings'
import { AVAILABLE_MODELS_QUERY_KEY } from '@/features/model-services/use-available-models'

import { useOperation, write } from './lib/api'
import {
  categories,
  type Category,
  type Channel,
  type ChannelForm,
  channelSchema,
} from './lib/channel'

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

// Key values stay in password inputs, outside form state, confirmations and cache.
function ChannelEditor(props: { uid: number; config: Channel }) {
  const { t } = useTranslation()
  const config = props.config
  const client = useQueryClient()
  const keys = useRef<Partial<Record<Category, HTMLInputElement | null>>>({})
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
      ModelMapping: JSON.stringify(config.ModelMapping ?? {}, null, 2),
      Reason: '',
    },
  })
  const url = useWatch({ control, name: 'BaseURL' })
  const changedURL =
    url.trim().replace(/\/+$/, '').replace(/\/v1$/, '') !== config.BaseURL
  const configured = categories.some((kind) => config.Catalogs[kind].HasKey)
  const labels = {
    text: t('Language model'),
    image: t('Image model'),
    video: t('Video Model'),
  }
  const pending = isDirty || hasInput
  const changedKeys = () => categories.some((kind) => keys.current[kind]?.value)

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
      for (const input of Object.values(keys.current)) {
        if (input) input.value = ''
      }
      setHasInput(false)
      setBusy(false)
    }
  }

  function save(values: ChannelForm) {
    const replaces = categories.some(
      (kind) => config.Catalogs[kind].HasKey && keys.current[kind]?.value
    )
    const warning =
      (configured && changedURL) || replaces
        ? t(
            'Changing the URL or replacing a key clears affected model lists and mappings.'
          )
        : ''
    if (
      !window.confirm(
        [t('Confirm this operation?'), warning].filter(Boolean).join('\n')
      )
    ) {
      return
    }
    return change('channel', {
      ...values,
      ModelMapping: JSON.parse(values.ModelMapping || '{}'),
      Keys: Object.fromEntries(
        categories.map((kind) => [kind, keys.current[kind]?.value ?? ''])
      ),
    })
  }

  function sync(kind: Category) {
    if (pending || changedKeys()) {
      toast.error(t('Save your changes before fetching models.'))
      return
    }
    void change('channel/models', { Category: kind, Reason: 'Sync models' })
  }

  // Confirm the channel name before clearing the current configuration.
  function clear() {
    const prompt = t(
      'This clears the current keys, models and mappings. Enter the channel name to confirm.'
    )
    if (
      !config.Name ||
      window.prompt(`${prompt}\n${config.Name}`) !== config.Name
    ) {
      return
    }
    void change('channel/clear', { Reason: 'Clear channel' })
  }

  return (
    <form
      autoComplete='off'
      className='bg-card rounded-xl border p-5 text-sm'
      onSubmit={handleSubmit(save)}
    >
      <fieldset disabled={busy || isSubmitting} className='min-w-0 space-y-5'>
        <legend className='font-semibold'>
          {t('Channel settings')} · v{config.Revision}
        </legend>
        <div className='grid gap-3 md:grid-cols-3'>
          {(
            [
              ['Name', t('Name')],
              ['BaseURL', t('Base URL')],
              ['Remark', t('Remark')],
            ] as const
          ).map(([field, label]) => (
            <label key={field} className='grid gap-2'>
              {label}
              <Input
                {...register(field)}
                required={field !== 'Remark'}
                aria-invalid={!!errors[field]}
              />
            </label>
          ))}
        </div>
        <label className='flex items-center gap-2'>
          <input type='checkbox' {...register('Enabled')} />
          {t('Enable channel')}
        </label>
        <div className='flex flex-wrap items-center gap-2'>
          <span
            className={
              changedURL ? 'text-destructive' : 'text-muted-foreground'
            }
          >
            {changedURL && configured
              ? t('Enter new keys for the new URL. Blank keys will be removed.')
              : t('Leave blank to keep existing keys.')}
          </span>
          <Input
            type='search'
            aria-label={t('Search')}
            className='ml-auto sm:w-56'
            placeholder={t('Search')}
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') e.preventDefault()
            }}
          />
        </div>
        <div className='grid gap-3 lg:grid-cols-3'>
          {categories.map((kind) => {
            const item = config.Catalogs[kind]
            const models = (item.Models ?? []).filter((id) =>
              id.toLowerCase().includes(filter.trim().toLowerCase())
            )
            return (
              <section
                key={kind}
                className='min-w-0 space-y-3 rounded-lg border p-4'
              >
                <div className='flex flex-wrap items-center justify-between gap-2'>
                  <label htmlFor={`channel-${kind}`} className='font-semibold'>
                    {labels[kind]} · {t('API Key')}
                  </label>
                  <span className='bg-muted rounded-full px-2 py-1 text-xs'>
                    {item.HasKey ? t('Configured') : t('Not configured')}
                  </span>
                </div>
                <Input
                  id={`channel-${kind}`}
                  type='password'
                  autoComplete='new-password'
                  minLength={12}
                  maxLength={4096}
                  ref={(input) => {
                    keys.current[kind] = input
                  }}
                  onInput={() => setHasInput(changedKeys())}
                />
                <div className='flex flex-wrap items-center justify-between gap-2'>
                  <Button
                    type='button'
                    variant='outline'
                    size='sm'
                    disabled={pending || !config.Enabled || !item.HasKey}
                    onClick={() => sync(kind)}
                  >
                    {t('Fetch models')}
                  </Button>
                  <span className='text-muted-foreground text-xs'>
                    {t('{{count}} items', { count: models.length })}
                  </span>
                </div>
                <p className='text-muted-foreground text-xs'>
                  {t('Last synced')} ·{' '}
                  {item.SyncedAt
                    ? new Date(item.SyncedAt * 1000).toLocaleString()
                    : '—'}
                </p>
                {models.length ? (
                  <ul className='max-h-48 space-y-1 overflow-auto font-mono text-xs break-all'>
                    {models.map((id) => (
                      <li key={id}>{id}</li>
                    ))}
                  </ul>
                ) : (
                  <p className='text-muted-foreground text-xs'>
                    {t('No results')}
                  </p>
                )}
              </section>
            )
          })}
        </div>
        {pending && <p>{t('Save your changes before fetching models.')}</p>}
        <p className='text-muted-foreground'>
          {t(
            'Only {{model}} is synced for video. Any replacement video key must be bound to this model.',
            { model: 'doubao-seedance-2.0' }
          )}
        </p>
        <details open={errors.ModelMapping ? true : undefined}>
          <summary className='cursor-pointer'>{t('Model mapping')}</summary>
          <label className='mt-2 grid gap-2'>
            {t('Map each local alias to a synced model ID in a JSON object.')}
            <Textarea
              className='font-mono'
              {...register('ModelMapping')}
              aria-invalid={!!errors.ModelMapping}
            />
          </label>
        </details>
        <label className='grid gap-2'>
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
            disabled={!configured || pending}
            onClick={clear}
          >
            {t('Clear channel')}
          </Button>
          <Button type='submit'>{t('Save')}</Button>
        </div>
      </fieldset>
    </form>
  )
}
