import * as React from 'react'
import { cn } from '@/lib/utils'
import { LOGO, barPath, trianglePath } from './logo-geometry'

interface LogoProps {
  /** `mark` is the play-head mark alone; `full` adds the "PlayHead" wordmark. */
  variant?: 'mark' | 'full'
  /** Mark size in px (the wordmark scales with it). */
  size?: number
  className?: string
  /** Accessible name; set to "" when a visible "PlayHead" label sits next to it. */
  title?: string
}

/** Logo is the play-head mark (DESIGN.md "Logo"), optionally with the wordmark. No subtitle. */
export function Logo({ variant = 'mark', size = 24, className, title = 'PlayHead' }: LogoProps) {
  const uid = React.useId().replace(/:/g, '')
  const id = (s: string) => `${uid}-${s}`
  const L = LOGO
  const mark = (
    <svg
      width={size}
      height={size}
      viewBox={`0 0 ${L.size} ${L.size}`}
      fill="none"
      role={variant === 'mark' && title ? 'img' : undefined}
      aria-label={variant === 'mark' && title ? title : undefined}
      aria-hidden={variant === 'full' || !title ? true : undefined}
      className="shrink-0"
    >
      <defs>
        <linearGradient id={id('stroke')} x1="4" y1="28" x2="28" y2="4" gradientUnits="userSpaceOnUse">
          <stop offset="0" style={{ stopColor: 'var(--logo-from)' }} />
          <stop offset="1" style={{ stopColor: 'var(--logo-to)' }} />
        </linearGradient>
        <linearGradient id={id('fill')} x1="9" y1="24" x2="26" y2="10" gradientUnits="userSpaceOnUse">
          <stop offset="0" style={{ stopColor: 'var(--logo-from)', stopOpacity: 0.12 }} />
          <stop offset="1" style={{ stopColor: 'var(--logo-to)', stopOpacity: 0.4 }} />
        </linearGradient>
      </defs>
      <path d={trianglePath} fill={`url(#${id('fill')})`} stroke={`url(#${id('stroke')})`} strokeWidth={L.stroke} strokeLinejoin="round" />
      <path d={barPath} stroke={`url(#${id('stroke')})`} strokeWidth={L.stroke} strokeLinecap="round" />
      <circle cx={L.barX} cy={L.barTop} r={L.capR} fill={`url(#${id('stroke')})`} />
    </svg>
  )
  if (variant === 'mark') return <span className={cn('inline-flex', className)}>{mark}</span>
  return (
    <span className={cn('inline-flex items-center', className)} style={{ gap: Math.round(size * 0.36) }} role={title ? 'img' : undefined} aria-label={title || undefined}>
      {mark}
      <span aria-hidden="true" className="leading-none font-semibold tracking-[-0.02em] text-primary" style={{ fontSize: Math.round(size * 0.78) }}>
        PlayHead
      </span>
    </span>
  )
}
