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
type IconProps = { className?: string }

/** Windows 四格标志 */
export function WindowsIcon({ className }: IconProps) {
  return (
    <svg viewBox='0 0 24 24' aria-hidden='true' className={className}>
      <path
        fill='currentColor'
        d='M3.2 5.6 10.6 4.5v6.9H3.2V5.6Zm8.5-1.2L20.8 3v8.4h-9.1V4.4ZM3.2 12.6h7.4v6.9L3.2 18.4v-5.8Zm8.5 0h9.1V21l-9.1-1.4v-7Z'
      />
    </svg>
  )
}

/** Apple 标志 */
export function AppleIcon({ className }: IconProps) {
  return (
    <svg viewBox='0 0 24 24' aria-hidden='true' className={className}>
      <path
        fill='currentColor'
        d='M16.37 1.43c0 1.14-.42 2.2-1.19 3.03-.9.98-2.13 1.55-3.3 1.46-.02-1.16.47-2.28 1.22-3.06.85-.9 2.24-1.55 3.27-1.43ZM20.6 17.2c-.5 1.15-.74 1.66-1.38 2.68-.9 1.43-2.17 3.21-3.75 3.22-1.4.01-1.76-.91-3.66-.9-1.9.01-2.3.92-3.7.9-1.58-.01-2.78-1.62-3.68-3.05-2.52-4-2.79-8.7-1.23-11.2 1.11-1.78 2.86-2.82 4.5-2.82 1.67 0 2.72.92 4.1.92 1.34 0 2.15-.92 4.08-.92 1.47 0 3.02.8 4.13 2.18-3.63 1.99-3.04 7.17 1.59 8.99Z'
      />
    </svg>
  )
}
