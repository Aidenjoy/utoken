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

// 非资源加载类运行时崩溃仍尝试刷新一次，sessionStorage 守卫防止无限刷新。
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

/** 路由分包失败可能由限流引起，交给用户在原地址手动重试。 */
export function RootError({ error }: { error?: unknown }) {
  // 渲染阶段消费并立即清除守卫：走到这里说明应用已重新构建成功，
  // 下一次崩溃允许再自动刷新一次（清除放 effect 里会因根组件已先挂载而失效）
  const [guardConsumed] = React.useState(consumeReloadGuard)

  const chunkLoadFailed =
    error instanceof Error &&
    (error.name === 'ChunkLoadError' ||
      /loading (css )?chunk |dynamically imported module|importing a module script failed/i.test(
        error.message
      ))
  const isRuntimeCrash = !chunkLoadFailed && getHttpStatus(error) === undefined

  React.useEffect(() => {
    if (!isRuntimeCrash || guardConsumed) return
    try {
      window.sessionStorage.setItem(RELOAD_GUARD_KEY, '1')
    } catch {
      /* 存储不可用时不刷新，直接展示错误页 */
      return
    }
    window.location.reload()
  }, [isRuntimeCrash, guardConsumed])

  return <GeneralError error={error} chunkLoadFailed={chunkLoadFailed} />
}
