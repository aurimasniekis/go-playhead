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
const QUEUE_DEVICE = 'Spotify did not add it to the queue. Check that a device is playing, then try again.'
const DEVICE_REASONS = ['no_active_device', 'device_restricted', 'other_device']

/** queueNotConfirmed words an unconfirmed add by the reasons the server gives per item (details.items[].reason). */
function queueNotConfirmed(e: ApiError): string {
  const items = (e.details as { items?: { reason?: string; confirmed?: boolean }[] } | undefined)?.items
  const reasons = Array.isArray(items) ? items.filter((i) => !i.confirmed).map((i) => i.reason ?? '') : []
  if (reasons.includes('not_playable')) return QUEUE_NOT_PLAYABLE
  if (reasons.some((r) => DEVICE_REASONS.includes(r))) return QUEUE_DEVICE
  return QUEUE_NOT_CONFIRMED
}

/** spotifyHint is a short next step for a stable Spotify error code, or undefined. */
export function spotifyHint(e: unknown): string | undefined {
  return e instanceof ApiError ? HINTS[e.code] : undefined
}

/** commandError is the message for a failed player command: the server's text plus a hint when one applies. */
export function commandError(e: unknown): string {
  if (!(e instanceof ApiError)) return 'Something went wrong. Try again.'
  if (e.code === 'queue_not_confirmed') return queueNotConfirmed(e)
  const hint = HINTS[e.code]
  if (!hint) return e.message
  return e.message.includes(hint) ? e.message : `${e.message} ${hint}`
}
