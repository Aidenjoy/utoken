import { useMutation } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { selectClass } from '@/features/operation/Editor'
import { write } from '@/features/operation/lib/api'

import { contentBase, safeImage, safeTarget, type Block } from './types'

export function Options(props: {
  name: string
  options: string[]
  value: string
  set: (s: string) => void
  prefix?: string
}) {
  const { t } = useTranslation()
  return (
    <label>
      {t(`Reach ${props.name}`)}
      <select
        className={selectClass}
        name={props.name}
        value={props.value}
        onChange={(e) => props.set(e.target.value)}
      >
        {props.options.map((x) => (
          <option key={x} value={x}>
            {t(`Reach ${props.prefix ?? ''}${x}`)}
          </option>
        ))}
      </select>
    </label>
  )
}

export function Toggle(props: {
  name: string
  value: boolean
  set: (next: boolean) => void
}) {
  const { t } = useTranslation()
  return (
    <label className='inline-flex items-center gap-2 py-1'>
      <input
        className='accent-primary size-4'
        type='checkbox'
        name={props.name}
        checked={props.value}
        onChange={(e) => props.set(e.target.checked)}
      />
      {t(`Reach ${props.name}`)}
    </label>
  )
}

export function ImageInput(props: {
  name: string
  value: string
  set: (value: string) => void
}) {
  const { t } = useTranslation()
  const upload = useMutation({
    mutationKey: ['reach-image'],
    mutationFn: async (file: File) => {
      const Image = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader()
        reader.addEventListener('load', () => resolve(String(reader.result)), {
          once: true,
        })
        reader.addEventListener(
          'error',
          () => reject(new Error(t('Upload failed'))),
          { once: true }
        )
        reader.readAsDataURL(file)
      })
      return (await write(`${contentBase}/image`, { Image })) as string
    },
    onError: (error) => toast.error(error.message),
    onSuccess: props.set,
    retry: false,
  })
  return (
    <div className='min-w-0 space-y-2'>
      <label>
        {t(`Reach ${props.name}`)}
        <Input
          type='file'
          name={props.name}
          accept='image/png,image/jpeg'
          disabled={upload.isPending}
          onChange={(e) => {
            const file = e.target.files?.[0]
            e.target.value = ''
            if (!file) return
            if (
              file.size > 2097152 ||
              !['image/png', 'image/jpeg'].includes(file.type)
            ) {
              toast.error(t('Upload a PNG or JPEG up to 2 MiB.'))
              return
            }
            upload.mutate(file)
          }}
        />
      </label>
      {upload.isPending && <p>{t('Uploading...')}</p>}
      {safeImage(props.value) && (
        <div className='flex items-center gap-2'>
          <img
            src={props.value}
            alt=''
            className='h-16 w-24 rounded-md object-cover'
          />
          <Button
            size='sm'
            type='button'
            variant='outline'
            onClick={() => props.set('')}
          >
            {t('Remove')}
          </Button>
        </div>
      )}
    </div>
  )
}

type Fields = Pick<Block, 'Image' | 'Body' | 'Target' | 'Button'>

export function TemplateFields(props: {
  mode: string
  values: Fields
  set: (v: Partial<Fields>) => void
}) {
  const { t } = useTranslation()
  const { values, mode, set } = props
  const link = [
    'hero',
    'link',
    'faq',
    'model',
    'popup',
    'banner',
    'notice',
  ].includes(mode)
  const button =
    link || ['checkin', 'claim', 'redeem', 'invite', 'member'].includes(mode)
  return (
    <>
      <label className='sm:col-span-2'>
        {t('Reach Body')}
        <textarea
          name='Body'
          rows={3}
          maxLength={6000}
          className='bg-background mt-1 w-full rounded-lg border p-2'
          value={values.Body}
          onChange={(e) => set({ Body: e.target.value })}
        />
      </label>
      {mode !== 'notice' && mode !== 'campaign' && (
        <ImageInput
          name='Image'
          value={values.Image}
          set={(Image) => set({ Image })}
        />
      )}
      {button && (
        <label>
          {t('Reach Button')}
          <Input
            name='Button'
            maxLength={60}
            value={values.Button}
            onChange={(e) => set({ Button: e.target.value })}
          />
        </label>
      )}
      {link && (
        <label className='sm:col-span-2'>
          {t('Reach Target')}
          <Input
            name='Target'
            list='reach-targets'
            maxLength={200}
            required={!!values.Button && mode !== 'model'}
            placeholder='/rewards'
            value={values.Target}
            onChange={(e) => {
              const Target = e.target.value
              e.target.setCustomValidity(
                Target && !safeTarget(Target)
                  ? t(
                      'Only internal links. Use ## for headings, - for lists and **bold** for emphasis. No HTML.'
                    )
                  : ''
              )
              set({ Target })
            }}
          />
        </label>
      )}
    </>
  )
}

const blockKinds = [
  'hero',
  'intro',
  'countdown',
  'rules',
  'checkin',
  'tasks',
  'reward',
  'claim',
  'redeem',
  'invite',
  'model',
  'member',
  'faq',
  'link',
]

export function BlockList(props: {
  blocks: Block[]
  set: (blocks: Block[]) => void
}) {
  const { t } = useTranslation()
  const [kind, choose] = useState('intro')
  const { blocks, set } = props
  function move(index: number, offset: number) {
    const next = [...blocks]
    next.splice(index + offset, 0, ...next.splice(index, 1))
    set(next)
  }
  return (
    <div className='space-y-3'>
      <h3 className='font-semibold'>
        {t('Page components')} · {blocks.length}/30
      </h3>
      {blocks.map((b, i) => {
        function edit(values: Partial<Block>) {
          set(blocks.map((x, k) => (i === k ? { ...x, ...values } : x)))
        }
        return (
          <section key={b.key} className='space-y-3 rounded-xl border p-3'>
            <header className='flex flex-wrap items-center gap-2'>
              <h4 className='mr-auto font-medium'>
                {i + 1} · {t(`Reach block ${b.Kind}`)}
              </h4>
              <Button
                size='icon-sm'
                variant='outline'
                type='button'
                disabled={!i}
                aria-label={t('Move up')}
                onClick={() => move(i, -1)}
              >
                <ArrowUp />
              </Button>
              <Button
                size='icon-sm'
                variant='outline'
                type='button'
                disabled={i === blocks.length - 1}
                aria-label={t('Move down')}
                onClick={() => move(i, 1)}
              >
                <ArrowDown />
              </Button>
              <Button
                size='icon-sm'
                variant='outline'
                type='button'
                aria-label={t('Remove component')}
                onClick={() => set(blocks.filter((x) => x !== b))}
              >
                <Trash2 />
              </Button>
            </header>
            <div className='grid gap-3 sm:grid-cols-2'>
              <label className='sm:col-span-2'>
                {t('Reach Title')}
                <Input
                  value={b.Title}
                  maxLength={120}
                  onChange={(e) => edit({ Title: e.target.value })}
                />
              </label>
              <TemplateFields mode={b.Kind} values={b} set={edit} />
            </div>
          </section>
        )
      })}
      <div className='flex flex-wrap items-end gap-3'>
        <Options
          name='Block'
          value={kind}
          set={choose}
          options={blockKinds}
          prefix='block '
        />
        <Button
          type='button'
          variant='outline'
          disabled={blocks.length >= 30}
          onClick={() =>
            set([
              ...blocks,
              {
                key: crypto.randomUUID(),
                Kind: kind,
                Title: '',
                Image: '',
                Body: '',
                Button: '',
                Target: '',
              },
            ])
          }
        >
          {t('Add component')}
        </Button>
      </div>
    </div>
  )
}
