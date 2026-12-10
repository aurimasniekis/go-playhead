import * as React from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
import { Heart, Play } from 'lucide-react'
import { PageContainer, PageHeader } from '@/components/shell/PageHeader'
import { Button, IconButton } from '@/components/ui/button'
import { EmptyState, ErrorState, Skeleton, Spinner } from '@/components/ui/feedback'
import { usePlay } from '@/features/playback/commands'
import { TrackList, TrackRow } from '@/features/playback/TrackRow'
import { likedInfiniteQuery } from '@/lib/api/queries'
import { formatClock, formatDate } from '@/lib/format'
import { playableUrisFrom } from '@/lib/playback'
import { can, useSession } from '@/lib/session'
import { spotifyHint } from '@/lib/spotify'

/**
 * LikedSongsPage: the saved tracks, newest first. Spotify has no context URI for
 * them, so playing sends the loaded tracks as a list (the first 100 playable ones from the chosen one, loading more pages when needed).
 */
export function LikedSongsPage() {
  const { data: session } = useSession()
  const canRead = can(session, 'library.read')
  const canControl = can(session, 'playback.control')
  const q = useInfiniteQuery({ ...likedInfiniteQuery, enabled: canRead })
  const entries = q.data?.pages.flatMap((p) => p.items) ?? []
  const total = q.data?.pages[0]?.total
  const play = usePlay()
  const [starting, setStarting] = React.useState(false)

  // Fetches the pages beyond those on screen that a 100-track list needs, then plays.
  const playFrom = async (i: number) => {
    setStarting(true)
    try {
      const uris = await playableUrisFrom(entries, i, async () => {
        if (!q.hasNextPage) return undefined
        const r = await q.fetchNextPage()
        return r.data?.pages.flatMap((p) => p.items)
      })
      if (uris.length > 0) play.mutate({ uris })
    } finally {
      setStarting(false)
    }
  }
  const busy = play.isPending || starting

  return (
    <PageContainer>
      <PageHeader
        title="Liked songs"
        icon={Heart}
        description={total !== undefined ? `${total} ${total === 1 ? 'track' : 'tracks'} saved in your Spotify library.` : 'The tracks you have saved in Spotify.'}
        actions={
          canControl && (
            <Button variant="primary" onClick={() => void playFrom(0)} disabled={busy || entries.length === 0}>
              <Play aria-hidden="true" /> Play liked songs
            </Button>
          )
        }
      />
      <div className="flex flex-col gap-6 pb-10">
        {!canRead && <EmptyState icon={Heart} title="You cannot see liked songs" description="Your account lacks the library.read permission." />}
        {canRead && q.isPending && (
          <div className="flex flex-col gap-2" aria-busy="true">
            {Array.from({ length: 6 }, (_, i) => (
              <Skeleton key={i} className="h-[60px] rounded-lg" />
            ))}
          </div>
        )}
        {q.isError && (
          <div>
            <ErrorState title="Could not load liked songs" error={q.error} onRetry={() => void q.refetch()} />
            {spotifyHint(q.error) && <p className="pb-6 text-center text-[13px] text-muted">{spotifyHint(q.error)}</p>}
          </div>
        )}
        {q.data && entries.length === 0 && <EmptyState icon={Heart} title="No liked songs yet" description="Save a track from Search or in any Spotify app and it shows up here." />}
        {entries.length > 0 && (
          <TrackList label="Liked songs">
            {entries.map((t, i) => (
              <TrackRow
                key={`${t.uri}-${i}`}
                image={t.image_url}
                imageAlt={t.album?.name ?? ''}
                title={t.name}
                subtitle={[t.artist_names, t.album?.name].filter(Boolean).join(' · ')}
                meta={
                  <>
                    <span className="block">{formatClock(t.duration_ms)}</span>
                    {t.added_at && <span className="block">Liked {formatDate(t.added_at)}</span>}
                  </>
                }
                actions={
                  canControl &&
                  t.kind !== 'local' && <IconButton label={`Play ${t.name} from liked songs`} icon={<Play />} tooltipSide="left" disabled={busy} onClick={() => void playFrom(i)} />
                }
              />
            ))}
          </TrackList>
        )}
        {q.hasNextPage && (
          <div className="flex justify-center">
            <Button onClick={() => void q.fetchNextPage()} disabled={q.isFetchingNextPage}>
              {q.isFetchingNextPage && <Spinner label="Loading more tracks" />}
              {q.isFetchingNextPage ? 'Loading' : 'Load more'}
            </Button>
          </div>
        )}
      </div>
    </PageContainer>
  )
}
