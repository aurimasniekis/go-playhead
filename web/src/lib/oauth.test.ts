import { describe, expect, it } from 'vitest'
import { canApprove, consentPath, defaultScopes, toggleScope } from './oauth'
import { safeNext } from './signin'

const scopes = [
  { scope: 'playback.read', requested: true, available: true },
  { scope: 'playback.control', requested: true, available: false },
  { scope: 'history.read', requested: false, available: true },
]

describe('oauth consent helpers', () => {
  it('pre-checks only requested scopes that are available', () => {
    expect(defaultScopes(scopes)).toEqual(['playback.read'])
  })

  it('toggles scopes and refuses unavailable ones', () => {
    expect(toggleScope(['playback.read'], 'history.read', true, scopes)).toEqual(['playback.read', 'history.read'])
    expect(toggleScope(['playback.read'], 'playback.read', false, scopes)).toEqual([])
    expect(toggleScope([], 'playback.control', true, scopes)).toEqual([])
  })

  it('needs at least one grantable scope to approve', () => {
    expect(canApprove([], scopes)).toBe(false)
    expect(canApprove(['playback.read'], scopes)).toBe(true)
    expect(canApprove(['playback.control'], scopes)).toBe(false)
  })

  it('builds a consent path that survives safeNext', () => {
    const p = consentPath('a b&c')
    expect(p).toBe('/oauth/consent?req=a%20b%26c')
    expect(safeNext(p)).toBe(p)
  })
})
