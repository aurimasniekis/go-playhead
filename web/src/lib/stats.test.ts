import { describe, expect, it } from 'vitest'
import { barPercent, bucketLabel, clampIndex, durationAxis, formatHoursMinutes, formatPercent, heatGrid, heatLevel, hourRange, labelIndexes, parsePeriod, plural } from './stats'

describe('formatHoursMinutes', () => {
  it.each([
    [0, '0 min'],
    [undefined, '0 min'],
    [-5, '0 min'],
    [10_000, '< 1 min'],
    [90_000, '2 min'],
    [45 * 60_000, '45 min'],
    [3_600_000, '1 h'],
    [(12 * 60 + 30) * 60_000, '12 h 30 min'],
    [59.6 * 60_000, '1 h'],
    [1000 * 3_600_000 + 60_000, '1000 h 1 min'],
  ])('%s -> %s', (ms, want) => expect(formatHoursMinutes(ms)).toBe(want))
})

describe('formatPercent', () => {
  it.each([
    [0, '0%'],
    [undefined, '0%'],
    [0.034, '3.4%'],
    [0.125, '13%'],
    [1, '100%'],
  ])('%s -> %s', (r, want) => expect(formatPercent(r)).toBe(want))
})

describe('plural', () => {
  it('uses the singular for one and groups thousands', () => {
    expect(plural(1, 'play')).toBe('1 play')
    expect(plural(0, 'play')).toBe('0 plays')
    expect(plural(1204, 'play')).toBe('1,204 plays')
  })
})

describe('durationAxis', () => {
  it('starts at zero and ends at or above the largest value', () => {
    for (const largest of [1, 59_000, 20 * 60_000, 3 * 3_600_000, 41 * 3_600_000, 900 * 3_600_000]) {
      const a = durationAxis(largest)
      expect(a.ticks[0]).toBe(0)
      expect(a.max).toBe(a.ticks[a.ticks.length - 1])
      expect(a.max).toBeGreaterThanOrEqual(largest)
      expect(a.ticks.length).toBeLessThanOrEqual(7)
    }
  })
  it('picks round steps', () => {
    expect(durationAxis(50 * 60_000).ticks).toEqual([0, 15, 30, 45, 60].map((m) => m * 60_000))
    expect(durationAxis(10 * 3_600_000).ticks).toEqual([0, 3, 6, 9, 12].map((h) => h * 3_600_000))
  })
  it('handles no data without dividing by zero', () => {
    expect(durationAxis(0).max).toBeGreaterThan(0)
    expect(durationAxis(NaN).max).toBeGreaterThan(0)
  })
})

describe('barPercent', () => {
  it('scales from zero and clamps', () => {
    expect(barPercent(0, 100)).toBe(0)
    expect(barPercent(50, 100)).toBe(50)
    expect(barPercent(200, 100)).toBe(100)
    expect(barPercent(5, 0)).toBe(0)
    expect(barPercent(-1, 10)).toBe(0)
  })
})

describe('labelIndexes', () => {
  it('always has the first and the last', () => {
    expect(labelIndexes(30, 5)).toEqual([0, 7, 15, 22, 29])
    expect(labelIndexes(2, 5)).toEqual([0, 1])
  })
  it('handles small and empty input', () => {
    expect(labelIndexes(0, 5)).toEqual([])
    expect(labelIndexes(1, 5)).toEqual([0])
    expect(labelIndexes(10, 1)).toEqual([0])
    expect(labelIndexes(3, 5)).toEqual([0, 1, 2])
  })
  it('never exceeds the maximum', () => {
    for (let n = 1; n < 400; n += 13) expect(labelIndexes(n, 5).length).toBeLessThanOrEqual(5)
  })
})

describe('bucketLabel', () => {
  it('names buckets by size', () => {
    expect(bucketLabel('2026-11-15', 'day', 'short')).toBe('15 Nov')
    expect(bucketLabel('2026-11-15', 'day', 'long')).toBe('Sun, 15 Nov 2026')
    expect(bucketLabel('2026-11-09', 'week', 'long')).toBe('Week of Mon, 9 Nov 2026')
    expect(bucketLabel('2026-11-01', 'month', 'short')).toBe('Nov 26')
    expect(bucketLabel('2026-11-01', 'month', 'long')).toBe('November 2026')
    expect(bucketLabel('2026-01-01', 'year', 'short')).toBe('2026')
  })
  it('returns unreadable input as it is', () => {
    expect(bucketLabel('soon', 'day', 'short')).toBe('soon')
  })
})

describe('heatLevel', () => {
  it('is zero only for no listening', () => {
    expect(heatLevel(0, 100)).toBe(0)
    expect(heatLevel(1, 100)).toBe(1)
    expect(heatLevel(100, 100)).toBe(4)
    expect(heatLevel(0, 0)).toBe(0)
  })
  it('steps up with the value', () => {
    expect([10, 30, 60, 90].map((v) => heatLevel(v, 100))).toEqual([1, 2, 3, 4])
    expect(heatLevel(500, 100)).toBe(4)
  })
})

describe('heatGrid', () => {
  it('fills 7 x 24 and places cells by weekday and hour', () => {
    const g = heatGrid([{ weekday: 6, hour: 23, plays: 2, listened_ms: 5 }, { weekday: 9, hour: 0, plays: 1, listened_ms: 1 }])
    expect(g).toHaveLength(7)
    expect(g.every((r) => r.length === 24)).toBe(true)
    expect(g[6]![23]!.plays).toBe(2)
    expect(g[0]![0]!.plays).toBe(0)
  })
})

describe('misc', () => {
  it('names an hour and clamps an index', () => {
    expect(hourRange(7)).toBe('07:00 to 08:00')
    expect(hourRange(23)).toBe('23:00 to 00:00')
    expect(clampIndex(-3, 10)).toBe(0)
    expect(clampIndex(12, 10)).toBe(9)
  })
  it('parses periods', () => {
    expect(parsePeriod('90d')).toBe('90d')
    expect(parsePeriod('2d')).toBeUndefined()
    expect(parsePeriod(7)).toBeUndefined()
  })
})
