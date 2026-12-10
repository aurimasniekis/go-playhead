import * as React from 'react'
import { cn } from '@/lib/utils'
import { Artwork } from './Artwork'

interface TrackRowProps {
  image?: string | undefined
  /** Alt text of the artwork, for example the album name. */
  imageAlt?: string
  title: React.ReactNode
  subtitle?: React.ReactNode
  /** Quiet facts on the right (time, duration). */
  meta?: React.ReactNode
  /** Extra classes of the meta column, for example to hide it on a very small screen. */
  metaClassName?: string
  /** Badges under the subtitle. */
  badges?: React.ReactNode
  /** Visible action buttons; kept outside the row's own button so nothing nests. */
  actions?: React.ReactNode
  /** Makes the text area a button. */
  onOpen?: () => void
  openLabel?: string
  className?: string
}

/** TrackRow is one line of a track list: artwork, title, artists, quiet facts and actions. Used by queue, history, search and playlists. */
export function TrackRow({ image, imageAlt = '', title, subtitle, meta, metaClassName, badges, actions, onOpen, openLabel, className }: TrackRowProps) {
  const body = (
    <>
      <Artwork src={image} alt={imageAlt} className="size-11 rounded-sm" iconClassName="size-1/2" />
      <span className="min-w-0 flex-1">
        <span className="block truncate text-[14px] leading-5 font-medium text-primary">{title}</span>
        {subtitle && <span className="block truncate text-meta font-normal text-muted">{subtitle}</span>}
        {badges && <span className="mt-1 flex flex-wrap gap-1">{badges}</span>}
      </span>
      {meta && <span className={cn('shrink-0 text-right text-meta font-normal text-muted tabular', metaClassName)}>{meta}</span>}
    </>
  )
  const cls = 'flex min-w-0 flex-1 items-center gap-3 text-left'
  return (
    <li className={cn('flex min-h-[60px] items-center gap-2 px-3 py-2', onOpen && 'transition-colors duration-150 ease-playhead hover:bg-surface-hover', className)}>
      {onOpen ? (
        <button type="button" onClick={onOpen} aria-label={openLabel} className={cn(cls, 'rounded-md outline-none focus-visible:ring-[3px] focus-visible:ring-accent/25')}>
          {body}
        </button>
      ) : (
        <div className={cls}>{body}</div>
      )}
      {actions && <div className="flex shrink-0 items-center gap-0.5">{actions}</div>}
    </li>
  )
}

/** TrackList is the bordered list container for TrackRow. */
export function TrackList({ label, className, children }: { label: string; className?: string; children: React.ReactNode }) {
  return (
    <ul aria-label={label} className={cn('divide-y divide-subtle overflow-hidden rounded-lg border border-subtle bg-surface', className)}>
      {children}
    </ul>
  )
}
