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
import { filterPlaylists, MAX_FILTER_ENTRIES, ownerOptions } from '@/lib/library-filter'
import { spotifyHint } from '@/lib/spotify'
import { LibraryFilterBar } from './LibraryFilterBar'
import { useFirstPageOnLeave, useLibrarySearch, useLoadAll } from './useLibraryFilter'
import { NewPlaylistDialog } from './NewPlaylistDialog'

/** PlaylistsPage: the account's playlists. The filter (name or owner, plus an owner select; kept in the URL) covers all of them, reading every page while it is set. */
export function PlaylistsPage() {
  const { data: session } = useSession()
  const navigate = useNavigate()
  const canRead = can(session, 'library.read')
  const canWrite = can(session, 'library.write')
  const [creating, setCreating] = React.useState(false)
  const q = useInfiniteQuery({ ...playlistsInfiniteQuery, enabled: canRead })
  const items = React.useMemo(() => q.data?.pages.flatMap((p) => p.items) ?? [], [q.data])
  const total = q.data?.pages[0]?.total
  const ls = useLibrarySearch()
  const owner = ls.search.owner ?? ''
  const filtering = ls.text.trim() !== '' || owner !== ''
  // The whole-list read starts from the text the URL holds (after the typing pause); until then Play-like actions have nothing to wait for, but the tally says it is still reading.
  const reading = ls.committed.trim() !== '' || owner !== ''
  const r = useLoadAll(q, items.length, reading)
  useFirstPageOnLeave(playlistsInfiniteQuery.queryKey, r.auto)
  const read = { ...r, loading: r.loading || (filtering && !reading && !!q.hasNextPage && items.length < MAX_FILTER_ENTRIES) }
  const shown = React.useMemo(() => filterPlaylists(items, ls.text, owner), [items, ls.text, owner])
  const owners = React.useMemo(() => ownerOptions(items), [items])
  const of = total ?? items.length
  const noun = shown.length === 1 ? 'match' : 'matches'
  const partial = `${shown.length} ${noun} so far${read.paused ? '; Spotify asked to slow down, continuing shortly' : ''}`
  const count = read.capped
      ? `${shown.length} ${shown.length === 1 ? 'match' : 'matches'} in the first ${items.length.toLocaleString('en-GB')} of ${of.toLocaleString('en-GB')} playlists`
      : `${shown.length} of ${of} ${of === 1 ? 'playlist' : 'playlists'}`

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
        {q.isError && !q.data && (
          <div>
            <ErrorState title="Could not load playlists" error={q.error} onRetry={() => void q.refetch()} />
            {spotifyHint(q.error) && <p className="pb-6 text-center text-[13px] text-muted">{spotifyHint(q.error)}</p>}
          </div>
        )}
        {q.data && items.length === 0 && <EmptyState icon={ListMusic} title="No playlists yet" description="Create a playlist and it is added to your Spotify account." action={newButton || undefined} />}
        {items.length > 0 && (
          <LibraryFilterBar
            label="Filter playlists"
            placeholder="Filter by name or owner"
            text={ls.text}
            onText={ls.setText}
            inputRef={ls.inputRef}
            filtering={filtering}
            onClear={ls.clear}
            count={count}
            progress={read.loading ? { loaded: items.length, total: of } : undefined}
            partial={partial}
            note={read.capped ? 'Only the first part of a very large library is searched.' : undefined}
            selects={owners.length > 1 ? [{ label: 'Owner', all: 'All owners', value: owner, options: owners, onChange: (v) => ls.set({ owner: v || undefined }) }] : []}
          />
        )}
        {read.failed && (
          <div className="flex items-center justify-between gap-3 text-[13px] text-secondary">
            <span>Could not read the rest of your playlists.</span>
            <Button size="sm" onClick={read.retry}>
              Try again
            </Button>
          </div>
        )}
        {filtering && shown.length === 0 && !read.loading && !read.failed && items.length > 0 && (
          <EmptyState icon={ListMusic} title="No playlists match" description="Try fewer words, or clear the filters." action={<Button onClick={ls.clear}>Clear filters</Button>} />
        )}
        {shown.length > 0 && (
          <TrackList label="Playlists">
            {shown.map((p) => (
              <TrackRow
                key={p.id}
                image={p.image_url}
                imageAlt=""
                title={p.name}
                subtitle={[p.owner && `by ${p.owner}`, p.public === false && 'Private', p.collaborative && 'Collaborative'].filter(Boolean).join(' · ')}
                meta={p.total !== undefined ? `${p.total} ${p.total === 1 ? 'track' : 'tracks'}` : undefined}
                onOpen={() => void navigate({ to: '/playlists/$id', params: { id: p.id } })}
              />
            ))}
          </TrackList>
        )}
        {q.hasNextPage && !filtering && (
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
