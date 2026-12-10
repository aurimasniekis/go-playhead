import * as React from 'react'
import { BarChart3 } from 'lucide-react'
import { EmptyState } from '@/components/ui/feedback'
import type { StatsTimeline } from '@/lib/api/types'
import { barPercent, bucketLabel, clampIndex, durationAxis, formatCount, formatHoursMinutes, labelIndexes, plural } from '@/lib/stats'
import { cn } from '@/lib/utils'

const UNIT: Record<string, string> = { day: 'day', week: 'week', month: 'month', year: 'year' }

/**
 * TimelineChart draws listening time per bucket as bars from zero. The value of
 * a bar shows on hover, on tap or touch-drag, and when the chart has keyboard
 * focus (arrow keys, Home, End); a hidden table lists every bucket for screen readers.
 */
export function TimelineChart({ data }: { data: StatsTimeline }) {
  const { buckets, bucket } = data
  const n = buckets.length
  const largest = React.useMemo(() => buckets.reduce((m, b) => Math.max(m, b.listened_ms), 0), [buckets])
  const axis = React.useMemo(() => durationAxis(largest), [largest])
  const [active, setActive] = React.useState<number | null>(null)
  const plot = React.useRef<HTMLDivElement>(null)
  const current = active !== null && active < n ? active : null

  if (n === 0 || largest === 0)
    return <EmptyState icon={BarChart3} title="No listening in this period" description="Pick a longer period, or play something and it appears here." className="py-10" />

  const at = (clientX: number) => {
    const r = plot.current?.getBoundingClientRect()
    if (!r || r.width === 0) return
    setActive(clampIndex(Math.floor(((clientX - r.left) / r.width) * n), n))
  }
  const onKeyDown = (e: React.KeyboardEvent) => {
    const from = current ?? n - 1
    const next = e.key === 'ArrowLeft' ? from - 1 : e.key === 'ArrowRight' ? from + 1 : e.key === 'Home' ? 0 : e.key === 'End' ? n - 1 : undefined
    if (next === undefined) return
    e.preventDefault()
    setActive(clampIndex(next, n))
  }
  const sel = current === null ? undefined : buckets[current]
  const unit = UNIT[bucket] ?? 'bucket'
  const gap = n > 60 ? '' : n > 30 ? 'gap-px' : 'gap-0.5'

  return (
    <figure className="flex flex-col gap-3">
      <figcaption className="min-h-10 text-[13px] leading-5" aria-live="polite">
        {sel ? (
          <>
            <span className="font-medium text-primary">{bucketLabel(sel.start, bucket, 'long')}</span>
            <span className="text-secondary">
              {' '}
              · {formatHoursMinutes(sel.listened_ms)} · {plural(sel.plays, 'play')}
            </span>
          </>
        ) : (
          <span className="text-muted">Hover or tap a bar to read it, or focus the chart and use the arrow keys. One bar per {unit}.</span>
        )}
      </figcaption>
      <div className="grid grid-cols-[2.75rem_minmax(0,1fr)] gap-x-2">
        <div aria-hidden="true" className="relative h-44">
          {axis.ticks.map((t) => (
            <span key={t} className="absolute right-0 translate-y-1/2 text-micro text-muted tabular" style={{ bottom: `${barPercent(t, axis.max)}%` }}>
              {t === 0 ? '0' : formatHoursMinutes(t)}
            </span>
          ))}
        </div>
        {/* tabIndex: the chart is one keyboard stop; its bars are read with the arrow keys. */}
        {/* eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions */}
        <div
          ref={plot}
          role="group"
          // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
          tabIndex={0}
          aria-label={`Listening time per ${unit}, ${n} bars. Use the left and right arrow keys to read each one.`}
          onKeyDown={onKeyDown}
          onFocus={() => setActive((a) => a ?? n - 1)}
          onPointerDown={(e) => at(e.clientX)}
          onPointerMove={(e) => (e.pointerType === 'mouse' || e.buttons > 0) && at(e.clientX)}
          className="relative h-44 cursor-crosshair touch-pan-y rounded-sm"
        >
          {axis.ticks.map((t) => (
            <span key={t} aria-hidden="true" className={cn('absolute inset-x-0 border-t', t === 0 ? 'border-default' : 'border-subtle')} style={{ bottom: `${barPercent(t, axis.max)}%` }} />
          ))}
          <div aria-hidden="true" className={cn('absolute inset-0 flex items-end', gap)}>
            {buckets.map((b, i) => (
              <div key={b.start} className="flex h-full min-w-0 flex-1 items-end">
                <div
                  className={cn('w-full rounded-t-[2px]', i === current ? 'bg-accent-fg' : 'bg-accent/70')}
                  style={{ height: `${barPercent(b.listened_ms, axis.max)}%`, minHeight: b.listened_ms > 0 ? 2 : 0 }}
                />
              </div>
            ))}
          </div>
        </div>
        <span />
        <div aria-hidden="true" className="relative mt-1.5 h-4">
          {labelIndexes(n, 5).map((i, k, all) => (
            <span
              key={i}
              className={cn('absolute text-micro whitespace-nowrap text-muted', k === 0 ? '' : k === all.length - 1 ? '-translate-x-full' : '-translate-x-1/2')}
              style={{ left: k === all.length - 1 ? `${((i + 1) / n) * 100}%` : k === 0 ? `${(i / n) * 100}%` : `${((i + 0.5) / n) * 100}%` }}
            >
              {bucketLabel(buckets[i]!.start, bucket, 'short')}
            </span>
          ))}
        </div>
      </div>
      <div className="sr-only">
      <table>
        <caption>Listening time per {unit}</caption>
        <thead>
          <tr>
            <th scope="col">Start</th>
            <th scope="col">Listening time</th>
            <th scope="col">Plays</th>
          </tr>
        </thead>
        <tbody>
          {buckets.map((b) => (
            <tr key={b.start}>
              <th scope="row">{bucketLabel(b.start, bucket, 'long')}</th>
              <td>{formatHoursMinutes(b.listened_ms)}</td>
              <td>{formatCount(b.plays)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      </div>
    </figure>
  )
}
