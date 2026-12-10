import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { History } from 'lucide-react'
import { ErrorState, Skeleton } from '@/components/ui/feedback'
import { recentPlaysQuery } from '@/lib/api/queries'
import { formatClock, relativeTime } from '@/lib/format'
import { TrackList, TrackRow } from './TrackRow'

/** RecentPlays: the last few recorded plays, newest first. */
export function RecentPlays() {
  const q = useQuery(recentPlaysQuery(10))
  return (
    <section aria-labelledby="recent-heading">
      <div className="mb-3 flex items-end justify-between gap-4">
        <h2 id="recent-heading" className="text-section text-primary">
          Recently played
        </h2>
        <Link to="/history" className="inline-flex min-h-6 items-center gap-1 rounded-sm text-meta text-accent-fg hover:underline">
          <History className="size-3.5" strokeWidth={1.75} aria-hidden="true" /> All history
        </Link>
      </div>
      {q.isPending && (
        <div className="flex flex-col gap-2" aria-busy="true">
          <Skeleton className="h-[60px] rounded-lg" />
          <Skeleton className="h-[60px] rounded-lg" />
        </div>
      )}
      {q.isError && <ErrorState title="Could not load recent plays" error={q.error} onRetry={() => void q.refetch()} className="py-8" />}
      {q.data && q.data.items.length === 0 && <p className="rounded-lg border border-dashed border-default px-4 py-6 text-center text-[13px] text-muted">Nothing has been recorded yet.</p>}
      {q.data && q.data.items.length > 0 && (
        <TrackList label="Recently played">
          {q.data.items.map((p) => (
            <TrackRow
              key={p.id}
              image={p.track.album?.image_url_small ?? p.track.album?.image_url}
              imageAlt={p.track.album?.name ?? ''}
              title={p.track.name}
              subtitle={p.track.artist_names}
              meta={p.open ? 'Playing now' : <>{formatClock(p.listened_ms)} · {relativeTime(p.started_at)}</>}
            />
          ))}
        </TrackList>
      )}
    </section>
  )
}
