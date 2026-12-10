import type { components } from './schema.gen'

type S = components['schemas']

// Friendly aliases for generated schema types. Regenerate with `pnpm run gen:api`.
export type AuditEntry = S['AuditEntry']
export type AuthConfig = S['AuthConfig']
export type SessionBody = S['SessionBody']
export type SessionUser = S['SessionUser']
export type AuthSession = S['Session']
export type OIDCLink = S['OIDCLink']
export type PermissionInfo = S['PermissionInfo']
export type Token = S['Token']
export type TokenCreated = S['TokenCreated']
export type User = S['User']
export type OAuthRequest = S['Request']
export type OAuthScope = S['ScopeInfo']
export type OAuthGrant = S['Grant']
export type TOTPEnrollment = S['TOTPEnrollment']

export type SpotifyConnection = S['Connection']
export type TrackerStatus = S['Status']
export type NowPlaying = S['NowPlaying']
export type PlaybackTrack = S['Track']
export type Device = S['Device']
export type Queue = S['Queue']
export type QueueItem = S['Item']
export type Play = S['Play']
export type PlayPage = S['PagePlay']
export type SearchResult = S['SearchResult']
export type PlaylistHit = S['PlaylistHit']
export type PlaylistPage = S['ListPlaylistHit']
export type PlaylistEntry = S['Entry']
export type PlaylistEntries = S['ListEntry']
export type PlaySource = Play['source']

export type StatsSummary = S['Summary']
export type StatsTimeline = S['Timeline']
export type StatsBucket = S['Bucket']
export type StatsTop = S['Top']
export type StatsTopItem = S['TopItem']
export type StatsHeatmap = S['Heatmap']
export type StatsStreaks = S['Streaks']
export type StatsBreakdown = S['Breakdown']
export type StatsPart = S['Part']
export type StatsDiscovery = S['Discovery']
export type StatsDiscovered = S['Discovered']
export type StatsRange = S['RangeOut']

export type ImportBatch = S['Batch']
export type ImportStatus = ImportBatch['status']

export interface Page<T> {
  items: T[]
  next_cursor?: string
}
