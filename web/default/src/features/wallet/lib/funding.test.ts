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
import { describe, it } from 'node:test'

import { fundingRemainingPercent } from './funding'

describe('fundingRemainingPercent', () => {
  it('reports the remaining share of a funding row', () => {
    assert.equal(fundingRemainingPercent(1000, 250), 25)
    assert.equal(fundingRemainingPercent(3, 1), 33.3)
  })

  it('never draws an empty or overflowing meter', () => {
    assert.equal(fundingRemainingPercent(0, 0), 0)
    assert.equal(fundingRemainingPercent(0, 500), 0)
    assert.equal(fundingRemainingPercent(1000, 0), 0)
    assert.equal(fundingRemainingPercent(1000, -5), 0)
    assert.equal(fundingRemainingPercent(100, 400), 100)
  })
})
