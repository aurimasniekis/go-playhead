import * as React from 'react'
import { Disc3 } from 'lucide-react'
import { cn } from '@/lib/utils'

/**
 * Artwork shows a cover at a fixed square ratio so lists do not jump while
 * images load. Without an image, or when it fails, a quiet placeholder takes its place.
 */
export function Artwork({ src, alt, className, iconClassName }: { src?: string | undefined; alt: string; className?: string; iconClassName?: string }) {
  const [failed, setFailed] = React.useState<string>()
  const show = !!src && failed !== src
  return (
    <div className={cn('relative aspect-square shrink-0 overflow-hidden rounded-md border border-subtle bg-surface', className)}>
      {show ? (
        <img src={src} alt={alt} loading="lazy" decoding="async" onError={() => setFailed(src)} className="size-full object-cover" />
      ) : (
        <div {...(alt ? { role: 'img', 'aria-label': `${alt}: no artwork` } : { 'aria-hidden': true })} className="flex size-full items-center justify-center text-faint">
          <Disc3 className={cn('size-1/3', iconClassName)} strokeWidth={1.5} aria-hidden="true" />
        </div>
      )}
    </div>
  )
}
