import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { LoadMore } from './LoadMore'

const base = { hasNextPage: true, isFetchingNextPage: false, isFetchNextPageError: false }

describe('LoadMore', () => {
  it('offers Load more and fetches on click', () => {
    const fetchNextPage = vi.fn()
    render(<LoadMore q={{ ...base, fetchNextPage }} filtering={false} what="tracks" />)
    expect(screen.queryByRole('alert')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Load more' }))
    expect(fetchNextPage).toHaveBeenCalledTimes(1)
  })

  it('says it could not load more after a failed page, and retries', () => {
    const fetchNextPage = vi.fn()
    render(<LoadMore q={{ ...base, isFetchNextPageError: true, fetchNextPage }} filtering={false} what="tracks" />)
    expect(screen.getByRole('alert').textContent).toBe('Could not load more tracks.')
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(fetchNextPage).toHaveBeenCalledTimes(1)
  })

  it('shows nothing while a filter is set or when there is no next page', () => {
    const { container, rerender } = render(<LoadMore q={{ ...base, isFetchNextPageError: true, fetchNextPage: vi.fn() }} filtering what="tracks" />)
    expect(container.firstChild).toBeNull()
    rerender(<LoadMore q={{ ...base, hasNextPage: false, fetchNextPage: vi.fn() }} filtering={false} what="tracks" />)
    expect(container.firstChild).toBeNull()
  })
})
