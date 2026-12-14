import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { Music } from 'lucide-react'
import { EmptyState } from '@/components/ui/feedback'
import { Artwork } from '@/features/playback/Artwork'
import { statsBreakdownQuery, statsDiscoveryQuery, statsTopQuery, type TopBy, type TopKind } from '@/lib/api/queries'
import type { StatsDiscovered, StatsPart, StatsTopItem } from '@/lib/api/types'
import { formatDate } from '@/lib/format'
import { formatHoursMinutes, formatPercent, plural, type Period } from '@/lib/stats'
import { Bar, Muted, QueryView } from './Parts'

const KIND_TITLE: Record<TopKind, string> = { tracks: 'Top tracks', artists: 'Top artists', albums: 'Top albums' }
const KIND_NOUN: Record<TopKind, string> = { tracks: 'track', artists: 'artist', albums: 'album' }

/** The History page, narrowed to the plays of one track, artist or album. */
function HistoryLink({ kind, id, all, label, className, children }: { kind: TopKind; id: string; all: boolean; label: string; className: string; children: React.ReactNode }) {
  const filter = kind === 'tracks' ? { track_id: id } : kind === 'artists' ? { artist_id: id } : { album_id: id }
  // The History keeps the Statistics' "Show all plays", so both show the same plays.
  const search = all ? { ...filter, all: true } : filter
  return (
    <Link to="/history" search={search} aria-label={label} className={className}>
      {children}
    </Link>
  )
}

const rowClass = 'flex items-center gap-3 px-3 py-2 outline-none transition-colors duration-150 ease-playhead hover:bg-surface-hover focus-visible:bg-surface-hover focus-visible:ring-[3px] focus-visible:ring-accent/25 focus-visible:ring-inset'

export function TopList({ period, all, kind, by }: { period: Period; all: boolean; kind: TopKind; by: TopBy }) {
  const q = useQuery(statsTopQuery(period, kind, by, all))
  return (
    <div className="min-w-0">
      <h3 className="mb-2 px-1 text-micro text-muted">{KIND_TITLE[kind]}</h3>
      <QueryView query={q} title={KIND_TITLE[kind].toLowerCase()} height="h-64">
        {(d) => <TopItems items={d.items} kind={kind} by={by} all={all} />}
      </QueryView>
    </div>
  )
}

function TopItems({ items, kind, by, all }: { items: StatsTopItem[]; kind: TopKind; by: TopBy; all: boolean }) {
  if (items.length === 0) return <div className="rounded-lg border border-subtle bg-surface"><Muted>Nothing played in this period.</Muted></div>
  const value = (i: StatsTopItem) => (by === 'time' ? i.listened_ms : i.plays)
  const max = items.reduce((m, i) => Math.max(m, value(i)), 0)
  return (
    <ol aria-label={KIND_TITLE[kind]} className="divide-y divide-subtle overflow-hidden rounded-lg border border-subtle bg-surface">
      {items.map((i) => (
        <li key={i.id}>
          <HistoryLink kind={kind} id={i.id} all={all} label={`${i.name}${i.subtitle ? `, ${i.subtitle}` : ''}: ${by === 'time' ? formatHoursMinutes(i.listened_ms) : plural(i.plays, 'play')}. Show its plays`} className={rowClass}>
            <span className="w-5 shrink-0 text-right text-meta text-muted tabular">{i.rank}</span>
            <Artwork src={i.image_url} alt="" className="size-10 rounded-sm" iconClassName="size-1/2" />
            <span className="min-w-0 flex-1">
              <span className="flex items-baseline justify-between gap-2">
                <span className="truncate text-[14px] leading-5 font-medium text-primary">{i.name}</span>
                <span className="shrink-0 text-meta text-secondary tabular">{by === 'time' ? formatHoursMinutes(i.listened_ms) : plural(i.plays, 'play')}</span>
              </span>
              {i.subtitle && <span className="block truncate text-meta font-normal text-muted">{i.subtitle}</span>}
              <Bar percent={max > 0 ? (value(i) / max) * 100 : 0} className="mt-1.5" />
            </span>
          </HistoryLink>
        </li>
      ))}
    </ol>
  )
}

/** ShareBars shows how listening splits over devices, contexts and the like. */
export function ShareBars({ period, all, by, title }: { period: Period; all: boolean; by: 'device' | 'context_type'; title: string }) {
  const q = useQuery(statsBreakdownQuery(period, by, all))
  return (
    <div className="min-w-0">
      <h3 className="mb-3 text-micro text-muted">{title}</h3>
      <QueryView query={q} title={title.toLowerCase()} height="h-32">
        {(d) => <Shares items={d.items} label={title} />}
      </QueryView>
    </div>
  )
}

function Shares({ items, label }: { items: StatsPart[]; label: string }) {
  if (items.length === 0) return <Muted>Nothing played in this period.</Muted>
  return (
    <ul aria-label={label} className="flex flex-col gap-3">
      {items.map((p) => (
        <li key={p.key}>
          <div className="flex items-baseline justify-between gap-3 text-[13px] leading-5">
            <span className="min-w-0 truncate text-primary">{p.name || p.key || 'Unknown'}</span>
            <span className="shrink-0 text-meta text-secondary tabular">
              {formatPercent(p.share)} · {formatHoursMinutes(p.listened_ms)}
            </span>
          </div>
          <Bar percent={p.share * 100} className="mt-1 h-1.5" />
        </li>
      ))}
    </ul>
  )
}

export function Discovery({ period, all }: { period: Period; all: boolean }) {
  const q = useQuery(statsDiscoveryQuery(period, all))
  return (
    <QueryView query={q} title="new music" height="h-48">
      {(d) =>
        d.artists.length === 0 && d.tracks.length === 0 ? (
          <EmptyState icon={Music} title="Nothing new in this period" description="Artists and tracks you hear for the first time appear here." className="py-8" />
        ) : (
          <div className="grid gap-6 md:grid-cols-2">
            <Discovered title="New artists" kind="artists" items={d.artists} all={all} />
            <Discovered title="New tracks" kind="tracks" items={d.tracks} all={all} />
          </div>
        )
      }
    </QueryView>
  )
}

function Discovered({ title, kind, items, all }: { title: string; kind: TopKind; items: StatsDiscovered[]; all: boolean }) {
  return (
    <div className="min-w-0">
      <h3 className="mb-2 text-micro text-muted">{title}</h3>
      {items.length === 0 ? (
        <Muted>No new {KIND_NOUN[kind]}s.</Muted>
      ) : (
        <ul aria-label={title} className="-mx-3 flex flex-col">
          {items.map((i) => (
            <li key={i.id}>
              <HistoryLink kind={kind} id={i.id} all={all} label={`${i.name}${i.subtitle ? `, ${i.subtitle}` : ''}, first played ${formatDate(i.first_played_at)}. Show its plays`} className={rowClass}>
                <Artwork src={i.image_url} alt="" className="size-10 rounded-sm" iconClassName="size-1/2" />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[14px] leading-5 font-medium text-primary">{i.name}</span>
                  <span className="block truncate text-meta font-normal text-muted">{[i.subtitle, `first played ${formatDate(i.first_played_at)}`].filter(Boolean).join(' · ')}</span>
                </span>
                <span className="shrink-0 text-meta text-secondary tabular">{plural(i.plays, 'play')}</span>
              </HistoryLink>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
