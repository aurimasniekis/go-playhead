import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook } from '@testing-library/react'
import * as React from 'react'
import { describe, expect, it, vi } from 'vitest'
import { useFirstPageOnLeave, useLoadAll } from './useLibraryFilter'

type Q = Parameters<typeof useLoadAll>[0]
const ok = (fetchNextPage: () => Promise<unknown>): Q => ({ hasNextPage: true, isFetchingNextPage: false, isFetchNextPageError: false, isPending: false, error: null, fetchNextPage }) as unknown as Q

describe('useLoadAll', () => {
  it('does not count a hand "Load more" after the read failed for good', async () => {
    vi.useFakeTimers()
    const fetchNextPage = vi.fn(() => Promise.resolve())
    const { result, rerender } = renderHook(({ q, loaded }) => useLoadAll(q, loaded, true), { initialProps: { q: ok(fetchNextPage), loaded: 50 } })
    await act(async () => void (await vi.advanceTimersByTimeAsync(200))) // the read asks for a page
    expect(fetchNextPage).toHaveBeenCalledTimes(1)
    const failed = { ...ok(fetchNextPage), isFetchNextPageError: true, error: new Error('boom') } as unknown as Q
    rerender({ q: failed, loaded: 50 }) // a 500: the read stops
    rerender({ q: ok(fetchNextPage), loaded: 100 }) // the user pressed Load more by hand, and it arrived
    expect(result.current.auto.current).toBe(0)
    vi.useRealTimers()
  })

  it('counts a page the read fetched', async () => {
    vi.useFakeTimers()
    const fetchNextPage = vi.fn(() => Promise.resolve())
    const { result, rerender } = renderHook(({ loaded }) => useLoadAll(ok(fetchNextPage), loaded, true), { initialProps: { loaded: 50 } })
    await act(async () => void (await vi.advanceTimersByTimeAsync(200)))
    rerender({ loaded: 100 })
    expect(result.current.auto.current).toBe(1)
    vi.useRealTimers()
  })
})

describe('useFirstPageOnLeave', () => {
  it('starts counting again when the key changes while mounted', () => {
    const qc = new QueryClient()
    const auto = { current: 3 }
    const wrapper = ({ children }: { children: React.ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    const { rerender } = renderHook(({ id }) => useFirstPageOnLeave(['playlist', id], auto), { wrapper, initialProps: { id: 'a' } })
    rerender({ id: 'b' })
    expect(auto.current).toBe(0)
  })
})
