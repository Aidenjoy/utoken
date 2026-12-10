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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Info, Loader2 } from 'lucide-react'
import * as React from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ComboboxInput } from '@/components/ui/combobox-input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import {
  listModelServices,
  listServiceCatalog,
  type AvailableModel,
  type ModelService,
} from '@/features/model-services/api'
import { handleServerError } from '@/lib/handle-server-error'

import { getDirectorSettings, updateDirectorSettings } from './api'

const CAPABILITIES = [
  {
    serviceKey: 'textServiceId',
    modelKey: 'textModel',
    category: 'text',
    titleKey: 'Text Model',
    descriptionKey: 'Used for rewriting, extraction and storyboard splitting',
  },
  {
    serviceKey: 'imageServiceId',
    modelKey: 'imageModel',
    category: 'image',
    titleKey: 'Image Model',
    descriptionKey: 'Used for character, scene, prop and storyboard images',
  },
  {
    serviceKey: 'videoServiceId',
    modelKey: 'videoModel',
    category: 'video',
    titleKey: 'Video Model',
    descriptionKey: 'Used for shot video generation',
  },
  {
    serviceKey: 'audioServiceId',
    modelKey: 'audioModel',
    category: 'audio',
    titleKey: 'Audio Model',
    descriptionKey: 'Used for speech generation on the canvas',
  },
] as const

type ServiceKey = (typeof CAPABILITIES)[number]['serviceKey']
type ModelKey = (typeof CAPABILITIES)[number]['modelKey']

type BindingState = Record<ServiceKey, number> & Record<ModelKey, string>

const EMPTY_BINDING: BindingState = {
  textServiceId: 0,
  imageServiceId: 0,
  videoServiceId: 0,
  audioServiceId: 0,
  textModel: '',
  imageModel: '',
  videoModel: '',
  audioModel: '',
}

const NONE = '0'

/** 单个能力的“服务 + 模型”选择器 */
function CapabilityBinding(props: {
  capability: (typeof CAPABILITIES)[number]
  services: ModelService[]
  binding: BindingState
  onServiceChange: (
    serviceKey: ServiceKey,
    modelKey: ModelKey,
    id: number
  ) => void
  onModelChange: (modelKey: ModelKey, model: string) => void
}) {
  const { t } = useTranslation()
  const { capability, services, binding } = props
  const serviceId = binding[capability.serviceKey]

  const modelsQuery = useQuery({
    queryKey: ['model-services', serviceId, 'catalog'],
    queryFn: () => listServiceCatalog(serviceId),
    enabled: serviceId > 0,
    retry: false,
  })

  // 只列出该服务下属于本能力的模型，恢复原有的模型能力筛选与选择限制。
  const modelOptions = React.useMemo(() => {
    const models: AvailableModel[] = modelsQuery.data?.data?.models ?? []
    return models
      .filter((model) => model.category === capability.category)
      .map((model) => ({ value: model.model, label: model.model }))
  }, [modelsQuery.data, capability.category])

  const loadFailed = modelsQuery.isError || modelsQuery.data?.success === false

  return (
    <div className='space-y-4 border-t pt-5 first:border-t-0 first:pt-0'>
      <div className='space-y-1'>
        <h3 className='text-sm font-semibold'>{t(capability.titleKey)}</h3>
        <p className='text-muted-foreground text-xs'>
          {t(capability.descriptionKey)}
        </p>
      </div>

      <div className='grid gap-2'>
        <Label htmlFor={`director-${capability.serviceKey}`}>
          {t('Model service')}
        </Label>
        <Select
          items={[
            { value: NONE, label: t('Not selected') },
            ...services.map((service) => ({
              value: String(service.id),
              label: service.name,
            })),
          ]}
          value={String(serviceId)}
          onValueChange={(value) =>
            props.onServiceChange(
              capability.serviceKey,
              capability.modelKey,
              Number(value) || 0
            )
          }
        >
          <SelectTrigger id={`director-${capability.serviceKey}`}>
            <SelectValue placeholder={t('Not selected')} />
          </SelectTrigger>
          <SelectContent alignItemWithTrigger={false}>
            <SelectGroup>
              <SelectItem value={NONE}>{t('Not selected')}</SelectItem>
              {services.map((service) => (
                <SelectItem key={service.id} value={String(service.id)}>
                  {service.name}
                </SelectItem>
              ))}
            </SelectGroup>
          </SelectContent>
        </Select>
      </div>

      {serviceId > 0 && (
        <div className='grid gap-2'>
          <Label htmlFor={`director-${capability.modelKey}`}>
            {t('Model')}
          </Label>
          <ComboboxInput
            id={`director-${capability.modelKey}`}
            options={modelOptions}
            value={binding[capability.modelKey]}
            onValueChange={(value) =>
              props.onModelChange(capability.modelKey, value)
            }
            placeholder={t('Not selected')}
            emptyText={t('No model found.')}
            allowCustomValue
          />
          {modelsQuery.isPending && (
            <p className='text-muted-foreground flex items-center gap-1 text-xs'>
              <Loader2 className='size-3 animate-spin' />
              {t('Loading models...')}
            </p>
          )}
          {loadFailed && (
            <p className='text-destructive text-xs'>
              {t(
                'Failed to load models from this service. You can still type a model name.'
              )}
            </p>
          )}
        </div>
      )}
    </div>
  )
}

export function DirectorSettingsPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()

  const [binding, setBinding] = React.useState<BindingState>(EMPTY_BINDING)

  const settingsQuery = useQuery({
    queryKey: ['director', 'settings'],
    queryFn: getDirectorSettings,
  })

  const servicesQuery = useQuery({
    queryKey: ['model-services'],
    queryFn: listModelServices,
  })

  const services = servicesQuery.data?.data ?? []

  React.useEffect(() => {
    const settings = settingsQuery.data?.data?.settings
    if (!settings) return
    setBinding({
      textServiceId: settings.textServiceId ?? 0,
      imageServiceId: settings.imageServiceId ?? 0,
      videoServiceId: settings.videoServiceId ?? 0,
      audioServiceId: settings.audioServiceId ?? 0,
      textModel: settings.textModel ?? '',
      imageModel: settings.imageModel ?? '',
      videoModel: settings.videoModel ?? '',
      audioModel: settings.audioModel ?? '',
    })
  }, [settingsQuery.data])

  const handleServiceChange = (
    serviceKey: ServiceKey,
    modelKey: ModelKey,
    id: number
  ) => {
    setBinding((prev) => {
      const service = services.find((item) => item.id === id)
      // 切换服务时回填该服务为该能力预设的模型，避免残留上一服务的模型名
      const preset = service
        ? (service[modelKey as keyof ModelService] as string)
        : ''
      return { ...prev, [serviceKey]: id, [modelKey]: preset ?? '' }
    })
  }

  const handleModelChange = (modelKey: ModelKey, model: string) => {
    setBinding((prev) => ({ ...prev, [modelKey]: model }))
  }

  const saveMutation = useMutation({
    mutationFn: () =>
      updateDirectorSettings({
        textServiceId: binding.textServiceId,
        imageServiceId: binding.imageServiceId,
        videoServiceId: binding.videoServiceId,
        audioServiceId: binding.audioServiceId,
        textModel: binding.textModel.trim(),
        imageModel: binding.imageModel.trim(),
        videoModel: binding.videoModel.trim(),
        audioModel: binding.audioModel.trim(),
      }),
    onSuccess: (res) => {
      if (res.success) {
        toast.success(t('Settings saved'))
        queryClient.invalidateQueries({ queryKey: ['director', 'settings'] })
      }
    },
    onError: handleServerError,
  })

  const isPending = settingsQuery.isPending || servicesQuery.isPending
  const hasAnyBinding =
    binding.textServiceId > 0 ||
    binding.imageServiceId > 0 ||
    binding.videoServiceId > 0 ||
    binding.audioServiceId > 0

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {t('Director Model Settings')}
      </SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='mx-auto max-w-2xl space-y-6'>
          <Alert>
            <Info aria-hidden='true' className='size-4' />
            <AlertDescription>
              {t(
                'Pick one of your own model services for each capability. Usage is billed by the service you connect, not by this platform.'
              )}
            </AlertDescription>
          </Alert>

          {!isPending && services.length === 0 && (
            <Alert variant='destructive'>
              <AlertDescription>
                {t(
                  'No model service configured yet. Add one on the Model Services page first.'
                )}
              </AlertDescription>
            </Alert>
          )}

          <Card>
            <CardHeader>
              <CardTitle>{t('Model Selection')}</CardTitle>
              <CardDescription>
                {t(
                  'Choose the model service and model used by the production pipeline'
                )}
              </CardDescription>
            </CardHeader>
            <CardContent className='space-y-5'>
              {isPending ? (
                <div className='space-y-4'>
                  <Skeleton className='h-9 w-full' />
                  <Skeleton className='h-9 w-full' />
                  <Skeleton className='h-9 w-full' />
                  <Skeleton className='h-9 w-full' />
                </div>
              ) : (
                <>
                  {CAPABILITIES.map((capability) => (
                    <CapabilityBinding
                      key={capability.serviceKey}
                      capability={capability}
                      services={services}
                      binding={binding}
                      onServiceChange={handleServiceChange}
                      onModelChange={handleModelChange}
                    />
                  ))}
                </>
              )}
              <Button
                onClick={() => saveMutation.mutate()}
                disabled={saveMutation.isPending || isPending || !hasAnyBinding}
              >
                {saveMutation.isPending && (
                  <Loader2 className='size-4 animate-spin' />
                )}
                {saveMutation.isPending ? t('Saving...') : t('Save')}
              </Button>
            </CardContent>
          </Card>
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
