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
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { SectionPageLayout } from '@/components/layout'
import { Card, CardContent } from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { encodeModelRef } from '@/features/model-services/api'
import { useAvailableModels } from '@/features/model-services/use-available-models'
import { handleServerError } from '@/lib/handle-server-error'

import { updateDirectorSettings } from './api'
import {
  DIRECTOR_SETTINGS_QUERY_KEY,
  useDirectorSettings,
} from './hooks/use-director-settings'
import type { DirectorModelSettings } from './types'

const CAPABILITIES = [
  ['text', 'textServiceId', 'textModel', 'Text Model'],
  ['image', 'imageServiceId', 'imageModel', 'Image Model'],
  ['video', 'videoServiceId', 'videoModel', 'Video Model'],
  ['audio', 'audioServiceId', 'audioModel', 'Audio Model'],
] as const

const UNSELECTED = '0'

/** 使用一个下拉框同时选择模型与提供该模型的服务。 */
function CapabilityBinding(props: {
  capability: (typeof CAPABILITIES)[number]
  settings: DirectorModelSettings | null | undefined
  settingsPending: boolean
  settingsFailed: boolean
  saving: boolean
  onChange: (serviceId: number, model: string) => void
}) {
  const { t } = useTranslation()
  const [category, serviceKey, modelKey, titleKey] = props.capability
  const catalog = useAvailableModels(category)
  const serviceId = props.settings?.[serviceKey] ?? 0
  const model = props.settings?.[modelKey] ?? ''
  const selected = encodeModelRef(serviceId, model)
  const hasSelection = catalog.options.some(
    (option) => option.value === selected
  )
  const canClear =
    catalog.legacyModels &&
    serviceId > 0 &&
    CAPABILITIES.some(
      ([, key]) => key !== serviceKey && (props.settings?.[key] ?? 0) > 0
    )
  const items = canClear
    ? [{ value: UNSELECTED, label: t('Not selected') }, ...catalog.options]
    : catalog.options

  let placeholder = t('Not selected')
  if (props.settingsFailed || catalog.errorMessage) {
    placeholder = t('Request failed')
  } else if (props.settingsPending || catalog.isLoading) {
    placeholder = t('Loading models...')
  } else if (catalog.options.length === 0) {
    placeholder =
      catalog.services.length > 0 &&
      catalog.unreachableServices.length === catalog.services.length
        ? t('Request failed')
        : t('No model found.')
  }

  return (
    <div className='grid min-w-0 gap-2 px-1 pt-5 pb-7 first:pt-2 last:pb-5'>
      <Label htmlFor={modelKey}>{t(titleKey)}</Label>
      <Select
        items={items}
        value={hasSelection ? selected : null}
        disabled={!props.settings || props.saving || items.length === 0}
        onValueChange={(value) => {
          if (value === UNSELECTED) {
            props.onChange(0, '')
            return
          }
          const option = catalog.options.find((item) => item.value === value)
          if (option) props.onChange(option.serviceId, option.model)
        }}
      >
        <SelectTrigger id={modelKey} className='w-full rounded-full'>
          <SelectValue className='min-w-0' placeholder={placeholder} />
        </SelectTrigger>
        <SelectContent alignItemWithTrigger={false}>
          {items.map((item) => (
            <SelectItem key={item.value} value={item.value}>
              {item.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}

/** 从当前模式的模型目录选择绑定，渠道只提供语言、图片和视频。 */
export function DirectorSettingsPage() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const { settings, isPending, legacyModels } = useDirectorSettings()
  const capabilities = legacyModels
    ? CAPABILITIES
    : CAPABILITIES.filter(([kind]) => kind !== 'audio')
  const saveMutation = useMutation({
    mutationFn: updateDirectorSettings,
    onSuccess: async (response) => {
      if (response.success) {
        await queryClient.invalidateQueries({
          queryKey: DIRECTOR_SETTINGS_QUERY_KEY,
        })
        toast.success(t('Settings saved'))
      }
    },
    onError: handleServerError,
  })

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Model Settings')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <Card className='mx-auto mt-4 w-full max-w-2xl rounded-[30px]'>
          <CardContent className='divide-border divide-y'>
            {capabilities.map((capability) => (
              <CapabilityBinding
                key={capability[0]}
                capability={capability}
                settings={settings}
                settingsPending={isPending}
                settingsFailed={!settings && !isPending}
                saving={saveMutation.isPending}
                onChange={(serviceId, model) => {
                  if (!settings) return
                  const [, serviceKey, modelKey] = capability
                  saveMutation.mutate({
                    ...settings,
                    [serviceKey]: serviceId,
                    [modelKey]: model,
                  })
                }}
              />
            ))}
          </CardContent>
        </Card>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
