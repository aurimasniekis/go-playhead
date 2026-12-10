import type { InfiniteData, QueryClient, QueryKey } from '@tanstack/react-query'

/**
 * firstPageOnly keeps only the first page of an infinite query's data. React Query refetches *every* loaded page when
 * such a query is stale and mounted or invalidated, one request each; a library filter loads dozens of pages, so
 * those would all go out again (unpaced, through Spotify's shared rate limit). Trimming first makes the refetch one request.
 */
export function firstPageOnly<T>(data: InfiniteData<T> | undefined, keep = 1): InfiniteData<T> | undefined {
  const n = Math.max(1, keep)
  if (!data || data.pages.length <= n) return data
  return { pages: data.pages.slice(0, n), pageParams: data.pageParams.slice(0, n) }
}

/** isLibraryList tells the keys of the paged library lists (liked songs, the playlists, the tracks of a playlist). */
export function isLibraryList(key: QueryKey): boolean {
  return (key[0] === 'liked' && key[1] === 'list') || (key[0] === 'playlists' && (key[1] === 'list' || key[1] === 'items'))
}

/** trimToPages trims the cached pages of one infinite query to the first `keep` (at least one; see firstPageOnly). */
export function trimToPages(qc: QueryClient, key: QueryKey, keep = 1) {
  qc.setQueryData<InfiniteData<unknown>>(key, (d) => firstPageOnly(d, keep))
}

/** trimToFirstPage trims the cached pages of one infinite query to the first (see firstPageOnly). */
export function trimToFirstPage(qc: QueryClient, key: QueryKey) {
  trimToPages(qc, key, 1)
}
