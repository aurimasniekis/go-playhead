import type { OAuthScope } from './api/types'

/** defaultScopes pre-checks the scopes the app asked for that this account can grant. */
export function defaultScopes(scopes: Pick<OAuthScope, 'scope' | 'requested' | 'available'>[]): string[] {
  return scopes.filter((s) => s.requested && s.available).map((s) => s.scope)
}

/** toggleScope adds or removes a scope, ignoring scopes that cannot be granted. */
export function toggleScope(selected: string[], scope: string, on: boolean, scopes: Pick<OAuthScope, 'scope' | 'available'>[]): string[] {
  if (on && !scopes.some((s) => s.scope === scope && s.available)) return selected
  const rest = selected.filter((x) => x !== scope)
  return on ? [...rest, scope] : rest
}

/** canApprove: at least one scope must be chosen, and every chosen scope must be grantable. */
export function canApprove(selected: string[], scopes: Pick<OAuthScope, 'scope' | 'available'>[]): boolean {
  return selected.length > 0 && selected.every((x) => scopes.some((s) => s.scope === x && s.available))
}

/** consentPath is the path and query of the consent page for a request handle. */
export function consentPath(req: string): string {
  return `/oauth/consent?req=${encodeURIComponent(req)}`
}
