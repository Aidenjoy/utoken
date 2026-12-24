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
import type { SVGProps } from 'react'

import { cn } from '@/lib/utils'

export function Logo({ className, ...props }: SVGProps<SVGSVGElement>) {
  return (
    <svg
      id='plavo-logo'
      viewBox='0 0 100 100'
      xmlns='http://www.w3.org/2000/svg'
      height='24'
      width='24'
      fill='none'
      className={cn('size-6', className)}
      {...props}
    >
      <title>PLAVO</title>
      <defs>
        <linearGradient
          id='plavo-inline-stem'
          x1='18'
          y1='88'
          x2='48'
          y2='14'
          gradientUnits='userSpaceOnUse'
        >
          <stop offset='0%' stopColor='#004BFF' />
          <stop offset='55%' stopColor='#0A72FF' />
          <stop offset='100%' stopColor='#00D2FF' />
        </linearGradient>
        <linearGradient
          id='plavo-inline-loop'
          x1='30'
          y1='14'
          x2='84'
          y2='62'
          gradientUnits='userSpaceOnUse'
        >
          <stop offset='0%' stopColor='#00D2FF' />
          <stop offset='48%' stopColor='#007BFF' />
          <stop offset='100%' stopColor='#004BFF' />
        </linearGradient>
      </defs>
      <path
        d='M36 12 H58 C76.5 12 86 22.2 86 37.5 C86 52.8 75.5 63 57 63 H44 L44 47.5 H55.5 C64.2 47.5 69.5 43.4 69.5 37.5 C69.5 31.6 64.2 27.5 55.5 27.5 H36 L24 12 Z'
        fill='url(#plavo-inline-loop)'
      />
      <path
        d='M21 16.5 C21 14 23 12 25.5 12 H37.5 V75.5 C37.5 78.2 36.2 80.7 34 82.2 L24.8 88.2 C22.8 89.5 21 88.1 21 85.7 V16.5 Z'
        fill='url(#plavo-inline-stem)'
      />
    </svg>
  )
}
