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
import { Link } from '@tanstack/react-router'
import { ArrowRight, Loader2, LockKeyhole, UserRound } from 'lucide-react'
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

/** 校验本站登录表单，成功后返回 redirectTo 指定的页面。 */
export function UserAuthForm({
  className,
  redirectTo,
  ...props
}: AuthFormProps) {
  const { t } = useTranslation()
  const [isLoading, setIsLoading] = useState(false)
  const [agreedToLegal, setAgreedToLegal] = useState(false)
  const legalConsentErrorMessage = t('Please agree to the legal terms first')

  const { status, loading } = useStatus()
  const passwordLoginEnabled =
    status?.password_login === true && status.local_login_enabled !== false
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

  /** 校验协议与验证码后提交本站账号密码。 */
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
        username: data.username.trim(),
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
                  <FormLabel>{t('Username or email')}</FormLabel>
                  <div className='pl-auth__field'>
                    <UserRound
                      className='pointer-events-none absolute start-4 top-1/2 z-10 size-[18px] -translate-y-1/2'
                      aria-hidden
                    />
                    <FormControl>
                      <Input
                        autoComplete='section-local username'
                        autoCapitalize='none'
                        spellCheck={false}
                        placeholder={t('Username or email')}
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
                  <div className='flex items-center justify-between'>
                    <FormLabel>{t('Password')}</FormLabel>
                    <Link
                      className='text-primary text-xs underline'
                      to='/sign-in'
                      search={{ redirect: redirectTo, forgot: true }}
                    >
                      {t('Forgot password?')}
                    </Link>
                  </div>
                  <div className='pl-auth__field'>
                    <LockKeyhole
                      className='pointer-events-none absolute start-4 top-1/2 z-10 size-[18px] -translate-y-1/2'
                      aria-hidden
                    />
                    <FormControl>
                      <PasswordInput
                        autoComplete='section-local current-password'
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
            className='pl-auth__primary pl-auth__account-submit group mt-1'
            disabled={
              !form.watch('username').trim() ||
              !form.watch('password') ||
              isLoading ||
              (requiresLegalConsent && !agreedToLegal)
            }
            aria-busy={isLoading}
          >
            {isLoading ? (
              <Loader2 aria-hidden className='animate-spin' />
            ) : (
              <ArrowRight
                aria-hidden
                className='size-[18px] motion-safe:transition-transform motion-safe:group-hover:translate-x-1 rtl:rotate-180'
              />
            )}
            {t('Sign in')}
          </Button>
        )}
      </form>
    </Form>
  )
}
