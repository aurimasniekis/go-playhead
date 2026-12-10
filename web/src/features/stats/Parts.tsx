import * as React from 'react'
import type { UseQueryResult } from '@tanstack/react-query'
import { ErrorState, Skeleton } from '@/components/ui/feedback'
import { cn } from '@/lib/utils'

/** Panel is a titled card of the statistics page. */
export function Panel({ title, description, actions, children, className }: { title: string; description?: React.ReactNode; actions?: React.ReactNode; children: React.ReactNode; className?: string }) {
  const id = React.useId()
  return (
    <section aria-labelledby={id} className={className}>
      <div className="mb-3 flex flex-wrap items-end justify-between gap-x-4 gap-y-2">
        <div className="min-w-0">
          <h2 id={id} className="text-section text-primary">
            {title}
          </h2>
          {description && <p className="mt-0.5 max-w-prose text-[13px] leading-5 text-muted">{description}</p>}
        </div>
        {actions && <div className="flex shrink-0 items-center gap-2">{actions}</div>}
      </div>
      <div className="rounded-lg border border-subtle bg-surface p-4 md:p-5">{children}</div>
    </section>
  )
}

/** QueryView shows a skeleton while loading, an error with a retry, or the data. */
export function QueryView<T>({ query, title, height = 'h-40', children }: { query: UseQueryResult<T>; title: string; height?: string; children: (data: T) => React.ReactNode }) {
  if (query.isPending)
    return (
      <div aria-busy="true" role="status">
        <span className="sr-only">Loading {title}</span>
        <Skeleton className={cn('w-full rounded-md', height)} />
      </div>
    )
  if (query.isError) return <ErrorState title={`Could not load ${title}`} error={query.error} onRetry={() => void query.refetch()} className="py-8" />
  return <>{children(query.data)}</>
}

/** Bar is a thin proportional bar; the number it stands for is always shown beside it. */
export function Bar({ percent, className }: { percent: number; className?: string }) {
  return (
    <span aria-hidden="true" className={cn('block h-1 overflow-hidden rounded-full bg-surface-hover', className)}>
      <span className="block h-full rounded-full bg-accent" style={{ width: `${Math.max(0, Math.min(100, percent))}%` }} />
    </span>
  )
}

export function Muted({ children }: { children: React.ReactNode }) {
  return <p className="py-6 text-center text-[13px] text-muted">{children}</p>
}
