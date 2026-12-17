import * as React from 'react'
import { Link, useRouterState } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { Pause, Play, SkipBack, SkipForward } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { playbackQuery } from '@/lib/api/queries'
import type { NowPlaying } from '@/lib/api/types'
import { useLayoutMode } from '@/lib/platform'
import { disallowed, miniPlayerShown, progressNow } from '@/lib/playback'
import { can, useSession } from '@/lib/session'
import { cn } from '@/lib/utils'
import { Artwork } from './Artwork'
import { usePlayerBusy, usePlayerCommand } from './commands'
import { useElapsedSince } from './Player'

/** The bar's height in px; the shell reserves the same room through --miniplayer-height. */
const HEIGHT = 60

/**
 * MiniPlayer: a compact bar fixed at the bottom of every page but Now playing,
 * while something plays or is paused. It reads the same playback query as Now
 * playing (one cache entry, kept fresh by the live change stream, so it does not poll), and tapping
 * it opens Now playing.
 */
export function MiniPlayer({ sidebarWidth }: { sidebarWidth?: string }) {
  const path = useRouterState({ select: (s) => s.location.pathname })
  if (path === '/') return null
  return <Bar path={path} sidebarWidth={sidebarWidth} />
}

function Bar({ path, sidebarWidth }: { path: string; sidebarWidth?: string }) {
  const { data: session } = useSession()
  const canRead = can(session, 'playback.read')
  const canControl = can(session, 'playback.control')
  const mobile = useLayoutMode() === 'mobile'
  const { data: np } = useQuery({ ...playbackQuery, enabled: canRead, refetchInterval: false })
  const shown = canRead && miniPlayerShown(path, np)

  // The page reserves room for the bar through this variable while it is on screen.
  React.useEffect(() => {
    if (!shown) return
    document.documentElement.style.setProperty('--miniplayer-height', `${HEIGHT}px`)
    return () => {
      document.documentElement.style.removeProperty('--miniplayer-height')
    }
  }, [shown])

  if (!shown || !np) return null
  return <BarBody np={np} canControl={canControl} mobile={mobile} sidebarWidth={sidebarWidth} />
}

function BarBody({ np, canControl, mobile, sidebarWidth }: { np: NowPlaying; canControl: boolean; mobile: boolean; sidebarWidth?: string }) {
  const track = np.track
  const playing = np.status === 'playing'
  const duration = track?.duration_ms ?? 0
  const live = progressNow(np, useElapsedSince(np, playing, 1000))
  const percent = duration > 0 ? Math.min(100, (live / duration) * 100) : 0
  const skip = usePlayerCommand<'next' | 'previous'>({ request: (direction) => ({ path: '/playback/skip', body: { direction } }) })
  const busy = usePlayerBusy()
  const play = usePlayerCommand({ request: () => ({ path: '/playback/play', body: {} }) })
  const pause = usePlayerCommand({ request: () => ({ path: '/playback/pause', body: {} }) })
  const button = 'size-10 rounded-full pointer-coarse:size-11'

  return (
    <section
      aria-label="Mini player"
      className={cn('fixed right-0 z-30 border-t border-default bg-sidebar/95 shadow-bar backdrop-blur-xl backdrop-saturate-150', mobile && 'left-0')}
      style={{
        height: HEIGHT,
        bottom: mobile ? 'calc(var(--tabbar-height) + env(safe-area-inset-bottom))' : 0,
        ...(mobile ? {} : { left: sidebarWidth }),
      }}
    >
      <div
        role="progressbar"
        aria-label="Track progress"
        aria-valuemin={0}
        aria-valuemax={Math.max(duration, 1)}
        aria-valuenow={Math.min(live, Math.max(duration, 1))}
        className="absolute inset-x-0 top-px h-[3px] bg-elevated-hover"
      >
        <div className="h-full bg-accent-solid" style={{ width: `${percent}%` }} />
      </div>
      <div className="mx-auto flex h-full max-w-[1100px] items-center gap-2 px-4 pt-1 sm:px-6 lg:px-10">
        <Link to="/" className="flex min-w-0 flex-1 items-center gap-3 rounded-md py-1 outline-none focus-visible:ring-[3px] focus-visible:ring-accent/25">
          <Artwork src={track?.album?.image_url} alt="" className="size-11 shrink-0 rounded-sm" iconClassName="size-1/2" />
          <span className="min-w-0 flex-1">
            <span className="sr-only">Open Now playing: </span>
            <span className="block truncate text-[14px] leading-5 font-medium text-primary">{track?.name ?? 'Unknown track'}</span>
            <span className="block truncate text-meta font-normal text-muted">{track?.artist_names}</span>
          </span>
        </Link>
        {canControl && (
          <div className="flex shrink-0 items-center">
            <Button variant="ghost" size="icon" aria-label="Previous track" disabled={busy || disallowed(np, 'skipping_prev')} onClick={() => skip.mutate('previous')} className={button}>
              <SkipBack aria-hidden="true" />
            </Button>
            <Button variant="primary" aria-label={playing ? 'Pause' : 'Play'} disabled={busy || disallowed(np, playing ? 'pausing' : 'resuming')} onClick={() => (playing ? pause.mutate() : play.mutate())} className={cn(button, 'p-0')}>
              {playing ? <Pause aria-hidden="true" /> : <Play aria-hidden="true" />}
            </Button>
            <Button variant="ghost" size="icon" aria-label="Next track" disabled={busy || disallowed(np, 'skipping_next')} onClick={() => skip.mutate('next')} className={button}>
              <SkipForward aria-hidden="true" />
            </Button>
          </div>
        )}
      </div>
    </section>
  )
}
