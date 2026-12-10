import * as React from 'react'
import { useNavigate, useSearch } from '@tanstack/react-router'
import type { UseInfiniteQueryResult } from '@tanstack/react-query'
import { useDebouncedCallback } from '@/lib/debounce'
import type { PlaylistEntry } from '@/lib/api/types'
import { albumOptions, artistOptions, filterEntries, isFiltering, MAX_FILTER_ENTRIES, type LibrarySearch } from '@/lib/library-filter'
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

  return { text, setText, search, set, clear, inputRef }
}

/**
 * useLoadAll reads the remaining pages of an infinite query, one request at a
 * time, while `active` (a filter is set), up to MAX_FILTER_ENTRIES entries. It
 * stops on an error and starts again on `retry`.
 */
export function useLoadAll(q: Pick<UseInfiniteQueryResult, 'hasNextPage' | 'isFetchingNextPage' | 'isFetchNextPageError' | 'isPending' | 'fetchNextPage'>, loaded: number, active: boolean) {
  const capped = loaded >= MAX_FILTER_ENTRIES
  const { hasNextPage, isFetchingNextPage, isFetchNextPageError, isPending, fetchNextPage } = q
  React.useEffect(() => {
    if (active && !isPending && hasNextPage && !isFetchingNextPage && !isFetchNextPageError && !capped) void fetchNextPage()
  }, [active, isPending, hasNextPage, isFetchingNextPage, isFetchNextPageError, capped, loaded, fetchNextPage])
  return {
    /** Still reading pages for the filter. */
    loading: active && hasNextPage && !capped && !isFetchNextPageError,
    /** Stopped at the cap with more left on Spotify. */
    capped: active && hasNextPage && capped,
    failed: active && hasNextPage && isFetchNextPageError,
    retry: () => void fetchNextPage(),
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
  const read = useLoadAll(pages, entries.length, filtering)
  const shown = React.useMemo(() => filterEntries(entries, { q: ls.text, artist, album }), [entries, ls.text, artist, album])
  // The artist select offers the artists of the tracks the words leave; the album select only the chosen artist's albums.
  // The artist is not narrowed by the album, so it can always be changed (which drops the album).
  const artists = React.useMemo(() => artistOptions(filterEntries(entries, { q: ls.text, artist: '', album: '' })), [entries, ls.text])
  const albums = React.useMemo(() => albumOptions(filterEntries(entries, { q: ls.text, artist, album: '' })), [entries, ls.text, artist])
  const of = total ?? entries.length

  let count: React.ReactNode = `${shown.length} of ${of} ${of === 1 ? 'track' : 'tracks'}`
  if (read.loading) count = `${shown.length} ${shown.length === 1 ? 'match' : 'matches'} so far`
  else if (read.capped) count = `${shown.length} ${shown.length === 1 ? 'match' : 'matches'} in the first ${entries.length.toLocaleString('en-GB')} of ${of.toLocaleString('en-GB')} tracks`

  const bar = {
    text: ls.text,
    onText: ls.setText,
    inputRef: ls.inputRef,
    filtering,
    onClear: ls.clear,
    count,
    progress: read.loading ? { loaded: entries.length, total: of } : undefined,
    selects: [
      { label: 'Artist', all: 'All artists', value: artist, options: artists, onChange: (v: string) => ls.set({ artist: v || undefined, album: undefined }) },
      { label: 'Album', all: 'All albums', value: album, options: albums, onChange: (v: string) => ls.set({ album: v || undefined }) },
    ],
  }
  return { shown, filtering, read, bar }
}
