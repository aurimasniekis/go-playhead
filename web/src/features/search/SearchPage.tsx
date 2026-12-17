import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { Bookmark, ListPlus, ListStart, MoreHorizontal, Play, Search as SearchIcon, X } from 'lucide-react'
import { PageContainer, PageHeader } from '@/components/shell/PageHeader'
import { IconButton } from '@/components/ui/button'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { useAddToQueue, usePlay, usePlayerBusy, usePlayNext, useSaveTrack } from '@/features/playback/commands'
import { TrackList, TrackRow } from '@/features/playback/TrackRow'
import { searchQuery } from '@/lib/api/queries'
import { useDebouncedValue } from '@/lib/debounce'
import { formatClock } from '@/lib/format'
import { can, useSession } from '@/lib/session'
import { spotifyHint } from '@/lib/spotify'

export function SearchPage({ initialQuery = '' }: { initialQuery?: string }) {
  const { data: session } = useSession()
  const [text, setText] = React.useState(initialQuery)
  const q = useDebouncedValue(text.trim(), 350)
  const canRead = can(session, 'library.read')
  const canControl = can(session, 'playback.control')
  const canSave = can(session, 'library.write')
  const res = useQuery({ ...searchQuery(q), enabled: canRead && q.length > 0 })
  const play = usePlay()
  const queue = useAddToQueue()
  const playNext = usePlayNext()
  const save = useSaveTrack()
  // Play next clears and refills the queue: no other play or queue command may run meanwhile.
  const busy = usePlayerBusy()
  const inputRef = React.useRef<HTMLInputElement>(null)

  const total = res.data ? res.data.tracks.length + res.data.albums.length + res.data.artists.length + res.data.playlists.length : 0
  const waiting = q !== text.trim() || (res.isFetching && !res.data)

  const playButton = (label: string, target: Parameters<typeof play.mutate>[0]) =>
    canControl && <IconButton label={label} icon={<Play />} onClick={() => play.mutate(target)} disabled={busy} tooltipSide="left" />

  return (
    <PageContainer>
      <PageHeader title="Search" icon={SearchIcon} description="Find tracks, albums, artists and playlists on Spotify." />
      <div className="flex flex-col gap-8 pb-10">
        <form role="search" onSubmit={(e) => e.preventDefault()} className="relative">
          <SearchIcon className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted" strokeWidth={1.75} aria-hidden="true" />
          <Input
            ref={inputRef}
            type="search"
            inputSize="lg"
            aria-label="Search Spotify"
            placeholder="Search for a track, album, artist or playlist"
            value={text}
            onChange={(e) => setText(e.target.value)}
            autoFocus
            className="pr-10 pl-9"
          />
          {text && (
            <IconButton
              label="Clear search"
              icon={<X />}
              size="icon-sm"
              tooltip={false}
              onClick={() => {
                setText('')
                inputRef.current?.focus()
              }}
              className="absolute top-1/2 right-1.5 -translate-y-1/2"
            />
          )}
        </form>

        {!canRead && <EmptyState icon={SearchIcon} title="You cannot search" description="Your account lacks the library.read permission." />}
        {canRead && q === '' && text.trim() === '' && <EmptyState icon={SearchIcon} title="Search Spotify" description="Type a name. Spotify’s filters work too, for example artist:&quot;Nina Simone&quot;." className="py-10" />}
        {canRead && q !== '' && waiting && (
          <div className="flex flex-col gap-2" aria-busy="true">
            <Skeleton className="h-[60px] rounded-lg" />
            <Skeleton className="h-[60px] rounded-lg" />
            <Skeleton className="h-[60px] rounded-lg" />
          </div>
        )}
        {res.isError && !waiting && (
          <div>
            <ErrorState title="Search failed" error={res.error} onRetry={() => void res.refetch()} />
            {spotifyHint(res.error) && <p className="pb-6 text-center text-[13px] text-muted">{spotifyHint(res.error)}</p>}
          </div>
        )}
        {res.data && !waiting && (
          <>
            <p className="sr-only" role="status">
              {total === 0 ? `No results for ${q}` : `${total} results for ${q}`}
            </p>
            {total === 0 && <EmptyState icon={SearchIcon} title={`No results for “${q}”`} description="Check the spelling or try fewer words." className="py-10" />}
            {res.data.tracks.length > 0 && (
              <Section title="Tracks">
                {res.data.tracks.map((t) => (
                  <TrackRow
                    key={t.uri}
                    image={t.image_url}
                    imageAlt={t.album?.name ?? ''}
                    title={t.name}
                    subtitle={[t.artist_names, t.album?.name].filter(Boolean).join(' · ')}
                    meta={formatClock(t.duration_ms)}
                    metaClassName="hidden sm:block"
                    actions={
                      <>
                        {playButton(`Play ${t.name}`, { uris: [t.uri] })}
                        {/* From sm up each action is a button; on a phone they share one menu so the title keeps its room. */}
                        <span className="hidden items-center gap-0.5 sm:flex">
                          {canControl && <IconButton label={`Add ${t.name} to the queue`} icon={<ListPlus />} onClick={() => queue.mutate(t.uri)} disabled={busy} tooltipSide="left" />}
                          {canControl && <IconButton label={`Play ${t.name} next`} icon={<ListStart />} onClick={() => playNext.mutate(t.uri)} disabled={busy} tooltipSide="left" />}
                          {canSave && <IconButton label={`Save ${t.name} to your library`} icon={<Bookmark />} onClick={() => save.mutate(t.uri)} disabled={save.isPending} tooltipSide="left" />}
                        </span>
                        {(canControl || canSave) && (
                          <span className="sm:hidden">
                            <DropdownMenu>
                              <DropdownMenuTrigger asChild>
                                <IconButton label={`More actions for ${t.name}`} icon={<MoreHorizontal />} tooltip={false} />
                              </DropdownMenuTrigger>
                              <DropdownMenuContent align="end">
                                {canControl && (
                                  <DropdownMenuItem disabled={busy} onSelect={() => queue.mutate(t.uri)}>
                                    <ListPlus aria-hidden="true" /> Add to queue
                                  </DropdownMenuItem>
                                )}
                                {canControl && (
                                  <DropdownMenuItem disabled={busy} onSelect={() => playNext.mutate(t.uri)}>
                                    <ListStart aria-hidden="true" /> Play next
                                  </DropdownMenuItem>
                                )}
                                {canSave && (
                                  <DropdownMenuItem disabled={save.isPending} onSelect={() => save.mutate(t.uri)}>
                                    <Bookmark aria-hidden="true" /> Save to your library
                                  </DropdownMenuItem>
                                )}
                              </DropdownMenuContent>
                            </DropdownMenu>
                          </span>
                        )}
                      </>
                    }
                  />
                ))}
              </Section>
            )}
            {res.data.albums.length > 0 && (
              <Section title="Albums">
                {res.data.albums.map((a) => (
                  <TrackRow
                    key={a.uri}
                    image={a.image_url}
                    imageAlt={a.name}
                    title={a.name}
                    subtitle={[a.artist_names, a.release_date?.slice(0, 4)].filter(Boolean).join(' · ')}
                    actions={playButton(`Play album ${a.name}`, { context_uri: a.uri })}
                  />
                ))}
              </Section>
            )}
            {res.data.artists.length > 0 && (
              <Section title="Artists">
                {res.data.artists.map((a) => (
                  <TrackRow key={a.uri} image={a.image_url} imageAlt={a.name} title={a.name} subtitle={a.genres?.slice(0, 3).join(', ')} actions={playButton(`Play ${a.name}`, { context_uri: a.uri })} />
                ))}
              </Section>
            )}
            {res.data.playlists.length > 0 && (
              <Section title="Playlists">
                {res.data.playlists.map((p) => (
                  <TrackRow
                    key={p.uri}
                    image={p.image_url}
                    imageAlt={p.name}
                    title={p.name}
                    subtitle={[p.owner && `by ${p.owner}`, p.total !== undefined && `${p.total} tracks`].filter(Boolean).join(' · ')}
                    actions={playButton(`Play playlist ${p.name}`, { context_uri: p.uri })}
                  />
                ))}
              </Section>
            )}
          </>
        )}
      </div>
    </PageContainer>
  )
}

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  const id = React.useId()
  return (
    <section aria-labelledby={id}>
      <h2 id={id} className="mb-3 text-section text-primary">
        {title}
      </h2>
      <TrackList label={title}>{children}</TrackList>
    </section>
  )
}
