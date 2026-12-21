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
import { t } from 'i18next'

import { api } from '@/lib/api'

const BASE = '/api/creative/model-services'

export interface ApiResponse<T = unknown> {
  success: boolean
  message?: string
  data?: T
}

/** 用户自备的模型服务。API Key 只回传脱敏提示，永不回传明文或密文。 */
export interface ModelService {
  id: number
  createdAt: number
  updatedAt: number
  userId: number
  name: string
  baseUrl: string
  apiKeyHint: string
  version: number
  textModel: string
  imageModel: string
  videoModel: string
  audioModel: string
}

export interface ModelServiceInput {
  name: string
  baseUrl: string
  /** 编辑时留空表示沿用已保存的 Key */
  apiKey?: string
  textModel?: string
  imageModel?: string
  videoModel?: string
  audioModel?: string
}

export interface ExternalModel {
  id: string
  owned_by?: string
  created?: number
}

export async function listModelServices(): Promise<
  ApiResponse<ModelService[]>
> {
  const res = await api.get(BASE)
  return res.data
}

export async function createModelService(
  input: ModelServiceInput
): Promise<ApiResponse<ModelService>> {
  const res = await api.post(BASE, input)
  return res.data
}

export async function updateModelService(
  id: number,
  input: ModelServiceInput
): Promise<ApiResponse<ModelService>> {
  const res = await api.put(`${BASE}/${id}`, input)
  return res.data
}

export async function deleteModelService(id: number): Promise<ApiResponse> {
  const res = await api.delete(`${BASE}/${id}`)
  return res.data
}

/**
 * 测试连接并返回可用模型。
 * 传入 baseUrl/apiKey 时探测未保存的凭证；只传 serviceId 时使用已保存凭证。
 */
export async function testModelService(params: {
  serviceId?: number
  baseUrl?: string
  apiKey?: string
}): Promise<ApiResponse<{ models: ExternalModel[] }>> {
  const res = await api.post(`${BASE}/test`, params, {
    skipErrorHandler: true,
    skipBusinessError: true,
  })
  return res.data
}

export async function listServiceModels(
  id: number
): Promise<ApiResponse<ExternalModel[]>> {
  const res = await api.get(`${BASE}/${id}/models`, {
    skipErrorHandler: true,
    skipBusinessError: true,
  })
  return res.data
}

/** 聚合目录中的一条可用模型。serviceId 与 model 共同构成唯一选择依据。 */
export interface AvailableModel {
  serviceId: number
  serviceName: string
  baseUrl: string
  credentialVersion: number
  model: string
  category: 'text' | 'image' | 'video' | 'audio'
  categorySource: 'modelsinfo' | 'name' | 'manual'
  inputModalities?: string[]
  ownedBy?: string
}

/** 单个服务的模型获取状态，用于区分「连接失败」与「连接成功但列表为空」。 */
export interface ServiceCatalogState {
  serviceId: number
  serviceName: string
  baseUrl: string
  reachable: boolean
  error?: string
  modelCount: number
  hasTypeInfo: boolean
}

export interface ModelCatalog {
  channelOnly?: boolean
  models: AvailableModel[]
  services: ServiceCatalogState[]
}

export interface ServiceUsage {
  boundCapabilities: string[]
  pendingTasks: number
}

/** 聚合当前用户全部模型服务的可用模型；category 为空表示全部能力。 */
export async function listAvailableModels(
  category?: 'text' | 'image' | 'video' | 'audio'
): Promise<ApiResponse<ModelCatalog>> {
  const res = await api.get('/api/creative/models', {
    params: category ? { category } : undefined,
    skipErrorHandler: true,
    skipBusinessError: true,
  })
  const result: ApiResponse<ModelCatalog> = res.data
  if (
    result?.success !== true ||
    !Array.isArray(result.data?.models) ||
    !Array.isArray(result.data?.services)
  ) {
    throw new Error(result?.message || t('Request failed'))
  }
  return result
}

/** 手动纠正某个模型的分类；category 传空串表示撤销纠正、恢复自动分类。 */
export async function setModelCategory(params: {
  serviceId: number
  model: string
  category: string
}): Promise<ApiResponse> {
  const res = await api.put('/api/creative/models/category', params)
  return res.data
}

/** 单个服务的模型及其自动分类，供视频工厂按能力筛选。 */
export async function listServiceCatalog(
  id: number
): Promise<ApiResponse<{ models: AvailableModel[]; empty: boolean }>> {
  const res = await api.get(`${BASE}/${id}/catalog`, {
    skipErrorHandler: true,
    skipBusinessError: true,
  })
  return res.data
}

/** 删除前预检：返回能力绑定与未完成异步任务。 */
export async function checkServiceUsage(
  id: number
): Promise<ApiResponse<ServiceUsage>> {
  const res = await api.get(`${BASE}/${id}/usage`)
  return res.data
}

/** 强制删除仍被使用的模型服务。 */
export async function forceDeleteModelService(
  id: number
): Promise<ApiResponse> {
  const res = await api.delete(`${BASE}/${id}`, { params: { force: 'true' } })
  return res.data
}

/**
 * 模型引用编码：多个服务可能提供同名模型，只凭模型名无法确定实际使用的
 * Base URL 与 API Key，因此下拉值必须同时携带 serviceId 与模型名。
 */
export const MODEL_REF_SEPARATOR = '::'

export function encodeModelRef(serviceId: number, model: string): string {
  return `${serviceId}${MODEL_REF_SEPARATOR}${model}`
}

export function decodeModelRef(
  ref: string
): { serviceId: number; model: string } | null {
  const index = ref.indexOf(MODEL_REF_SEPARATOR)
  if (index <= 0) return null
  const serviceId = Number(ref.slice(0, index))
  if (!Number.isInteger(serviceId) || serviceId <= 0) return null
  return { serviceId, model: ref.slice(index + MODEL_REF_SEPARATOR.length) }
}
