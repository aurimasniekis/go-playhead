import * as React from 'react'
import { Slider as S } from 'radix-ui'
import { cn } from '@/lib/utils'

interface SliderProps extends Omit<React.ComponentProps<typeof S.Root>, 'value' | 'defaultValue' | 'onValueChange' | 'onValueCommit' | 'aria-label'> {
  value: number
  onValueChange?: (v: number) => void
  /** Called when a drag ends or a key changes the value. */
  onValueCommit?: (v: number) => void
  /** Accessible name. Required. */
  label: string
  /** Spoken value, for example "1:05 of 3:20". */
  valueText?: string
}

/** Slider is a single-thumb range input: drag, click the track, or use the arrow, Page and Home/End keys. */
export function Slider({ value, onValueChange, onValueCommit, label, valueText, className, ...props }: SliderProps) {
  return (
    <S.Root
      value={[value]}
      onValueChange={(v) => onValueChange?.(v[0] ?? 0)}
      onValueCommit={(v) => onValueCommit?.(v[0] ?? 0)}
      className={cn('group relative flex h-6 w-full touch-none items-center select-none data-[disabled]:opacity-50 pointer-coarse:h-10', className)}
      {...props}
    >
      <S.Track className="relative h-1.5 grow overflow-hidden rounded-full bg-elevated-hover">
        <S.Range className="absolute h-full rounded-full bg-accent-solid" />
      </S.Track>
      <S.Thumb
        aria-label={label}
        aria-valuetext={valueText}
        className="block size-4 rounded-full border border-accent bg-primary shadow-float outline-none transition-shadow duration-150 ease-playhead focus-visible:ring-[3px] focus-visible:ring-accent/40 pointer-coarse:size-5"
      />
    </S.Root>
  )
}
