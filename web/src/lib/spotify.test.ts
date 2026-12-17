import { describe, expect, it } from 'vitest'
import { ApiError } from '@/lib/api/client'
import { callbackNotice, commandError, expiryState, expiryText, playNextError, spotifyHint } from './spotify'

const now = Date.parse('2026-11-15T12:00:00Z')
const inDays = (n: number) => new Date(now + n * 86_400_000).toISOString()

describe('expiryState', () => {
  it('is quiet with plenty of time left', () => {
    const e = expiryState({ status: 'connected', expires_at: inDays(100) }, now)
    expect(e).toMatchObject({ daysLeft: 100, warn: false, expired: false })
  })
  it('warns under 14 days', () => {
    expect(expiryState({ status: 'connected', expires_at: inDays(13) }, now).warn).toBe(true)
    expect(expiryState({ status: 'connected', expires_at: inDays(14) }, now).warn).toBe(false)
  })
  it('warns when reauthorisation is required whatever the date', () => {
    expect(expiryState({ status: 'reauth_required', expires_at: inDays(100) }, now).warn).toBe(true)
    expect(expiryState({ status: 'reauth_required' }, now).warn).toBe(true)
  })
  it('flags an expired authorisation', () => {
    const e = expiryState({ status: 'connected', expires_at: inDays(-2) }, now)
    expect(e.expired).toBe(true)
    expect(e.warn).toBe(true)
    expect(expiryText(e)).toBe('The authorisation has expired.')
  })
  it('does not warn when not connected', () => {
    expect(expiryState({ status: 'disconnected' }, now).warn).toBe(false)
  })
  it('words the days left', () => {
    expect(expiryText(expiryState({ status: 'connected', expires_at: inDays(1) }, now))).toBe('The authorisation expires in 1 day.')
    expect(expiryText(expiryState({ status: 'connected', expires_at: inDays(9) }, now))).toBe('The authorisation expires in 9 days.')
  })
})

describe('callbackNotice', () => {
  it('reports success', () => expect(callbackNotice({ connected: true })?.tone).toBe('success'))
  it.each(['sign_in', 'state', 'denied', 'failed', 'no_refresh_token', 'forbidden'])('explains %s', (code) => {
    const n = callbackNotice({ error: code })
    expect(n?.tone).toBe('error')
    expect(n?.detail).toBeTruthy()
  })
  it('handles an unknown code and no query', () => {
    expect(callbackNotice({ error: 'weird' })?.detail).toMatch(/try again/i)
    expect(callbackNotice({})).toBeUndefined()
  })
})

describe('error hints', () => {
  it('adds a hint for stable codes only', () => {
    const e = new ApiError(404, 'no_active_device', 'No active device.')
    expect(spotifyHint(e)).toMatch(/choose a device/i)
    expect(commandError(e)).toBe('No active device. No device is active. Choose a device and try again.')
    expect(commandError(new ApiError(500, 'internal', 'Boom.'))).toBe('Boom.')
    expect(commandError(new Error('x'))).toBe('Something went wrong. Try again.')
  })
  it('keeps the agent-oriented text of queue_not_confirmed out of the UI', () => {
    const msg = commandError(new ApiError(409, 'queue_not_confirmed', '1 of 1 items are not confirmed: check get_queue before adding it again'))
    expect(msg).toMatch(/did not add it to the queue/i)
    expect(msg).not.toMatch(/get_queue|list_devices/)
  })
  it('tailors the queue_not_confirmed toast to the reason', () => {
    const err = (...reasons: string[]) =>
      new ApiError(409, 'queue_not_confirmed', 'agent text', undefined, { items: reasons.map((reason) => ({ uri: 'spotify:track:x', confirmed: false, reason })) })
    expect(commandError(err('not_playable'))).toMatch(/not playable in your country/i)
    expect(commandError(err('no_active_device'))).toMatch(/check that a device is playing/i)
    expect(commandError(err('device_restricted'))).toMatch(/check that a device is playing/i)
    expect(commandError(err('other_device'))).toMatch(/check that a device is playing/i)
    expect(commandError(err('not_seen'))).toMatch(/check that a device is playing/i)
    expect(commandError(err('not_playable', 'no_active_device'))).toMatch(/not playable in your country/i)
  })
})

describe('play next errors', () => {
  const item = (name: string) => ({ uri: `spotify:track:${name}`, name })
  it('names the tracks that could not be put back, without the agent text', () => {
    const e = new ApiError(422, 'spotify_rejected', 'Spotify rejected the request. Play next removed ... Add them again with add_to_queue', undefined, {
      not_restored: [item('Song C'), { uri: 'spotify:track:D' }],
      may_be_queued: [],
    })
    const msg = commandError(e)
    expect(msg).toBe("These tracks were removed from your queue and couldn't be put back: Song C, spotify:track:D. Add them again.")
    expect(msg).not.toMatch(/add_to_queue|get_queue|position/)
  })
  it('says which tracks may be queued, apart from the lost ones', () => {
    const e = new ApiError(409, 'queue_not_confirmed', 'agent text with get_queue', undefined, { not_restored: [item('Song C')], may_be_queued: [item('Song B')] })
    const msg = commandError(e)
    expect(msg).toMatch(/couldn't be put back: Song C/)
    expect(msg).toMatch(/may be back in your queue.*Song B/)
    expect(msg).not.toMatch(/get_queue/)
  })
  it('gives the 20-track refusal a web hint', () => {
    const e = new ApiError(409, 'queue_not_cleared', 'skipped nothing ... use position end, or clear_queue first', undefined, { reason: 'not_visible', not_queued: ['spotify:track:D'] })
    const msg = commandError(e)
    expect(msg).toMatch(/longer than the 20 tracks/)
    expect(msg).toMatch(/end of the queue/)
    expect(msg).not.toMatch(/position end|clear_queue|marker/)
  })
  it('says a clear that stopped did not add the track', () => {
    const msg = commandError(new ApiError(409, 'queue_not_cleared', 'agent text', undefined, { reason: 'skip_failed' }))
    expect(msg).toMatch(/not added/)
    expect(msg).not.toMatch(/clear_queue|get_queue/)
  })
  it('words a track that is refused before anything is changed', () => {
    expect(playNextError(new ApiError(409, 'not_playable', 'spotify:track:U cannot be played ...'))).toMatch(/market.*nothing was changed/)
    expect(playNextError(new ApiError(409, 'not_clearable', 'the item that is playing ...'))).toMatch(/local file or an ad.*nothing was changed/)
    // Any other conflict keeps the server's own text.
    expect(playNextError(new ApiError(409, 'conflict', 'position next works on the playing device'))).toMatch(/playing device/)
    const stopped = new ApiError(429, 'spotify_rate_limited', 'limited', undefined, {
      items: [{ confirmed: false, reason: 'not_sent' }],
      not_restored: [{ name: 'Song B', uri: 'spotify:track:B' }],
      may_be_queued: [],
    })
    expect(playNextError(stopped)).toMatch(/new track was not added because Spotify is limiting requests.*Song B/)
    expect(playNextError(new ApiError(422, 'validation_failed', 'spotify:track:U was not found'))).toMatch(/nothing was changed/)
    expect(playNextError(new ApiError(404, 'no_active_device', 'No active device.'))).toMatch(/Choose a device/)
  })
})
