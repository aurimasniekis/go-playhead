import * as React from 'react'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { ListMusic, Play, Trash2 } from 'lucide-react'
import { PageContainer, PageHeader } from '@/components/shell/PageHeader'
import { Button, IconButton } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState, ErrorState, Skeleton, Spinner } from '@/components/ui/feedback'
import { usePlay } from '@/features/playback/commands'
import { Artwork } from '@/features/playback/Artwork'
import { TrackList, TrackRow } from '@/features/playback/TrackRow'
import { api } from '@/lib/api/client'
import { playlistItemsInfiniteQuery, playlistQuery, qk } from '@/lib/api/queries'
import type { PlaylistEntry } from '@/lib/api/types'
import { formatClock, formatDate } from '@/lib/format'
import { usePlayHeadMutation } from '@/lib/mutation'
import { can, useSession } from '@/lib/session'
import { trimToFirstPage } from '@/lib/library-pages'
import { playableUris } from '@/lib/playback'
import { commandError, spotifyHint } from '@/lib/spotify'
import { LibraryFilterBar } from './LibraryFilterBar'
import { useFirstPageOnLeave, useTrackFilter } from './useLibraryFilter'

/**
 * PlaylistPage: one playlist. The filter (words, artist, album; kept in the URL) covers the whole playlist, reading every
 * page while it is set. Unfiltered, playing uses the playlist as the context; filtered, it sends the matching tracks as a
 * list, in order, since a context cannot be narrowed.
 */
export function PlaylistPage({ id }: { id: string }) {
  const { data: session } = useSession()
  const canRead = can(session, 'library.read')
  const canWrite = can(session, 'library.write')
  const canControl = can(session, 'playback.control')
  const qc = useQueryClient()
  const meta = useQuery({ ...playlistQuery(id), enabled: canRead })
  const items = useInfiniteQuery({ ...playlistItemsInfiniteQuery(id), enabled: canRead })
  const entries = React.useMemo(() => items.data?.pages.flatMap((p) => p.items) ?? [], [items.data])
  const total = items.data?.pages[0]?.total ?? meta.data?.total
  const { shown, filtering, read, bar } = useTrackFilter(items, entries, total)
  useFirstPageOnLeave(playlistItemsInfiniteQuery(id).queryKey, read.auto)
  const play = usePlay()
  const waiting = play.isPending || read.loading
  const [removing, setRemoving] = React.useState<PlaylistEntry>()
  const remove = usePlayHeadMutation({
    mutationFn: async (uri: string) => {
      const res = await api(`/playlists/${encodeURIComponent(id)}/items/remove`, { method: 'POST', body: { uris: [uri] } })
      // The tracks after the removed one moved up, so every loaded page is out of date. Dropping all but the first page
      // makes the invalidation below read one page, not all of them again (a filter then reads the rest, paced).
      trimToFirstPage(qc, playlistItemsInfiniteQuery(id).queryKey)
      return res
    },
    errorMessage: commandError,
    invalidate: [qk.playlists],
    success: 'Track removed from the playlist.',
  })
  const contextUri = meta.data?.uri ?? `spotify:playlist:${id}`
  const name = meta.data?.name ?? 'Playlist'

  return (
    <PageContainer>
      <PageHeader
        title={name}
        icon={ListMusic}
        back={{ to: '/playlists', label: 'Playlists' }}
        description={[meta.data?.owner && `by ${meta.data.owner}`, total !== undefined && `${total} ${total === 1 ? 'track' : 'tracks'}`].filter(Boolean).join(' · ') || undefined}
        actions={
          canControl && (
            <Button variant="primary" onClick={() => play.mutate(filtering ? { uris: playableUris(shown, 0) } : { context_uri: contextUri })} disabled={waiting || shown.length === 0}>
              <Play aria-hidden="true" /> {filtering ? 'Play filtered tracks' : 'Play playlist'}
            </Button>
          )
        }
      />
      <div className="flex flex-col gap-6 pb-10">
        {!canRead && <EmptyState icon={ListMusic} title="You cannot see playlists" description="Your account lacks the library.read permission." />}
        {meta.data && (meta.data.description || meta.data.image_url) && (
          <div className="flex items-start gap-4">
            <Artwork src={meta.data.image_url} alt={`Cover of ${meta.data.name}`} className="size-24 rounded-md" />
            {meta.data.description && <p className="max-w-prose text-[13px] leading-5 break-words text-secondary">{meta.data.description}</p>}
          </div>
        )}
        {canRead && items.isPending && (
          <div className="flex flex-col gap-2" aria-busy="true">
            {Array.from({ length: 6 }, (_, i) => (
              <Skeleton key={i} className="h-[60px] rounded-lg" />
            ))}
          </div>
        )}
        {items.isError && !items.data && (
          <div>
            <ErrorState title="Could not load this playlist" error={items.error} onRetry={() => void items.refetch()} />
            {spotifyHint(items.error) && <p className="pb-6 text-center text-[13px] text-muted">{spotifyHint(items.error)}</p>}
          </div>
        )}
        {items.data && entries.length === 0 && <EmptyState icon={ListMusic} title="This playlist is empty" description="Add tracks from Search." />}
        {canRead && entries.length > 0 && (
          <LibraryFilterBar label="Filter this playlist" placeholder="Filter by title, artist or album" {...bar} note={read.capped ? 'Only the first part of a very large playlist is searched.' : undefined} />
        )}
        {read.failed && (
          <div className="flex items-center justify-between gap-3 text-[13px] text-secondary">
            <span>Could not read the rest of this playlist.</span>
            <Button size="sm" onClick={read.retry}>
              Try again
            </Button>
          </div>
        )}
        {filtering && shown.length === 0 && !read.loading && !read.failed && (
          <EmptyState icon={ListMusic} title="No tracks match" description="Try fewer words, or clear the filters." action={<Button onClick={bar.onClear}>Clear filters</Button>} />
        )}
        {shown.length > 0 && (
          <TrackList label={`Tracks in ${name}`}>
            {shown.map((t, i) => (
              <TrackRow
                key={`${t.uri}-${i}`}
                image={t.image_url}
                imageAlt={t.album?.name ?? ''}
                title={t.name}
                subtitle={[t.artist_names, t.album?.name].filter(Boolean).join(' · ')}
                // A phone narrower than 360 px has no room for the time and the date beside the buttons: the title and artist come first.
                metaClassName="max-[359px]:hidden"
                meta={
                  <>
                    <span className="block">{formatClock(t.duration_ms)}</span>
                    {t.added_at && <span className="block max-[439px]:hidden">Added {formatDate(t.added_at)}</span>}
                  </>
                }
                actions={
                  <>
                    {canControl && t.kind !== 'local' && (
                      <IconButton label={`Play ${t.name} from this playlist`} icon={<Play />} tooltipSide="left" disabled={waiting} onClick={() => play.mutate(filtering ? { uris: playableUris(shown, i) } : { context_uri: contextUri, offset_uri: t.uri })} />
                    )}
                    {canWrite && <IconButton label={`Remove ${t.name} from this playlist`} icon={<Trash2 />} tooltipSide="left" onClick={() => setRemoving(t)} />}
                  </>
                }
              />
            ))}
          </TrackList>
        )}
        {items.hasNextPage && !filtering && (
          <div className="flex justify-center">
            <Button onClick={() => void items.fetchNextPage()} disabled={items.isFetchingNextPage}>
              {items.isFetchingNextPage && <Spinner label="Loading more tracks" />}
              {items.isFetchingNextPage ? 'Loading' : 'Load more'}
            </Button>
          </div>
        )}
      </div>
      <ConfirmDialog
        open={!!removing}
        onOpenChange={(o) => !o && setRemoving(undefined)}
        title={`Remove “${removing?.name ?? ''}”?`}
        description={`The track is removed from ${name}, every copy of it if it appears more than once. It stays in Spotify and in your history.`}
        confirmLabel="Remove track"
        tone="danger"
        onConfirm={() => (removing ? remove.mutateAsync(removing.uri) : undefined)}
      />
    </PageContainer>
  )
}
