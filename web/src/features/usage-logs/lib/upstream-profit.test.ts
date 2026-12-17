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
import { describe, expect, test } from 'vitest'

import type { UsageLog } from '../data/schema'
import type { TaskLog } from '../types'
import { getTaskUpstreamProfit, getUpstreamProfit } from './format'

function makeLog(overrides: Partial<UsageLog> = {}): UsageLog {
  return {
    id: 1,
    user_id: 1,
    created_at: 1700000000,
    type: 2,
    content: '',
    username: 'alice',
    token_name: 'primary',
    model_name: 'gpt-4.1',
    quota: 5000,
    subscription_quota: 0,
    prompt_tokens: 100,
    completion_tokens: 200,
    upstream_prompt_tokens: 0,
    upstream_completion_tokens: 0,
    use_time: 1,
    is_stream: false,
    channel: 1,
    channel_name: 'east',
    channel_info: '',
    token_id: 1,
    group: 'default',
    ip: '',
    other: '',
    request_id: '',
    upstream_request_id: '',
    http_status: 0,
    task_settle: false,
    ...overrides,
  }
}

function withAdminInfo(info: Record<string, unknown>): string {
  return JSON.stringify({ admin_info: info })
}

describe('getUpstreamProfit', () => {
  test('consume row: wallet charge minus upstream paid', () => {
    const log = makeLog({
      quota: 5000,
      other: withAdminInfo({ upstream_paid_quota: 4000 }),
    })
    expect(getUpstreamProfit(log)).toBe(1000)
  })

  test('missing snapshot yields null (rendered as —)', () => {
    expect(getUpstreamProfit(makeLog())).toBe(null)
    expect(getUpstreamProfit(makeLog({ other: withAdminInfo({}) }))).toBe(null)
  })

  test('subscription rows are incomparable (points vs quota)', () => {
    const log = makeLog({
      quota: 0,
      subscription_quota: 5000,
      other: JSON.stringify({
        billing_source: 'subscription',
        admin_info: { upstream_paid_quota: 4000 },
      }),
    })
    expect(getUpstreamProfit(log)).toBe(null)
  })

  test('task settle delta rows are excluded to avoid double counting', () => {
    const log = makeLog({
      task_settle: true,
      other: withAdminInfo({ upstream_paid_quota: 4000 }),
    })
    expect(getUpstreamProfit(log)).toBe(null)
  })

  test('refund rows (type 6) carry a reversal but no profit', () => {
    const log = makeLog({
      type: 6,
      quota: -5000,
      other: withAdminInfo({ upstream_paid_quota: -4000 }),
    })
    expect(getUpstreamProfit(log)).toBe(null)
  })

  test('coupon-funded rows count the coupon charge as revenue', () => {
    const log = makeLog({
      quota: 3000,
      other: JSON.stringify({
        billing_source: 'coupon',
        admin_info: { upstream_paid_quota: 4000 },
      }),
    })
    expect(getUpstreamProfit(log)).toBe(-1000)
  })

  test('non-finite snapshot yields null', () => {
    const log = makeLog({
      other: withAdminInfo({ upstream_paid_quota: Number.NaN }),
    })
    expect(getUpstreamProfit(log)).toBe(null)
  })
})

describe('getTaskUpstreamProfit', () => {
  const baseTask: TaskLog = {
    id: 1,
    user_id: 1,
    task_id: 'task-1',
    action: 'GENERATE',
    channel_id: 1,
    submit_time: 1700000000,
    status: 'SUCCESS',
    quota: 10000,
    upstream_paid_quota: 5000,
  }

  test('task charge minus upstream paid', () => {
    expect(getTaskUpstreamProfit(baseTask)).toBe(5000)
  })

  test('missing snapshot yields null', () => {
    expect(
      getTaskUpstreamProfit({ ...baseTask, upstream_paid_quota: undefined })
    ).toBe(null)
  })

  test('subscription tasks are incomparable', () => {
    expect(
      getTaskUpstreamProfit({ ...baseTask, billing_source: 'subscription' })
    ).toBe(null)
  })

  test('negative profit when cost exceeds charge', () => {
    expect(
      getTaskUpstreamProfit({
        ...baseTask,
        quota: 1000,
        upstream_paid_quota: 2000,
      })
    ).toBe(-1000)
  })

  test('missing charge treated as zero', () => {
    expect(getTaskUpstreamProfit({ ...baseTask, quota: undefined })).toBe(-5000)
  })
})
