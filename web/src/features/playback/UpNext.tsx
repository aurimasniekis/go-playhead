import { useQuery } from '@tanstack/react-query'
import { ErrorState, Skeleton } from '@/components/ui/feedback'
import { queueQuery } from '@/lib/api/queries'
import { formatClock } from '@/lib/format'
import { TrackList, TrackRow } from './TrackRow'

const SHOWN = 15

/** UpNext lists what plays after the current track. */
export function UpNext() {
  const q = useQuery(queueQuery)
  const next = q.data?.next ?? []
  return (
    <section aria-labelledby="up-next-heading">
      <h2 id="up-next-heading" className="mb-3 text-section text-primary">
        Next up
      </h2>
      {q.isPending && <Skeleton className="h-[60px] rounded-lg" aria-busy="true" />}
      {q.isError && <ErrorState title="Could not load the queue" error={q.error} onRetry={() => void q.refetch()} className="py-8" />}
      {q.data && next.length === 0 && <p className="rounded-lg border border-dashed border-default px-4 py-6 text-center text-[13px] text-muted">The queue is empty.</p>}
      {next.length > 0 && (
        <>
          <TrackList label="Next up">
            {next.slice(0, SHOWN).map((t, i) => (
              <TrackRow key={`${t.uri}-${i}`} image={t.image_url} imageAlt={t.album?.name ?? ''} title={t.name} subtitle={t.artist_names} meta={formatClock(t.duration_ms)} />
            ))}
          </TrackList>
          {next.length > SHOWN && <p className="mt-2 px-1 text-meta font-normal text-muted">and {next.length - SHOWN} more</p>}
        </>
      )}
    </section>
  )
}
