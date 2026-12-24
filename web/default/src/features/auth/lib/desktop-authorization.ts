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
const DESKTOP_AUTH_PATH = '/api/desktop-auth/authorize'
const DESKTOP_CALLBACK =
  /^http:\/\/127\.0\.0\.1:([1-9]\d{0,4})\/desktop-auth\/callback$/

/**
 * 从登录或注册的 redirect 中识别站内桌面授权确认页。
 * 只接受约定的六个 GET 参数，实际会话与授权请求仍由 Go 端复核。
 */
export function getDesktopAuthorizationPath(
  redirect?: string
): string | undefined {
  if (
    !redirect?.startsWith(`${DESKTOP_AUTH_PATH}?`) ||
    redirect.includes('#')
  ) {
    return undefined
  }

  const params = new URLSearchParams(redirect.slice(DESKTOP_AUTH_PATH.length))
  const callback = DESKTOP_CALLBACK.exec(params.get('redirect_uri') ?? '')
  if (
    [...params].length !== 6 ||
    params.get('response_type') !== 'code' ||
    params.get('client_id') !== 'yun-token-desktop' ||
    params.get('code_challenge_method') !== 'S256' ||
    !/^[A-Za-z0-9_-]{43}$/.test(params.get('code_challenge') ?? '') ||
    !/^[A-Za-z0-9_-]{22,128}$/.test(params.get('state') ?? '') ||
    !callback ||
    Number(callback[1]) > 65535
  ) {
    return undefined
  }

  return `${DESKTOP_AUTH_PATH}?${params.toString()}`
}
