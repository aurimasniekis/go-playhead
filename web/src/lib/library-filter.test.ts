import { describe, expect, it } from 'vitest'
import { albumOptions, artistOptions, filterEntries, filterPlaylists, fold, isFiltering, NO_FILTER, ownerOptions, parseLibrarySearch } from './library-filter'

type E = Parameters<typeof filterEntries>[0][number]
const e = (name: string, artists: string[], album?: string): E =>
  ({ name, artists: artists.map((a) => ({ name: a, uri: `spotify:artist:${a}` })), artist_names: artists.join(', '), ...(album ? { album: { name: album, uri: 'spotify:album:x' } } : {}) }) as E

const tracks = [
  e('Harbour Lights', ['Aurora Lane'], 'Night Shift'),
  e('Slow Tide', ['Blue Harbor', 'Aurora Lane'], 'Night Shift'),
  e('Beyoncé Medley', ['Cedar Choir'], 'Live'),
  e('Paper Kites', ['Blue Harbor'], 'Paper'),
]
const names = (l: E[]) => l.map((t) => t.name)

describe('filterEntries', () => {
  it('returns the same list when nothing is set', () => {
    expect(filterEntries(tracks, NO_FILTER)).toBe(tracks)
    expect(filterEntries(tracks, { ...NO_FILTER, q: '   ' })).toBe(tracks)
  })
  it('matches title, artist and album words, in any order', () => {
    expect(names(filterEntries(tracks, { ...NO_FILTER, q: 'harbour' }))).toEqual(['Harbour Lights'])
    expect(names(filterEntries(tracks, { ...NO_FILTER, q: 'blue' }))).toEqual(['Slow Tide', 'Paper Kites'])
    expect(names(filterEntries(tracks, { ...NO_FILTER, q: 'night shift' }))).toEqual(['Harbour Lights', 'Slow Tide'])
    expect(names(filterEntries(tracks, { ...NO_FILTER, q: 'tide blue' }))).toEqual(['Slow Tide'])
  })
  it('ignores case and accents', () => {
    expect(names(filterEntries(tracks, { ...NO_FILTER, q: 'BEYONCE' }))).toEqual(['Beyoncé Medley'])
    expect(names(filterEntries(tracks, { ...NO_FILTER, q: 'beyoncé' }))).toEqual(['Beyoncé Medley'])
  })
  it('filters by any of a track\'s artists, exactly', () => {
    expect(names(filterEntries(tracks, { ...NO_FILTER, artist: 'Aurora Lane' }))).toEqual(['Harbour Lights', 'Slow Tide'])
    expect(filterEntries(tracks, { ...NO_FILTER, artist: 'Aurora' })).toEqual([])
  })
  it('combines words, artist and album, keeping the order', () => {
    expect(names(filterEntries(tracks, { q: 'tide', artist: 'Blue Harbor', album: 'Night Shift' }))).toEqual(['Slow Tide'])
    expect(filterEntries(tracks, { q: 'kites', artist: 'Aurora Lane', album: '' })).toEqual([])
  })
  it('falls back to artist_names when the artist list is empty', () => {
    const old = { name: 'Old', artists: [], artist_names: 'Someone' } as unknown as E
    expect(filterEntries([old], { ...NO_FILTER, artist: 'Someone' })).toEqual([old])
  })
  it('handles an entry without an album', () => {
    expect(filterEntries([e('Solo', ['A'])], { ...NO_FILTER, album: 'X' })).toEqual([])
  })
})

describe('options', () => {
  it('counts artists once per track, most tracks first, then by name', () => {
    expect(artistOptions(tracks)).toEqual([
      { name: 'Aurora Lane', count: 2 },
      { name: 'Blue Harbor', count: 2 },
      { name: 'Cedar Choir', count: 1 },
    ])
    expect(artistOptions([e('Twice', ['A', 'A'])])).toEqual([{ name: 'A', count: 1 }])
  })
  it('lists albums, narrowed by artist when given the narrowed tracks', () => {
    expect(albumOptions(tracks)).toEqual([
      { name: 'Night Shift', count: 2 },
      { name: 'Live', count: 1 },
      { name: 'Paper', count: 1 },
    ])
    expect(albumOptions(filterEntries(tracks, { ...NO_FILTER, artist: 'Blue Harbor' })).map((o) => o.name)).toEqual(['Night Shift', 'Paper'])
  })
})

describe('playlists', () => {
  const lists = [
    { name: 'Morning Run', owner: 'Alice' },
    { name: 'Daily Mix 01', owner: 'Spotify' },
    { name: 'Run Club', owner: 'Spotify' },
    { name: 'Quiet', owner: undefined },
  ]
  it('matches name or owner words', () => {
    expect(filterPlaylists(lists, 'run', '').map((p) => p.name)).toEqual(['Morning Run', 'Run Club'])
    expect(filterPlaylists(lists, 'alice', '').map((p) => p.name)).toEqual(['Morning Run'])
    expect(filterPlaylists(lists, 'run spotify', '').map((p) => p.name)).toEqual(['Run Club'])
  })
  it('narrows by owner and keeps everything when empty', () => {
    expect(filterPlaylists(lists, '', 'Spotify').map((p) => p.name)).toEqual(['Daily Mix 01', 'Run Club'])
    expect(filterPlaylists(lists, '', '')).toBe(lists)
  })
  it('counts owners', () => {
    expect(ownerOptions(lists)).toEqual([
      { name: 'Spotify', count: 2 },
      { name: 'Alice', count: 1 },
    ])
  })
})

describe('helpers', () => {
  it('folds accents and case', () => expect(fold('Ünïcode Ä')).toBe('unicode a'))
  it('knows when a filter is set', () => {
    expect(isFiltering(NO_FILTER)).toBe(false)
    expect(isFiltering({ ...NO_FILTER, q: ' ' })).toBe(false)
    expect(isFiltering({ ...NO_FILTER, album: 'x' })).toBe(true)
  })
  it('parses the URL query to text and drops the rest', () => {
    expect(parseLibrarySearch({ q: 2024, artist: ' ', album: ['x'], owner: 'Alice' })).toEqual({ q: '2024', artist: undefined, album: undefined, owner: 'Alice' })
  })
})
