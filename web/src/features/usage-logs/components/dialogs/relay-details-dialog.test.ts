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

import { detectSnapshotTruncation, prettyJson } from './relay-details-dialog'

// 锁定后端落库快照截断标记（service/logsnapshot 与 controller.relayBodyWriter）
// 与前端「已截断」徽标之间的展示契约：两种标记形态都必须被识别并取出原始字节数。
describe('detectSnapshotTruncation', () => {
  test('structured meta after pretty print yields original bytes', () => {
    const stored =
      '{"model":"m","messages":[],"_snapshot_truncated":{"original_bytes":2097152,"omitted_messages":294,"strategy":"head_tail_messages"}}'
    assert.deepEqual(detectSnapshotTruncation(prettyJson(stored)), {
      originalBytes: 2097152,
    })
  })

  test('compact structured meta is detected without pretty print', () => {
    const stored =
      '{"_snapshot_truncated":{"original_bytes":300000,"strategy":"preview"},"preview":"head"}'
    assert.deepEqual(detectSnapshotTruncation(stored), {
      originalBytes: 300000,
    })
  })

  test('byte-fallback text marker yields original bytes', () => {
    const stored =
      'HEAD-MARKER\n...[snapshot truncated: original_bytes=26, omitted_bytes=6]...\ndata: [DONE]'
    assert.deepEqual(detectSnapshotTruncation(stored), { originalBytes: 26 })
  })

  test('untruncated snapshot and empty text yield null', () => {
    assert.equal(detectSnapshotTruncation('{"model":"m"}'), null)
    assert.equal(detectSnapshotTruncation(''), null)
  })
})
