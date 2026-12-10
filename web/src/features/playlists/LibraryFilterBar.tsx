import * as React from 'react'
import { Search, X } from 'lucide-react'
import { Button, IconButton } from '@/components/ui/button'
import { Input, NativeSelect } from '@/components/ui/input'
import { Spinner } from '@/components/ui/feedback'
import type { FilterOption } from '@/lib/library-filter'

export interface FilterSelect {
  /** Accessible name, such as "Artist". */
  label: string
  /** The option that means "no filter", such as "All artists". */
  all: string
  value: string
  options: FilterOption[]
  onChange: (value: string) => void
}

interface LibraryFilterBarProps {
  /** Names the search landmark and the box, such as "Filter liked songs". */
  label: string
  placeholder: string
  text: string
  onText: (v: string) => void
  inputRef: React.Ref<HTMLInputElement>
  selects?: FilterSelect[]
  filtering: boolean
  onClear: () => void
  /** The "n of m" line; shown while filtering. */
  count: React.ReactNode
  /** Pages are still being read for the filter. */
  progress?: { loaded: number; total: number } | undefined
  /** The running tally shown while `progress` is set; it is not announced, only the final `count` is. */
  partial?: React.ReactNode
  /** A note under the count, such as the cap or a failed page. */
  note?: React.ReactNode
}

/**
 * LibraryFilterBar: the search box, the artist/album selects, the "n of m"
 * line with its Clear filters button and the progress of reading the rest of
 * the list. The selects are native, which phones open as their own picker.
 */
export function LibraryFilterBar({ label, placeholder, text, onText, inputRef, selects = [], filtering, onClear, count, progress, partial, note }: LibraryFilterBarProps) {
  return (
    <div className="flex flex-col gap-3">
      <form role="search" aria-label={label} onSubmit={(e) => e.preventDefault()} className="relative">
        <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted" strokeWidth={1.75} aria-hidden="true" />
        <Input ref={inputRef} type="search" inputSize="lg" aria-label={label} aria-keyshortcuts="/" placeholder={placeholder} value={text} onChange={(e) => onText(e.target.value)} autoComplete="off" className="pr-10 pl-9" />
        {text && <IconButton label="Clear search" icon={<X />} size="icon-sm" tooltip={false} onClick={() => onText('')} className="absolute top-1/2 right-1.5 -translate-y-1/2" />}
      </form>
      {selects.length > 0 && (
        <div className={selects.length > 1 ? 'grid grid-cols-1 gap-2 sm:grid-cols-2' : 'grid grid-cols-1 gap-2'}>
          {selects.map((s) => {
            // A value from the URL that the loaded entries lack still has to show.
            const options = s.value && !s.options.some((o) => o.name === s.value) ? [{ name: s.value, count: 0 }, ...s.options] : s.options
            return (
              <NativeSelect key={s.label} aria-label={s.label} value={s.value} onChange={(e) => s.onChange(e.target.value)}>
                <option value="">{s.all}</option>
                {options.map((o) => (
                  <option key={o.name} value={o.name}>
                    {o.count > 0 ? `${o.name} (${o.count})` : o.name}
                  </option>
                ))}
              </NativeSelect>
            )
          })}
        </div>
      )}
      {(filtering || progress) && (
        <div className="flex min-h-8 flex-wrap items-center justify-between gap-x-4 gap-y-1">
          {/* The one live region: empty while pages are read (the progress bar carries that), then the final count is announced once. */}
          <p role="status" className="text-[13px] text-secondary tabular">
            {progress ? '' : count}
          </p>
          {progress && <p className="text-[13px] text-secondary tabular">{partial}</p>}
          {filtering && (
            <Button variant="ghost" size="sm" onClick={onClear} className="pointer-coarse:h-9">
              Clear filters
            </Button>
          )}
        </div>
      )}
      {progress && (
        <div className="flex items-center gap-3 text-[13px] text-muted">
          <Spinner size={14} label="Reading the whole list" />
          <div
            role="progressbar"
            aria-label="Reading the whole list"
            aria-valuemin={0}
            aria-valuemax={progress.total}
            aria-valuenow={Math.min(progress.loaded, progress.total)}
            className="h-1 min-w-0 flex-1 overflow-hidden rounded-full bg-surface-hover"
          >
            <div className="h-full rounded-full bg-accent-solid transition-[width] duration-150 ease-playhead" style={{ width: `${progress.total > 0 ? Math.min(100, (progress.loaded / progress.total) * 100) : 0}%` }} />
          </div>
          <span className="tabular">
            {progress.loaded} of {progress.total}
          </span>
        </div>
      )}
      {note && <p className="text-[13px] text-muted">{note}</p>}
    </div>
  )
}
