import type { InfiniteData, QueryClient, QueryKey } from '@tanstack/react-query'

/**
 * firstPageOnly keeps only the first page of an infinite query's data. React Query refetches *every* loaded page when
 * such a query is stale and mounted or invalidated, one request each; a library filter loads dozens of pages, so
 * those would all go out again (unpaced, through Spotify's shared rate limit). Trimming first makes the refetch one request.
 */
export function firstPageOnly<T>(data: InfiniteData<T> | undefined): InfiniteData<T> | undefined {
  if (!data || data.pages.length <= 1) return data
  return { pages: data.pages.slice(0, 1), pageParams: data.pageParams.slice(0, 1) }
}

/** trimToFirstPage trims the cached pages of one infinite query (see firstPageOnly). */
export function trimToFirstPage(qc: QueryClient, key: QueryKey) {
  qc.setQueryData<InfiniteData<unknown>>(key, (d) => firstPageOnly(d))
}
