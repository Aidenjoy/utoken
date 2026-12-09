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
import creativePages from '../../creative/pages.json'
import { getStatus } from './api'

type AppMode = 'creative' | 'full'

export const CREATIVE_HOME = creativePages.home

const creativeWorkspace = new RegExp(
  `^(?:${creativePages.workspace.join('|')})$`
)
const creativeAccess = new RegExp(`^(?:${creativePages.access.join('|')})$`)
let appMode: AppMode = 'creative'
let appModeRequest: Promise<AppMode> | undefined

/** Resolve the server mode before any route or navigation menu can render. */
export function loadAppMode(): Promise<AppMode> {
  const embeddedMode = document.querySelector<HTMLMetaElement>(
    'meta[name="app-mode"]'
  )?.content
  if (embeddedMode === 'creative' || embeddedMode === 'full') {
    appMode = embeddedMode
    return Promise.resolve(appMode)
  }

  // A standalone frontend or Rsbuild dev server does not inject the mode.
  appModeRequest ??= getStatus()
    .then((status) => {
      appMode = status?.app_mode === 'full' ? 'full' : 'creative'
      return appMode
    })
    .catch(() => appMode)
  return appModeRequest
}

/** Read the mode already resolved by the root route. */
export function isCreativeMode(): boolean {
  return appMode === 'creative'
}

/** Match the creative workspaces and their signed-in support pages. */
export function isCreativeWorkspace(pathname: string): boolean {
  return creativeWorkspace.test(pathname.replace(/\/$/, ''))
}

/** Match pages allowed by the creative mode router. */
export function isCreativePage(pathname: string): boolean {
  return (
    isCreativeWorkspace(pathname) ||
    creativeAccess.test(pathname.replace(/\/$/, ''))
  )
}

/** Keep valid login return targets and use the mode's workspace by default. */
export function postLoginPath(redirectTo?: string): string {
  if (!isCreativeMode()) return redirectTo || '/dashboard'
  if (!redirectTo) return CREATIVE_HOME

  try {
    const url = new URL(redirectTo, window.location.origin)
    if (
      url.origin === window.location.origin &&
      isCreativeWorkspace(url.pathname)
    ) {
      return url.pathname + url.search + url.hash
    }
  } catch {
    // Invalid return targets use the creative home.
  }
  return CREATIVE_HOME
}
