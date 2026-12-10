import * as React from 'react'
import { useQueryClient, type QueryClient } from '@tanstack/react-query'
import { qk } from './api/queries'
import { isLibraryList, trimToFirstPage } from './library-pages'
import { sessionQuery } from './session'
import { createWatch, watchStore, type ChangeEvent, type Watch } from './watch'

/**
 * applyChanges invalidates the queries a batch of changes affects. Kinds map
 * to query-key roots: `playback` -> playback, `play` -> plays and stats,
 * `spotify` -> spotify, `tracker` -> tracker, `import` -> imports; unknown
 * kinds are ignored. Only active queries refetch; the others are marked stale
 * for their next use.
 */
export function applyChanges(qc: QueryClient, changes: ChangeEvent[]) {
  const kinds = new Set(changes.map((c) => c.kind))
  if (kinds.has('playback')) void qc.invalidateQueries({ queryKey: qk.playback })
  if (kinds.has('play')) {
    void qc.invalidateQueries({ queryKey: qk.plays })
    void qc.invalidateQueries({ queryKey: qk.stats })
  }
  if (kinds.has('spotify')) void qc.invalidateQueries({ queryKey: qk.spotify })
  if (kinds.has('tracker')) void qc.invalidateQueries({ queryKey: qk.tracker })
  if (kinds.has('import')) void qc.invalidateQueries({ queryKey: qk.imports })
}

/** resetAll refetches everything but the session (the server could not replay what we missed). */
export function resetAll(qc: QueryClient) {
  // The library lists hold as many pages as a filter read; refetching them would re-read every page at once, so they
  // go back to the first page and an active filter reads the rest again, paced.
  for (const q of qc.getQueryCache().findAll({ predicate: (x) => isLibraryList(x.queryKey) })) trimToFirstPage(qc, q.queryKey)
  void qc.invalidateQueries({ predicate: (q) => q.queryKey[0] !== qk.session[0] })
}

/** Changes arriving within this window are applied together. */
const BATCH_MS = 120

/**
 * useLiveUpdates keeps one /watch stream open while the app shell is mounted
 * and turns its events into query invalidations, so a play recorded on
 * another device or a change made by the assistant appears without a refresh.
 */
export function useLiveUpdates() {
  const qc = useQueryClient()
  React.useEffect(() => {
    if (typeof EventSource === 'undefined') return
    let batch: ChangeEvent[] = []
    let flushTimer: ReturnType<typeof setTimeout> | undefined
    const flush = () => {
      flushTimer = undefined
      const b = batch
      batch = []
      if (b.length) applyChanges(qc, b)
    }
    const w: Watch = createWatch({
      onChange: (c) => {
        batch.push(c)
        flushTimer ??= setTimeout(flush, BATCH_MS)
      },
      onReset: () => resetAll(qc),
      onState: (s) => watchStore.setState(() => s),
      // The stream ends when the session does: refresh the session (the route guard then goes to sign-in) and stop.
      checkSession: async () => {
        const s = await qc.fetchQuery({ ...sessionQuery, staleTime: 0, retry: false })
        return !!s.authenticated && !s.limit
      },
    })
    w.start()
    const online = () => w.reconnectNow()
    window.addEventListener('online', online)
    return () => {
      window.removeEventListener('online', online)
      if (flushTimer) clearTimeout(flushTimer)
      w.stop()
    }
  }, [qc])
}
