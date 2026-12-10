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
