import { type ComponentProps, type ReactNode, useId } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'

// 对齐输入、错误及单位，确保键盘焦点可读。
export function Field({
  label,
  error,
  ...props
}: ComponentProps<'input'> & { label: string; error?: string }) {
  const id = useId()
  return (
    <div className='min-w-0 space-y-1.5 wrap-anywhere'>
      <label htmlFor={id} className='block text-sm font-medium'>
        {label}
      </label>
      <Input
        id={id}
        className='read-only:bg-muted/60 h-9 tabular-nums max-sm:h-11'
        aria-invalid={!!error}
        aria-describedby={error ? `${id}-error` : undefined}
        {...props}
      />
      {error && (
        <p role='alert' id={`${id}-error`} className='text-destructive text-xs'>
          {error}
        </p>
      )}
    </div>
  )
}

// 表单内容区可独立滚动，保留窄屏的标题和操作区。
export function EditorDialog(props: {
  title: string
  children: ReactNode
  close: () => void
  onSubmit: ComponentProps<'form'>['onSubmit']
}) {
  const { t } = useTranslation()
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) props.close()
      }}
    >
      <DialogContent
        className='flex max-h-[calc(100dvh-2rem)] min-w-0 flex-col gap-0 p-0 [--radius:0.625rem] sm:max-w-[min(52rem,calc(100%-2rem))]'
        aria-describedby={undefined}
      >
        <DialogHeader className='shrink-0 border-b px-4 py-4 pe-12 sm:ps-5'>
          <DialogTitle className='leading-5 font-semibold wrap-anywhere'>
            {props.title}
          </DialogTitle>
        </DialogHeader>
        <form
          onSubmit={props.onSubmit}
          noValidate
          className='flex min-h-0 min-w-0 flex-col'
        >
          <div className='min-h-0 scroll-py-5 space-y-5 overflow-y-auto overscroll-contain p-4 wrap-anywhere sm:p-5'>
            {props.children}
          </div>
          <DialogFooter className='mx-0 mb-0 shrink-0 flex-row flex-wrap justify-end px-4 py-3 sm:px-5'>
            <Button
              size='lg'
              className='max-sm:min-h-11'
              type='button'
              variant='outline'
              onClick={props.close}
            >
              {t('Cancel')}
            </Button>
            <Button size='lg' className='max-sm:min-h-11' type='submit'>
              {t('Save changes')}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
