import { infiniteQueryOptions, queryOptions } from '@tanstack/react-query'
import { api } from './client'
import type { operations } from './schema.gen'
import type {
  AuthSession,
  Device,
  ImportBatch,
  NowPlaying,
  OIDCLink,
  PermissionInfo,
  Play,
  PlayPage,
  PlaySource,
  PlaylistEntries,
  PlaylistHit,
  PlaylistPage,
  Queue,
  SearchResult,
  SpotifyConnection,
  StatsBreakdown,
  StatsDiscovery,
  StatsHeatmap,
  StatsStreaks,
  StatsSummary,
  StatsTimeline,
  StatsTop,
  OAuthGrant,
  OAuthRequest,
  Token,
  TrackerStatus,
  User,
} from './types'

/**
 * Query keys. Plain arrays with a stable first segment so a whole family can
 * be invalidated with its prefix (e.g. `qc.invalidateQueries({ queryKey: qk.plays })`
 * refreshes every list of plays and every single play). Feature code adds its own keys
 * here rather than inlining arrays.
 */
export const qk = {
  session: ['session'] as const,
  /** Live playback state (what is playing, devices, queue). */
  playback: ['playback'] as const,
  /** Recorded plays (listening history). */
  plays: ['plays'] as const,
  /** Listening statistics. */
  stats: ['stats'] as const,
  /** The Spotify connection (account link, scopes). */
  spotify: ['spotify'] as const,
  /** The tracker (polling status). */
  tracker: ['tracker'] as const,
  /** The playlists of the connected account and their tracks. */
  playlists: ['playlists'] as const,
  /** The saved (liked) tracks of the connected account. */
  liked: ['liked'] as const,
  /** Spotify catalogue searches. */
  search: ['search'] as const,
  /** History imports. */
  imports: ['imports'] as const,
  authSessions: ['auth', 'sessions'] as const,
  oidcLinks: ['auth', 'oidc-links'] as const,
  permissions: ['auth', 'permissions'] as const,
  tokens: ['tokens'] as const,
  users: ['users'] as const,
  /** Apps connected by signing in (OAuth grants) and pending consent requests. */
  oauthGrants: ['oauth', 'grants'] as const,
  oauthRequest: ['oauth', 'request'] as const,
}

export const authSessionsQuery = queryOptions({
  queryKey: qk.authSessions,
  queryFn: ({ signal }) => api<{ items: AuthSession[] }>('/auth/sessions', { signal }).then((r) => r.items),
})

export const oidcLinksQuery = queryOptions({
  queryKey: qk.oidcLinks,
  queryFn: ({ signal }) => api<{ items: OIDCLink[] }>('/auth/oidc/links', { signal }).then((r) => r.items),
})

export const permissionsQuery = queryOptions({
  queryKey: qk.permissions,
  queryFn: ({ signal }) => api<{ items: PermissionInfo[] }>('/auth/permissions', { signal }).then((r) => r.items),
  staleTime: 5 * 60_000,
})

export const tokensQuery = queryOptions({
  queryKey: qk.tokens,
  queryFn: ({ signal }) => api<{ items: Token[] }>('/tokens', { signal }).then((r) => r.items),
})

export const oauthGrantsQuery = queryOptions({
  queryKey: qk.oauthGrants,
  queryFn: ({ signal }) => api<{ items: OAuthGrant[] }>('/oauth/grants', { signal }).then((r) => r.items),
})

/** A pending consent request. Never retried or refetched: it is single-use and expires. */
export const oauthRequestQuery = (req: string) =>
  queryOptions({
    queryKey: [...qk.oauthRequest, req] as const,
    queryFn: ({ signal }) => api<OAuthRequest>('/oauth/request', { signal, query: { req } }),
    retry: false,
    staleTime: Infinity,
    gcTime: 0,
    refetchOnWindowFocus: false,
  })

export const usersQuery = queryOptions({
  queryKey: qk.users,
  queryFn: ({ signal }) => api<{ items: User[] }>('/users', { signal }).then((r) => r.items),
})

/** The playback state. Lives under qk.playback so a `playback` change refetches it with the queue and devices. */
export const nowPlayingKey = [...qk.playback, 'now'] as const

export const spotifyQuery = queryOptions({
  queryKey: qk.spotify,
  queryFn: ({ signal }) => api<SpotifyConnection>('/spotify', { signal }),
})

export const trackerQuery = queryOptions({
  queryKey: qk.tracker,
  queryFn: ({ signal }) => api<TrackerStatus>('/tracker', { signal }),
})

/** Refetched every 10 s while the tab is visible, on top of the live change stream. */
export const playbackQuery = queryOptions({
  queryKey: nowPlayingKey,
  queryFn: ({ signal }) => api<NowPlaying>('/playback', { signal }),
  refetchInterval: 10_000,
  retry: false,
})

export const queueQuery = queryOptions({
  queryKey: [...qk.playback, 'queue'] as const,
  queryFn: ({ signal }) => api<Queue>('/playback/queue', { signal }),
  retry: false,
})

export const devicesQuery = queryOptions({
  queryKey: [...qk.playback, 'devices'] as const,
  queryFn: ({ signal }) => api<{ items: Device[] }>('/playback/devices', { signal }).then((r) => r.items),
  retry: false,
})

export const recentPlaysQuery = (limit = 10) =>
  queryOptions({
    queryKey: [...qk.plays, 'recent', limit] as const,
    queryFn: ({ signal }) => api<PlayPage>('/plays', { query: { limit }, signal }),
  })

export interface PlayFilters {
  q?: string
  source?: PlaySource | ''
  /** Only plays of this track, by any artist or album it appears under. */
  track_id?: string
  artist_id?: string
  album_id?: string
  /** Also list short listens (`include_all`). */
  all?: boolean
}

/** The history, newest first, one cursor page at a time. */
export const playsInfiniteQuery = (f: PlayFilters = {}, limit = 50) =>
  infiniteQueryOptions({
    queryKey: [...qk.plays, 'list', { q: f.q ?? '', source: f.source ?? '', track_id: f.track_id ?? '', artist_id: f.artist_id ?? '', album_id: f.album_id ?? '', all: f.all ?? false }] as const,
    initialPageParam: '',
    queryFn: ({ pageParam, signal }) => api<PlayPage>('/plays', { query: { limit, q: f.q, source: f.source, track_id: f.track_id, artist_id: f.artist_id, album_id: f.album_id, include_all: f.all || undefined, cursor: pageParam }, signal }),
    getNextPageParam: (last) => last.next_cursor || undefined,
  })

export const playQuery = (id: string | undefined) =>
  queryOptions({
    queryKey: [...qk.plays, 'one', id] as const,
    queryFn: ({ signal }) => api<Play>(`/plays/${encodeURIComponent(id ?? '')}`, { signal }),
    enabled: !!id,
  })

export const SEARCH_TYPES = 'track,album,artist,playlist'

export const searchQuery = (q: string) =>
  queryOptions({
    queryKey: [...qk.search, q] as const,
    queryFn: ({ signal }) => api<SearchResult>('/search', { query: { q, types: SEARCH_TYPES, limit: 10 }, signal }),
    enabled: q.trim().length > 0,
    staleTime: 60_000,
    retry: false,
  })

export const PLAYLIST_PAGE = 50

/**
 * The library lists are infinite queries a filter fills with dozens of pages. React Query would re-read every loaded
 * page back to back (through Spotify's shared rate limit) when the window regains focus or the network returns, so
 * these two refetches are off; a screen visit and a live change still refresh the list.
 */
const NO_AUTO_REFETCH = { refetchOnWindowFocus: false, refetchOnReconnect: false } as const

export const playlistsInfiniteQuery = infiniteQueryOptions({
  queryKey: [...qk.playlists, 'list'] as const,
  ...NO_AUTO_REFETCH,
  initialPageParam: 0,
  queryFn: ({ pageParam, signal }) => api<PlaylistPage>('/playlists', { query: { limit: PLAYLIST_PAGE, offset: pageParam }, signal }),
  getNextPageParam: (last) => last.next_offset ?? undefined,
  retry: false,
})

export const playlistQuery = (id: string) =>
  queryOptions({
    queryKey: [...qk.playlists, 'one', id] as const,
    queryFn: ({ signal }) => api<PlaylistHit>(`/playlists/${encodeURIComponent(id)}`, { signal }),
    retry: false,
  })

export const playlistItemsInfiniteQuery = (id: string) =>
  infiniteQueryOptions({
    queryKey: [...qk.playlists, 'items', id] as const,
    ...NO_AUTO_REFETCH,
    initialPageParam: 0,
    queryFn: ({ pageParam, signal }) => api<PlaylistEntries>(`/playlists/${encodeURIComponent(id)}/items`, { query: { limit: PLAYLIST_PAGE, offset: pageParam }, signal }),
    getNextPageParam: (last) => last.next_offset ?? undefined,
    retry: false,
  })

/** The saved (liked) tracks, newest first. */
export const likedInfiniteQuery = infiniteQueryOptions({
  queryKey: [...qk.liked, 'list'] as const,
  ...NO_AUTO_REFETCH,
  initialPageParam: 0,
  queryFn: ({ pageParam, signal }) => api<PlaylistEntries>('/library/tracks', { query: { limit: PLAYLIST_PAGE, offset: pageParam }, signal }),
  getNextPageParam: (last) => last.next_offset ?? undefined,
  retry: false,
})

/** A statistics period as the API takes it (see `Period` in lib/stats.ts). */
type StatsPeriod = NonNullable<operations['stats-summary']['parameters']['query']>['period']

export const statsSummaryQuery = (period: StatsPeriod, all = false) =>
  queryOptions({
    queryKey: [...qk.stats, 'summary', period, all] as const,
    queryFn: ({ signal }) => api<StatsSummary>('/stats/summary', { query: { period, include_all: all || undefined }, signal }),
  })

export const statsTimelineQuery = (period: StatsPeriod, all = false) =>
  queryOptions({
    queryKey: [...qk.stats, 'timeline', period, all] as const,
    // No `bucket`: the server picks a step that suits the length of the range.
    queryFn: ({ signal }) => api<StatsTimeline>('/stats/timeline', { query: { period, include_all: all || undefined }, signal }),
  })

export type TopKind = 'tracks' | 'artists' | 'albums'
export type TopBy = 'plays' | 'time'

export const statsTopQuery = (period: StatsPeriod, kind: TopKind, by: TopBy, all = false, limit = 10) =>
  queryOptions({
    queryKey: [...qk.stats, 'top', period, kind, by, all, limit] as const,
    queryFn: ({ signal }) => api<StatsTop>('/stats/top', { query: { period, kind, by, limit, include_all: all || undefined }, signal }),
  })

export const statsHeatmapQuery = (period: StatsPeriod, all = false) =>
  queryOptions({
    queryKey: [...qk.stats, 'heatmap', period, all] as const,
    queryFn: ({ signal }) => api<StatsHeatmap>('/stats/heatmap', { query: { period, include_all: all || undefined }, signal }),
  })

export const statsStreaksQuery = (period: StatsPeriod, all = false) =>
  queryOptions({
    queryKey: [...qk.stats, 'streaks', period, all] as const,
    queryFn: ({ signal }) => api<StatsStreaks>('/stats/streaks', { query: { period, include_all: all || undefined }, signal }),
  })

export const statsBreakdownQuery = (period: StatsPeriod, by: 'device' | 'device_type' | 'context_type' | 'kind' | 'source' | 'platform', all = false) =>
  queryOptions({
    queryKey: [...qk.stats, 'breakdown', period, by, all] as const,
    queryFn: ({ signal }) => api<StatsBreakdown>('/stats/breakdown', { query: { period, by, include_all: all || undefined }, signal }),
  })

export const statsDiscoveryQuery = (period: StatsPeriod, all = false, limit = 8) =>
  queryOptions({
    queryKey: [...qk.stats, 'discovery', period, all, limit] as const,
    queryFn: ({ signal }) => api<StatsDiscovery>('/stats/discovery', { query: { period, limit, include_all: all || undefined }, signal }),
  })

/** An import still being worked on; the list refetches while one exists. */
export const importActive = (b: Pick<ImportBatch, 'status'>) => b.status === 'queued' || b.status === 'running'

/** The history imports, newest first. Refetched every 2 s while any is queued or running, on top of the `import` change. */
export const importsQuery = queryOptions({
  queryKey: qk.imports,
  queryFn: ({ signal }) => api<{ items: ImportBatch[] }>('/imports', { signal }).then((r) => r.items),
  refetchInterval: (q) => (q.state.data?.some(importActive) ? 2_000 : false),
})
