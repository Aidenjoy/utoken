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

import type {
  ChannelDiscountAdjustInput,
  ChannelDiscountCreateInput,
  ChannelDiscountDeleteInput,
  ChannelDiscountMutationResponse,
  ChannelRecalcControlInput,
  ChannelRecalcJobsResponse,
  ChannelRecalcStartInput,
  ChannelRecalcTaskResponse,
  ChannelTopupCreateInput,
  ChannelTopupMutationResponse,
  ChannelTopupSummaryResponse,
  ChannelTopupUpdateInput,
  GetChannelDiscountsResponse,
  GetChannelTopupsResponse,
  GetUpstreamDiscountsResponse,
  GetUpstreamHolidaysResponse,
  ImportUpstreamHolidaysResponse,
  SaveUpstreamDiscountsResponse,
  SaveUpstreamHolidaysInput,
  SaveUpstreamHolidaysResponse,
  UpstreamDiscountMap,
  UpstreamDiscountsStatusResponse,
} from './types'

export async function getUpstreamDiscounts(
  channelId: number
): Promise<GetUpstreamDiscountsResponse> {
  const res = await api.get('/api/upstream-discounts', {
    params: { channel_id: channelId },
  })
  return res.data
}

export async function getUpstreamDiscountsStatus(): Promise<UpstreamDiscountsStatusResponse> {
  const res = await api.get('/api/upstream-discounts/status')
  return res.data
}

export async function saveUpstreamDiscounts(
  channelId: number,
  discounts: UpstreamDiscountMap,
  offpeakModels: string[] = []
): Promise<SaveUpstreamDiscountsResponse> {
  const res = await api.post('/api/upstream-discounts', {
    channel_id: channelId,
    discounts,
    offpeak_models: offpeakModels,
  })
  return res.data
}

// ============================================================================
// 节假日日历（分时计价用）
// ============================================================================

export async function getUpstreamHolidays(): Promise<GetUpstreamHolidaysResponse> {
  const res = await api.get('/api/upstream-discounts/holidays')
  return res.data
}

export async function saveUpstreamHolidays(
  input: SaveUpstreamHolidaysInput
): Promise<SaveUpstreamHolidaysResponse> {
  const res = await api.post('/api/upstream-discounts/holidays', input)
  return res.data
}

export async function importUpstreamHolidays(
  year: number
): Promise<ImportUpstreamHolidaysResponse> {
  // 服务端代理拉取，两个数据源各 15s 超时，放宽请求超时；
  // 失败提示由调用方单次弹出：跳过全局拦截器，避免重复 toast。
  const res = await api.get('/api/upstream-discounts/holidays/import', {
    params: { year },
    timeout: 35000,
    skipBusinessError: true,
    skipErrorHandler: true,
  })
  return res.data
}

// ============================================================================
// 渠道优惠（统一优惠记录）
// ============================================================================

export async function getChannelDiscounts(
  channelId: number
): Promise<GetChannelDiscountsResponse> {
  const res = await api.get('/api/channel-discounts', {
    params: { channel_id: channelId },
  })
  return res.data
}

export async function createChannelDiscount(
  input: ChannelDiscountCreateInput
): Promise<ChannelDiscountMutationResponse> {
  const res = await api.post('/api/channel-discounts', input)
  return res.data
}

export async function adjustChannelDiscount(
  input: ChannelDiscountAdjustInput
): Promise<ChannelDiscountMutationResponse> {
  const res = await api.post('/api/channel-discounts/adjust', input)
  return res.data
}

export async function deleteChannelDiscount(
  input: ChannelDiscountDeleteInput
): Promise<ChannelDiscountMutationResponse> {
  const res = await api.post('/api/channel-discounts/delete', input)
  return res.data
}

// ============================================================================
// 渠道重算（异步后台任务）
// ============================================================================

export async function startChannelDiscountRecalc(
  input: ChannelRecalcStartInput
): Promise<ChannelRecalcTaskResponse> {
  // 失败提示由调用方单次弹出：跳过全局拦截器，避免重复 toast。
  const res = await api.post('/api/channel-discounts/recalculate', input, {
    skipBusinessError: true,
    skipErrorHandler: true,
  })
  return res.data
}

export async function listChannelDiscountRecalcJobs(
  channelId: number
): Promise<ChannelRecalcJobsResponse> {
  // 轮询接口：404/网络错误时组件停止轮询并单次提示，不刷屏。
  const res = await api.get('/api/channel-discounts/recalculate/jobs', {
    params: { channel_id: channelId },
    skipErrorHandler: true,
  })
  return res.data
}

export async function controlChannelDiscountRecalc(
  input: ChannelRecalcControlInput
): Promise<ChannelRecalcTaskResponse> {
  const res = await api.post(
    '/api/channel-discounts/recalculate/control',
    input,
    { skipBusinessError: true, skipErrorHandler: true }
  )
  return res.data
}

// ============================================================================
// 上游充值记录（仅档案，不参与计费）
// ============================================================================

export async function getChannelTopups(
  channelId: number
): Promise<GetChannelTopupsResponse> {
  const res = await api.get('/api/channel-topups', {
    params: { channel_id: channelId },
  })
  return res.data
}

export async function getChannelTopupSummary(): Promise<ChannelTopupSummaryResponse> {
  const res = await api.get('/api/channel-topups/summary')
  return res.data
}

export async function createChannelTopup(
  input: ChannelTopupCreateInput
): Promise<ChannelTopupMutationResponse> {
  const res = await api.post('/api/channel-topups', input)
  return res.data
}

export async function updateChannelTopup(
  input: ChannelTopupUpdateInput
): Promise<ChannelTopupMutationResponse> {
  const res = await api.put('/api/channel-topups', input)
  return res.data
}

export async function deleteChannelTopup(
  id: number
): Promise<ChannelTopupMutationResponse> {
  const res = await api.delete(`/api/channel-topups/${id}`)
  return res.data
}
