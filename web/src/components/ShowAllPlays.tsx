import * as React from 'react'
import { Switch } from '@/components/ui/switch'

/**
 * ShowAllPlays switches short listens (plays below the minimum listened share,
 * `stats.min_listened_percent`) in or out of a view. Off by default.
 */
export function ShowAllPlays({ checked, onCheckedChange, hint }: { checked: boolean; onCheckedChange: (v: boolean) => void; hint: string }) {
  const id = React.useId()
  return (
    <div className="flex items-center gap-2.5">
      <Switch id={id} checked={checked} onCheckedChange={onCheckedChange} aria-describedby={`${id}-hint`} />
      <label htmlFor={id} className="text-[13px] leading-5 text-secondary select-none">
        Show all plays
      </label>
      <span id={`${id}-hint`} className="sr-only">
        {hint}
      </span>
    </div>
  )
}
