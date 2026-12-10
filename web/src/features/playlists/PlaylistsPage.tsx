import * as React from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useInfiniteQuery } from '@tanstack/react-query'
import { ListMusic, Plus } from 'lucide-react'
import { PageContainer, PageHeader } from '@/components/shell/PageHeader'
import { Button } from '@/components/ui/button'
import { EmptyState, ErrorState, Skeleton, Spinner } from '@/components/ui/feedback'
import { TrackList, TrackRow } from '@/features/playback/TrackRow'
import { playlistsInfiniteQuery } from '@/lib/api/queries'
import { can, useSession } from '@/lib/session'
import { spotifyHint } from '@/lib/spotify'
import { NewPlaylistDialog } from './NewPlaylistDialog'

export function PlaylistsPage() {
  const { data: session } = useSession()
  const navigate = useNavigate()
  const canRead = can(session, 'library.read')
  const canWrite = can(session, 'library.write')
  const [creating, setCreating] = React.useState(false)
  const q = useInfiniteQuery({ ...playlistsInfiniteQuery, enabled: canRead })
  const items = q.data?.pages.flatMap((p) => p.items) ?? []
  const total = q.data?.pages[0]?.total

  const newButton = canWrite && (
    <Button variant="primary" onClick={() => setCreating(true)}>
      <Plus aria-hidden="true" /> New playlist
    </Button>
  )
  return (
    <PageContainer>
      <PageHeader title="Playlists" icon={ListMusic} description={total !== undefined ? `${total} ${total === 1 ? 'playlist' : 'playlists'} in your Spotify library.` : 'The playlists of your Spotify account.'} actions={items.length > 0 ? newButton : undefined} />
      <div className="flex flex-col gap-6 pb-10">
        {!canRead && <EmptyState icon={ListMusic} title="You cannot see playlists" description="Your account lacks the library.read permission." />}
        {canRead && q.isPending && (
          <div className="flex flex-col gap-2" aria-busy="true">
            {Array.from({ length: 6 }, (_, i) => (
              <Skeleton key={i} className="h-[60px] rounded-lg" />
            ))}
          </div>
        )}
        {q.isError && (
          <div>
            <ErrorState title="Could not load playlists" error={q.error} onRetry={() => void q.refetch()} />
            {spotifyHint(q.error) && <p className="pb-6 text-center text-[13px] text-muted">{spotifyHint(q.error)}</p>}
          </div>
        )}
        {q.data && items.length === 0 && <EmptyState icon={ListMusic} title="No playlists yet" description="Create a playlist and it is added to your Spotify account." action={newButton || undefined} />}
        {items.length > 0 && (
          <TrackList label="Playlists">
            {items.map((p) => (
              <TrackRow
                key={p.id}
                image={p.image_url}
                imageAlt={p.name}
                title={p.name}
                subtitle={[p.owner && `by ${p.owner}`, p.public === false && 'Private', p.collaborative && 'Collaborative'].filter(Boolean).join(' · ')}
                meta={p.total !== undefined ? `${p.total} ${p.total === 1 ? 'track' : 'tracks'}` : undefined}
                onOpen={() => void navigate({ to: '/playlists/$id', params: { id: p.id } })}
                openLabel={`Open playlist ${p.name}`}
              />
            ))}
          </TrackList>
        )}
        {q.hasNextPage && (
          <div className="flex justify-center">
            <Button onClick={() => void q.fetchNextPage()} disabled={q.isFetchingNextPage}>
              {q.isFetchingNextPage && <Spinner label="Loading more playlists" />}
              {q.isFetchingNextPage ? 'Loading' : 'Load more'}
            </Button>
          </div>
        )}
      </div>
      <NewPlaylistDialog open={creating} onOpenChange={setCreating} />
    </PageContainer>
  )
}
