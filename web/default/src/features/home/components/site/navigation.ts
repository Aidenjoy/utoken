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
/** 页内锚点滚动：优先平滑滚动，系统开启「减少动态效果」时直接跳转。 */
export function scrollToSection(id: string) {
  const target = document.querySelector<HTMLElement>(`#${id}`)
  if (!target) return
  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches
  target.scrollIntoView({
    behavior: reduced ? 'auto' : 'smooth',
    block: 'start',
  })
  window.history.replaceState(window.history.state, '', `#${id}`)
}

/** 区块是否存在于当前页面，避免对无效锚点做拦截。 */
export function hasSection(id: string): boolean {
  return Boolean(document.querySelector(`#${id}`))
}
