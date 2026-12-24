import { ArrowRight, LoaderCircle } from 'lucide-react'
import { type FormEvent, type ReactNode, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { formatCanvasYuan } from '@/lib/canvas-money'

export type OperationRow = {
  label: string
  value: ReactNode
  before?: ReactNode
  currency?: 'CNY'
}
type ReviewField = {
  name: string
  label: string
  placeholder?: string
  type?: 'text' | 'number' | 'textarea'
  required?: boolean
  min?: number
  max?: number
  match?: string
  pattern?: string
  patternMessage?: string
}
export type ReviewOptions = {
  title: string
  description?: string
  confirmLabel: string
  destructive?: boolean
  rows?: OperationRow[]
  fields?: ReviewField[]
  children?: ReactNode
}

// 审批以原始输入比较差异，默认展示分位。需要查看更细的定价时可悬停或返回表单。
function reviewValue(value: ReactNode, currency?: 'CNY') {
  if (
    currency !== 'CNY' ||
    typeof value !== 'string' ||
    !/^\d+(?:\.\d+)?$/.test(value)
  ) {
    return value
  }
  return <span title={value}>{formatCanvasYuan(value)}</span>
}

// 只展示调用方筛选的业务信息。长名称、数字和多行规则在当前行内折行。
export function OperationRows({ rows }: { rows: OperationRow[] }) {
  const { t } = useTranslation()
  return (
    <dl className='@container/changes divide-y border-y text-sm'>
      {rows.map(({ label, value, before, currency }) => {
        const changed = before !== undefined && before !== value
        return (
          <div
            key={label}
            className='grid grid-cols-[minmax(0,35%)_minmax(0,1fr)] items-baseline gap-3 py-2.5 @max-[16rem]/changes:grid-cols-1 @max-[16rem]/changes:gap-1'
          >
            <dt className='text-muted-foreground wrap-anywhere'>{label}</dt>
            <dd className='flex min-w-0 flex-wrap items-center justify-end gap-x-2 gap-y-1 text-end wrap-anywhere whitespace-pre-wrap tabular-nums @max-[16rem]/changes:justify-start @max-[16rem]/changes:text-start'>
              {changed && (
                <>
                  <span className='text-muted-foreground min-w-0'>
                    <span className='sr-only'>{t('Before change')} </span>
                    {reviewValue(before, currency)}
                  </span>
                  <ArrowRight
                    aria-hidden
                    className='text-muted-foreground size-3.5 shrink-0 rtl:rotate-180'
                  />
                </>
              )}
              <span className='min-w-0 font-medium'>
                {changed && (
                  <span className='sr-only'>{t('After change')} </span>
                )}
                {reviewValue(value, currency)}
              </span>
            </dd>
          </div>
        )
      })}
    </dl>
  )
}

// 对同一次操作集中核对目标、变更和必要的原因。取消不触发写入，确认期间保留提交状态。
export function OperationDialog(
  props: ReviewOptions & {
    onCancel: () => void
    onConfirm: (values: FormData) => void
    error?: string
    busy?: boolean
    disabled?: boolean
  }
) {
  const { t } = useTranslation()
  const prefix = useId()
  const [errors, setErrors] = useState<Record<string, string>>({})
  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    e.stopPropagation()
    if (props.busy || props.disabled) return
    const form = e.currentTarget
    const data = new FormData(form)
    const issues: Record<string, string> = {}
    for (const field of props.fields ?? []) {
      const raw = String(data.get(field.name) ?? '')
      const v = field.match === undefined ? raw.trim() : raw
      data.set(field.name, v)
      if (!v && field.required !== false) {
        issues[field.name] = t('This field is required.')
      } else if (
        field.name === 'Reason' &&
        new TextEncoder().encode(v).length > 500
      ) {
        issues[field.name] = t(
          'Check the highlighted fields. Use a reason of up to 500 bytes.'
        )
      } else if (field.match !== undefined && v !== field.match) {
        issues[field.name] = t('Enter the exact name shown above.')
      } else if (v && field.pattern && !new RegExp(field.pattern).test(v)) {
        issues[field.name] =
          field.patternMessage ?? t('Check the format of this field.')
      } else if (
        v &&
        field.type === 'number' &&
        (!Number.isSafeInteger(Number(v)) ||
          Number(v) < (field.min ?? 0) ||
          Number(v) > (field.max ?? Number.MAX_SAFE_INTEGER))
      ) {
        issues[field.name] = t(
          'Enter a whole number from {{min}} to {{max}}.',
          { min: field.min ?? 0, max: field.max ?? Number.MAX_SAFE_INTEGER }
        )
      }
    }
    setErrors(issues)
    const first = Object.keys(issues)[0]
    if (first) {
      const input = form.elements.namedItem(first)
      if (input instanceof HTMLElement) input.focus()
      return
    }
    props.onConfirm(data)
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !props.busy) props.onCancel()
      }}
    >
      <DialogContent
        showCloseButton={!props.busy}
        className='block overflow-hidden rounded-xl p-0 [--radius:0.625rem] sm:max-w-[32rem]'
      >
        <form
          className='flex max-h-[min(88dvh,48rem)] min-w-0 flex-col'
          onSubmit={submit}
          noValidate
          aria-busy={props.busy}
        >
          <DialogHeader className='gap-1.5 px-5 pe-12 pt-5 pb-4'>
            <DialogTitle className='text-base leading-snug font-semibold wrap-anywhere'>
              {props.title}
            </DialogTitle>
            {props.description && (
              <DialogDescription className='wrap-anywhere'>
                {props.description}
              </DialogDescription>
            )}
          </DialogHeader>
          <div className='min-h-0 space-y-4 overflow-y-auto overscroll-contain px-5 pt-0.5 pb-5'>
            {!!props.rows?.length && <OperationRows rows={props.rows} />}
            {props.fields?.map((f) => {
              const id = prefix + f.name
              const message = errors[f.name]
              const shared = {
                id,
                name: f.name,
                required: f.required !== false,
                placeholder: f.placeholder,
                disabled: props.busy,
                'aria-invalid': !!message,
                'aria-describedby': message ? `${id}-error` : undefined,
                onChange: () => {
                  if (message) setErrors({ ...errors, [f.name]: '' })
                },
              }
              return (
                <div key={f.name} className='grid gap-1.5'>
                  <label htmlFor={id} className='font-medium wrap-anywhere'>
                    {f.label}
                  </label>
                  {f.type === 'textarea' ? (
                    <Textarea
                      {...shared}
                      rows={3}
                      className='max-h-36 min-h-20 resize-y'
                    />
                  ) : (
                    <Input
                      {...shared}
                      autoComplete='off'
                      type={f.type ?? 'text'}
                      min={f.min}
                      max={f.max}
                    />
                  )}
                  {message && (
                    <p
                      className='text-destructive text-xs'
                      role='alert'
                      id={`${id}-error`}
                    >
                      {message}
                    </p>
                  )}
                </div>
              )
            })}
            {props.children}
          </div>
          {props.error && (
            <p
              role='alert'
              className='text-destructive max-h-24 overflow-auto px-5 pb-3 text-sm wrap-anywhere'
            >
              {props.error}
            </p>
          )}
          <DialogFooter className='m-0 flex-row flex-wrap justify-end px-5 py-3 max-sm:[&_button]:min-h-10'>
            <Button
              variant='outline'
              type='button'
              disabled={props.busy}
              onClick={props.onCancel}
            >
              {t('Cancel')}
            </Button>
            <Button
              type='submit'
              variant={props.destructive ? 'destructive' : 'default'}
              disabled={props.busy || props.disabled}
              className='h-auto min-h-9 max-w-full whitespace-normal'
            >
              {props.busy && (
                <LoaderCircle
                  className='size-4 motion-safe:animate-spin'
                  aria-hidden
                />
              )}
              {props.busy ? t('Saving...') : props.confirmLabel}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
