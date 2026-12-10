/**
 * Pure helpers for the statistics page: periods, duration text, chart scales,
 * axis ticks and heatmap intensity. No DOM, no React, so they are easy to test.
 */

export const PERIODS = [
  { value: '7d', label: '7 days' },
  { value: '30d', label: '30 days' },
  { value: '90d', label: '90 days' },
  { value: '365d', label: '1 year' },
  { value: 'today', label: 'Today' },
  { value: 'this_week', label: 'This week' },
  { value: 'this_month', label: 'This month' },
  { value: 'this_year', label: 'This year' },
  { value: 'all', label: 'All time' },
] as const

export type Period = (typeof PERIODS)[number]['value']

export const DEFAULT_PERIOD: Period = '30d'

/** parsePeriod accepts a URL value and falls back to undefined for anything unknown. */
export function parsePeriod(v: unknown): Period | undefined {
  return PERIODS.find((p) => p.value === v)?.value
}

export function periodLabel(p: Period): string {
  return PERIODS.find((x) => x.value === p)?.label ?? p
}

const MIN = 60_000
const HOUR = 3_600_000

/**
 * formatHoursMinutes renders a listening time as "12 h 30 min", "45 min" or
 * "0 min". Seconds are rounded to the nearest minute; under half a minute of
 * real listening shows "< 1 min" so a small value never looks like none.
 */
export function formatHoursMinutes(ms: number | undefined | null): string {
  if (!ms || !Number.isFinite(ms) || ms <= 0) return '0 min'
  const total = Math.round(ms / MIN)
  if (total === 0) return '< 1 min'
  const h = Math.floor(total / 60)
  const m = total % 60
  if (h === 0) return `${m} min`
  return m === 0 ? `${h} h` : `${h} h ${m} min`
}

/** formatPercent renders 0..1 as "12%" (one decimal under 10%, none above). */
export function formatPercent(ratio: number | undefined | null): string {
  if (ratio === undefined || ratio === null || !Number.isFinite(ratio) || ratio <= 0) return '0%'
  const pct = ratio * 100
  if (pct < 10) return `${Math.round(pct * 10) / 10}%`
  return `${Math.round(pct)}%`
}

export function formatCount(n: number | undefined | null): string {
  return (n ?? 0).toLocaleString('en-GB')
}

export function plural(n: number, one: string, many = `${one}s`): string {
  return `${formatCount(n)} ${n === 1 ? one : many}`
}

/** Step sizes an axis may use, in milliseconds: minutes, then hours. */
const STEPS_MS = [1, 2, 5, 10, 15, 30].map((m) => m * MIN).concat([1, 2, 3, 6, 12, 24, 50, 100, 200, 500, 1000, 2000, 5000, 10000].map((h) => h * HOUR))

export interface Axis {
  /** Tick values from 0 up to and including `max`. */
  ticks: number[]
  /** The top of the scale; every bar is `value / max` tall. Zero data gives 1 so nothing divides by zero. */
  max: number
}

/**
 * durationAxis picks readable tick steps (15 min, 1 h, 6 h ...) for a duration
 * scale that starts at zero and has about `target` intervals. The top tick is at
 * or above the largest value.
 */
export function durationAxis(largest: number, target = 4): Axis {
  if (!Number.isFinite(largest) || largest <= 0) return { ticks: [0, MIN], max: MIN }
  const wanted = largest / target
  const step = STEPS_MS.find((s) => s >= wanted) ?? STEPS_MS[STEPS_MS.length - 1]!
  const ticks = [0]
  while (ticks[ticks.length - 1]! < largest) ticks.push(ticks[ticks.length - 1]! + step)
  return { ticks, max: ticks[ticks.length - 1]! }
}

/** barPercent is the height of a bar as a percentage of the axis, from zero. Non-zero values never round down to nothing visible by this function. */
export function barPercent(value: number, max: number): number {
  if (!(max > 0) || !Number.isFinite(value) || value <= 0) return 0
  return Math.min(100, (value / max) * 100)
}

/**
 * labelIndexes picks which of `count` items get an axis label: always the first
 * and the last, plus evenly spaced ones between, at most `max` in all.
 */
export function labelIndexes(count: number, max: number): number[] {
  if (count <= 0 || max <= 0) return []
  if (count === 1 || max === 1) return [0]
  const n = Math.min(count, max)
  const out = new Set<number>()
  for (let i = 0; i < n; i++) out.add(Math.round((i * (count - 1)) / (n - 1)))
  return [...out]
}

export type Bucket = 'day' | 'week' | 'month' | 'year'

const dayShort = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', timeZone: 'UTC' })
const dayLong = new Intl.DateTimeFormat('en-GB', { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' })
const monthShort = new Intl.DateTimeFormat('en-GB', { month: 'short', year: '2-digit', timeZone: 'UTC' })
const monthLong = new Intl.DateTimeFormat('en-GB', { month: 'long', year: 'numeric', timeZone: 'UTC' })

/** bucketLabel names a bucket by its first day (YYYY-MM-DD); `short` is for axes, `long` for readouts and tables. */
export function bucketLabel(start: string, bucket: string, form: 'short' | 'long'): string {
  const d = new Date(`${start}T12:00:00Z`)
  if (Number.isNaN(d.getTime())) return start
  switch (bucket) {
    case 'year':
      return String(d.getUTCFullYear())
    case 'month':
      return (form === 'short' ? monthShort : monthLong).format(d)
    case 'week':
      return form === 'short' ? dayShort.format(d) : `Week of ${dayLong.format(d)}`
    default:
      return (form === 'short' ? dayShort : dayLong).format(d)
  }
}

/** The five intensity levels of the heatmap: 0 is no listening, 4 the most. */
export const HEAT_LEVELS = 4

/**
 * heatLevel maps a cell's value to 0 (nothing) or 1..4 relative to the busiest
 * cell, so any listening at all is visibly different from none.
 */
export function heatLevel(value: number, max: number): number {
  if (!(max > 0) || !Number.isFinite(value) || value <= 0) return 0
  return Math.min(HEAT_LEVELS, Math.max(1, Math.ceil((value / max) * HEAT_LEVELS)))
}

export const WEEKDAYS = ['Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday', 'Sunday'] as const

/** hourRange names an hour of the day: 7 gives "07:00 to 08:00". */
export function hourRange(hour: number): string {
  const p = (n: number) => String(n % 24).padStart(2, '0')
  return `${p(hour)}:00 to ${p(hour + 1)}:00`
}

export interface HeatCell {
  weekday: number
  hour: number
  plays: number
  listened_ms: number
}

/**
 * heatGrid lays the cells out as 7 rows (Monday first) of 24 hours. Missing
 * cells are zeros and cells outside the range are ignored.
 */
export function heatGrid(cells: readonly HeatCell[]): HeatCell[][] {
  const grid = Array.from({ length: 7 }, (_, weekday) => Array.from({ length: 24 }, (_, hour): HeatCell => ({ weekday, hour, plays: 0, listened_ms: 0 })))
  for (const c of cells) {
    const row = grid[c.weekday]
    if (row && c.hour >= 0 && c.hour < 24) row[c.hour] = { weekday: c.weekday, hour: c.hour, plays: c.plays, listened_ms: c.listened_ms }
  }
  return grid
}

/** clampIndex keeps a keyboard-moved position inside 0..count-1. */
export function clampIndex(i: number, count: number): number {
  return Math.max(0, Math.min(count - 1, i))
}
