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
import { useNavigate, useSearch } from '@tanstack/react-router'
import { Loader2 } from 'lucide-react'
import { useState } from 'react'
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
import { register } from '@/features/auth/api'
import { registerFormSchema } from '@/features/auth/constants'
import { useAuthRedirect } from '@/features/auth/hooks/use-auth-redirect'
import { useTurnstile } from '@/features/auth/hooks/use-turnstile'
import type { AuthFormProps } from '@/features/auth/types'
import { useLegalDocument } from '@/features/legal/api'
import { useStatus } from '@/hooks/use-status'
import { cn } from '@/lib/utils'

import { useMail } from '../../hooks/use-mail'
import { isValidEmail } from '../../lib/validation'
import { RegistrationConsent } from './registration-consent'

/** 提交本地注册并复用登录回跳，保留原有协议和验证要求。 */
export function SignUpForm({ className, redirectTo, ...props }: AuthFormProps) {
  const { t } = useTranslation()
  const [isLoading, setIsLoading] = useState(false)
  const [accepted, setAccepted] = useState<{
    agreement: string
    privacy: string
  } | null>(null)
  const legalConsentErrorMessage = t('Please agree to the legal terms first')

  const { status, isPlaceholderData } = useStatus()
  const { invite } = useSearch({ from: '/(auth)/sign-up' })
  const navigate = useNavigate()
  const verified = status?.email_verification === true
  const [email, updateEmail] = useState('')
  const [code, updateCode] = useState('')
  const [invitation, updateInvite] = useState(invite ?? '')
  const mail = useMail('register')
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

  const form = useForm<z.infer<typeof registerFormSchema>>({
    resolver: zodResolver(registerFormSchema),
    defaultValues: {
      username: '',
      password: '',
      confirmPassword: '',
    },
  })

  const agreement = useLegalDocument(
    'user-agreement',
    verified || Boolean(status?.user_agreement_enabled)
  )
  const privacy = useLegalDocument(
    'privacy-policy',
    Boolean(status?.privacy_policy_enabled)
  )
  const requiresLegalConsent = agreement.enabled || privacy.enabled
  // 同意只对当前两份正文有效，内容变更后必须重新确认。
  const ready =
    (!agreement.enabled || !!agreement.content) &&
    (!privacy.enabled || !!privacy.content)
  const agreedToLegal =
    ready &&
    accepted?.agreement === agreement.content &&
    accepted.privacy === privacy.content
  const turnstileReady = !isTurnstileEnabled || Boolean(turnstileToken)

  /** 提交前复核当前正文及勾选状态，沿用两种邮箱验证模式的回跳逻辑。 */
  async function onSubmit(data: z.infer<typeof registerFormSchema>) {
    if (isLoading || isPlaceholderData) return
    if (requiresLegalConsent && !agreedToLegal) {
      toast.error(legalConsentErrorMessage)
      return
    }

    if (
      verified &&
      (!isValidEmail(email) ||
        !/^\d{6}$/.test(code) ||
        [...data.password].length > 20)
    ) {
      toast.error(
        t(
          'Enter a valid email, six-digit code and password of 8–20 characters.'
        )
      )
      return
    }
    if (!validateTurnstile()) return

    setIsLoading(true)
    try {
      const res = await register({
        username: data.username,
        agreement: requiresLegalConsent ? agreedToLegal : undefined,
        ...(verified && {
          email: email.trim(),
          code,
          invite_code: invitation.trim(),
        }),
        password: data.password,
        turnstile: turnstileToken,
      })

      if (res?.success) {
        if (verified) {
          toast.success(t('Account created! Please sign in.'))
          await navigate({
            to: '/sign-in',
            search: { redirect: redirectTo },
            replace: true,
          })
          return
        }
        // 关闭邮箱验证时，兼容旧部署注册后直接登录。
        await handleLoginSuccess(res.data, redirectTo)
        toast.success(t('Account created!'))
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
        <FormField
          control={form.control}
          name='username'
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t('Username')}</FormLabel>
              <FormControl>
                <Input
                  autoComplete='section-local username'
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
                  autoComplete='section-local new-password'
                  placeholder={
                    verified
                      ? t('8–20 characters')
                      : t('Enter password (at least 8 characters)')
                  }
                  {...field}
                />
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />

        <FormField
          control={form.control}
          name='confirmPassword'
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t('Confirm password')}</FormLabel>
              <FormControl>
                <PasswordInput
                  autoComplete='section-local new-password'
                  placeholder={t('Confirm password')}
                  {...field}
                />
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />

        {verified && (
          <>
            <label data-slot='form-item' className='grid gap-2 text-sm'>
              {t('Email')}
              <Input
                required
                type='email'
                autoComplete='email'
                placeholder='name@example.com'
                value={email}
                onChange={(e) => updateEmail(e.target.value)}
              />
            </label>
            <div data-slot='form-item' className='grid gap-2 text-sm'>
              <label htmlFor='registration-code'>
                {t('Verification code')}
              </label>
              <div className='grid grid-cols-[minmax(0,1fr)_auto] gap-2'>
                <Input
                  id='registration-code'
                  inputMode='numeric'
                  placeholder={t('Verification code')}
                  autoComplete='one-time-code'
                  maxLength={6}
                  required
                  value={code}
                  onChange={(e) => updateCode(e.target.value)}
                />
                <Button
                  type='button'
                  className='pl-auth__send-code'
                  variant='outline'
                  disabled={mail.busy || !isValidEmail(email)}
                  onClick={() => mail.send(email)}
                >
                  {mail.remaining ? `${mail.remaining}s` : t('Send code')}
                </Button>
              </div>
            </div>
            <label data-slot='form-item' className='grid gap-2 text-sm'>
              {t('Invitation code (optional)')}
              <Input
                value={invitation}
                placeholder={t('Invitation code')}
                maxLength={128}
                onChange={(e) => updateInvite(e.target.value)}
              />
            </label>
          </>
        )}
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

        {requiresLegalConsent && (
          <RegistrationConsent
            agreement={agreement}
            privacy={privacy}
            ready={ready}
            checked={agreedToLegal}
            onChange={(checked) =>
              setAccepted(
                checked && ready
                  ? { agreement: agreement.content, privacy: privacy.content }
                  : null
              )
            }
          />
        )}

        <Button
          type='submit'
          className='pl-auth__primary pl-auth__account-submit mt-2'
          disabled={
            isLoading ||
            isPlaceholderData ||
            (verified &&
              (!isValidEmail(email) ||
                !/^\d{6}$/.test(code) ||
                !form.watch('username') ||
                !form.watch('password') ||
                !form.watch('confirmPassword'))) ||
            (requiresLegalConsent && !agreedToLegal) ||
            !turnstileReady
          }
        >
          {isLoading ? <Loader2 className='h-4 w-4 animate-spin' /> : null}
          {t('Create account')}
        </Button>
      </form>
    </Form>
  )
}
