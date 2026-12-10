import * as React from 'react'

/** useDebouncedValue follows `value`, but only after it has been still for `ms`. */
export function useDebouncedValue<T>(value: T, ms = 300): T {
  const [v, setV] = React.useState(value)
  React.useEffect(() => {
    const t = setTimeout(() => setV(value), ms)
    return () => clearTimeout(t)
  }, [value, ms])
  return v
}

/** useDebouncedCallback returns a stable function that calls `fn` once calls have stopped for `ms`. */
export function useDebouncedCallback<A extends unknown[]>(fn: (...args: A) => void, ms = 300): (...args: A) => void {
  const ref = React.useRef(fn)
  const timer = React.useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  React.useEffect(() => {
    ref.current = fn
  })
  React.useEffect(() => () => clearTimeout(timer.current), [])
  return React.useCallback(
    (...args: A) => {
      clearTimeout(timer.current)
      timer.current = setTimeout(() => ref.current(...args), ms)
    },
    [ms],
  )
}
