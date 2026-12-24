import { zodResolver } from '@hookform/resolvers/zod'
import { useForm, useWatch } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import type { z } from 'zod'

import { Button } from '@/components/ui/button'
import { FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'

import { useOperation } from './lib/api'
import type { ReviewAction } from './lib/review'
import { siteNameSchema } from './lib/schema'

type SiteConfig = { Name: string; Managed: boolean }
type Props = { uid: number; busy: boolean; save: ReviewAction }

// 站点名称与积分活动分开保存，刷新活动版本不会丢失改名草稿。
export function SiteName({ uid, busy, save }: Props) {
  const { t } = useTranslation()
  const { data, error } = useOperation<SiteConfig>('site', uid)
  if (error) return <p role='alert'>{error.message}</p>
  if (!data) return <p role='status'>{t('Loading...')}</p>
  return <NameForm key={data.Name} config={data} busy={busy} save={save} />
}

function NameForm({
  config,
  busy,
  save,
}: Omit<Props, 'uid'> & { config: SiteConfig }) {
  const { t } = useTranslation()
  const {
    register,
    handleSubmit,
    control,
    formState: { errors },
  } = useForm<z.infer<typeof siteNameSchema>>({
    resolver: zodResolver(siteNameSchema),
    defaultValues: { Name: config.Name },
    mode: 'onChange',
  })
  const name = useWatch({ control, name: 'Name' })
  const unchanged = name.trim() === config.Name
  return (
    <form
      className='bg-card mb-5 rounded-xl border p-4 @lg:px-6 @lg:py-5'
      onSubmit={handleSubmit(({ Name }) => {
        if (!config.Managed && !busy && !unchanged) {
          save('site', { Name, Previous: config.Name })
        }
      })}
    >
      <div className='grid items-center gap-3 @lg:grid-cols-[minmax(0,1fr)_auto] @3xl:grid-cols-[auto_minmax(0,28rem)_auto] @3xl:justify-start @3xl:gap-4'>
        <FieldLabel
          htmlFor='site-name'
          className='@lg:col-span-2 @3xl:col-span-1'
        >
          {t('Site name')}
        </FieldLabel>
        <Input
          id='site-name'
          className='h-10 @lg:h-9'
          autoComplete='off'
          readOnly={config.Managed || busy}
          aria-invalid={!!errors.Name}
          aria-describedby={
            config.Managed || errors.Name ? 'site-name-info' : undefined
          }
          {...register('Name')}
        />
        {!config.Managed && (
          <Button
            type='submit'
            variant='outline'
            className='h-10 @lg:h-9'
            disabled={busy || unchanged || !!errors.Name}
          >
            {t('Ops site')}
          </Button>
        )}
      </div>
      {config.Managed ? (
        <p
          id='site-name-info'
          className='text-muted-foreground mt-2 text-sm wrap-anywhere'
        >
          {t('This name is set by CREATIVE_SITE_NAME on the server.')}
        </p>
      ) : (
        errors.Name && (
          <p
            id='site-name-info'
            role='alert'
            className='text-destructive mt-2 text-sm'
          >
            {t('Enter a site name of 1–64 characters on one line.')}
          </p>
        )
      )}
    </form>
  )
}
