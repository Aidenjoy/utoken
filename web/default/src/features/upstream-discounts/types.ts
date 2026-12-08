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
// 上游进货折扣：模型名 → (0,1] ratio，精确匹配。平台机密，仅管理员读写。
export type UpstreamDiscountMap = Record<string, number>

export interface UpstreamDiscountsData {
  channel_id: number
  channel_name: string
  models: string[]
  discounts: UpstreamDiscountMap
}

export interface GetUpstreamDiscountsResponse {
  success: boolean
  message?: string
  data?: UpstreamDiscountsData
}

export interface SaveUpstreamDiscountsResponse {
  success: boolean
  message?: string
}

// 列表状态标签：仅返回已配置渠道的 id 集合，不携带折扣值（平台机密）。
export interface UpstreamDiscountsStatusResponse {
  success: boolean
  message?: string
  data?: {
    configured_channel_ids: number[]
  }
}
