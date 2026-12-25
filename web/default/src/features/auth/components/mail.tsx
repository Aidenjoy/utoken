import { useMutation, useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowRight, Copy } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { getUserAgreement } from '@/features/legal/api'
import { api } from '@/lib/api'
import { isHttpUrl } from '@/lib/content-format'

import { AuthLayout } from '../auth-layout'
import { useMail } from '../hooks/use-mail'
import { isValidEmail } from '../lib/validation'

// 重置只在用户确认时触发。临时新密码仅保留在本页，复制失败时仍可手动复制。
export function PasswordRecovery(props: {
  email?: string
  token?: string
  reset: boolean
  redirect?: string
  register: boolean
}) {
  const { t } = useTranslation()
  const [email, setEmail] = useState(props.email ?? '')
  const [password, setPassword] = useState('')
  const mail = useMail('reset')
  const invalid = !isValidEmail(email) || !props.token
  async function copy(value: string) {
    try {
      await navigator.clipboard.writeText(value)
      toast.success(t('Copied'))
    } catch {
      toast.info(t('Select the new password to copy it manually.'))
    }
  }
  const reset = useMutation({
    mutationFn: async () => {
      const { data } = await api.post('/api/user/reset', {
        email,
        token: props.token,
      })
      if (!data.success || !data.data?.password) throw new Error(data.message)
      setPassword(data.data.password)
      toast.success(t('Your password has been reset.'))
      await copy(data.data.password)
    },
    retry: false,
    gcTime: 0,
  })
  let description = t(
    'Enter your registered email to receive a password reset link.'
  )
  if (props.reset) {
    description = password
      ? t('Your password has been reset.')
      : t('Confirm your request to generate a new password.')
  }
  return (
    <AuthLayout>
      <h1 className='pl-auth__title'>
        {props.reset ? t('Reset password') : t('Forgot password')}
      </h1>
      <p className='pl-auth__lead'>{description}</p>
      <form
        className='grid gap-4'
        onSubmit={(e) => {
          e.preventDefault()
          if (props.reset) {
            if (!invalid && !password && !reset.isPending) reset.mutate()
          } else if (!mail.busy && isValidEmail(email)) mail.send(email)
        }}
      >
        <label data-slot='form-item' className='grid gap-2 text-sm'>
          {t('Email')}
          <Input
            type='email'
            autoComplete='email'
            required
            readOnly={props.reset}
            placeholder='name@example.com'
            value={email}
            onChange={(e) => setEmail(e.target.value)}
          />
        </label>
        {props.reset && invalid && (
          <p role='alert' className='text-destructive text-sm'>
            {t('Invalid reset link. Request a new password reset.')}
          </p>
        )}
        {password && (
          <div data-slot='form-item' className='grid gap-2 text-sm'>
            <label htmlFor='new-password'>{t('New password')}</label>
            <div className='flex items-center gap-2'>
              <Input id='new-password' readOnly value={password} />
              <Button
                type='button'
                variant='ghost'
                aria-label={t('Copy')}
                onClick={() => void copy(password)}
              >
                <Copy aria-hidden />
              </Button>
            </div>
          </div>
        )}
        {!props.reset && (
          <Button
            type='submit'
            className='pl-auth__primary'
            disabled={mail.busy || !isValidEmail(email)}
          >
            {mail.remaining ? `${mail.remaining}s` : t('Send reset email')}
            <ArrowRight aria-hidden />
          </Button>
        )}
        {props.reset && !password && (
          <Button
            type='submit'
            className='pl-auth__primary'
            disabled={invalid || reset.isPending}
          >
            {t('Confirm password reset')}
          </Button>
        )}
        <Link
          to='/sign-in'
          search={{ redirect: props.redirect }}
          className={
            password
              ? 'pl-auth__primary'
              : 'text-primary text-center text-sm underline'
          }
        >
          {t('Back to sign in')}
        </Link>
        {!props.reset && props.register && (
          <Link
            to='/sign-up'
            search={{ redirect: props.redirect }}
            className='text-primary text-center text-sm underline'
          >
            {t('Sign up')}
          </Link>
        )}
      </form>
    </AuthLayout>
  )
}

// 声明取自当前站点的协议配置，保持与独立协议页面相同的正文来源。
export function Agreement(props: {
  checked: boolean
  onChange: (value: boolean) => void
  privacy: boolean
}) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const query = useQuery({
    queryKey: ['user-agreement'],
    queryFn: getUserAgreement,
    enabled: open,
    retry: false,
  })
  const raw = query.data?.data?.trim()
  return (
    <div className='flex items-start gap-2 text-sm leading-5'>
      <Checkbox
        className='mt-0.5'
        id='signup-agreement'
        checked={props.checked}
        onCheckedChange={(v) => props.onChange(v === true)}
      />
      <span>
        <label htmlFor='signup-agreement'>
          {t('I have read and agree to the')}
        </label>{' '}
        <button
          type='button'
          className='text-primary cursor-pointer underline'
          onClick={() => setOpen(true)}
        >
          {t('Data use and disclaimer')}
        </button>
        {props.privacy && (
          <>
            {' '}
            ·{' '}
            <a
              href='/privacy-policy'
              target='_blank'
              rel='noopener noreferrer'
              className='text-primary underline'
            >
              {t('Privacy Policy')}
            </a>
          </>
        )}
      </span>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle>{t('Data use and disclaimer')}</DialogTitle>
          </DialogHeader>
          <div className='max-h-[56dvh] overflow-y-auto text-sm leading-relaxed wrap-anywhere whitespace-pre-wrap'>
            {query.isLoading && t('Loading...')}
            {raw && isHttpUrl(raw) && (
              <a
                href={raw}
                className='underline'
                target='_blank'
                rel='noopener noreferrer'
              >
                {t('User Agreement')}
              </a>
            )}
            {raw && !isHttpUrl(raw) && raw}
            {!raw &&
              !query.isLoading &&
              t('The administrator has not configured a user agreement yet.')}
          </div>
          <DialogFooter>
            <Button variant='outline' onClick={() => setOpen(false)}>
              {t('Close')}
            </Button>
            <Button
              disabled={!raw}
              onClick={() => {
                props.onChange(true)
                setOpen(false)
              }}
            >
              {t('Agree')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  )
}
