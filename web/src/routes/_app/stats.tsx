import { createFileRoute } from '@tanstack/react-router'
import { StatsPage } from '@/features/stats/StatsPage'
import { parsePeriod, type Period } from '@/lib/stats'

interface StatsSearch {
  period?: Period | undefined
}

/** The chosen period lives in the address (`?period=90d`), so a view can be shared and survives a reload. */
export const Route = createFileRoute('/_app/stats')({
  validateSearch: (s: Record<string, unknown>): StatsSearch => ({ period: parsePeriod(s.period) }),
  component: Stats,
})

function Stats() {
  return <StatsPage period={Route.useSearch().period} />
}
