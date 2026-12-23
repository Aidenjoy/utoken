import { zodResolver } from '@hookform/resolvers/zod'
import { useQueryClient } from '@tanstack/react-query'
import { useId, useState } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  Field,
  FieldError,
  FieldGroup,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { isHttpUrl } from '@/lib/content-format'
import { useAuthStore } from '@/stores/auth-store'

import {
  type SourceAsset,
  submitForReview,
  uploadSourceAsset,
} from '../source-asset-api'

// 仅在用户确认送审后上传文件或登记公网地址，打开期间渠道受限则保留表单并停用送审。
export function VirtualAssetDialog(props: {
  userId: number
  reviewMessage?: string
  onClose: () => void
  onSubmitted: () => void
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const id = useId()
  const [local, setLocal] = useState(true)
  const [file, setFile] = useState<File>()
  const [savedId, setSavedId] = useState<string>()
  const [type, setType] = useState<SourceAsset['asset_type']>('Image')
  const form = useForm({
    defaultValues: { name: '', url: '' },
    resolver: zodResolver(
      z.object({
        name: z.string().trim(),
        url: z
          .string()
          .trim()
          .refine((value) => {
            if (local) return true
            if (!isHttpUrl(value)) return false
            const link = new URL(value)
            return !link.username && !link.password && !link.hash
          }),
      })
    ),
  })
  const { isSubmitting, errors } = form.formState

  const submit = form.handleSubmit(async ({ name, url }) => {
    if (isSubmitting || props.reviewMessage) return
    try {
      if (local) {
        if (!file) return
        // 步骤1：入库成功后固定原件，送审失败可直接用同一个 ID 重试。
        let sourceId = savedId
        if (!sourceId) {
          const source = await uploadSourceAsset(file, name)
          sourceId = source.id
          setSavedId(sourceId)
          void client.invalidateQueries({
            queryKey: ['source-assets', props.userId, 'originals'],
          })
        }
        // 步骤2：上传期间切换了账号时，不再发起后续送审请求。
        if (useAuthStore.getState().auth.user?.id !== props.userId) return
        await submitForReview({ source_asset_id: sourceId })
      } else {
        await submitForReview({
          url: new URL(url).href,
          asset_type: type,
          name,
        })
      }
      if (useAuthStore.getState().auth.user?.id === props.userId) {
        props.onSubmitted()
      }
    } catch (error) {
      form.setError('root', {
        type: 'submit',
        message: error instanceof Error ? error.message : t('Operation failed'),
      })
    }
  })

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !isSubmitting) props.onClose()
      }}
    >
      <DialogContent
        className='max-h-[90dvh] overflow-y-auto sm:max-w-md'
        showCloseButton={!isSubmitting}
      >
        <DialogHeader>
          <DialogTitle>{t('Add virtual asset')}</DialogTitle>
          <DialogDescription>
            {t('Local files are saved to your source library before review.')}
          </DialogDescription>
        </DialogHeader>
        <form id={id} onSubmit={submit} noValidate>
          <FieldGroup className='gap-4'>
            <ToggleGroup
              aria-label={t('Source')}
              variant='outline'
              value={[local ? 'file' : 'url']}
              disabled={isSubmitting || !!savedId}
              onValueChange={([value]) => {
                if (!value) return
                setLocal(value === 'file')
                setFile(undefined)
                form.clearErrors()
              }}
            >
              <ToggleGroupItem value='file'>{t('File')}</ToggleGroupItem>
              <ToggleGroupItem value='url'>{t('URL')}</ToggleGroupItem>
            </ToggleGroup>
            {local ? (
              <Input
                type='file'
                aria-label={t('File')}
                accept='image/*,video/*,audio/*'
                disabled={isSubmitting || !!savedId}
                onChange={(event) => setFile(event.currentTarget.files?.[0])}
              />
            ) : (
              <Field data-invalid={!!errors.url}>
                <Input
                  type='url'
                  placeholder='https://…'
                  aria-label={t('URL')}
                  aria-invalid={!!errors.url}
                  disabled={isSubmitting}
                  {...form.register('url')}
                />
                {errors.url && (
                  <FieldError>
                    {t('Provide a valid URL starting with http:// or https://')}
                  </FieldError>
                )}
                <ToggleGroup
                  variant='outline'
                  aria-label={t('Type')}
                  disabled={isSubmitting}
                  value={[type]}
                  onValueChange={([value]) => {
                    if (
                      value === 'Image' ||
                      value === 'Video' ||
                      value === 'Audio'
                    ) {
                      setType(value)
                    }
                  }}
                >
                  <ToggleGroupItem value='Image'>{t('Image')}</ToggleGroupItem>
                  <ToggleGroupItem value='Video'>{t('Video')}</ToggleGroupItem>
                  <ToggleGroupItem value='Audio'>{t('Audio')}</ToggleGroupItem>
                </ToggleGroup>
              </Field>
            )}
            <Field>
              <FieldLabel htmlFor={`${id}-name`}>{t('Name')}</FieldLabel>
              <Input
                id={`${id}-name`}
                placeholder={t('Optional')}
                maxLength={191}
                readOnly={isSubmitting || !!savedId}
                {...form.register('name')}
              />
            </Field>
            {props.reviewMessage && (
              <FieldError className='wrap-anywhere'>
                {props.reviewMessage}
              </FieldError>
            )}
            {!props.reviewMessage && errors.root && (
              <FieldError className='wrap-anywhere'>
                {errors.root.message}
                {savedId && (
                  <span className='block'>
                    {t(
                      'Saved to your source library. Retry to submit for review without uploading again.'
                    )}
                  </span>
                )}
              </FieldError>
            )}
          </FieldGroup>
        </form>
        <DialogFooter>
          <Button
            variant='outline'
            disabled={isSubmitting}
            onClick={props.onClose}
          >
            {t('Cancel')}
          </Button>
          <Button
            type='submit'
            form={id}
            disabled={isSubmitting || !!props.reviewMessage || (local && !file)}
          >
            {isSubmitting ? t('Submitting...') : t('Submit for review')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
