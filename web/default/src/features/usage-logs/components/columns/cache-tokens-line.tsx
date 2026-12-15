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
import { useTranslation } from 'react-i18next'

import type { LogOtherData } from '../../types'

// 缓存读写子行：Tokens 与原始 Tokens 两列共用。费率缩放只作用于输出 tokens，
// 缓存不被缩放（同后端导出口径），故两列读同一份 other.cache_* 值。
// 格式「缓存↓ 命中 / 写入」：斜杠前为缓存命中、后为缓存写入，避免另起一行挤占空间。
export function CacheTokensLine({
  other,
}: {
  other: LogOtherData | null | undefined
}) {
  const { t } = useTranslation()
  const cacheReadTokens = other?.cache_tokens || 0
  const cacheCreationTokens = other?.cache_creation_tokens || 0
  const cacheWrite5m = other?.cache_creation_tokens_5m || 0
  const cacheWrite1h = other?.cache_creation_tokens_1h || 0
  const hasSplitCache = cacheWrite5m > 0 || cacheWrite1h > 0
  // 同后端 cacheWriteTokensTotal：总量与 5m+1h 拆分取较大者，避免漏计未拆分部分。
  const cacheWriteTokens = hasSplitCache
    ? Math.max(cacheCreationTokens, cacheWrite5m + cacheWrite1h)
    : cacheCreationTokens
  if (cacheReadTokens <= 0 && cacheWriteTokens <= 0) return null
  return (
    <div className='flex items-center gap-1 text-[11px]'>
      <span
        className='text-muted-foreground/60'
        title={`${t('Cache Hit')} / ${t('Cache Write')}`}
      >
        {t('Cache')}↓ {cacheReadTokens.toLocaleString()}
        {cacheWriteTokens > 0 && ` / ${cacheWriteTokens.toLocaleString()}`}
      </span>
    </div>
  )
}
