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
import { createFileRoute, redirect } from '@tanstack/react-router'

import { CREATIVE_HOME } from '@/lib/app-mode'

// 根路径由 __root 的 beforeLoad 统一重定向到创作首页，这里仅作兜底。
export const Route = createFileRoute('/')({
  beforeLoad: () => {
    throw redirect({ to: CREATIVE_HOME, search: true, replace: true })
  },
})
