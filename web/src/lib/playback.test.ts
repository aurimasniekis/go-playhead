import { describe, expect, it, vi } from 'vitest'
import { dayKey, dayLabel, disallowed, groupByDay, miniPlayerShown, nextRepeat, playableUris, playableUrisFrom, progressNow, serverLag } from './playback'

const observed = '2026-11-15T12:00:00.000Z'
const t0 = Date.parse(observed)
const track = { duration_ms: 200_000 } as never

describe('progressNow', () => {
  const at = (ms: number) => new Date(t0 + ms).toISOString()
  const base = { status: 'playing', progress_ms: 10_000, observed_at: observed, server_time: observed, track } as const
  it('advances by the time since the answer arrived', () => {
    expect(progressNow(base, 5_000)).toBe(15_000)
  })
  it('adds the server lag between observation and answer', () => {
    expect(progressNow({ ...base, server_time: at(3_000) }, 5_000)).toBe(18_000)
  })
  it('does not depend on the browser wall clock', () => {
    const spy = vi.spyOn(Date, 'now').mockReturnValue(0)
    expect(progressNow({ ...base, server_time: at(2_000) }, 1_000)).toBe(13_000)
    spy.mockRestore()
  })
  it('does not advance when paused', () => {
    expect(progressNow({ ...base, status: 'paused', server_time: at(3_000) }, 5_000)).toBe(10_000)
  })
  it('caps at the track length', () => {
    expect(progressNow({ ...base, progress_ms: 190_000 }, 60_000)).toBe(200_000)
  })
  it('never goes backwards on a negative lag or elapsed time', () => {
    expect(progressNow({ ...base, server_time: at(-4_000) }, -5_000)).toBe(10_000)
  })
  it('uses the observed position without an observation time or a track', () => {
    expect(progressNow({ status: 'playing', progress_ms: 4_000, server_time: observed, track: undefined }, 1_000)).toBe(4_000)
  })
})

describe('serverLag', () => {
  it('is server_time minus observed_at', () => {
    expect(serverLag({ observed_at: observed, server_time: new Date(t0 + 1_500).toISOString() })).toBe(1_500)
  })
  it('is zero when a timestamp is missing or unreadable', () => {
    expect(serverLag({ observed_at: undefined, server_time: observed })).toBe(0)
    expect(serverLag({ observed_at: observed, server_time: 'nope' })).toBe(0)
  })
})

describe('nextRepeat', () => {
  it('cycles off, context, track', () => {
    expect(nextRepeat('off')).toBe('context')
    expect(nextRepeat('context')).toBe('track')
    expect(nextRepeat('track')).toBe('off')
  })
})

describe('disallowed', () => {
  it('reads the disallows list', () => {
    expect(disallowed({ disallows: ['seeking'] }, 'seeking')).toBe(true)
    expect(disallowed({ disallows: [] }, 'seeking')).toBe(false)
    expect(disallowed(undefined, 'seeking')).toBe(false)
  })
})

describe('groupByDay', () => {
  const now = new Date(2026, 10, 15, 18, 0)
  const at = (s: string) => s
  it('groups by local calendar day and keeps order', () => {
    const items = [new Date(2026, 10, 15, 17, 0), new Date(2026, 10, 15, 0, 5), new Date(2026, 10, 14, 23, 59), new Date(2026, 10, 1, 9, 0)].map((d) => d.toISOString())
    const g = groupByDay(items, at, now)
    expect(g.map((x) => [x.key, x.items.length])).toEqual([
      ['2026-11-15', 2],
      ['2026-11-14', 1],
      ['2026-11-01', 1],
    ])
    expect(g[0]!.label).toBe('Today')
    expect(g[1]!.label).toBe('Yesterday')
    expect(g[2]!.label).toBe('Sunday 1 November')
  })
  it('does not merge the same day of different months or years', () => {
    const g = groupByDay([new Date(2026, 10, 15, 9).toISOString(), new Date(2025, 10, 15, 9).toISOString()], at, now)
    expect(g).toHaveLength(2)
    expect(g[1]!.label).toContain('2025')
  })
  it('keeps items with a bad timestamp', () => {
    const g = groupByDay([new Date(2026, 10, 15, 9).toISOString(), 'nonsense'], at, now)
    expect(g).toHaveLength(1)
    expect(g[0]!.items).toHaveLength(2)
  })
  it('returns nothing for nothing', () => expect(groupByDay([], at, now)).toEqual([]))
})

describe('dayKey and dayLabel', () => {
  it('formats the local day', () => {
    expect(dayKey(new Date(2026, 0, 5, 23, 59))).toBe('2026-01-05')
    expect(dayLabel(new Date(2026, 0, 5), new Date(2026, 0, 7))).toBe('Monday 5 January')
  })
})

describe('miniPlayerShown', () => {
  const np = (status: string, withTrack = true) => ({ status, track: withTrack ? track : undefined }) as never
  it('shows while playing or paused, away from Now playing', () => {
    expect(miniPlayerShown('/history', np('playing'))).toBe(true)
    expect(miniPlayerShown('/liked', np('paused'))).toBe(true)
  })
  it('is hidden on Now playing', () => {
    expect(miniPlayerShown('/', np('playing'))).toBe(false)
  })
  it('is hidden when nothing plays or Spotify is not connected', () => {
    for (const s of ['idle', 'private', 'disconnected', 'unknown']) expect(miniPlayerShown('/history', np(s))).toBe(false)
    expect(miniPlayerShown('/history', np('playing', false))).toBe(false)
    expect(miniPlayerShown('/history', undefined)).toBe(false)
  })
})

describe('playableUris', () => {
  const e = (uri: string, kind = 'track') => ({ uri, kind })
  it('starts at the chosen track and skips what a list cannot start', () => {
    expect(playableUris([e('a'), e('b'), e('c', 'local'), e('d')], 1)).toEqual(['b', 'd'])
  })
  it('stops at 100 tracks', () => {
    expect(playableUris(Array.from({ length: 150 }, (_, i) => e(String(i))), 0)).toHaveLength(100)
  })
})

describe('playableUrisFrom', () => {
  const lib = Array.from({ length: 230 }, (_, i) => ({ uri: 'u' + i, kind: i % 10 === 9 ? 'local' : 'track' }))
  /** A library served 50 at a time, as the page does; counts the extra pages asked for. */
  const serve = (loaded: number) => {
    let n = loaded
    const calls = { n: 0 }
    return { calls, more: async () => (n >= lib.length ? undefined : (calls.n++, (n += 50), lib.slice(0, n))) }
  }
  it('fills a 100-track list from the first loaded page', async () => {
    const s = serve(50)
    const uris = await playableUrisFrom(lib.slice(0, 50), 0, s.more)
    expect(uris).toHaveLength(100)
    expect(uris).not.toContain('u9')
    expect(s.calls.n).toBe(2)
  })
  it('loads more when a late row is chosen', async () => {
    const s = serve(50)
    const uris = await playableUrisFrom(lib.slice(0, 50), 48, s.more)
    expect(uris).toHaveLength(100)
    expect(uris[0]).toBe('u48')
  })
  it('asks for nothing when enough is loaded', async () => {
    const s = serve(150)
    expect(await playableUrisFrom(lib.slice(0, 150), 0, s.more)).toHaveLength(100)
    expect(s.calls.n).toBe(0)
  })
  it('stops where the library ends and handles an empty one', async () => {
    const s = serve(200)
    expect(await playableUrisFrom(lib.slice(0, 200), 180, s.more)).toHaveLength(45)
    expect(await playableUrisFrom([], 0, async () => undefined)).toEqual([])
  })
})
