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
import { Scale } from 'lucide-react'

import { TitledCard } from '@/components/ui/titled-card'
import { AttributionNotice } from '@/features/legal'

/**
 * 设置页的「关于与开源许可」卡片。
 *
 * NOTICE（AGPLv3 第 7 条附加条款）要求修改版在 UI 的 about / legal /
 * footer / attribution 位置保留原项目归属与可见链接。
 */
export function AboutLicenseCard() {
  return (
    <TitledCard
      title='关于与开源许可'
      description='本软件为修改版本，遵循 GNU AGPL v3.0'
      icon={<Scale className='size-4' />}
      disableHoverEffect
    >
      <div className='space-y-3'>
        <AttributionNotice />
        <p className='text-muted-foreground text-xs leading-relaxed'>
          许可证全文、NOTICE 与第三方许可证清单：
          <a
            href='/about'
            className='hover:text-primary ml-1 underline underline-offset-4'
          >
            /about
          </a>
        </p>
      </div>
    </TitledCard>
  )
}
