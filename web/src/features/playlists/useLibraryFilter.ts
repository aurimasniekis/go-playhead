import * as React from 'react'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useQueryClient, type InfiniteData, type QueryKey, type UseInfiniteQueryResult } from '@tanstack/react-query'
import { ApiError } from '@/lib/api/client'
import { trimToPages } from '@/lib/library-pages'
import { useDebouncedCallback } from '@/lib/debounce'
import type { PlaylistEntry } from '@/lib/api/types'
import { albumOptions, artistOptions, filterEntries, isFiltering, MAX_FILTER_ENTRIES, MAX_RATE_LIMIT_RETRIES, PAGE_GAP_MS, type LibrarySearch } from '@/lib/library-filter'
import { useShortcut } from '@/lib/shortcuts'

const URL_DELAY_MS = 250

/**
 * useLibrarySearch keeps the filter of a library screen in the URL query
 * (`?q=&artist=&album=&owner=`), so it survives a reload and the back button.
 * The text box is local state that filters at once; the URL follows when typing
 * pauses, replacing the history entry so one search is not a hundred Back steps.
 * "/" focuses the box, taking the key over from the global "go to Search".
 */
export function useLibrarySearch() {
  const search = useSearch({ strict: false }) as LibrarySearch
  const navigate = useNavigate()
  const urlQ = search.q ?? ''
  const [text, setTextState] = React.useState(urlQ)
  // What this screen last wrote to the URL, so only a change from elsewhere (Back, a link) resets the box.
  const written = React.useRef(urlQ)
  const latest = React.useRef(urlQ)
  const inputRef = React.useRef<HTMLInputElement>(null)

  React.useEffect(() => {
    if (urlQ !== written.current) {
      written.current = urlQ
      latest.current = urlQ
      setTextState(urlQ)
    }
  }, [urlQ])

  const commit = React.useCallback(
    (patch: LibrarySearch) => {
      void navigate({ to: '.', search: (prev: LibrarySearch) => ({ ...prev, ...patch }) as never, replace: true })
    },
    [navigate],
  )
  const commitText = useDebouncedCallback(() => {
    const q = latest.current.trim() === '' ? '' : latest.current
    written.current = q
    commit({ q: q || undefined })
  }, URL_DELAY_MS)

  const setText = (v: string) => {
    latest.current = v
    setTextState(v)
    commitText()
  }
  /** set changes the selects (artist, album, owner) at once. */
  const set = (patch: Omit<LibrarySearch, 'q'>) => commit(patch)
  const clear = () => {
    latest.current = ''
    written.current = ''
    setTextState('')
    commit({ q: undefined, artist: undefined, album: undefined, owner: undefined })
  }

  // The global "/" opens Search. A screen's own registration is added after the shell's, so it wins.
  const [ready, setReady] = React.useState(false)
  React.useEffect(() => setReady(true), [])
  useShortcut('/', () => inputRef.current?.focus(), { description: 'Filter this list', scope: 'General', hidden: true }, ready)

  // `committed` is the text the URL holds: what the whole-list read starts from, so typing does not fire a request per keystroke.
  return { text, committed: urlQ, setText, search, set, clear, inputRef }
}

/**
 * useFirstPageOnLeave trims an infinite query when the screen goes away (or the key changes): to the pages the user
 * loaded by hand ("Load more"), dropping the ones a filter read on top. Those can be dozens, and the next visit, once
 * stale, would read every one of them again; the pages the user asked for stay, so Back keeps their place.
 * `auto` counts the pages the whole-list read fetched (see useLoadAll).
 */
export function useFirstPageOnLeave(key: QueryKey, auto: React.RefObject<number>) {
  const qc = useQueryClient()
  const k = JSON.stringify(key)
  React.useEffect(
    () => () => {
      const keep = (qc.getQueryData<InfiniteData<unknown>>(JSON.parse(k) as QueryKey)?.pages.length ?? 1) - auto.current
      trimToPages(qc, JSON.parse(k) as QueryKey, keep)
      auto.current = 0 // the screen may stay mounted for another key (a playlist id change)
    },
    [qc, k, auto],
  )}

/** retryAfterMs reads how long Spotify wants PlayHead to wait from a 429 (1 to 60 s; 5 s when it does not say). */
function retryAfterMs(err: ApiError): number {
  const secs = (err.details as { retry_after_seconds?: number } | undefined)?.retry_after_seconds
  return Math.min(60, Math.max(1, typeof secs === 'number' ? secs : 5)) * 1000
}

/**
 * useLoadAll reads the remaining pages of an infinite query, one request at a
 * time and PAGE_GAP_MS apart, while `active` (a filter is set), up to
 * MAX_FILTER_ENTRIES entries. A 429 pauses it for the Retry-After and goes on by
 * itself (a few times); any other error stops it until `retry`.
 */
export function useLoadAll(q: Pick<UseInfiniteQueryResult, 'hasNextPage' | 'isFetchingNextPage' | 'isFetchNextPageError' | 'isPending' | 'fetchNextPage' | 'error'>, loaded: number, active: boolean) {
  const capped = loaded >= MAX_FILTER_ENTRIES
  const { hasNextPage, isFetchingNextPage, isFetchNextPageError, isPending, fetchNextPage, error } = q
  const tries = React.useRef(0)
  const auto = React.useRef(0) // pages this read fetched, as opposed to the ones the user asked for
  const fetching = React.useRef(false) // the last page was asked for by the read (it counts once it arrives)
  const was = React.useRef(loaded)
  const rateLimited = isFetchNextPageError && error instanceof ApiError && error.status === 429
  const pausing = rateLimited && tries.current < MAX_RATE_LIMIT_RETRIES
  const delay = pausing ? retryAfterMs(error) : PAGE_GAP_MS
  React.useEffect(() => {
    tries.current = 0 // a page arrived: the rate limit let go
    if (loaded < was.current) auto.current = 0 // the list was trimmed or reloaded: what was read is gone
    else if (loaded > was.current && fetching.current) auto.current += 1
    if (loaded !== was.current) fetching.current = false
    was.current = loaded
  }, [loaded])
  React.useEffect(() => {
    // A read that failed for good (not a 429 it waits out) delivers no page: a later hand "Load more" is not the read's.
    if (isFetchNextPageError && !pausing) fetching.current = false
  }, [isFetchNextPageError, pausing, error])
  React.useEffect(() => {
    if (!active || isPending || !hasNextPage || isFetchingNextPage || capped) return
    if (isFetchNextPageError && !pausing) return
    const t = setTimeout(() => {
      if (pausing) tries.current += 1
      fetching.current = true
      void fetchNextPage()
    }, delay)
    return () => clearTimeout(t)
  }, [active, isPending, hasNextPage, isFetchingNextPage, isFetchNextPageError, pausing, delay, capped, loaded, fetchNextPage])
  return {
    auto,
    /** Still reading pages for the filter. */
    loading: active && hasNextPage && !capped && (!isFetchNextPageError || pausing),
    /** Waiting out a Spotify rate limit before the next page. */
    paused: active && hasNextPage && pausing,
    /** Stopped at the cap with more left on Spotify. */
    capped: active && hasNextPage && capped,
    failed: active && hasNextPage && isFetchNextPageError && !pausing,
    retry: () => {
      tries.current = 0
      fetching.current = true
      void fetchNextPage()
    },
  }
}

type Pages = Parameters<typeof useLoadAll>[0]

/**
 * useTrackFilter filters the tracks of a list (liked songs, a playlist) by
 * words, artist and album over the *whole* list: while a filter is set it
 * reads the pages that are not loaded yet (see useLoadAll). `entries` are the
 * loaded tracks in order and `total` how many Spotify says there are.
 */
export function useTrackFilter(pages: Pages, entries: PlaylistEntry[], total: number | undefined) {
  const ls = useLibrarySearch()
  const artist = ls.search.artist ?? ''
  const album = ls.search.album ?? ''
  const filtering = isFiltering({ q: ls.text, artist, album })
  // The whole-list read starts from the text the URL holds (after the typing pause), not the first keystroke; until then
  // the list is not complete, so Play waits.
  const reading = isFiltering({ q: ls.committed, artist, album })
  const r = useLoadAll(pages, entries.length, reading)
  const read = { ...r, loading: r.loading || (filtering && !reading && !!pages.hasNextPage && entries.length < MAX_FILTER_ENTRIES) }
  const shown = React.useMemo(() => filterEntries(entries, { q: ls.text, artist, album }), [entries, ls.text, artist, album])
  // The artist select offers the artists of the tracks the words leave; the album select only the chosen artist's albums.
  // The artist is not narrowed by the album, so it can always be changed (which drops the album).
  const artists = React.useMemo(() => artistOptions(filterEntries(entries, { q: ls.text, artist: '', album: '' })), [entries, ls.text])
  const albums = React.useMemo(() => albumOptions(filterEntries(entries, { q: ls.text, artist, album: '' })), [entries, ls.text, artist])
  const of = total ?? entries.length

  const noun = (n: number) => (n === 1 ? 'match' : 'matches')
  let count: React.ReactNode = `${shown.length} of ${of} ${of === 1 ? 'track' : 'tracks'}`
  if (read.capped) count = `${shown.length} ${noun(shown.length)} in the first ${entries.length.toLocaleString('en-GB')} of ${of.toLocaleString('en-GB')} tracks`

  const bar = {
    text: ls.text,
    onText: ls.setText,
    inputRef: ls.inputRef,
    filtering,
    onClear: ls.clear,
    count,
    progress: read.loading ? { loaded: entries.length, total: of } : undefined,
    partial: `${shown.length} ${noun(shown.length)} so far${read.paused ? '; Spotify asked to slow down, continuing shortly' : ''}`,
    selects: [
      { label: 'Artist', all: 'All artists', value: artist, options: artists, onChange: (v: string) => ls.set({ artist: v || undefined, album: undefined }) },
      { label: 'Album', all: 'All albums', value: album, options: albums, onChange: (v: string) => ls.set({ album: v || undefined }) },
    ],
  }
  return { shown, filtering, read, bar }
}
