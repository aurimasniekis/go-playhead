import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { Disc3, EyeOff, Moon, WifiOff } from 'lucide-react'
import { PageContainer, PageHeader } from '@/components/shell/PageHeader'
import { Button } from '@/components/ui/button'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { ApiError } from '@/lib/api/client'
import { playbackQuery, spotifyQuery, trackerQuery } from '@/lib/api/queries'
import { can, useSession } from '@/lib/session'
import { spotifyHint } from '@/lib/spotify'
import { DevicePicker } from './DevicePicker'
import { Player } from './Player'
import { RecentPlays } from './RecentPlays'
import { UpNext } from './UpNext'

const settingsLink = (
  <Button asChild variant="primary">
    <Link to="/settings/spotify">Open Spotify settings</Link>
  </Button>
)

function NotConnected() {
  return (
    <EmptyState
      icon={Disc3}
      title="Spotify is not connected yet"
      description="Connect your Spotify account in settings and what you are playing will show up here."
      action={settingsLink}
    />
  )
}

/** NowPlayingPage: what is playing, with controls, the queue and the latest plays. */
export function NowPlayingPage() {
  const { data: session } = useSession()
  const canRead = can(session, 'playback.read')
  const canControl = can(session, 'playback.control')
  const canHistory = can(session, 'history.read')
  const q = useQuery({ ...playbackQuery, enabled: canRead })
  const np = q.data

  let body: React.ReactNode = null
  if (!canRead) {
    body = <EmptyState icon={EyeOff} title="You cannot see playback" description="Your account lacks the playback.read permission. Ask an administrator to grant it." />
  } else if (q.isPending) {
    body = (
      <div className="grid gap-6 md:grid-cols-[20rem_1fr]" aria-busy="true">
        <Skeleton className="aspect-square w-full max-w-[22rem] rounded-lg" />
        <div className="flex flex-col gap-3">
          <Skeleton className="h-8 w-2/3" />
          <Skeleton className="h-5 w-1/3" />
          <Skeleton className="h-6 w-full" />
        </div>
      </div>
    )
  } else if (q.isError) {
    body =
      q.error instanceof ApiError && q.error.code === 'spotify_not_connected' ? (
        <NotConnected />
      ) : (
        <div>
          <ErrorState title="Could not load playback" error={q.error} onRetry={() => void q.refetch()} />
          {spotifyHint(q.error) && <p className="pb-6 text-center text-[13px] text-muted">{spotifyHint(q.error)}</p>}
        </div>
      )
  } else if (np) {
    switch (np.status) {
      case 'playing':
      case 'paused':
        body = (
          <div className="flex flex-col gap-10">
            <p className="sr-only" role="status">
              {np.status === 'playing' ? 'Now playing' : 'Paused'}: {np.track?.name}
              {np.track?.artist_names ? `, ${np.track.artist_names}` : ''}
            </p>
            <Player np={np} canControl={canControl} />
            <UpNext />
          </div>
        )
        break
      case 'idle':
        body = (
          <div className="flex flex-col gap-8">
            <EmptyState
              icon={Moon}
              title="Nothing is playing"
              description={canControl ? 'Start playback in any Spotify app, or move it to a device below.' : 'Start playback in any Spotify app and it shows up here.'}
              className="pb-4"
            />
            {canControl && (
              <div className="mx-auto w-full max-w-sm">
                <DevicePicker />
              </div>
            )}
          </div>
        )
        break
      case 'private':
        body = <EmptyState icon={EyeOff} title="A private session is not recorded" description="Spotify is in a private session, so PlayHead does not see or record what plays. End the private session in Spotify to resume." />
        break
      case 'disconnected':
        body = <Disconnected />
        break
      default:
        body = <EmptyState icon={Disc3} title="Waiting for the first update" description="PlayHead has not asked Spotify yet. This usually takes a few seconds." />
    }
  }

  const connected = !!np && np.status !== 'disconnected' && np.status !== 'unknown'
  return (
    <PageContainer>
      <PageHeader title="Now playing" icon={Disc3} className="mobile-shell:short-landscape:py-2 mobile-shell:short-landscape:[&_h1]:opacity-0" />
      <div className="flex flex-col gap-12 pb-10">
        <div>{body}</div>
        {canHistory && connected && <RecentPlays />}
      </div>
    </PageContainer>
  )
}

/** Disconnected: the tracker cannot ask Spotify. Say why when it is known. */
function Disconnected() {
  const { data: session } = useSession()
  const tracker = useQuery(trackerQuery)
  const canSettings = can(session, 'settings.read')
  const spotify = useQuery({ ...spotifyQuery, enabled: canSettings })
  const status = spotify.data?.status
  if (status === 'not_configured' || status === 'disconnected') return <NotConnected />
  const problem = tracker.data?.problem || tracker.data?.last_error
  return (
    <EmptyState
      icon={WifiOff}
      title="PlayHead cannot reach Spotify"
      description={
        <>
          {tracker.isPending ? 'Checking what went wrong.' : (problem ?? 'The tracker is not asking Spotify right now.')}
          {status === 'reauth_required' && ' Spotify needs you to connect again.'}
        </>
      }
      action={canSettings ? settingsLink : undefined}
    />
  )
}
