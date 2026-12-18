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
import { Loader2, LogIn } from 'lucide-react'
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
        className={cn('grid gap-4', className)}
        {...props}
      >
        {(localEnabled || local) && (
          <fieldset
            className='bg-muted grid grid-cols-2 gap-1 rounded-lg p-1'
            disabled={isLoading}
          >
            <legend className='sr-only'>{t('Sign in')}</legend>
            {methods.map((method) => (
              <label key={String(method.local)}>
                <input
                  type='radio'
                  name='provider'
                  className='peer sr-only'
                  checked={local === method.local}
                  disabled={!method.enabled}
                  onChange={() =>
                    navigate({
                      to: '/sign-in',
                      replace: true,
                      search: {
                        redirect: redirectTo,
                        provider: method.local ? 'local' : undefined,
                      },
                    })
                  }
                />
                <span className='text-muted-foreground peer-checked:bg-background peer-checked:text-foreground peer-focus-visible:ring-ring block cursor-pointer rounded-md px-2 py-1.5 text-center text-sm font-medium peer-checked:shadow-xs peer-focus-visible:ring-2 peer-disabled:cursor-not-allowed peer-disabled:opacity-50'>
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
                  <FormControl>
                    <Input
                      autoComplete={`${section} username`}
                      placeholder={t('Enter your username')}
                      {...field}
                    />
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
                    <PasswordInput
                      autoComplete={`${section} current-password`}
                      placeholder={t('Enter password')}
                      {...field}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

            <Button
              type='submit'
              className='mt-2 w-full justify-center gap-2'
              disabled={isLoading || (requiresLegalConsent && !agreedToLegal)}
            >
              {isLoading ? <Loader2 className='animate-spin' /> : <LogIn />}
              {t('Sign in')}
            </Button>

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
          className='mt-1'
        />
      </form>
    </Form>
  )
}
