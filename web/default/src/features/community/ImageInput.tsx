import { useMutation } from '@tanstack/react-query'
import { useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

// Limit uploads before encoding; the server independently validates and re-encodes pixels.
export function ImageInput(props: {
  name: string
  label: string
  value: string
  set: (value: string) => void
  busy: (active: boolean) => void
}) {
  const { t } = useTranslation()
  const input = useRef<HTMLInputElement>(null)
  const upload = useMutation({
    mutationFn: async (file: File) => {
      if (
        !['image/jpeg', 'image/png'].includes(file.type) ||
        file.size > 2 * 1024 * 1024
      ) {
        throw new Error()
      }
      return new Promise<string>((resolve, reject) => {
        const reader = new FileReader()
        reader.addEventListener('load', () =>
          typeof reader.result === 'string' ? resolve(reader.result) : reject()
        )
        reader.addEventListener('error', reject)
        reader.readAsDataURL(file)
      })
    },
    onSuccess: props.set,
    onError: () => toast.error(t('Choose a PNG or JPEG image up to 2 MiB.')),
    onSettled: () => {
      props.busy(false)
      if (input.current) input.current.value = ''
    },
  })
  return (
    <div className='min-w-0 space-y-2'>
      <label className='grid gap-1'>
        {props.label}
        <Input
          ref={input}
          type='file'
          name={props.name}
          className='max-w-full overflow-hidden'
          accept='image/jpeg,image/png'
          disabled={upload.isPending}
          onChange={(e) => {
            const file = e.target.files?.[0]
            if (file) {
              props.busy(true)
              upload.mutate(file)
            }
          }}
        />
      </label>
      <p className='text-muted-foreground text-xs'>
        {t('PNG or JPEG · up to 2 MiB, 4096 px per side and 8 MP')}
      </p>
      {props.value && (
        <div className='flex items-center gap-3'>
          <img
            src={props.value}
            alt={props.label}
            className='h-16 rounded-lg object-cover'
          />
          <Button
            type='button'
            size='sm'
            variant='ghost'
            onClick={() => props.set('')}
          >
            {t('Remove')}
          </Button>
        </div>
      )}
    </div>
  )
}
