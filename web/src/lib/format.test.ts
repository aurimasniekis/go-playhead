import { describe, expect, it } from 'vitest'
import { formatClock, formatListened } from './format'

describe('formatClock', () => {
  it.each([
    [0, '0:00'],
    [999, '0:00'],
    [7_000, '0:07'],
    [187_000, '3:07'],
    [3_723_000, '1:02:03'],
    [-5, '0:00'],
    [Number.NaN, '0:00'],
    [undefined, '0:00'],
  ])('%s -> %s', (ms, want) => expect(formatClock(ms)).toBe(want))
})

describe('formatListened', () => {
  it.each([
    [0, '0 s'],
    [500, '0 s'],
    [45_000, '45 s'],
    [187_000, '3 min 7 s'],
    [180_000, '3 min'],
    [3_900_000, '1 h 5 min'],
    [3_600_000, '1 h'],
  ])('%s -> %s', (ms, want) => expect(formatListened(ms)).toBe(want))
})
