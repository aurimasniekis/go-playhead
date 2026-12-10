import type { NowPlaying } from '@/lib/api/types'

/**
 * serverLag is how long before the server answered the position was observed
 * (`server_time - observed_at`, never negative). Both timestamps come from the
 * server's clock, so the browser's clock plays no part.
 */
export function serverLag(p: Pick<NowPlaying, 'server_time' | 'observed_at'>): number {
  if (!p.observed_at || !p.server_time) return 0
  const lag = Date.parse(p.server_time) - Date.parse(p.observed_at)
  return Number.isFinite(lag) ? Math.max(0, lag) : 0
}

/**
 * progressNow is the playhead position to show `sinceReceivedMs` after the
 * answer arrived (measured with a monotonic clock such as `performance.now()`,
 * not with the wall clock). While the state is `playing` it advances from the
 * server's `progress_ms` by the server's lag plus that elapsed time, never past
 * the track's length; in every other state it is the observed position.
 */
export function progressNow(p: Pick<NowPlaying, 'status' | 'progress_ms' | 'observed_at' | 'server_time' | 'track'>, sinceReceivedMs: number): number {
  const base = Math.max(0, p.progress_ms || 0)
  const duration = p.track?.duration_ms ?? 0
  let pos = base
  if (p.status === 'playing' && p.observed_at) pos = base + serverLag(p) + Math.max(0, sinceReceivedMs)
  return duration > 0 ? Math.min(pos, duration) : pos
}

export type RepeatMode = NowPlaying['repeat']

/** nextRepeat cycles the repeat mode: off, then the context, then the track, then off again. */
export function nextRepeat(r: RepeatMode): RepeatMode {
  return r === 'off' ? 'context' : r === 'context' ? 'track' : 'off'
}

/** disallowed tells whether Spotify refuses a player action right now (see `disallows` in the playback state). */
export function disallowed(p: Pick<NowPlaying, 'disallows'> | undefined, action: string): boolean {
  return !!p?.disallows?.includes(action)
}

export interface DayGroup<T> {
  /** Local calendar day, YYYY-MM-DD. */
  key: string
  label: string
  items: T[]
}

function pad(n: number) {
  return String(n).padStart(2, '0')
}

/** dayKey is the YYYY-MM-DD of a moment in the browser's time zone. */
export function dayKey(d: Date): string {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

const dayFmt = new Intl.DateTimeFormat('en-GB', { weekday: 'long', day: 'numeric', month: 'long' })
const dayYearFmt = new Intl.DateTimeFormat('en-GB', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })

/** dayLabel is "Today", "Yesterday" or a full date, by the browser's calendar. */
export function dayLabel(d: Date, now: Date): string {
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  const that = new Date(d.getFullYear(), d.getMonth(), d.getDate())
  const diff = Math.round((today.getTime() - that.getTime()) / 86_400_000)
  if (diff === 0) return 'Today'
  if (diff === 1) return 'Yesterday'
  return (d.getFullYear() === now.getFullYear() ? dayFmt : dayYearFmt).format(d)
}

/**
 * groupByDay splits a newest-first list into runs that share a local calendar
 * day, keeping the order. Items whose timestamp does not parse join the
 * previous group so nothing disappears.
 */
export function groupByDay<T>(items: T[], at: (item: T) => string, now: Date = new Date()): DayGroup<T>[] {
  const groups: DayGroup<T>[] = []
  for (const item of items) {
    const d = new Date(at(item))
    const valid = !Number.isNaN(d.getTime())
    const last = groups[groups.length - 1]
    if (!valid && last) {
      last.items.push(item)
      continue
    }
    const key = valid ? dayKey(d) : 'unknown'
    if (last && last.key === key) last.items.push(item)
    else groups.push({ key, label: valid ? dayLabel(d, now) : 'Unknown date', items: [item] })
  }
  return groups
}

/** The most items one play command takes. */
export const MAX_PLAY_URIS = 100

/** playableUris lists up to ${MAX_PLAY_URIS} track URIs from `from` on, leaving out local files and episodes, which Spotify cannot start from a list. */
export function playableUris(entries: { uri: string; kind?: string }[], from: number): string[] {
  return entries
    .slice(from)
    .filter((e) => !e.kind || e.kind === 'track')
    .slice(0, MAX_PLAY_URIS)
    .map((e) => e.uri)
}

/** The most extra pages fetched to fill one play command. */
export const MAX_EXTRA_PAGES = 3

/**
 * playableUrisFrom is playableUris that first loads further pages, through
 * `more`, until ${MAX_PLAY_URIS} playable tracks follow `from` or the list ends
 * (`more` answers undefined), fetching at most ${MAX_EXTRA_PAGES} extra pages.
 */
export async function playableUrisFrom<T extends { uri: string; kind?: string }>(entries: T[], from: number, more: () => Promise<T[] | undefined>): Promise<string[]> {
  let all = entries
  for (let n = 0; n < MAX_EXTRA_PAGES && playableUris(all, from).length < MAX_PLAY_URIS; n++) {
    const next = await more()
    if (!next || next.length <= all.length) break
    all = next
  }
  return playableUris(all, from)
}

/** miniPlayerShown tells whether the compact player belongs on this page: anywhere but Now playing, while something plays or is paused. */
export function miniPlayerShown(path: string, np: Pick<NowPlaying, 'status' | 'track'> | undefined): boolean {
  if (path === '/' || !np?.track) return false
  return np.status === 'playing' || np.status === 'paused'
}
