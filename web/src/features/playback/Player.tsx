import * as React from 'react'
import { Pause, Play, Repeat, Repeat1, Shuffle, SkipBack, SkipForward, Volume1, Volume2, VolumeX } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Slider } from '@/components/ui/slider'
import { Tooltip } from '@/components/ui/tooltip'
import type { NowPlaying } from '@/lib/api/types'
import { useDebouncedCallback } from '@/lib/debounce'
import { formatClock } from '@/lib/format'
import { disallowed, nextRepeat, progressNow } from '@/lib/playback'
import { cn } from '@/lib/utils'
import { Artwork } from './Artwork'
import { usePlayerBusy, usePlayerCommand } from './commands'
import { DevicePicker } from './DevicePicker'

/**
 * useElapsedSince returns the milliseconds that passed, on the monotonic clock,
 * since `answer` (a playback state) was first rendered, re-rendering about once a
 * second while `active`. The browser's wall clock is not used, so a wrong clock
 * cannot move the progress bar.
 */
export function useElapsedSince(answer: unknown, active: boolean, intervalMs = 1000) {
  const [t, setT] = React.useState(() => {
    const n = performance.now()
    return { answer, start: n, now: n }
  })
  React.useEffect(() => {
    const n = performance.now()
    setT({ answer, start: n, now: n })
    if (!active) return
    const id = setInterval(() => setT((s) => ({ ...s, now: performance.now() })), intervalMs)
    return () => clearInterval(id)
  }, [answer, active, intervalMs])
  return t.answer === answer ? Math.max(0, t.now - t.start) : 0
}

const REPEAT_LABEL: Record<NowPlaying['repeat'], string> = { off: 'off', context: 'playlist or album', track: 'current track' }
const CONTEXT_LABEL: Record<string, string> = { playlist: 'Playlist', album: 'Album', artist: 'Artist', show: 'Show', collection: 'Liked Songs', other: 'Spotify' }

/** The track, its progress and, with permission, the controls. */
export function Player({ np, canControl }: { np: NowPlaying; canControl: boolean }) {
  const track = np.track
  const playing = np.status === 'playing'
  const duration = track?.duration_ms ?? 0
  const elapsed = useElapsedSince(np, playing)
  const live = progressNow(np, elapsed)

  // A seek target is shown until the next state arrives (the poll after the command).
  const [seek, setSeek] = React.useState<{ ms: number; at: string | undefined }>()
  const seeking = seek && seek.at === np.observed_at ? seek.ms : undefined
  const [drag, setDrag] = React.useState<number>()
  const shown = drag ?? seeking ?? live

  const seekCmd = usePlayerCommand<number>({ request: (ms) => ({ path: '/playback/seek', body: { position_ms: ms } }) })
  const skip = usePlayerCommand<'next' | 'previous'>({ request: (direction) => ({ path: '/playback/skip', body: { direction } }) })
  const busy = usePlayerBusy()
  const play = usePlayerCommand({ request: () => ({ path: '/playback/play', body: {} }) })
  const pause = usePlayerCommand({ request: () => ({ path: '/playback/pause', body: {} }) })
  const options = usePlayerCommand<{ shuffle?: boolean; repeat?: NowPlaying['repeat']; volume_percent?: number }>({ request: (body) => ({ path: '/playback/options', body }) })

  const commitSeek = (ms: number) => {
    setDrag(undefined)
    setSeek({ ms, at: np.observed_at })
    seekCmd.mutate(ms, { onError: () => setSeek(undefined) })
  }

  const contextLine = [np.context && `From ${CONTEXT_LABEL[np.context.type] ?? 'Spotify'}${np.context.name ? `: ${np.context.name}` : ''}`, np.device && `on ${np.device.name}`].filter(Boolean).join(' ')
  const text = `${formatClock(shown)} of ${formatClock(duration)}`

  return (
    <div className="grid gap-[clamp(0.75rem,2.5dvh,1.5rem)] md:grid-cols-[minmax(0,20rem)_minmax(0,1fr)] md:gap-8 mobile-shell:short-landscape:grid-cols-[auto_minmax(0,1fr)] mobile-shell:short-landscape:items-start mobile-shell:short-landscape:gap-4">
      <Artwork src={track?.album?.image_url} alt={track?.album ? `Cover of ${track.album.name}` : 'Album cover'} className="w-full max-w-[min(22rem,24dvh)] justify-self-center rounded-lg md:max-w-none mobile-shell:max-w-[min(22rem,24dvh)] mobile-shell:short-landscape:w-[min(10rem,36dvh)] mobile-shell:short-landscape:max-w-none" iconClassName="size-1/4" />
      <div className="flex min-w-0 flex-col justify-center gap-[clamp(0.5rem,2dvh,1.25rem)] md:gap-5 mobile-shell:short-landscape:gap-2">
        <div className="min-w-0">
          <p className="text-meta text-muted">{playing ? 'Playing' : 'Paused'}</p>
          <h2 className="mt-1 text-title break-words text-primary md:text-large-title">{track?.name ?? 'Unknown track'}</h2>
          <p className="mt-1 text-[15px] leading-6 break-words text-secondary">{track?.artist_names}</p>
          {track?.album && <p className="text-[13px] leading-5 break-words text-muted mobile-shell:short-landscape:hidden">{track.album.name}</p>}
          {contextLine && <p className="mt-2 text-meta font-normal text-muted mobile-shell:short-landscape:hidden">{contextLine}</p>}
        </div>

        <div>
          {canControl ? (
            <Slider
              label="Seek"
              value={Math.min(shown, Math.max(duration, 1))}
              max={Math.max(duration, 1)}
              step={1000}
              onValueChange={setDrag}
              onValueCommit={commitSeek}
              valueText={text}
              disabled={duration <= 0 || disallowed(np, 'seeking')}
            />
          ) : (
            <div
              role="progressbar"
              aria-label="Progress"
              aria-valuemin={0}
              aria-valuemax={Math.max(duration, 1)}
              aria-valuenow={Math.min(shown, Math.max(duration, 1))}
              aria-valuetext={text}
              className="h-1.5 w-full overflow-hidden rounded-full bg-elevated-hover"
            >
              <div className="h-full rounded-full bg-accent-solid" style={{ width: `${duration > 0 ? Math.min(100, (shown / duration) * 100) : 0}%` }} />
            </div>
          )}
          <div className="mt-1 flex justify-between text-meta font-normal text-muted tabular" aria-hidden="true">
            <span>{formatClock(shown)}</span>
            <span>{formatClock(duration)}</span>
          </div>
        </div>

        {canControl && (
          <>
            <div className="flex items-center justify-center gap-3 sm:justify-start">
              <ToggleButton
                label={np.shuffle ? 'Shuffle on' : 'Shuffle off'}
                pressed={np.shuffle}
                disabled={disallowed(np, 'toggling_shuffle')}
                onClick={() => options.mutate({ shuffle: !np.shuffle })}
                icon={<Shuffle />}
              />
              <Tooltip content="Previous">
                <Button variant="secondary" size="icon" aria-label="Previous track" disabled={busy || disallowed(np, 'skipping_prev')} onClick={() => skip.mutate('previous')} className="size-11 rounded-full pointer-coarse:size-12">
                  <SkipBack aria-hidden="true" />
                </Button>
              </Tooltip>
              <Tooltip content={playing ? 'Pause' : 'Play'}>
                <Button
                  variant="primary"
                  aria-label={playing ? 'Pause' : 'Play'}
                  disabled={busy || disallowed(np, playing ? 'pausing' : 'resuming')}
                  onClick={() => (playing ? pause.mutate() : play.mutate())}
                  className="size-14 rounded-full p-0 pointer-coarse:size-14 [&_svg]:size-6"
                >
                  {playing ? <Pause aria-hidden="true" /> : <Play aria-hidden="true" />}
                </Button>
              </Tooltip>
              <Tooltip content="Next">
                <Button variant="secondary" size="icon" aria-label="Next track" disabled={busy || disallowed(np, 'skipping_next')} onClick={() => skip.mutate('next')} className="size-11 rounded-full pointer-coarse:size-12">
                  <SkipForward aria-hidden="true" />
                </Button>
              </Tooltip>
              <ToggleButton
                label={`Repeat ${REPEAT_LABEL[np.repeat]}. Switch to ${REPEAT_LABEL[nextRepeat(np.repeat)]}`}
                tooltip="Repeat"
                pressed={np.repeat !== 'off'}
                disabled={disallowed(np, np.repeat === 'context' ? 'toggling_repeat_track' : 'toggling_repeat_context')}
                onClick={() => options.mutate({ repeat: nextRepeat(np.repeat) })}
                icon={np.repeat === 'track' ? <Repeat1 /> : <Repeat />}
              />
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <DevicePicker activeId={np.device?.id} />
              {np.device?.supports_volume && <VolumeControl key={np.device.id} volume={np.device.volume_percent} observedAt={np.observed_at} onChange={(v) => options.mutate({ volume_percent: v })} />}
            </div>
          </>
        )}
        {!canControl && np.device && <p className="text-meta font-normal text-muted">Controlling playback needs the playback.control permission.</p>}
      </div>
    </div>
  )
}

function ToggleButton({ label, tooltip, pressed, disabled, onClick, icon }: { label: string; tooltip?: string; pressed: boolean; disabled?: boolean; onClick: () => void; icon: React.ReactElement }) {
  return (
    <Tooltip content={tooltip ?? label}>
      <Button
        variant="ghost"
        size="icon"
        aria-label={label}
        aria-pressed={pressed}
        disabled={disabled}
        onClick={onClick}
        className={cn('size-10 rounded-full pointer-coarse:size-11', pressed && 'bg-accent-soft text-accent-fg hover:bg-accent-soft')}
      >
        {icon}
      </Button>
    </Tooltip>
  )
}

/** VolumeControl follows the device's volume; dragging shows the value at once and sends it once it has been still for a moment. */
function VolumeControl({ volume, observedAt, onChange }: { volume: number | undefined; observedAt: string | undefined; onChange: (v: number) => void }) {
  const [draft, setDraft] = React.useState<{ v: number; at: string | undefined }>()
  const send = useDebouncedCallback(onChange, 350)
  const value = draft && draft.at === observedAt ? draft.v : (volume ?? 0)
  const Icon = value === 0 ? VolumeX : value < 50 ? Volume1 : Volume2
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <span className="inline-flex items-center gap-1.5 text-meta text-secondary" aria-hidden="true">
        <Icon className="size-3.5" strokeWidth={1.75} aria-hidden="true" /> Volume
        <span className="ml-auto font-normal text-muted tabular">{value}%</span>
      </span>
      <Slider
        label="Volume"
        value={value}
        max={100}
        step={1}
        valueText={`${value} percent`}
        onValueChange={(v) => {
          setDraft({ v, at: observedAt })
          send(v)
        }}
      />
    </div>
  )
}
