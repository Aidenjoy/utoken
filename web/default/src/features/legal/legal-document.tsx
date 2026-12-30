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
import { Link } from '@tanstack/react-router'
import { FileWarning } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { PublicLayout } from '@/components/layout'
import { RichContent } from '@/components/rich-content'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { isHttpUrl, isLikelyHtml } from '@/lib/content-format'

import { type LegalDocumentKey, useLegalDocument } from './api'

type LegalDocumentProps = {
  title: string
  queryKey: LegalDocumentKey
}

/** 公开文档支持 Markdown、隔离 HTML 和站外链接，异常时原页重试。 */
export function LegalDocument({ title, queryKey }: LegalDocumentProps) {
  const { t } = useTranslation()
  const { content: rawContent, loading, retry } = useLegalDocument(queryKey)

  if (loading && !rawContent) {
    return (
      <PublicLayout>
        <div className='mx-auto flex max-w-4xl flex-col gap-4 py-12'>
          <Skeleton className='h-8 w-[45%]' />
          <Skeleton className='h-4 w-full' />
          <Skeleton className='h-4 w-[90%]' />
          <Skeleton className='h-4 w-[80%]' />
        </div>
      </PublicLayout>
    )
  }

  if (!rawContent) {
    return (
      <PublicLayout>
        <div className='mx-auto max-w-2xl space-y-6 py-12'>
          <Card className='border-dashed'>
            <CardHeader className='flex flex-row items-center gap-4'>
              <div className='bg-muted rounded-lg p-2'>
                <FileWarning className='text-muted-foreground h-5 w-5' />
              </div>
              <div className='space-y-1'>
                <CardTitle className='text-lg font-semibold'>{title}</CardTitle>
                <p role='alert' className='text-muted-foreground text-sm'>
                  {t('Could not load this page.')}
                </p>
                <Button size='sm' onClick={() => void retry()}>
                  {t('Retry')}
                </Button>
              </div>
            </CardHeader>
          </Card>

          <LicenseLink />
        </div>
      </PublicLayout>
    )
  }

  if (isHttpUrl(rawContent)) {
    return (
      <PublicLayout>
        <div className='mx-auto max-w-2xl space-y-6 py-12'>
          <Card>
            <CardHeader>
              <CardTitle>{title}</CardTitle>
            </CardHeader>
            <CardContent className='space-y-4'>
              <p className='text-muted-foreground text-sm'>
                {t(
                  'The administrator configured an external link for this document.'
                )}
              </p>
              <Button
                render={
                  <a
                    href={rawContent}
                    target='_blank'
                    rel='noopener noreferrer'
                  />
                }
              >
                {t('View document')}
              </Button>
            </CardContent>
          </Card>

          <LicenseLink />
        </div>
      </PublicLayout>
    )
  }

  const contentIsHtml = isLikelyHtml(rawContent)
  return (
    <PublicLayout showMainContainer={!contentIsHtml}>
      {contentIsHtml ? (
        <>
          <RichContent
            mode='html'
            htmlVariant='isolated'
            content={rawContent}
            className='pt-14'
          />
          <div className='mx-auto max-w-4xl px-4 pb-10'>
            <LicenseLink />
          </div>
        </>
      ) : (
        <div className='mx-auto max-w-3xl space-y-6 py-5 sm:py-10'>
          <div className='space-y-2'>
            <h1 className='text-3xl font-semibold tracking-tight'>{title}</h1>
          </div>

          <RichContent
            mode='markdown'
            content={rawContent}
            className='prose-neutral dark:prose-invert max-w-none text-base wrap-anywhere [&_h2]:mt-9 [&_li]:my-2 [&_li]:leading-7 [&_p]:my-3 [&_p]:leading-7'
          />

          <LicenseLink />
        </div>
      )}
    </PublicLayout>
  )
}

/** 所有协议页均提供公开的开源声明入口。 */
function LicenseLink() {
  const { t } = useTranslation()
  return (
    <Link
      to='/about'
      className='text-muted-foreground hover:text-primary text-sm underline underline-offset-4'
    >
      {t('Open source licenses')}
    </Link>
  )
}
