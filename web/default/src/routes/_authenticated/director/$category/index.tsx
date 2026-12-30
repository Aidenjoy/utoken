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
import { createFileRoute } from '@tanstack/react-router'
import { z } from 'zod'

import { Main } from '@/components/layout'
import { isDirectorCategory } from '@/features/director/constants'
import { DirectorListPage } from '@/features/director/director-list-page'
import { SHOWCASE_WORKS } from '@/features/home/plavo-site-data'

export const Route = createFileRoute('/_authenticated/director/$category/')({
  validateSearch: z.object({
    showcase: z.string().optional().catch(undefined),
  }),
  component: DirectorCategoryIndexRoutePage,
})

// 只匹配本站画廊中已公开的案例，链接参数不会当作项目 ID 或项目内容。
function DirectorCategoryIndexRoutePage() {
  const category = Route.useParams().category
  const { showcase } = Route.useSearch()
  if (!isDirectorCategory(category)) {
    return null
  }
  return (
    <Main>
      <DirectorListPage
        key={category}
        category={category}
        example={
          category === 'drama'
            ? SHOWCASE_WORKS.find((work) => work.id === showcase)
            : undefined
        }
      />
    </Main>
  )
}
