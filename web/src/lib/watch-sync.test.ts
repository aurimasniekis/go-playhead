import { QueryClient } from '@tanstack/react-query'
import { applyChanges, resetAll } from './watch-sync'
import type { ChangeEvent } from './watch'

const ev = (kind: string, id = 'x_1'): ChangeEvent => ({ seq: 1, kind, id, action: 'updated', at: '2026-12-08T09:00:00Z' }) as ChangeEvent

/** invalidated runs applyChanges on a client holding `keys` and returns the keys that became stale. */
function invalidated(keys: readonly (readonly unknown[])[], changes: ChangeEvent[]): string[] {
  const qc = new QueryClient()
  for (const k of keys) qc.setQueryData(k, { ok: true })
  applyChanges(qc, changes)
  return qc
    .getQueryCache()
    .getAll()
    .filter((q) => q.state.isInvalidated)
    .map((q) => JSON.stringify(q.queryKey))
    .sort()
}

const ALL = [
  ['session'],
  ['playback', 'now'],
  ['playback', 'devices'],
  ['plays', 'list', { page: 1 }],
  ['stats', 'top-tracks'],
  ['spotify', 'account'],
  ['tracker', 'status'],
  ['imports', 'list'],
  ['tokens'],
] as const

describe('applyChanges', () => {
  it.each([
    ['playback', ['["playback","devices"]', '["playback","now"]']],
    ['play', ['["plays","list",{"page":1}]', '["stats","top-tracks"]']],
    ['spotify', ['["spotify","account"]']],
    ['tracker', ['["tracker","status"]']],
    ['import', ['["imports","list"]']],
    ['something_new', []],
  ])('%s refreshes only its own queries', (kind, want) => {
    expect(invalidated(ALL, [ev(kind)])).toEqual(want)
  })

  it('combines the queries of every kind in a batch', () => {
    expect(invalidated(ALL, [ev('playback'), ev('import')])).toEqual(['["imports","list"]', '["playback","devices"]', '["playback","now"]'])
  })
})

describe('resetAll', () => {
  it('sends the paged library lists back to their first page and marks everything but the session stale', () => {
    const qc = new QueryClient()
    const d = { pages: ['a', 'b', 'c'], pageParams: [0, 50, 100] }
    qc.setQueryData(['session'], { ok: true })
    qc.setQueryData(['liked', 'list'], d)
    qc.setQueryData(['playlists', 'items', 'big'], d)
    qc.setQueryData(['playlists', 'one', 'big'], { ok: true })
    resetAll(qc)
    expect(qc.getQueryData<typeof d>(['liked', 'list'])?.pages).toEqual(['a'])
    expect(qc.getQueryData<typeof d>(['playlists', 'items', 'big'])?.pages).toEqual(['a'])
    expect(qc.getQueryState(['session'])?.isInvalidated).toBe(false)
    expect(qc.getQueryState(['liked', 'list'])?.isInvalidated).toBe(true)
  })
})
