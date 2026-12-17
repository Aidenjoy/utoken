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
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  flexRender,
  getCoreRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { act, render, screen, within } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import {
  afterAll,
  afterEach,
  beforeEach,
  describe,
  expect,
  test,
  vi,
} from 'vitest'

import en from '@/i18n/locales/en.json'
import zh from '@/i18n/locales/zh.json'
import { formatLogQuota, parseQuotaFromDollars } from '@/lib/format'
import {
  DEFAULT_CURRENCY_CONFIG,
  useSystemConfigStore,
} from '@/stores/system-config-store'

import { usageLogSchema, type UsageLog } from '../../data/schema'
import { renderAuditContent } from '../../lib/format'
import type { LogOtherData } from '../../types'
import { useCommonLogsColumns } from '../columns/common-logs-columns'
import { DetailsDialog } from '../dialogs/details-dialog'

// Provider icons are unused by quota logs; their browser-only dependencies
// cannot be loaded by Vitest's Node ESM resolver.
vi.mock('@lobehub/icons', () => ({}))

vi.hoisted(() => {
  vi.stubGlobal('localStorage', {
    getItem: () => null,
    setItem: () => undefined,
    removeItem: () => undefined,
  })
})

// Stored quota is micro quota (config.quotaPerUnit micro = $1) and the log
// formatter keeps eight decimals, so fixtures and expected copy both go through
// the production helpers instead of a hard-coded quotaPerUnit / digit policy.
const usdQuota = (usd: number) => parseQuotaFromDollars(usd)
const usdMoney = (usd: number) => formatLogQuota(parseQuotaFromDollars(usd))

// yunb 定制：加减额度（user.quota_add / user.quota_subtract）的审计行会追加资金
// 性质后缀，未识别的 mark 归为“测试额度”；覆盖额度不带该后缀。
const FUNDING_EN = ' · Test Quota'
const FUNDING_ZH = ' · 测试额度'

afterAll(() => vi.unstubAllGlobals())

function QuotaLogPreview(props: { log: UsageLog }) {
  const table = useReactTable({
    data: [props.log],
    // 合并后列 hook 接收三态 scope；审计日志预览走个人视角。
    columns: useCommonLogsColumns('self'),
    getCoreRowModel: getCoreRowModel(),
  })
  const cell = table
    .getRowModel()
    .rows[0].getAllCells()
    .find((item) => item.column.id === 'content')
  if (!cell) throw new Error('The quota log must have a content column')

  return (
    <>
      {flexRender(cell.column.columnDef.cell, cell.getContext())}
      <DetailsDialog
        log={props.log}
        isAdmin={false}
        isRoot={false}
        open
        onOpenChange={() => undefined}
      />
    </>
  )
}

const cases = [
  {
    action: 'user.quota_add',
    params: {
      target_user_id: 42,
      target_username: 'quota-owner',
      mode: 'add',
      requested_quota: usdQuota(1),
      quota: usdQuota(1),
      from: usdQuota(1),
      to: usdQuota(2),
    },
    english: `Increase quota for user “quota-owner” (ID: 42) · Requested quota: ${usdMoney(1)} · ${usdMoney(1)} → ${usdMoney(2)}${FUNDING_EN}`,
    chinese: `增加用户「quota-owner」的额度（ID: 42） · 请求数额：${usdMoney(1)} · ${usdMoney(1)} → ${usdMoney(2)}${FUNDING_ZH}`,
  },
  {
    action: 'user.quota_add',
    params: { quota: usdQuota(1) },
    english: `Increase user quota · Target not recorded · Requested quota: ${usdMoney(1)} · Not recorded → Not recorded${FUNDING_EN}`,
    chinese: `增加用户额度 · 目标未记录 · 请求数额：${usdMoney(1)} · 未记录 → 未记录${FUNDING_ZH}`,
  },
  {
    action: 'user.quota_subtract',
    params: { quota: usdQuota(1) },
    english: `Decrease user quota · Target not recorded · Requested quota: ${usdMoney(1)} · Not recorded → Not recorded${FUNDING_EN}`,
    chinese: `减少用户额度 · 目标未记录 · 请求数额：${usdMoney(1)} · 未记录 → 未记录${FUNDING_ZH}`,
  },
  {
    action: 'user.quota_override',
    params: { from: usdQuota(1), to: 0 },
    english: `Override user quota · Target not recorded · Requested quota: ${usdMoney(0)} · ${usdMoney(1)} → ${usdMoney(0)}`,
    chinese: `覆盖用户额度 · 目标未记录 · 请求数额：${usdMoney(0)} · ${usdMoney(1)} → ${usdMoney(0)}`,
  },
]

describe('quota adjustment log localization', () => {
  const previousConfig = useSystemConfigStore.getState().config
  let queryClient: QueryClient

  beforeEach(() => {
    useSystemConfigStore.getState().setConfig({
      currency: { ...DEFAULT_CURRENCY_CONFIG },
    })
    queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    queryClient.setQueryData(['status'], {}, { updatedAt: Date.now() + 60_000 })
  })

  afterEach(() => {
    queryClient.clear()
    useSystemConfigStore.getState().setConfig(previousConfig)
  })

  test.each(cases)(
    '$action switches language in the preview and details',
    async (scenario) => {
      const i18n = createInstance()
      await i18n.init({
        lng: 'en',
        fallbackLng: 'en',
        resources: { en, zh },
        interpolation: { escapeValue: false },
      })
      // UsageLog 在合并后是 yunb 全字段口径，用 schema 补齐 subscription_quota /
      // upstream_* / channel_info / http_status / task_settle 默认值。
      const log: UsageLog = usageLogSchema.parse({
        id: 1,
        user_id: 1,
        created_at: 1,
        type: 1,
        content: 'English export fallback',
        username: 'quota-user',
        token_name: '',
        model_name: '',
        quota: 0,
        prompt_tokens: 0,
        completion_tokens: 0,
        use_time: 0,
        is_stream: false,
        channel: 0,
        channel_name: '',
        token_id: 0,
        group: '',
        ip: '',
        request_id: 'quota-request',
        upstream_request_id: '',
        other: JSON.stringify({
          op: { action: scenario.action, params: scenario.params },
        }),
      })
      render(
        <I18nextProvider i18n={i18n}>
          <QueryClientProvider client={queryClient}>
            <QuotaLogPreview log={log} />
          </QueryClientProvider>
        </I18nextProvider>
      )

      // The modal makes the table preview inert, but both remain rendered.
      expect(screen.getAllByText(scenario.english)).toHaveLength(2)
      expect(
        within(screen.getByRole('dialog')).getByText(scenario.english)
      ).toBeInTheDocument()
      await act(() => i18n.changeLanguage('zh'))
      expect(screen.getAllByText(scenario.chinese)).toHaveLength(2)
      expect(
        within(screen.getByRole('dialog')).getByText(scenario.chinese)
      ).toBeInTheDocument()
      expect(screen.queryByText('English export fallback')).toBeNull()
      if ('target_user_id' in scenario.params) {
        const dialog = within(screen.getByRole('dialog'))
        expect(dialog.getByText('quota-owner')).toBeVisible()
        expect(dialog.getByText('调整前额度')).toBeVisible()
        expect(dialog.getByText('调整后额度')).toBeVisible()
      }
    }
  )

  test('preserves legacy formatted quota parameters and unknown-action fallback', async () => {
    const i18n = createInstance()
    await i18n.init({ lng: 'en', resources: { en } })
    const other: LogOtherData = {
      op: {
        action: 'user.quota_add',
        params: { quota: 'legacy formatted quota' },
      },
    }
    expect(renderAuditContent(other, i18n.t)).toBe(
      `Increase user quota · Target not recorded · Requested quota: legacy formatted quota · Not recorded → Not recorded${FUNDING_EN}`
    )
    expect(
      renderAuditContent({ op: { action: 'unknown', params: {} } }, i18n.t)
    ).toBeNull()
    expect(renderAuditContent({}, i18n.t)).toBeNull()
  })
})
