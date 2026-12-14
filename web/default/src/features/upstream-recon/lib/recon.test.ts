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
import assert from 'node:assert/strict'
import { describe, test } from 'node:test'

import {
  buildReconFormData,
  filterReconDetails,
  formatReconTimeDiff,
  RECON_ISSUE_KEYS,
  RECON_ISSUE_ORDER,
} from './recon'
import type { UpstreamReconDetail } from '../types'

function makeDetail(
  overrides: Partial<UpstreamReconDetail> = {}
): UpstreamReconDetail {
  return {
    request_id: 'rid',
    source: 'upstream',
    status: 'ok',
    cost_diff: 0,
    cost_diff_known: true,
    time_diff_seconds: 0,
    time_diff_known: true,
    ...overrides,
  }
}

describe('filterReconDetails', () => {
  const details = [
    makeDetail({ request_id: 'a', status: 'ok' }),
    makeDetail({
      request_id: 'b',
      status: 'anomaly',
      issues: ['token_mismatch', 'cost_mismatch'],
    }),
    makeDetail({
      request_id: 'c',
      status: 'anomaly',
      issues: ['upstream_only'],
    }),
  ]

  test('no filter keeps all rows', () => {
    assert.equal(filterReconDetails(details, 'all', 'all').length, 3)
  })

  test('status filter', () => {
    const ok = filterReconDetails(details, 'ok', 'all')
    assert.deepEqual(
      ok.map((d) => d.request_id),
      ['a']
    )
    const anomaly = filterReconDetails(details, 'anomaly', 'all')
    assert.deepEqual(
      anomaly.map((d) => d.request_id),
      ['b', 'c']
    )
  })

  test('issue filter matches any issue on the row', () => {
    const cost = filterReconDetails(details, 'all', 'cost_mismatch')
    assert.deepEqual(
      cost.map((d) => d.request_id),
      ['b']
    )
  })

  test('status and issue filters combine', () => {
    assert.equal(filterReconDetails(details, 'ok', 'cost_mismatch').length, 0)
  })
})

describe('formatReconTimeDiff', () => {
  test('formats signed compact durations', () => {
    assert.equal(formatReconTimeDiff(0), '0s')
    assert.equal(formatReconTimeDiff(30), '+30s')
    assert.equal(formatReconTimeDiff(-30), '-30s')
    assert.equal(formatReconTimeDiff(120), '+2m')
    assert.equal(formatReconTimeDiff(121), '+2m1s')
    assert.equal(formatReconTimeDiff(-121), '-2m1s')
    assert.equal(formatReconTimeDiff(Number.NaN), '0s')
  })
})

describe('issue metadata', () => {
  test('every issue code has a label key and every ordered code is known', () => {
    for (const code of RECON_ISSUE_ORDER) {
      assert.ok(RECON_ISSUE_KEYS[code], code)
    }
    assert.equal(Object.keys(RECON_ISSUE_KEYS).length, RECON_ISSUE_ORDER.length)
  })
})

describe('buildReconFormData', () => {
  test('appends required fields and optional tolerances', () => {
    const file = new File(['x'], 'bill.csv', { type: 'text/csv' })
    const form = buildReconFormData(
      { channelId: 7, start: 100, end: 200 },
      file
    )
    assert.equal(form.get('channel_id'), '7')
    assert.equal(form.get('start'), '100')
    assert.equal(form.get('end'), '200')
    assert.equal(form.get('time_tolerance_minutes'), null)
    assert.equal(form.get('cost_tolerance'), null)
    // FormData 可能克隆 File 对象，按内容断言而非引用相等
    const formFile = form.get('file') as File
    assert.equal(formFile.name, 'bill.csv')
    assert.equal(formFile.type, 'text/csv')
    assert.equal(formFile.size, 1)

    const withTolerance = buildReconFormData(
      {
        channelId: 7,
        start: 100,
        end: 200,
        timeToleranceMinutes: 5,
        costTolerance: 0.001,
      },
      file
    )
    assert.equal(withTolerance.get('time_tolerance_minutes'), '5')
    assert.equal(withTolerance.get('cost_tolerance'), '0.001')
  })
})
