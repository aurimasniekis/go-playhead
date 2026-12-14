import * as React from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { BarChart3 } from 'lucide-react'
import { PageContainer, PageHeader } from '@/components/shell/PageHeader'
import { EmptyState } from '@/components/ui/feedback'
import { NativeSelect } from '@/components/ui/input'
import { Segmented } from '@/components/ui/segmented'
import { statsHeatmapQuery, statsStreaksQuery, statsSummaryQuery, statsTimelineQuery, type TopBy } from '@/lib/api/queries'
import type { StatsStreaks, StatsSummary } from '@/lib/api/types'
import { formatDate } from '@/lib/format'
import { can, useSession } from '@/lib/session'
import { DEFAULT_PERIOD, formatCount, formatHoursMinutes, formatPercent, parsePeriod, PERIODS, plural, type Period } from '@/lib/stats'
import { ShowAllPlays } from '@/components/ShowAllPlays'
import { Heatmap } from './Heatmap'
import { Discovery, ShareBars, TopList } from './Lists'
import { Panel, QueryView } from './Parts'
import { TimelineChart } from './TimelineChart'

export function StatsPage({ period: given, all = false }: { period: Period | undefined; all?: boolean | undefined }) {
  const { data: session } = useSession()
  const navigate = useNavigate()
  const period = parsePeriod(given) ?? DEFAULT_PERIOD
  const canRead = can(session, 'history.read')
  const summary = useQuery({ ...statsSummaryQuery(period, all), enabled: canRead })
  const tz = summary.data?.range.timezone

  return (
    <PageContainer>
      <PageHeader
        title="Statistics"
        icon={BarChart3}
        description="What and when you listen to."
        actions={
          canRead && (
            <NativeSelect aria-label="Period" value={period} onChange={(e) => void navigate({ to: '/stats', search: { period: parsePeriod(e.target.value), all: all || undefined }, replace: true })} className="w-40">
              {PERIODS.map((p) => (
                <option key={p.value} value={p.value}>
                  {p.label}
                </option>
              ))}
            </NativeSelect>
          )
        }
      />
      {!canRead ? (
        <EmptyState icon={BarChart3} title="You cannot see the statistics" description="Your account lacks the history.read permission." />
      ) : (
        <Content period={period} all={all} summary={summary} tz={tz} />
      )}
    </PageContainer>
  )
}

function Content({ period, all, summary, tz }: { period: Period; all: boolean; summary: ReturnType<typeof useQuery<StatsSummary>>; tz: string | undefined }) {
  const navigate = useNavigate()
  const [by, setBy] = React.useState<TopBy>('plays')
  const timeline = useQuery(statsTimelineQuery(period, all))
  const heatmap = useQuery(statsHeatmapQuery(period, all))
  const streaks = useQuery(statsStreaksQuery(period, all))
  return (
    <div className="flex flex-col gap-8 pb-10">
      <div className="-mt-3 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        {tz ? <p className="text-meta font-normal text-muted">Days, weeks and hours use the {tz} time zone.</p> : <span />}
        <ShowAllPlays
          checked={all}
          onCheckedChange={(v) => void navigate({ to: '/stats', search: { period: parsePeriod(period), all: v || undefined }, replace: true })}
          hint="Off: plays listened to for less than the minimum share of the track are left out of every figure."
        />
      </div>

      <section aria-label="Totals">
        <QueryView query={summary} title="the totals" height="h-40">
          {(s) => <Tiles s={s} />}
        </QueryView>
      </section>

      <Panel title="Listening over time" description="Listening time in each step of the period.">
        <QueryView query={timeline} title="the timeline" height="h-64">
          {(d) => <TimelineChart data={d} />}
        </QueryView>
      </Panel>

      <section aria-label="Streaks">
        <QueryView query={streaks} title="the streaks" height="h-24">
          {(s) => <StreakTiles s={s} />}
        </QueryView>
      </section>

      <Panel
        title="Top music"
        description="The ten most played in this period."
        actions={
          <Segmented
            label="Rank by"
            size="sm"
            value={by}
            onValueChange={setBy}
            options={[
              { value: 'plays', label: 'By plays' },
              { value: 'time', label: 'By time' },
            ]}
          />
        }
      >
        <div className="grid gap-6 lg:grid-cols-3">
          <TopList period={period} all={all} kind="tracks" by={by} />
          <TopList period={period} all={all} kind="artists" by={by} />
          <TopList period={period} all={all} kind="albums" by={by} />
        </div>
      </Panel>

      <Panel title="When you listen" description="Listening time by weekday and hour of the day.">
        <QueryView query={heatmap} title="the weekly pattern" height="h-56">
          {(d) => <Heatmap data={d} />}
        </QueryView>
      </Panel>

      <Panel title="Where you listen" description="Share of the listening time.">
        <div className="grid gap-8 md:grid-cols-2">
          <ShareBars period={period} all={all} by="device" title="Devices" />
          <ShareBars period={period} all={all} by="context_type" title="Played from" />
        </div>
      </Panel>

      <Panel title="New this period" description="Artists and tracks you heard for the first time, with their plays so far.">
        <Discovery period={period} all={all} />
      </Panel>
    </div>
  )
}

function Tile({ label, value, hint }: { label: string; value: React.ReactNode; hint?: React.ReactNode }) {
  return (
    <div className="min-w-0 rounded-lg border border-subtle bg-surface px-4 py-3">
      <dt className="text-meta text-muted">{label}</dt>
      <dd className="mt-1 text-title break-words text-primary tabular">{value}</dd>
      {hint && <dd className="mt-0.5 text-meta font-normal break-words text-muted">{hint}</dd>}
    </div>
  )
}

function Tiles({ s }: { s: StatsSummary }) {
  return (
    <dl className="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-5">
      <Tile label="Listening time" value={formatHoursMinutes(s.listened_ms)} />
      <Tile label="Plays" value={formatCount(s.plays)} />
      <Tile label="Tracks" value={formatCount(s.tracks)} hint="different" />
      <Tile label="Artists" value={formatCount(s.artists)} hint="different" />
      <Tile label="Albums" value={formatCount(s.albums)} hint="different" />
      <Tile label="Skip rate" value={formatPercent(s.skip_rate)} hint={`${formatCount(s.skipped)} of ${formatCount(s.started)} started`} />
      <Tile label="Active days" value={formatCount(s.active_days)} />
      <Tile label="Daily average" value={formatHoursMinutes(s.daily_average_ms)} />
      <Tile label="New tracks" value={formatCount(s.new_tracks)} hint="first heard" />
      <Tile label="New artists" value={formatCount(s.new_artists)} hint="first heard" />
    </dl>
  )
}

function StreakTiles({ s }: { s: StatsStreaks }) {
  const longest = s.longest_start && s.longest_end ? `${formatDate(s.longest_start)} to ${formatDate(s.longest_end)}` : undefined
  return (
    <dl className="grid gap-2 sm:grid-cols-3">
      <Tile label="Current streak" value={plural(s.current_days, 'day')} hint="days in a row" />
      <Tile label="Longest streak" value={plural(s.longest_days, 'day')} hint={longest} />
      <Tile
        label="Busiest day"
        value={s.busiest_day ? formatDate(s.busiest_day.date) : 'None yet'}
        hint={s.busiest_day ? `${formatHoursMinutes(s.busiest_day.listened_ms)} · ${plural(s.busiest_day.plays, 'play')}` : undefined}
      />
    </dl>
  )
}
