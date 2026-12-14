import { createFileRoute } from '@tanstack/react-router'
import { StatsPage } from '@/features/stats/StatsPage'
import { parsePeriod, type Period } from '@/lib/stats'

interface StatsSearch {
  period?: Period | undefined
  /** Count short listens too (`?all=1`). */
  all?: boolean | undefined
}

/** The chosen period lives in the address (`?period=90d`), so a view can be shared and survives a reload. */
export const Route = createFileRoute('/_app/stats')({
  validateSearch: (s: Record<string, unknown>): StatsSearch => ({ period: parsePeriod(s.period), all: s.all === true || s.all === 1 || s.all === '1' || s.all === 'true' ? true : undefined }),
  component: Stats,
})

function Stats() {
  const { period, all } = Route.useSearch()
  return <StatsPage period={period} all={all} />
}
