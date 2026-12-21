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

import { useAuthStore } from '@/stores/auth-store'

import {
  encodeModelRef,
  listAvailableModels,
  type AvailableModel,
  type ServiceCatalogState,
} from './api'

export type ModelCapability = 'text' | 'image' | 'video' | 'audio'

export interface ModelOption {
  /** 复合值：serviceId::modelName，唯一确定实际使用的服务与模型 */
  value: string
  label: string
  serviceId: number
  serviceName: string
  model: string
  categorySource: AvailableModel['categorySource']
}

/** 聚合目录的统一 Query Key：所有业务页面共用一份缓存，避免重复请求。 */
export const AVAILABLE_MODELS_QUERY_KEY = 'creative-available-models'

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
 * 渠道模式只使用服务端按能力返回的已同步目录和别名，不拼接旧服务模型。
 *
 * 选项值同时携带 serviceId 与模型名：多个服务可能提供同名模型，
 * 前端选中的服务与模型必须与后端实际使用的 Base URL 和 API Key 完全一致。
 * 只有一个服务时不显示服务名，保持原有下拉观感。
 */
export function useAvailableModels(capability: ModelCapability) {
  const uid = useAuthStore((s) => s.auth.user?.id)
  const catalogQuery = useQuery({
    queryKey: [AVAILABLE_MODELS_QUERY_KEY, capability, uid],
    queryFn: () => listAvailableModels(capability),
    retry: false,
    staleTime: 60_000,
  })

  const data = catalogQuery.data?.data
  const models = useMemo(() => data?.models ?? [], [data])
  const services = useMemo(() => data?.services ?? [], [data])

  const options = useMemo<ModelOption[]>(() => {
    const multipleServices =
      new Set(models.map((item) => item.serviceId)).size > 1
    return models.map((item) => ({
      value: encodeModelRef(item.serviceId, item.model),
      label: multipleServices
        ? `${item.model} · ${item.serviceName}`
        : item.model,
      serviceId: item.serviceId,
      serviceName: item.serviceName,
      model: item.model,
      categorySource: item.categorySource,
    }))
  }, [models])

  const unreachableServices = useMemo<ServiceCatalogState[]>(
    () => services.filter((service) => !service.reachable),
    [services]
  )

  const names = useMemo(() => options.map((option) => option.model), [options])

  return {
    legacyModels: catalogQuery.isSuccess && !!data && !data.channelOnly,
    /** 兼容旧调用方：仅模型名列表 */
    models: names,
    options,
    services,
    unreachableServices,
    /** 没有任何模型：可能是未配置服务、连接失败，或连接成功但列表为空 */
    isEmpty: !catalogQuery.isPending && options.length === 0,
    isLoading: catalogQuery.isPending,
    errorMessage: readErrorMessage(catalogQuery.error),
    refetch: catalogQuery.refetch,
  }
}
