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
import { useEffect, useRef } from 'react'

declare global {
  interface Window {
    turnstile?: {
      render: (element: HTMLElement, options: Record<string, unknown>) => string
      remove: (widgetId: string) => void
    }
  }
}

interface TurnstileProps {
  siteKey: string
  onVerify: (token: string) => void
  onExpire?: () => void
  className?: string
}

export function Turnstile({
  siteKey,
  onVerify,
  onExpire,
  className,
}: TurnstileProps) {
  const ref = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    let widget: string | undefined
    const render = () => {
      if (!ref.current || !window.turnstile) return
      try {
        widget = window.turnstile.render(ref.current, {
          sitekey: siteKey,
          callback: (token: string) => onVerify(token),
          'error-callback': () => onExpire?.(),
          'expired-callback': () => onExpire?.(),
        })
      } catch {
        /* empty */
      }
    }

    // 切换登录方式或进入注册页时，脚本可能仍在加载。新表单需要自己的监听。
    const scriptId = 'cf-turnstile'
    let script = document.querySelector<HTMLScriptElement>(`#${scriptId}`)
    if (window.turnstile) {
      render()
    } else {
      if (!script) {
        const tag = document.createElement('script')
        tag.id = scriptId
        tag.src =
          'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit'
        tag.async = true
        tag.defer = true
        script = document.head.appendChild(tag)
      }
      script.addEventListener('load', render)
    }
    return () => {
      script?.removeEventListener('load', render)
      if (widget !== undefined) window.turnstile?.remove(widget)
    }
  }, [siteKey, onVerify, onExpire])

  return <div ref={ref} className={className} />
}
