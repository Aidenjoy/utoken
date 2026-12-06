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
import { api } from '@/lib/api'

import type {
  OperationsWorkbenchResponse,
  WorkbenchBreakdownDim,
  WorkbenchBreakdownResponse,
  WorkbenchDetailResponse,
  WorkbenchDetailTarget,
  WorkbenchPromotionResponse,
  WorkbenchRange,
} from './types'

function rangeParams(range: WorkbenchRange) {
  return { start: range.start ?? 0, end: range.end ?? 0 }
}

export async function getOperationsWorkbench(
  range: WorkbenchRange
): Promise<OperationsWorkbenchResponse> {
  const res = await api.get('/api/operations/workbench', {
    params: rangeParams(range),
  })
  return res.data
}

export async function getWorkbenchBreakdown(
  dim: WorkbenchBreakdownDim,
  range: WorkbenchRange
): Promise<WorkbenchBreakdownResponse> {
  const res = await api.get('/api/operations/workbench/breakdown', {
    params: { dim, ...rangeParams(range) },
  })
  return res.data
}

export async function getWorkbenchPromotion(
  range: WorkbenchRange
): Promise<WorkbenchPromotionResponse> {
  const res = await api.get('/api/operations/workbench/promotion', {
    params: rangeParams(range),
  })
  return res.data
}

export async function getWorkbenchDetail(
  target: WorkbenchDetailTarget,
  range: WorkbenchRange
): Promise<WorkbenchDetailResponse> {
  const res = await api.get('/api/operations/workbench/detail', {
    params: {
      kind: target.kind,
      id: target.id,
      model: target.key,
      ...rangeParams(range),
    },
  })
  return res.data
}
