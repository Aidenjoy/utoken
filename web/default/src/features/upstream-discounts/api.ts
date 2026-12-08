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
  GetUpstreamDiscountsResponse,
  GetUpstreamTrialDataResponse,
  GraduationAdjustmentInput,
  GraduationDeleteInput,
  RetroGraduationInput,
  SaveUpstreamDiscountsResponse,
  SaveUpstreamTrialPlanInput,
  UpstreamDiscountMap,
  UpstreamDiscountsStatusResponse,
  UpstreamRebateInput,
  UpstreamRecalculateInput,
  UpstreamRecalculateResponse,
  UpstreamTrialMutationResponse,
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
  discounts: UpstreamDiscountMap
): Promise<SaveUpstreamDiscountsResponse> {
  const res = await api.post('/api/upstream-discounts', {
    channel_id: channelId,
    discounts,
  })
  return res.data
}

export async function getUpstreamTrialData(
  channelId: number
): Promise<GetUpstreamTrialDataResponse> {
  const res = await api.get('/api/upstream-discounts/trial', {
    params: { channel_id: channelId },
  })
  return res.data
}

export async function saveUpstreamTrialPlan(
  input: SaveUpstreamTrialPlanInput
): Promise<UpstreamTrialMutationResponse> {
  const res = await api.post('/api/upstream-discounts/trial-plan', input)
  return res.data
}

export async function graduateUpstreamTrialModel(
  channelId: number,
  modelName: string,
  discount: number
): Promise<UpstreamTrialMutationResponse> {
  const res = await api.post('/api/upstream-discounts/graduate', {
    channel_id: channelId,
    model_name: modelName,
    discount,
  })
  return res.data
}

export async function adjustUpstreamGraduation(
  input: GraduationAdjustmentInput
): Promise<UpstreamTrialMutationResponse> {
  const res = await api.post(
    '/api/upstream-discounts/graduation-adjustment',
    input
  )
  return res.data
}

export async function saveUpstreamRebate(
  input: UpstreamRebateInput
): Promise<UpstreamTrialMutationResponse> {
  const res = await api.post('/api/upstream-discounts/rebate', input)
  return res.data
}

export async function createRetroGraduation(
  input: RetroGraduationInput
): Promise<UpstreamTrialMutationResponse> {
  const res = await api.post('/api/upstream-discounts/retro-graduation', input)
  return res.data
}

export async function deleteUpstreamGraduation(
  input: GraduationDeleteInput
): Promise<UpstreamTrialMutationResponse> {
  const res = await api.post('/api/upstream-discounts/graduation-delete', input)
  return res.data
}

export async function recalculateUpstreamCost(
  input: UpstreamRecalculateInput
): Promise<UpstreamRecalculateResponse> {
  const res = await api.post('/api/upstream-discounts/recalculate', input)
  return res.data
}
