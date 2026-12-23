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
    <div className='min-w-0 space-y-1.5'>
      <label htmlFor={id} className='block text-sm font-medium'>
        {label}
      </label>
      <Input
        id={id}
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
        className='min-w-0 sm:max-w-3xl'
        aria-describedby={undefined}
      >
        <DialogHeader>
          <DialogTitle>{props.title}</DialogTitle>
        </DialogHeader>
        <form onSubmit={props.onSubmit} noValidate className='min-w-0'>
          <div className='-mx-4 max-h-[calc(100dvh-11rem)] space-y-4 overflow-y-auto px-4 pt-1 pb-5'>
            {props.children}
          </div>
          <DialogFooter className='flex-row justify-end'>
            <Button type='button' variant='outline' onClick={props.close}>
              {t('Cancel')}
            </Button>
            <Button type='submit'>{t('Save changes')}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
