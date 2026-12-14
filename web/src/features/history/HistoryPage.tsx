import * as React from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { History, Search as SearchIcon, X } from 'lucide-react'
import { PageContainer, PageHeader } from '@/components/shell/PageHeader'
import { Button, IconButton } from '@/components/ui/button'
import { EmptyState, ErrorState, Skeleton, Spinner } from '@/components/ui/feedback'
import { Input, NativeSelect } from '@/components/ui/input'
import { TrackList, TrackRow } from '@/features/playback/TrackRow'
import { playsInfiniteQuery } from '@/lib/api/queries'
import type { PlaySource } from '@/lib/api/types'
import { useDebouncedValue } from '@/lib/debounce'
import { formatListened, formatTime } from '@/lib/format'
import { groupByDay } from '@/lib/playback'
import { can, useSession } from '@/lib/session'
import { ShowAllPlays } from '@/components/ShowAllPlays'
import { PlayBadges } from './PlayBadges'
import { PlayDetail } from './PlayDetail'

const SOURCES: { value: PlaySource | ''; label: string }[] = [
  { value: '', label: 'All sources' },
  { value: 'live', label: 'Live' },
  { value: 'recent', label: 'Recovered' },
  { value: 'import', label: 'Imported' },
]

/** Narrows the history to the plays of one track, artist or album (from the address). */
export interface HistoryScope {
  track_id?: string | undefined
  artist_id?: string | undefined
  album_id?: string | undefined
  /** Also show short listens (`?all=1`). */
  all?: boolean | undefined
}

function scopeText(s: HistoryScope): string | undefined {
  if (s.track_id) return 'one track'
  if (s.artist_id) return 'one artist'
  if (s.album_id) return 'one album'
  return undefined
}

export function HistoryPage({ scope = {} }: { scope?: HistoryScope }) {
  const navigate = useNavigate()
  const { data: session } = useSession()
  const [text, setText] = React.useState('')
  const [source, setSource] = React.useState<PlaySource | ''>('')
  const q = useDebouncedValue(text.trim(), 300)
  const [openId, setOpenId] = React.useState<string>()
  const canRead = can(session, 'history.read')
  const plays = useInfiniteQuery({ ...playsInfiniteQuery({ q, source, track_id: scope.track_id, artist_id: scope.artist_id, album_id: scope.album_id, all: scope.all }), enabled: canRead, placeholderData: (prev) => prev })
  const items = React.useMemo(() => plays.data?.pages.flatMap((p) => p.items) ?? [], [plays.data])
  const groups = React.useMemo(() => groupByDay(items, (p) => p.started_at), [items])
  const scoped = scopeText(scope)
  const filtered = q !== '' || source !== '' || !!scoped
  const all = scope.all === true
  const setAll = (v: boolean) => void navigate({ to: '/history', search: { ...scope, all: v || undefined }, replace: true })

  return (
    <PageContainer>
      <PageHeader title="History" icon={History} description="Everything you have listened to, newest first." />
      <div className="flex flex-col gap-6 pb-10">
        <form role="search" onSubmit={(e) => e.preventDefault()} className="flex flex-col gap-2 sm:flex-row">
          <div className="relative min-w-0 flex-1">
            <SearchIcon className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted" strokeWidth={1.75} aria-hidden="true" />
            <Input type="search" aria-label="Search history" placeholder="Track, artist or album" value={text} onChange={(e) => setText(e.target.value)} className="pr-10 pl-9" />
            {text && (
              <IconButton label="Clear search" icon={<X />} size="icon-sm" tooltip={false} onClick={() => setText('')} className="absolute top-1/2 right-1 -translate-y-1/2" />
            )}
          </div>
          <NativeSelect aria-label="Source" value={source} onChange={(e) => setSource(e.target.value as PlaySource | '')} className="sm:w-48">
            {SOURCES.map((o) => (
              <option key={o.value} value={o.value}>
                {o.label}
              </option>
            ))}
          </NativeSelect>
        </form>

        <ShowAllPlays checked={all} onCheckedChange={setAll} hint="Off: plays listened to for less than the minimum share of the track are left out of the history." />

        {scoped && (
          <div className="flex items-center justify-between gap-3 rounded-lg border border-subtle bg-surface px-3.5 py-2.5 text-[13px]">
            <p className="min-w-0 text-secondary">Showing the plays of {scoped}.</p>
            <Button onClick={() => void navigate({ to: '/history', search: { all: scope.all } })}>Clear filter</Button>
          </div>
        )}

        {!canRead && <EmptyState icon={History} title="You cannot see the history" description="Your account lacks the history.read permission." />}
        {canRead && plays.isPending && (
          <div className="flex flex-col gap-2" aria-busy="true">
            {Array.from({ length: 6 }, (_, i) => (
              <Skeleton key={i} className="h-[60px] rounded-lg" />
            ))}
          </div>
        )}
        {canRead && plays.isError && <ErrorState title="Could not load the history" error={plays.error} onRetry={() => void plays.refetch()} />}
        {plays.data && items.length === 0 && (
          <EmptyState
            icon={History}
            title={filtered ? 'No plays match' : 'Nothing has been recorded yet'}
            description={filtered ? 'Try a different search or source.' : all ? 'Plays appear here as soon as PlayHead sees something playing.' : 'Plays appear here as soon as PlayHead sees something playing. Short listens are hidden; turn on Show all plays to see them.'}
            action={
              filtered ? (
                <Button
                  onClick={() => {
                    setText('')
                    setSource('')
                    if (scoped) void navigate({ to: '/history', search: { all: scope.all } })
                  }}
                >
                  Clear filters
                </Button>
              ) : undefined
            }
          />
        )}
        {groups.map((g) => (
          <section key={g.key} aria-labelledby={`day-${g.key}`}>
            <h2 id={`day-${g.key}`} className="mb-2 px-1 text-micro text-muted">
              {g.label}
            </h2>
            <TrackList label={g.label}>
              {g.items.map((p) => (
                <TrackRow
                  key={p.id}
                  image={p.track.album?.image_url_small ?? p.track.album?.image_url}
                  imageAlt={p.track.album?.name ?? ''}
                  title={p.track.name}
                  subtitle={p.track.artist_names}
                  badges={<PlayBadges p={p} />}
                  className={p.counted ? undefined : 'border-l-2 border-dashed border-strong'}
                  meta={
                    <>
                      <span className="block">{formatTime(p.started_at)}</span>
                      <span className="block">{p.open ? 'so far ' : ''}{formatListened(p.listened_ms)}</span>
                    </>
                  }
                  onOpen={() => setOpenId(p.id)}
                  openLabel={`${p.track.name} by ${p.track.artist_names}, open details`}
                />
              ))}
            </TrackList>
          </section>
        ))}
        {plays.hasNextPage && (
          <div className="flex justify-center">
            <Button onClick={() => void plays.fetchNextPage()} disabled={plays.isFetchingNextPage}>
              {plays.isFetchingNextPage ? <Spinner label="Loading more plays" /> : null}
              {plays.isFetchingNextPage ? 'Loading' : 'Load more'}
            </Button>
          </div>
        )}
        {plays.isFetchNextPageError && <p role="alert" className="text-center text-[13px] text-urgent-fg">Could not load more plays. {plays.error?.message}</p>}
      </div>
      <PlayDetail id={openId} onClose={() => setOpenId(undefined)} />
    </PageContainer>
  )
}

