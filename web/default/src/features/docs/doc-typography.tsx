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
import type { ReactNode } from 'react'

export function P(props: { children: ReactNode }) {
  return (
    <p className='text-muted-foreground text-sm leading-relaxed'>
      {props.children}
    </p>
  )
}

export function InlineCode(props: { children: ReactNode }) {
  return (
    <code className='bg-muted rounded px-1.5 py-0.5 font-mono text-xs'>
      {props.children}
    </code>
  )
}

export function Note(props: { children: ReactNode }) {
  return (
    <div className='border-border/70 bg-muted/40 text-muted-foreground rounded-lg border px-3.5 py-2.5 text-xs leading-relaxed'>
      {props.children}
    </div>
  )
}

/** 渲染 i18n 译文：反引号包裹的片段渲染为行内代码，避免译文与 InlineCode 碎片拼接 */
export function DocText(props: { text: string }) {
  let offset = 0
  return props.text.split('`').map((part, i) => {
    const start = offset
    offset += part.length + 1
    if (i % 2 === 0) return part
    return <InlineCode key={start}>{part}</InlineCode>
  })
}

export function FaqItem(props: { q: string; a: ReactNode }) {
  return (
    <div className='border-border/60 bg-card/40 rounded-xl border px-4 py-3'>
      <p className='mb-1.5 text-sm font-medium'>{props.q}</p>
      <div className='text-muted-foreground space-y-2 text-sm leading-relaxed'>
        {props.a}
      </div>
    </div>
  )
}
