import * as React from 'react'
import { BarChart3 } from 'lucide-react'
import { EmptyState } from '@/components/ui/feedback'
import type { StatsHeatmap } from '@/lib/api/types'
import { clampIndex, formatHoursMinutes, heatGrid, heatLevel, hourRange, plural, WEEKDAYS } from '@/lib/stats'
import { cn } from '@/lib/utils'

/** Level 0 is no listening; 1 to 4 are steps of the accent colour's opacity. */
const LEVEL = ['bg-surface-hover', 'bg-accent/25', 'bg-accent/50', 'bg-accent/75', 'bg-accent']
const HOURS = Array.from({ length: 24 }, (_, i) => i)

/**
 * Heatmap is 7 weekdays by 24 hours, shaded by listening time. A cell's value
 * shows on hover, on tap and when the grid has keyboard focus (arrow keys);
 * a hidden table gives the same numbers to screen readers.
 */
export function Heatmap({ data }: { data: StatsHeatmap }) {
  const grid = React.useMemo(() => heatGrid(data.cells), [data.cells])
  const max = React.useMemo(() => data.cells.reduce((m, c) => Math.max(m, c.listened_ms), 0), [data.cells])
  const [active, setActive] = React.useState<number | null>(null)

  if (max === 0) return <EmptyState icon={BarChart3} title="No listening in this period" description="Pick a longer period to see when you listen." className="py-10" />

  const flat = grid.flat()
  const sel = active === null ? undefined : flat[active]
  const onKeyDown = (e: React.KeyboardEvent) => {
    const from = active ?? 0
    const row = Math.floor(from / 24)
    const next =
      e.key === 'ArrowLeft' ? from - 1 : e.key === 'ArrowRight' ? from + 1 : e.key === 'ArrowUp' ? from - 24 : e.key === 'ArrowDown' ? from + 24 : e.key === 'Home' ? row * 24 : e.key === 'End' ? row * 24 + 23 : undefined
    if (next === undefined) return
    e.preventDefault()
    setActive(clampIndex(next, 168))
  }

  return (
    <figure className="flex flex-col gap-3">
      <figcaption className="min-h-10 text-[13px] leading-5" aria-live="polite">
        {sel ? (
          <>
            <span className="font-medium text-primary">
              {WEEKDAYS[sel.weekday]}, {hourRange(sel.hour)}
            </span>
            <span className="text-secondary">
              {' '}
              · {formatHoursMinutes(sel.listened_ms)} · {plural(sel.plays, 'play')}
            </span>
          </>
        ) : (
          <span className="text-muted">Hover or tap a square to read it, or focus the grid and use the arrow keys. Darker means more listening.</span>
        )}
      </figcaption>
      {/* tabIndex: the grid is one keyboard stop; its cells are read with the arrow keys. */}
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-element-interactions */}
      <div
        role="group"
        // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
        tabIndex={0}
        aria-label="Listening by weekday and hour, 7 rows of 24 hours. Use the arrow keys to read each hour."
        onKeyDown={onKeyDown}
        onFocus={() => setActive((a) => a ?? 0)}
        className="grid grid-cols-[2rem_repeat(24,minmax(0,1fr))] gap-0.5 rounded-sm"
      >
        {grid.map((row, w) => (
          <React.Fragment key={w}>
            <span aria-hidden="true" className="flex items-center text-micro text-muted">
              {WEEKDAYS[w]!.slice(0, 3)}
            </span>
            {row.map((c) => {
              const i = w * 24 + c.hour
              return (
                <span
                  key={c.hour}
                  aria-hidden="true"
                  onPointerDown={() => setActive(i)}
                  onPointerEnter={(e) => e.pointerType === 'mouse' && setActive(i)}
                  className={cn('h-5 rounded-[3px] sm:h-6', LEVEL[heatLevel(c.listened_ms, max)], i === active && 'ring-2 ring-primary')}
                />
              )
            })}
          </React.Fragment>
        ))}
        <span aria-hidden="true" />
        {[0, 6, 12, 18].map((h) => (
          <span key={h} aria-hidden="true" className="col-span-6 mt-0.5 text-micro text-muted tabular">
            {String(h).padStart(2, '0')}
          </span>
        ))}
      </div>
      <div aria-hidden="true" className="flex items-center justify-end gap-1.5 text-micro text-muted">
        Less
        {LEVEL.map((l) => (
          <span key={l} className={cn('size-3 rounded-[3px]', l)} />
        ))}
        More
      </div>
      <div className="sr-only">
      <table>
        <caption>Listening time by weekday and hour</caption>
        <thead>
          <tr>
            <th scope="col">Weekday</th>
            {HOURS.map((h) => (
              <th key={h} scope="col">
                {hourRange(h)}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {grid.map((row, w) => (
            <tr key={w}>
              <th scope="row">{WEEKDAYS[w]}</th>
              {row.map((c) => (
                <td key={c.hour}>
                  {formatHoursMinutes(c.listened_ms)}, {plural(c.plays, 'play')}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      </div>
    </figure>
  )
}
