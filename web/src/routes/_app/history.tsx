import { createFileRoute } from '@tanstack/react-router'
import { HistoryPage } from '@/features/history/HistoryPage'
import type { HistoryScope } from '@/features/history/HistoryPage'

const id = (v: unknown) => (typeof v === 'string' && v !== '' ? v : undefined)

/** Statistics link here with `?track_id=`, `?artist_id=` or `?album_id=` to show the plays of one of them. */
export const Route = createFileRoute('/_app/history')({
  validateSearch: (s: Record<string, unknown>): HistoryScope => ({ track_id: id(s.track_id), artist_id: id(s.artist_id), album_id: id(s.album_id) }),
  component: History,
})

function History() {
  return <HistoryPage scope={Route.useSearch()} />
}
