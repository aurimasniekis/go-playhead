import type { PlaylistEntry, PlaylistHit } from '@/lib/api/types'

/**
 * The most entries read to filter a list; Spotify serves 50 per request, so this is at most 40 requests. A library
 * that fits is read in about six seconds at PAGE_GAP_MS; beyond it the screen says only the first part is searched.
 */
export const MAX_FILTER_ENTRIES = 2_000

/** Pause between two page reads for a filter, so a long read does not burst against the shared Spotify rate limit. */
export const PAGE_GAP_MS = 150

/** How often a rate-limited read waits and tries again by itself before it hands the choice to the user. */
export const MAX_RATE_LIMIT_RETRIES = 3

/** What the filter box and the selects hold; empty strings mean "no filter". */
export interface LibraryFilter {
  q: string
  artist: string
  album: string
}

export const NO_FILTER: LibraryFilter = { q: '', artist: '', album: '' }

/** isFiltering tells whether any part of the filter narrows the list. */
export function isFiltering(f: LibraryFilter): boolean {
  return f.q.trim() !== '' || f.artist !== '' || f.album !== ''
}

/** fold lower-cases and strips accents, so "beyonce" finds "Beyoncé". */
export function fold(s: string): string {
  return s.normalize('NFKD').replace(/\p{M}/gu, '').toLowerCase()
}

/** terms splits a query into folded words; an entry must contain every one. */
function terms(q: string): string[] {
  return fold(q).split(/\s+/).filter(Boolean)
}

/** artistNames lists the artists of an entry; some entries only carry the joined `artist_names`. */
export function artistNames(e: Pick<PlaylistEntry, 'artists' | 'artist_names'>): string[] {
  const names = (e.artists ?? []).map((a) => a.name).filter(Boolean)
  return names.length > 0 ? names : e.artist_names ? [e.artist_names] : []
}

/** filterEntries keeps the entries whose title, artists or album contain every word of the query, and that match the artist and album selected. The order is kept. */
export function filterEntries<T extends Pick<PlaylistEntry, 'name' | 'artists' | 'artist_names' | 'album'>>(entries: T[], f: LibraryFilter): T[] {
  if (!isFiltering(f)) return entries
  const words = terms(f.q)
  const artist = fold(f.artist)
  const album = fold(f.album)
  return entries.filter((e) => {
    if (artist && !artistNames(e).some((a) => fold(a) === artist)) return false
    if (album && fold(e.album?.name ?? '') !== album) return false
    if (words.length === 0) return true
    const hay = fold([e.name, e.artist_names, ...artistNames(e), e.album?.name].filter(Boolean).join(' '))
    return words.every((w) => hay.includes(w))
  })
}

export interface FilterOption {
  name: string
  count: number
}

function tally(names: string[][]): FilterOption[] {
  const seen = new Map<string, FilterOption>()
  for (const list of names) {
    // One entry counts once per name even when the name repeats on it.
    for (const name of new Set(list)) {
      const key = fold(name)
      const o = seen.get(key)
      if (o) o.count++
      else seen.set(key, { name, count: 1 })
    }
  }
  return [...seen.values()].sort((a, b) => b.count - a.count || a.name.localeCompare(b.name))
}

/** artistOptions lists the artists in the entries, most tracks first, with their counts. */
export function artistOptions(entries: Pick<PlaylistEntry, 'artists' | 'artist_names'>[]): FilterOption[] {
  return tally(entries.map(artistNames))
}

/** albumOptions lists the albums in the entries. Pass the entries already narrowed to the chosen artist to offer only that artist's albums. */
export function albumOptions(entries: Pick<PlaylistEntry, 'album'>[]): FilterOption[] {
  return tally(entries.map((e) => (e.album?.name ? [e.album.name] : [])))
}

/** filterPlaylists keeps the playlists whose name or owner contains every word of the query and, when given, that the owner selected owns. */
export function filterPlaylists<T extends Pick<PlaylistHit, 'name' | 'owner'>>(items: T[], q: string, owner: string): T[] {
  const words = terms(q)
  const who = fold(owner)
  if (words.length === 0 && !who) return items
  return items.filter((p) => {
    if (who && fold(p.owner ?? '') !== who) return false
    const hay = fold(`${p.name} ${p.owner ?? ''}`)
    return words.every((w) => hay.includes(w))
  })
}

/** ownerOptions lists the playlist owners with their playlist counts. */
export function ownerOptions(items: Pick<PlaylistHit, 'owner'>[]): FilterOption[] {
  return tally(items.map((p) => (p.owner ? [p.owner] : [])))
}

/** The URL query of the library screens; every key is optional and empty ones are left out. */
export interface LibrarySearch {
  q?: string
  artist?: string
  album?: string
  owner?: string
}

function text(v: unknown): string | undefined {
  // The router parses a query such as "?q=2024" into a number.
  const s = typeof v === 'string' ? v : typeof v === 'number' ? String(v) : ''
  return s.trim() === '' ? undefined : s
}

/** parseLibrarySearch is the routes' validateSearch: it keeps only well-formed text values. */
export function parseLibrarySearch(s: Record<string, unknown>): LibrarySearch {
  return { q: text(s.q), artist: text(s.artist), album: text(s.album), owner: text(s.owner) }
}
