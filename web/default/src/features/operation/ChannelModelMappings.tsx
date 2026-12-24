import { Plus, Trash2 } from 'lucide-react'
import {
  type Control,
  useFieldArray,
  useFormState,
  type UseFormRegister,
} from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'

import { categories, type Channel, type ChannelForm } from './lib/channel'

// 编辑别名与目标模型的对应关系。候选项使用完整同步清单，不受页面搜索影响。
export function ChannelModelMappings(props: {
  control: Control<ChannelForm>
  register: UseFormRegister<ChannelForm>
  catalogs: Channel['Catalogs']
}) {
  const { t } = useTranslation()
  const { fields, append, remove } = useFieldArray({
    control: props.control,
    name: 'ModelMapping',
  })
  const { errors } = useFormState({
    control: props.control,
    name: 'ModelMapping',
  })

  return (
    <fieldset className='min-w-0 space-y-3'>
      <legend className='mb-1 text-base font-semibold'>
        {t('Model mapping')}
      </legend>
      <p className='text-muted-foreground text-sm'>
        {t('Map each local alias to a synced model ID.')}
      </p>
      {fields.length > 0 && (
        <datalist id='channel-models'>
          {categories.flatMap(
            (kind) =>
              props.catalogs[kind].Models?.map((id) => (
                <option key={id} value={id} />
              )) ?? []
          )}
        </datalist>
      )}
      {fields.map((field, index) => {
        const error = errors.ModelMapping?.[index]
        return (
          <div
            key={field.id}
            className='space-y-2 border-b pb-3 last-of-type:border-0 last-of-type:pb-0 @xl:border-0 @xl:pb-0'
          >
            <div className='grid items-end gap-3 @xl:grid-cols-[1fr_1fr_auto]'>
              <label className='grid min-w-0 gap-2'>
                {t('Local alias')}
                <Input
                  required
                  {...props.register(`ModelMapping.${index}.alias`)}
                  aria-invalid={!!error?.alias}
                  aria-describedby={error?.alias ? field.id : undefined}
                />
              </label>
              <label className='grid min-w-0 gap-2'>
                {t('Synced model ID')}
                <Input
                  required
                  list='channel-models'
                  {...props.register(`ModelMapping.${index}.target`)}
                  aria-invalid={!!error?.target}
                  aria-describedby={error?.target ? field.id : undefined}
                />
              </label>
              <Button
                type='button'
                variant='outline'
                className='hover:text-destructive justify-self-end'
                aria-label={t('Remove mapping {{index}}', { index: index + 1 })}
                onClick={() => remove(index)}
              >
                <Trash2 aria-hidden />
                {t('Remove')}
              </Button>
            </div>
            {error && (
              <p id={field.id} role='alert' className='text-destructive'>
                {t('Enter a unique alias and a synced model ID.')}
              </p>
            )}
          </div>
        )
      })}
      <Button
        type='button'
        variant='outline'
        onClick={() => append({ alias: '', target: '' })}
      >
        <Plus aria-hidden />
        {t('Add mapping')}
      </Button>
    </fieldset>
  )
}
