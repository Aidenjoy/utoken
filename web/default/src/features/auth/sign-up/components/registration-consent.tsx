import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { RichContent } from '@/components/rich-content'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import type { LegalDocumentKey, useLegalDocument } from '@/features/legal/api'
import { isHttpUrl, isLikelyHtml } from '@/lib/content-format'

type RegistrationConsentProps = {
  agreement: ReturnType<typeof useLegalDocument>
  privacy: ReturnType<typeof useLegalDocument>
  ready: boolean
  checked: boolean
  onChange: (checked: boolean) => void
}

/** 注册时可就地阅读两份文档。外层勾选和弹窗确认使用同一条件，只重试缺失的正文。 */
export function RegistrationConsent(props: RegistrationConsentProps) {
  const { t } = useTranslation()
  const [open, setOpen] = useState<LegalDocumentKey | null>(null)
  const documents = [
    { key: 'user-agreement', title: t('User Agreement'), ...props.agreement },
    { key: 'privacy-policy', title: t('Privacy Policy'), ...props.privacy },
  ] as const
  const enabled = documents.filter((item) => item.enabled)
  const current = enabled.find((item) => item.key === open)
  const pending = enabled.filter((item) => !item.content)
  const feedback = pending.map((item) => (
    <div
      key={item.key}
      role='status'
      className='flex flex-wrap items-center gap-2 text-sm'
    >
      <span>
        {item.title} · {item.loading ? t('Loading...') : t('Request failed')}
      </span>
      {!item.loading && (
        <Button
          type='button'
          size='sm'
          variant='outline'
          onClick={() => void item.retry()}
        >
          {t('Retry')}
        </Button>
      )}
    </div>
  ))

  return (
    <div className='grid gap-2 text-sm leading-5'>
      <div className='flex items-start gap-2'>
        <Checkbox
          className='mt-0.5'
          id='signup-agreement'
          checked={props.checked}
          disabled={!props.ready}
          onCheckedChange={(value) => props.onChange(value === true)}
          aria-labelledby='signup-terms'
        />
        <span id='signup-terms'>
          <label htmlFor='signup-agreement'>
            {t('I have read and agree to the')}
          </label>{' '}
          {enabled.map((item, index) => (
            <span key={item.key}>
              {index > 0 && ` ${t('and')} `}
              <button
                type='button'
                aria-haspopup='dialog'
                className='text-primary underline underline-offset-4'
                onClick={() => setOpen(item.key)}
              >
                {item.title}
              </button>
            </span>
          ))}
        </span>
      </div>
      {feedback}
      <Dialog
        open={!!current}
        onOpenChange={(next) => {
          if (!next) setOpen(null)
        }}
      >
        <DialogContent
          className='max-h-[90dvh] grid-rows-[auto_minmax(0,1fr)_auto] sm:max-w-2xl'
          aria-describedby={undefined}
        >
          <DialogHeader className='pe-8'>
            <DialogTitle className='leading-snug'>{current?.title}</DialogTitle>
          </DialogHeader>
          <div
            tabIndex={0}
            role='region'
            aria-label={current?.title}
            className='focus-visible:outline-ring min-w-0 overflow-y-auto overscroll-contain pe-2 wrap-anywhere focus-visible:outline-2 focus-visible:outline-offset-4'
          >
            {feedback}
            {current?.content &&
              (isHttpUrl(current.content) ? (
                <a
                  href={current.content}
                  target='_blank'
                  rel='noopener noreferrer'
                  className='underline'
                >
                  {t('View document')}
                </a>
              ) : (
                <RichContent
                  content={current.content}
                  mode={isLikelyHtml(current.content) ? 'html' : 'markdown'}
                  htmlVariant='isolated'
                  className='[&_h2]:text-lg [&_p]:leading-6'
                />
              ))}
          </div>
          <DialogFooter className='flex-row flex-wrap items-center justify-end'>
            <span className='text-muted-foreground me-auto basis-full text-xs leading-5 sm:flex-1'>
              {t('I have read and agree to the')}{' '}
              {enabled.map((item, index) => (
                <span key={item.key}>
                  {index > 0 && ` ${t('and')} `}
                  <a
                    href={`/${item.key}`}
                    target='_blank'
                    rel='noopener noreferrer'
                    className='underline underline-offset-2'
                  >
                    {item.title}
                  </a>
                </span>
              ))}
            </span>
            <Button
              type='button'
              variant='outline'
              onClick={() => setOpen(null)}
            >
              {t('Close')}
            </Button>
            <Button
              type='button'
              disabled={!props.ready}
              onClick={() => {
                props.onChange(true)
                setOpen(null)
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
