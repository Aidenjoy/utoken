import { Dialog } from '@base-ui/react/dialog'
import { X } from 'lucide-react'
import { type ReactElement, type ReactNode, useRef } from 'react'
import { useTranslation } from 'react-i18next'

/** 官网弹窗由 Base UI 管理焦点循环、Esc 和关闭后的焦点归还。 */
export function PlavoDialog(props: {
  trigger: ReactElement
  title: string
  children: ReactNode
}) {
  const { t } = useTranslation()
  const close = useRef<HTMLButtonElement>(null)

  return (
    <Dialog.Root>
      <Dialog.Trigger render={props.trigger} />
      <Dialog.Portal>
        <Dialog.Backdrop className='plavo-modal-backdrop' />
        <Dialog.Popup
          initialFocus={close}
          className='plavo-modal'
          aria-describedby={undefined}
        >
          <div className='flex items-center justify-between gap-4'>
            <Dialog.Title className='text-lg font-bold text-white'>
              {props.title}
            </Dialog.Title>
            <Dialog.Close
              ref={close}
              aria-label={t('Close')}
              className='-mr-2 flex size-11 shrink-0 items-center justify-center rounded-lg text-zinc-300 hover:bg-white/10 hover:text-white'
            >
              <X className='size-5' aria-hidden />
            </Dialog.Close>
          </div>
          {props.children}
        </Dialog.Popup>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
