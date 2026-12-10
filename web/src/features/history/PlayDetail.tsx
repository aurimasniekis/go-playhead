import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ErrorState, Skeleton } from '@/components/ui/feedback'
import { Sheet, SheetContent } from '@/components/ui/sheet'
import { Artwork } from '@/features/playback/Artwork'
import { api } from '@/lib/api/client'
import { playQuery, qk } from '@/lib/api/queries'
import type { Play } from '@/lib/api/types'
import { formatClock, formatDateTime, formatListened } from '@/lib/format'
import { usePlayHeadMutation } from '@/lib/mutation'
import { can, useSession } from '@/lib/session'
import { PlayBadges } from './PlayBadges'

/** Reasons Spotify gives for a play starting or ending, in plain words. */
const REASONS: Record<string, string> = {
  trackdone: 'The track finished',
  fwdbtn: 'Skipped forward',
  backbtn: 'Went back',
  clickrow: 'Picked from a list',
  playbtn: 'Pressed play',
  appload: 'The app started',
  endplay: 'Playback ended',
  logout: 'Signed out',
  remote: 'Started from another device',
  unknown: 'Unknown',
}
const reason = (r: string | undefined) => (r ? (REASONS[r.toLowerCase()] ?? r.replace(/_/g, ' ')) : undefined)

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex items-baseline justify-between gap-4 py-2.5">
      <dt className="shrink-0 text-meta text-muted">{label}</dt>
      <dd className="min-w-0 text-right text-[13px] break-words text-primary">{children}</dd>
    </div>
  )
}

/** PlayDetail is the sheet that opens a recorded play: where it played, how it started and ended, and Delete. */
export function PlayDetail({ id, onClose }: { id: string | undefined; onClose: () => void }) {
  const { data: session } = useSession()
  const q = useQuery(playQuery(id))
  const [confirm, setConfirm] = React.useState(false)
  const remove = usePlayHeadMutation({
    mutationFn: (p: Play) => api(`/plays/${encodeURIComponent(p.id)}`, { method: 'DELETE', ifMatch: `"r${p.revision}"` }),
    invalidate: [qk.plays, qk.stats],
    success: 'Play deleted.',
    onSuccess: onClose,
  })
  const p = q.data
  // An open play is still being recorded and cannot be deleted.
  const canDelete = !!p && !p.open && can(session, 'history.write')
  return (
    <>
      <Sheet open={!!id} onOpenChange={(o) => !o && onClose()}>
        <SheetContent
          title={p?.track.name ?? 'Play'}
          description={p?.track.artist_names}
          width={440}
          footer={
            canDelete ? (
              <Button variant="danger" onClick={() => setConfirm(true)}>
                <Trash2 aria-hidden="true" /> Delete play
              </Button>
            ) : undefined
          }
        >
          {q.isPending && q.fetchStatus !== 'idle' && (
            <div className="flex flex-col gap-3" aria-busy="true">
              <Skeleton className="aspect-square w-40" />
              <Skeleton className="h-24" />
            </div>
          )}
          {q.isError && <ErrorState title="Could not load this play" error={q.error} onRetry={() => void q.refetch()} className="py-8" />}
          {p && (
            <div className="flex flex-col gap-4">
              <div className="flex items-center gap-4">
                <Artwork src={p.track.album?.image_url} alt={p.track.album ? `Cover of ${p.track.album.name}` : 'Album cover'} className="size-24 rounded-md" />
                <div className="min-w-0 text-[13px] leading-5">
                  {p.track.album && <p className="break-words text-secondary">{p.track.album.name}</p>}
                  <p className="text-muted">{formatClock(p.duration_ms)} long</p>
                  <div className="mt-1.5 flex flex-wrap gap-1">
                    <PlayBadges p={p} />
                    {p.completed && !p.skipped && <span className="sr-only">Played to the end</span>}
                  </div>
                </div>
              </div>
              <dl className="divide-y divide-subtle border-y border-subtle">
                <Row label="Started">{formatDateTime(p.started_at)}</Row>
                <Row label="Ended">{p.open ? 'Still playing' : p.ended_at ? formatDateTime(p.ended_at) : '—'}</Row>
                <Row label="Listened">{formatListened(p.listened_ms)}</Row>
                <Row label="Device">{p.device ? `${p.device.name} (${p.device.type.toLowerCase()})` : 'Unknown'}</Row>
                <Row label="Played from">{p.context ? `${p.context.type}${p.context.name ? `: ${p.context.name}` : ''}` : 'No context'}</Row>
                <Row label="Started by">{reason(p.reason_start) ?? 'Unknown'}</Row>
                <Row label="Ended by">{p.open ? '—' : (reason(p.end_reason) ?? 'Unknown')}</Row>
                <Row label="Pauses">{p.pauses}</Row>
                <Row label="Seeks">{p.seeks}</Row>
                {p.shuffle !== undefined && <Row label="Shuffle">{p.shuffle ? 'On' : 'Off'}</Row>}
                {p.repeat_mode && <Row label="Repeat">{p.repeat_mode}</Row>}
                <Row label="Recorded from">{p.sources.length ? p.sources.join(', ') : p.source}</Row>
              </dl>
            </div>
          )}
        </SheetContent>
      </Sheet>
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title="Delete this play?"
        description={p ? `“${p.track.name}” is removed from your history and statistics. This cannot be undone.` : undefined}
        confirmLabel="Delete play"
        tone="danger"
        onConfirm={() => (p ? remove.mutateAsync(p) : undefined)}
      />
    </>
  )
}
