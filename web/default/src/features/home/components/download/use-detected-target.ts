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
import { useEffect, useState } from 'react'

import type { DownloadTargetKey } from './platforms'

type UserAgentData = {
  platform?: string
  getHighEntropyValues?: (
    hints: string[]
  ) => Promise<{ architecture?: string; platform?: string }>
}

type NavigatorWithUA = Navigator & { userAgentData?: UserAgentData }

function targetFromPlatform(platform: string): DownloadTargetKey | null {
  if (/windows/i.test(platform)) return 'windows-x64'
  if (/mac/i.test(platform)) return 'macos-arm64'
  return null
}

/**
 * 识别访客系统并给出推荐平台。
 *
 * 先读 navigator.userAgentData（Chromium 系），再用 UA 字符串兜底；
 * macOS 的芯片架构通过 getHighEntropyValues 异步修正，识别失败时按
 * Apple Silicon 推荐（当前绝大多数 Mac 机型）。
 */
export function useDetectedTarget(): DownloadTargetKey | null {
  const [target, setTarget] = useState<DownloadTargetKey | null>(null)

  useEffect(() => {
    let active = true
    const nav = navigator as NavigatorWithUA
    const data = nav.userAgentData
    const ua = nav.userAgent || ''
    const platform =
      data?.platform ||
      (/Windows/i.test(ua) ? 'Windows' : /Mac/i.test(ua) ? 'macOS' : '')
    const detected = targetFromPlatform(platform)
    if (!detected) {
      setTarget(null)
      return
    }
    setTarget(detected)
    if (detected !== 'macos-arm64' || !data?.getHighEntropyValues) {
      return
    }
    data
      .getHighEntropyValues(['architecture'])
      .then((values) => {
        if (!active) return
        if (/x86/i.test(values?.architecture ?? '')) {
          setTarget('macos-x64')
        }
      })
      .catch(() => {
        // 无法读取芯片架构时保留 Apple Silicon 推荐。
      })
    return () => {
      active = false
    }
  }, [])

  return target
}
