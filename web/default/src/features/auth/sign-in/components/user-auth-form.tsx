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
import { useNavigate } from '@tanstack/react-router'
import {
  ArrowRight,
  Cloud,
  Loader2,
  LockKeyhole,
  Monitor,
  UserRound,
} from 'lucide-react'
import { useEffect, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import type { z } from 'zod'

import { PasswordInput } from '@/components/password-input'
import { Turnstile } from '@/components/turnstile'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { login } from '@/features/auth/api'
import { LegalConsent } from '@/features/auth/components/legal-consent'
import { loginFormSchema } from '@/features/auth/constants'
import { useAuthRedirect } from '@/features/auth/hooks/use-auth-redirect'
import { useTurnstile } from '@/features/auth/hooks/use-turnstile'
import type { AuthFormProps } from '@/features/auth/types'
import { useStatus } from '@/hooks/use-status'
import { cn } from '@/lib/utils'

/** 展示已开放的登录方式，按账号类型隔离自动填充并执行原有校验。 */
export function UserAuthForm({
  className,
  redirectTo,
  local,
  ...props
}: AuthFormProps & { local: boolean }) {
  const { t } = useTranslation()
  const [isLoading, setIsLoading] = useState(false)
  const [agreedToLegal, setAgreedToLegal] = useState(false)
  const legalConsentErrorMessage = t('Please agree to the legal terms first')

  const navigate = useNavigate()
  const { status, loading } = useStatus()
  const upstreamEnabled = status?.password_login !== false
  const localEnabled = status?.local_login_enabled === true
  const passwordLoginEnabled = local ? localEnabled : upstreamEnabled
  const methods = [
    { local: false, label: t('Upstream account'), enabled: upstreamEnabled },
    { local: true, label: t('Local account'), enabled: localEnabled },
  ]
  const section = local ? 'section-local' : 'section-upstream'
  const {
    isTurnstileEnabled,
    turnstileSiteKey,
    turnstileToken,
    setTurnstileToken,
    validateTurnstile,
    challenge,
    clearToken,
    renewChallenge,
  } = useTurnstile()
  const { handleLoginSuccess } = useAuthRedirect()

  const hasUserAgreement = Boolean(status?.user_agreement_enabled)
  const hasPrivacyPolicy = Boolean(status?.privacy_policy_enabled)
  const requiresLegalConsent = hasUserAgreement || hasPrivacyPolicy

  useEffect(() => {
    setAgreedToLegal(!requiresLegalConsent)
  }, [requiresLegalConsent])

  const form = useForm<z.infer<typeof loginFormSchema>>({
    resolver: zodResolver(loginFormSchema),
    defaultValues: {
      username: '',
      password: '',
    },
  })

  async function onSubmit(data: z.infer<typeof loginFormSchema>) {
    if (!passwordLoginEnabled || isLoading) return
    if (requiresLegalConsent && !agreedToLegal) {
      toast.error(legalConsentErrorMessage)
      return
    }

    if (!validateTurnstile()) return

    setIsLoading(true)
    try {
      const res = await login({
        provider: local ? 'local' : undefined,
        username: local ? data.username.trim() : data.username,
        password: data.password,
        turnstile: turnstileToken,
      })

      if (res.success) {
        await handleLoginSuccess(res.data ?? null, redirectTo)
        toast.success(t('Welcome back!'))
      } else {
        renewChallenge()
      }
    } catch {
      renewChallenge()
      // Errors are handled by global interceptor
    } finally {
      setIsLoading(false)
    }
  }

  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit(onSubmit)}
        className={cn('grid min-w-0 gap-5', className)}
        {...props}
      >
        {(localEnabled || local) && (
          <fieldset className='pl-auth__methods' disabled={isLoading}>
            <legend className='sr-only'>{t('Sign in')}</legend>
            {methods.map((method) => (
              <label key={String(method.local)}>
                <input
                  type='radio'
                  name='provider'
                  className='sr-only'
                  checked={local === method.local}
                  disabled={!method.enabled}
                  onChange={async (event) => {
                    const keyboard =
                      event.currentTarget.matches(':focus-visible')
                    await navigate({
                      to: '/sign-in',
                      replace: true,
                      search: {
                        redirect: redirectTo,
                        provider: method.local ? 'local' : undefined,
                      },
                    })
                    // 换号时表单会重建，方向键用户仍应能继续在单选组内操作。
                    if (keyboard) {
                      requestAnimationFrame(() => {
                        document
                          .querySelector<HTMLInputElement>(
                            '.pl-auth__methods input:checked'
                          )
                          ?.focus({ preventScroll: true })
                      })
                    }
                  }}
                />
                <span>
                  {method.local ? (
                    <Monitor aria-hidden className='size-4 shrink-0' />
                  ) : (
                    <Cloud aria-hidden className='size-4 shrink-0' />
                  )}
                  {method.label}
                </span>
              </label>
            ))}
          </fieldset>
        )}

        {!passwordLoginEnabled && (
          <p className='text-muted-foreground text-sm' role='status'>
            {loading
              ? t('Loading...')
              : t('This sign-in method is currently unavailable.')}
          </p>
        )}
        {passwordLoginEnabled && (
          <>
            <FormField
              control={form.control}
              name='username'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t('Username')}</FormLabel>
                  <div className='pl-auth__field'>
                    <UserRound
                      className='pointer-events-none absolute start-4 top-1/2 z-10 size-[18px] -translate-y-1/2'
                      aria-hidden
                    />
                    <FormControl>
                      <Input
                        autoComplete={`${section} username`}
                        autoCapitalize='none'
                        spellCheck={false}
                        placeholder={t('Enter your username')}
                        {...field}
                      />
                    </FormControl>
                  </div>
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
                  <div className='pl-auth__field'>
                    <LockKeyhole
                      className='pointer-events-none absolute start-4 top-1/2 z-10 size-[18px] -translate-y-1/2'
                      aria-hidden
                    />
                    <FormControl>
                      <PasswordInput
                        autoComplete={`${section} current-password`}
                        placeholder={t('Enter password')}
                        {...field}
                      />
                    </FormControl>
                  </div>
                  <FormMessage />
                </FormItem>
              )}
            />

            {isTurnstileEnabled && (
              <div className='mt-2'>
                <Turnstile
                  key={challenge}
                  siteKey={turnstileSiteKey}
                  onExpire={clearToken}
                  onVerify={setTurnstileToken}
                />
              </div>
            )}
          </>
        )}

        <LegalConsent
          status={status}
          checked={agreedToLegal}
          onCheckedChange={setAgreedToLegal}
          className='border-0 bg-transparent p-0'
        />
        {passwordLoginEnabled && (
          <Button
            type='submit'
            className='pl-auth__primary group mt-1'
            disabled={isLoading || (requiresLegalConsent && !agreedToLegal)}
            aria-busy={isLoading}
          >
            {t('Sign in')}
            {isLoading ? (
              <Loader2 aria-hidden className='animate-spin' />
            ) : (
              <ArrowRight
                aria-hidden
                className='size-[18px] motion-safe:transition-transform motion-safe:group-hover:translate-x-1 rtl:rotate-180'
              />
            )}
          </Button>
        )}
      </form>
    </Form>
  )
}
