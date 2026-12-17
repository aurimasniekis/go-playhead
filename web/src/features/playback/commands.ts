import { useIsMutating, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { api } from '@/lib/api/client'
import { nowPlayingKey, qk } from '@/lib/api/queries'
import type { NowPlaying } from '@/lib/api/types'
import { usePlayHeadMutation } from '@/lib/mutation'
import { commandError, playNextError } from '@/lib/spotify'

/** Spotify takes a moment to apply a command; ask for the new state this long after sending it. */
export const POLL_DELAY_MS = 500

let pollTimer: ReturnType<typeof setTimeout> | undefined

/**
 * schedulePoll asks the server to read Spotify once, shortly after a command,
 * and puts the answer into the playback cache so the screen changes at once.
 * Commands sent close together share one poll.
 */
export function schedulePoll(qc: QueryClient, delay = POLL_DELAY_MS) {
  clearTimeout(pollTimer)
  pollTimer = setTimeout(async () => {
    try {
      const state = await api<NowPlaying>('/playback/poll', { method: 'POST' })
      qc.setQueryData(nowPlayingKey, state)
    } catch {
      // The regular refetch and the change stream will catch up; the command itself already reported its result.
    }
    void qc.invalidateQueries({ queryKey: [...qk.playback, 'queue'] })
    void qc.invalidateQueries({ queryKey: [...qk.playback, 'devices'] })
  }, delay)
}

interface Command<V> {
  /** Path under /api/v1 and body of the POST. */
  request: (v: V) => { path: string; body: unknown }
  /** Announced on success; player controls stay quiet because the screen shows the result. */
  success?: string | ((v: V) => string)
  /** Poll afterwards (default true). */
  poll?: boolean
  /** Replaces commandError for the failure message. */
  errorMessage?: (e: unknown) => string
}

const COMMAND_KEY = ['player-command']

/** usePlayerBusy is true while any player command is in flight: "play next" clears and refills the queue, so other queue and play commands must wait for it. */
export function usePlayerBusy(): boolean {
  return useIsMutating({ mutationKey: COMMAND_KEY }) > 0
}

/** usePlayerCommand sends one playback command, reports a failure with a hint, and refreshes the state. */
export function usePlayerCommand<V = void>(c: Command<V>) {
  const qc = useQueryClient()
  return usePlayHeadMutation<V, void>({
    mutationKey: COMMAND_KEY,
    mutationFn: (v) => {
      const r = c.request(v)
      return api<void>(r.path, { method: 'POST', body: r.body })
    },
    errorMessage: c.errorMessage ?? commandError,
    success: c.success ? (_d, v) => (typeof c.success === 'function' ? c.success(v) : (c.success as string)) : undefined,
    onSuccess: () => {
      if (c.poll !== false) schedulePoll(qc)
    },
  })
}

/** Commands that start playback, shared by Search, Playlists and History. */
export interface PlayTarget {
  uris?: string[]
  context_uri?: string
  offset_uri?: string
}

export function usePlay() {
  return usePlayerCommand<PlayTarget>({ request: (t) => ({ path: '/playback/play', body: t }) })
}

export function useAddToQueue() {
  return usePlayerCommand<string>({
    request: (uri) => ({ path: '/playback/queue', body: { uris: [uri] } }),
    success: 'Added to the queue.',
  })
}

export function usePlayNext() {
  return usePlayerCommand<string>({
    request: (uri) => ({ path: '/playback/queue', body: { uris: [uri], position: 'next' } }),
    success: 'Will play next.',
    errorMessage: playNextError,
  })
}

export function useSaveTrack() {
  return usePlayerCommand<string>({
    request: (uri) => ({ path: '/library/save', body: { uris: [uri] } }),
    success: 'Saved to your library.',
    poll: false,
  })
}
