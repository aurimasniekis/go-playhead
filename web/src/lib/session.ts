import { queryOptions, useQuery, type QueryClient } from '@tanstack/react-query'
import { redirect } from '@tanstack/react-router'
import { api, setCSRFToken } from './api/client'
import { qk } from './api/queries'

export type Permission =
  | 'playback.read'
  | 'playback.control'
  | 'library.read'
  | 'library.write'
  | 'history.read'
  | 'history.write'
  | 'settings.read'
  | 'settings.write'
  | 'tokens.manage'
  | 'users.manage'
  | 'audit.read'

export type Role = 'admin' | 'member'

export interface SessionUser {
  id: string
  username: string
  display_name: string
  role: Role
  totp_enabled: boolean
  password_set: boolean
}

export interface AuthConfig {
  password_login: boolean
  oidc_enabled: boolean
  oidc_display_name?: string
  require_totp: boolean
  break_glass: boolean
  password_min_bytes: number
}

export type SessionLimit = 'second_factor_required' | 'totp_enrollment_required' | ''

export interface SessionInfo {
  authenticated: boolean
  kind: 'anonymous' | 'user' | 'token'
  user?: SessionUser
  permissions: Permission[]
  limit?: SessionLimit
  csrf_token?: string
  session_id?: string
  auth_config: AuthConfig
}

export async function fetchSession(): Promise<SessionInfo> {
  const s = await api<SessionInfo>('/session')
  setCSRFToken(s.csrf_token ?? '')
  return s
}

export const sessionQuery = queryOptions({ queryKey: qk.session, queryFn: fetchSession, staleTime: 30_000 })

export function useSession() {
  return useQuery(sessionQuery)
}

/** can reports whether a fully signed-in session holds the permission. */
export function can(s: SessionInfo | undefined, p: Permission) {
  return !!s && !s.limit && s.permissions.includes(p)
}

/** displayName is the name shown for the signed-in user. */
export function displayName(u: SessionUser | undefined) {
  return u?.display_name || u?.username || ''
}

/** requireSession redirects to /sign-in (returning to `next` afterwards) unless the session is complete. */
export async function requireSession(qc: QueryClient, next: string) {
  const s = await qc.ensureQueryData(sessionQuery)
  if (!s.authenticated || s.limit) {
    throw redirect({ to: '/sign-in', search: { next, error: undefined } })
  }
}
