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
import { useNavigate, useRouter } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

import { getHttpStatus } from './http-status'

type GeneralErrorProps = React.HTMLAttributes<HTMLDivElement> & {
  minimal?: boolean
  error?: unknown
  chunkLoadFailed?: boolean
}

/** 对限流和分包加载失败提供原页重试，分包错误不推测 HTTP 状态。 */
export function GeneralError({
  className,
  minimal = false,
  error,
  chunkLoadFailed = false,
}: GeneralErrorProps) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { history } = useRouter()
  const status = getHttpStatus(error)
  const isRateLimited = status === 429
  const canRetry = isRateLimited || chunkLoadFailed
  let title = `${t('Oops! Something went wrong')} ${`:')`}`
  if (chunkLoadFailed) title = t('Could not load this page.')
  if (isRateLimited) title = t('Too many requests')
  const description = canRetry
    ? t('Please wait a moment before trying again.')
    : t('Please try again later.')

  return (
    <div className={cn('h-svh w-full', className)}>
      <div className='m-auto flex h-full w-full flex-col items-center justify-center gap-3 px-6 text-center'>
        {!minimal && !chunkLoadFailed && (
          <span
            aria-hidden='true'
            className='text-muted-foreground/25 text-[6.5rem] leading-none font-bold tracking-tight select-none'
          >
            {status ?? 500}
          </span>
        )}
        <h1 className='text-lg font-semibold'>{title}</h1>
        <p className='text-muted-foreground max-w-md text-sm leading-relaxed'>
          {t('We apologize for the inconvenience.')} {description}
        </p>
        {!minimal && (
          <div className='mt-4 flex flex-wrap justify-center gap-3'>
            <Button variant='outline' onClick={() => history.go(-1)}>
              {t('Go Back')}
            </Button>
            {canRetry ? (
              <Button onClick={() => window.location.reload()}>
                {t('Retry')}
              </Button>
            ) : (
              <Button onClick={() => navigate({ to: '/' })}>
                {t('Back to Home')}
              </Button>
            )}
          </div>
        )}
      </div>
    </div>
  )
}
