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

import { afterEach, beforeEach, describe, test } from 'vitest'

import { DASHBOARD_CHART_PREFERENCES_STORAGE_KEY } from '@/features/dashboard/constants'
import { getCalendarDateRange } from '@/lib/time'

import { getDefaultDays, getDefaultRange } from '../filters'

describe('dashboard calendar ranges', () => {
  test('resolves each calendar preference to exact period boundaries', () => {
    const now = new Date(2026, 6, 30, 12, 34, 56)
    const expected = [
      ['today', new Date(2026, 6, 30), new Date(2026, 6, 30, 23, 59, 59, 999)],
      [
        'thisWeek',
        new Date(2026, 6, 27),
        new Date(2026, 7, 2, 23, 59, 59, 999),
      ],
      [
        'thisMonth',
        new Date(2026, 6, 1),
        new Date(2026, 6, 31, 23, 59, 59, 999),
      ],
      [
        'lastMonth',
        new Date(2026, 5, 1),
        new Date(2026, 5, 30, 23, 59, 59, 999),
      ],
    ] as const

    for (const [range, start, end] of expected) {
      assert.deepEqual(getCalendarDateRange(range, now), { start, end })
    }
  })
})

describe('dashboard default day and range fallbacks', () => {
  beforeEach(() => {
    window.localStorage.clear()
  })

  afterEach(() => {
    window.localStorage.clear()
  })

  test('maps each granularity to its default day count', () => {
    assert.equal(getDefaultDays('hour'), 1)
    assert.equal(getDefaultDays('day'), 7)
    assert.equal(getDefaultDays('week'), 29)
  })

  test('maps each granularity to its calendar range preset', () => {
    assert.equal(getDefaultRange('hour'), 'today')
    assert.equal(getDefaultRange('day'), 'thisWeek')
    assert.equal(getDefaultRange('week'), 'lastMonth')
  })

  test('falls back to the saved default range days without a granularity', () => {
    window.localStorage.setItem(
      DASHBOARD_CHART_PREFERENCES_STORAGE_KEY,
      JSON.stringify({ defaultTimeRange: 'today' })
    )
    assert.equal(getDefaultDays(), 1)

    window.localStorage.setItem(
      DASHBOARD_CHART_PREFERENCES_STORAGE_KEY,
      JSON.stringify({ defaultTimeRange: 'lastMonth' })
    )
    assert.equal(getDefaultDays(), 30)
  })

  test('uses the saved default range without a granularity', () => {
    window.localStorage.setItem(
      DASHBOARD_CHART_PREFERENCES_STORAGE_KEY,
      JSON.stringify({ defaultTimeRange: 'thisMonth' })
    )
    assert.equal(getDefaultRange(), 'thisMonth')
  })

  test('falls back to defaults when saved preferences are invalid', () => {
    window.localStorage.setItem(
      DASHBOARD_CHART_PREFERENCES_STORAGE_KEY,
      JSON.stringify({ defaultTimeRange: 'not-a-range' })
    )
    assert.equal(getDefaultDays(), 1)
    assert.equal(getDefaultRange(), 'today')
  })
})
