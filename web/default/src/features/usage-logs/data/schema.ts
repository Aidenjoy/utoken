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
/**
 * Zod schemas for common logs
 * This file should only contain Zod schemas and types inferred from them
 */
import { z } from 'zod'

// Usage log schema
export const usageLogSchema = z.object({
  id: z.number(),
  user_id: z.number(),
  created_at: z.number(),
  type: z.number(),
  content: z.string(),
  username: z.string().default(''),
  token_name: z.string().default(''),
  model_name: z.string().default(''),
  quota: z.number().default(0),
  subscription_quota: z.number().default(0),
  prompt_tokens: z.number().default(0),
  completion_tokens: z.number().default(0),
  // Real upstream tokens before user token-rate scaling (seedance video tasks).
  // 0 means "no separate record" -> fall back to the billed tokens above.
  upstream_prompt_tokens: z.number().default(0),
  upstream_completion_tokens: z.number().default(0),
  use_time: z.number().default(0),
  is_stream: z.boolean().default(false),
  channel: z.number().default(0),
  channel_name: z.string().nullish().default(''),
  channel_info: z.string().nullish().default(''),
  token_id: z.number().default(0),
  group: z.string().default(''),
  ip: z.string().default(''),
  other: z.string().default(''),
  request_id: z.string().default(''),
  upstream_request_id: z.string().default(''),
  // API 审计日志（type=8/9）的响应 HTTP 状态码；非 API 行与历史行为 0，
  // 展示层为 0 时回落 other.http_status 兜底。
  http_status: z.number().default(0),
  // 异步任务差额结算行标记：tokens 为任务全量用量而非差额，利润列对其显示 —。
  task_settle: z.boolean().default(false),
  // 本行资金来源真列（写入时一次算定，不做现场推算）：
  // coupon / subscription / organization / test_quota / balance / mixed /
  // channel_test；空串表示历史行无法重建，展示层回落 other.billing_source。
  funding_source: z.string().default(''),
  // 本行由钱包「测试额度」子池承担的金额，恒满足 0 <= test_quota <= quota
  // （退款行存正数，净额 = consume − refund）；非钱包行恒为 0。
  test_quota: z.number().default(0),
})

export type UsageLog = z.infer<typeof usageLogSchema>
