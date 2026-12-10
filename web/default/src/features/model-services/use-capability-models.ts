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
import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'

import { getDirectorSettings } from '@/features/director/api'

import { listServiceModels } from './api'

export type ModelCapability = 'text' | 'image' | 'video' | 'audio'

const SERVICE_ID_FIELD = {
  text: 'textServiceId',
  image: 'imageServiceId',
  video: 'videoServiceId',
  audio: 'audioServiceId',
} as const

const MODEL_FIELD = {
  text: 'textModel',
  image: 'imageModel',
  video: 'videoModel',
  audio: 'audioModel',
} as const

function readErrorMessage(cause: unknown): string {
  if (!cause || typeof cause !== 'object') return ''
  const response = (cause as { response?: { data?: unknown } }).response
  const data = response?.data as
    | { message?: string; error?: { message?: string } }
    | undefined
  return data?.message || data?.error?.message || (cause as Error).message || ''
}

/**
 * 业务页面共用的模型下拉数据源。
 *
 * 选项始终来自「该能力绑定的模型服务」，与后端实际发起调用的服务一致，
 * 因此页面里选择的模型一定能在同一个服务上被调用。绑定模型本身恒在首位，
 * 上游 /v1/models 不可用时页面仍可继续使用绑定模型，不会退化为空列表。
 */
export function useCapabilityModels(capability: ModelCapability) {
  const settingsQuery = useQuery({
    queryKey: ['director-settings'],
    queryFn: getDirectorSettings,
  })

  const settings = settingsQuery.data?.data?.settings ?? null
  const serviceId = settings?.[SERVICE_ID_FIELD[capability]] ?? 0
  const boundModel = settings?.[MODEL_FIELD[capability]]?.trim() ?? ''

  const modelsQuery = useQuery({
    queryKey: ['model-service-models', serviceId],
    queryFn: () => listServiceModels(serviceId),
    enabled: serviceId > 0,
    retry: false,
  })

  const models = useMemo(() => {
    const names = (modelsQuery.data?.data ?? [])
      .map((model) => model.id?.trim())
      .filter((name): name is string => Boolean(name))
    if (!boundModel) return names
    return [boundModel, ...names.filter((name) => name !== boundModel)]
  }, [modelsQuery.data, boundModel])

  return {
    models,
    boundModel,
    serviceId,
    /** 该能力已绑定服务与模型，可直接发起调用 */
    isConfigured: serviceId > 0 && Boolean(boundModel),
    isLoading:
      settingsQuery.isLoading || (serviceId > 0 && modelsQuery.isLoading),
    errorMessage:
      readErrorMessage(settingsQuery.error) ||
      readErrorMessage(modelsQuery.error),
  }
}
