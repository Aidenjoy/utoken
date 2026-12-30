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
import * as React from 'react'

import { GeneralError } from './general-error'
import { getHttpStatus } from './http-status'

// 运行时崩溃及发版后失效的分包最多自动刷新一次。
const RELOAD_GUARD_KEY = 'root_error_auto_reloaded'

// StrictMode double-invokes useState initializers in dev. Reading and clearing
// the guard inside the initializer would let the second invocation see an
// already-consumed key, so every crash would look "not yet reloaded" and turn
// the single recovery reload into an infinite reload loop. Memoize the consume
// at module scope so repeated invocations agree; a fresh page load resets it.
let reloadGuardConsumed: boolean | null = null

function consumeReloadGuard(): boolean {
  if (reloadGuardConsumed !== null) return reloadGuardConsumed
  try {
    reloadGuardConsumed =
      window.sessionStorage.getItem(RELOAD_GUARD_KEY) === '1'
    window.sessionStorage.removeItem(RELOAD_GUARD_KEY)
  } catch {
    reloadGuardConsumed = true // 存储不可用时视为已刷新过，避免刷新循环
  }
  return reloadGuardConsumed
}

/** 已知限流交给用户手动重试，旧版本分包失效时尝试刷新获取新入口。 */
export function RootError({ error }: { error?: unknown }) {
  // 渲染阶段消费并立即清除守卫：走到这里说明应用已重新构建成功，
  // 下一次崩溃允许再自动刷新一次（清除放 effect 里会因根组件已先挂载而失效）
  const [guardConsumed] = React.useState(consumeReloadGuard)

  const bundleFailed =
    error instanceof Error &&
    (error.name === 'ChunkLoadError' ||
      /loading (css )?chunk /i.test(error.message))
  // 原生动态导入失败已由 TanStack Router 尝试一次恢复，避免重复刷新。
  const importFailed =
    error instanceof Error &&
    /dynamically imported module|importing a module script failed/i.test(
      error.message
    )
  const status = getHttpStatus(error)
  const shouldReload = bundleFailed
    ? status !== 429
    : !importFailed && status === undefined

  React.useEffect(() => {
    if (!shouldReload || guardConsumed) return
    try {
      window.sessionStorage.setItem(RELOAD_GUARD_KEY, '1')
    } catch {
      /* 存储不可用时不刷新，直接展示错误页 */
      return
    }
    window.location.reload()
  }, [shouldReload, guardConsumed])

  return (
    <GeneralError
      error={error}
      chunkLoadFailed={bundleFailed || importFailed}
    />
  )
}
