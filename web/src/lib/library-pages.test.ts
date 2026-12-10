import { QueryClient, type InfiniteData } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import { firstPageOnly, isLibraryList, trimToFirstPage, trimToPages } from './library-pages'

const data = (n: number): InfiniteData<string, number> => ({ pages: Array.from({ length: n }, (_, i) => `p${i}`), pageParams: Array.from({ length: n }, (_, i) => i * 50) })

describe('firstPageOnly', () => {
  it('keeps just the first page and its param', () => {
    expect(firstPageOnly(data(20))).toEqual({ pages: ['p0'], pageParams: [0] })
  })
  it('leaves one page and no data as they are', () => {
    const one = data(1)
    expect(firstPageOnly(one)).toBe(one)
    expect(firstPageOnly(undefined)).toBeUndefined()
  })
})

describe('trimToFirstPage', () => {
  it('trims the cached query and does nothing for a missing one', () => {
    const qc = new QueryClient()
    qc.setQueryData(['liked', 'list'], data(5))
    trimToFirstPage(qc, ['liked', 'list'])
    expect(qc.getQueryData<InfiniteData<string>>(['liked', 'list'])?.pages).toEqual(['p0'])
    trimToFirstPage(qc, ['nothing'])
    expect(qc.getQueryData(['nothing'])).toBeUndefined()
  })
})

describe('trimToPages', () => {
  it('keeps the pages asked for, at least one', () => {
    const qc = new QueryClient()
    qc.setQueryData(['liked', 'list'], data(10))
    trimToPages(qc, ['liked', 'list'], 3)
    expect(qc.getQueryData<InfiniteData<string>>(['liked', 'list'])?.pages).toEqual(['p0', 'p1', 'p2'])
    trimToPages(qc, ['liked', 'list'], 0)
    expect(qc.getQueryData<InfiniteData<string>>(['liked', 'list'])?.pages).toEqual(['p0'])
  })
  it('does not add pages', () => {
    expect(firstPageOnly(data(2), 5)?.pages).toHaveLength(2)
  })
})

describe('isLibraryList', () => {
  it('matches the paged library lists only', () => {
    expect(isLibraryList(['liked', 'list'])).toBe(true)
    expect(isLibraryList(['playlists', 'list'])).toBe(true)
    expect(isLibraryList(['playlists', 'items', 'big'])).toBe(true)
    expect(isLibraryList(['playlists', 'one', 'big'])).toBe(false)
    expect(isLibraryList(['plays', 'list'])).toBe(false)
  })
})
