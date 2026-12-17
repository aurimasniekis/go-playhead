import { ApiError } from '@/lib/api/client'
import type { SpotifyConnection } from '@/lib/api/types'

/** Spotify's authorisation stops working this long after it was granted. */
export const AUTH_LIFETIME_DAYS = 180
/** Warn when fewer days than this remain. */
export const EXPIRY_WARN_DAYS = 14

const DAY = 86_400_000

export interface Expiry {
  /** Whole days left; negative once expired. Undefined when there is no expiry. */
  daysLeft?: number
  expired: boolean
  /** True when the user should reconnect soon. */
  warn: boolean
}

/** expiryState decides whether the Spotify authorisation needs attention. */
export function expiryState(c: Pick<SpotifyConnection, 'status' | 'expires_at'>, now = Date.now()): Expiry {
  const at = c.expires_at ? Date.parse(c.expires_at) : NaN
  const daysLeft = Number.isFinite(at) ? Math.ceil((at - now) / DAY) : undefined
  const expired = daysLeft !== undefined && daysLeft <= 0
  const reauth = c.status === 'reauth_required'
  const warn = reauth || (c.status === 'connected' && (expired || (daysLeft !== undefined && daysLeft < EXPIRY_WARN_DAYS)))
  return { daysLeft, expired, warn }
}

/** expiryText is a sentence about when the authorisation ends. */
export function expiryText(e: Expiry): string {
  if (e.daysLeft === undefined) return 'No expiry is known.'
  if (e.expired) return 'The authorisation has expired.'
  return e.daysLeft === 1 ? 'The authorisation expires in 1 day.' : `The authorisation expires in ${e.daysLeft} days.`
}

export interface CallbackNotice {
  tone: 'success' | 'error'
  title: string
  detail?: string
}

const CALLBACK_ERRORS: Record<string, string> = {
  sign_in: 'You were not signed in to PlayHead when Spotify sent you back. Sign in and try again.',
  state: 'The connection request expired or did not start here. Start it again from this page.',
  denied: 'Spotify access was not granted. PlayHead needs it to record what you play.',
  failed: 'Spotify did not complete the connection. Try again in a moment.',
  no_refresh_token: 'Spotify did not return a long-lived authorisation. Remove PlayHead from your Spotify apps at spotify.com/account/apps, then connect again.',
  forbidden: 'Your account is not allowed to connect Spotify. You need the settings.write permission.',
}

/** callbackNotice turns the `connected` / `error` query of the OAuth callback into a message; undefined when neither is set. */
export function callbackNotice(q: { connected?: boolean; error?: string }): CallbackNotice | undefined {
  if (q.error) return { tone: 'error', title: 'Spotify was not connected', detail: CALLBACK_ERRORS[q.error] ?? 'Something went wrong while connecting Spotify. Try again.' }
  if (q.connected) return { tone: 'success', title: 'Spotify is connected', detail: 'PlayHead now records what you play.' }
  return undefined
}

const HINTS: Record<string, string> = {
  spotify_not_connected: 'Connect Spotify in settings first.',
  spotify_reauth_required: 'Spotify needs you to connect again. Open Spotify settings and reconnect.',
  no_active_device: 'No device is active. Choose a device and try again.',
  premium_required: 'Spotify only allows remote control with a Premium account.',
  device_restricted: 'This device does not accept remote commands. Choose another device.',
  spotify_rate_limited: 'Spotify is limiting requests. Wait a moment and try again.',
}

/** Shown instead of the server's text for an add that Spotify accepted but did not queue (that text is written for agents). */
const QUEUE_NOT_CONFIRMED = 'Spotify did not add it to the queue. Check that a device is playing, then try again.'
const QUEUE_NOT_PLAYABLE = 'Spotify did not add it to the queue: it is not playable in your country.'

const NOT_QUEUED_TOO_LONG =
  'Your queue is longer than the 20 tracks Spotify shows, so it cannot be put back behind this track, and nothing was added. A copy of the playing track may have been added to the queue. Add the track to the end of the queue instead.'
const NOT_QUEUED_STOPPED = 'Spotify stopped part way while making room in your queue, so this track was not added. Check your queue, then try again.'

interface Named {
  name?: string
  uri?: string
}

const namesOf = (v: unknown): string[] => (Array.isArray(v) ? (v as Named[]).map((i) => i.name || i.uri || 'a track') : [])

/** restoreNote words what a failed "play next" did to the tracks it took out of the queue (details.not_restored, details.may_be_queued). */
function restoreNote(e: ApiError): string | undefined {
  const d = e.details as { not_restored?: unknown; may_be_queued?: unknown } | undefined
  const lost = namesOf(d?.not_restored)
  const maybe = namesOf(d?.may_be_queued)
  const parts: string[] = []
  if (lost.length) parts.push(`These tracks were removed from your queue and couldn't be put back: ${lost.join(', ')}. Add them again.`)
  if (maybe.length) parts.push(`These tracks may be back in your queue, but Spotify did not show them: ${maybe.join(', ')}. Check your queue before adding them again.`)
  return parts.length ? parts.join(' ') : undefined
}

/** queueNotConfirmed words an unconfirmed add by the reasons the server gives per item (details.items[].reason):
 * a track that cannot play here, or else (a device problem or an add not seen) the device hint. */
function queueNotConfirmed(e: ApiError): string {
  const items = (e.details as { items?: { reason?: string; confirmed?: boolean }[] } | undefined)?.items
  const reasons = Array.isArray(items) ? items.filter((i) => !i.confirmed).map((i) => i.reason ?? '') : []
  return reasons.includes('not_playable') ? QUEUE_NOT_PLAYABLE : QUEUE_NOT_CONFIRMED
}

/** spotifyHint is a short next step for a stable Spotify error code, or undefined. */
export function spotifyHint(e: unknown): string | undefined {
  return e instanceof ApiError ? HINTS[e.code] : undefined
}

/** commandError is the message for a failed player command: the server's text plus a hint when one applies. */
export function commandError(e: unknown): string {
  if (!(e instanceof ApiError)) return 'Something went wrong. Try again.'
  const lost = restoreNote(e)
  if (lost) return lost
  if (e.code === 'queue_not_cleared') {
    const reason = (e.details as { reason?: string } | undefined)?.reason
    return reason === 'not_visible' ? NOT_QUEUED_TOO_LONG : NOT_QUEUED_STOPPED
  }
  if (e.code === 'queue_not_confirmed') return queueNotConfirmed(e)
  const hint = HINTS[e.code]
  if (!hint) return e.message
  return e.message.includes(hint) ? e.message : `${e.message} ${hint}`
}

/** playNextError is commandError for "play next", which checks the new track before it changes the queue: nothing was changed then. */
export function playNextError(e: unknown): string {
  if (!(e instanceof ApiError)) return commandError(e)
  if (e.code === 'not_playable') return "This track can't be played in your account's market, so nothing was changed."
  if (e.code === 'not_clearable') return "Can't make room in the queue while a local file or an ad is playing, so nothing was changed."
  if (e.code === 'validation_failed') return 'Spotify did not find this track, so nothing was changed.'
  // The adds stopped (rate limiting, an expired login) or one failed: say the new track is not in the queue.
  const items = (e.details as { items?: { confirmed?: boolean }[] } | undefined)?.items
  const note = restoreNote(e)
  if (note && Array.isArray(items) && items[0] && !items[0].confirmed) {
    const why = e.code === 'spotify_rate_limited' ? ' because Spotify is limiting requests' : ''
    return `The new track was not added${why}. ${note}`
  }
  return commandError(e)
}
