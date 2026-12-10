import { describe, expect, it } from 'vitest'
import { formatBytes, importPercent, importSummary, uploadProblem } from './imports'

describe('importSummary', () => {
  it('lists every non-zero count in words', () => {
    expect(importSummary({ rows_inserted: 1204, rows_merged: 37, rows_duplicate: 12, rows_skipped: 3 })).toBe('1,204 plays added, 37 matched plays PlayHead already had, 12 already imported, 3 skipped')
  })
  it('leaves out zeros and uses the singular', () => {
    expect(importSummary({ rows_inserted: 1, rows_merged: 1, rows_duplicate: 0, rows_skipped: 0 })).toBe('1 play added, 1 matched a play PlayHead already had')
  })
  it('says so when there is nothing', () => {
    expect(importSummary({ rows_inserted: 0, rows_merged: 0, rows_duplicate: 0, rows_skipped: 0 })).toBe('No plays were found in this file')
  })
})

describe('importPercent', () => {
  it('is rows done over total, clamped', () => {
    expect(importPercent({ rows_done: 50, rows_total: 200 })).toBe(25)
    expect(importPercent({ rows_done: 300, rows_total: 200 })).toBe(100)
    expect(importPercent({ rows_done: 0, rows_total: 200 })).toBe(0)
  })
  it('is unknown without a total', () => {
    expect(importPercent({ rows_done: 0, rows_total: 0 })).toBeUndefined()
  })
})

describe('uploadProblem', () => {
  it('accepts zip and json in any case', () => {
    expect(uploadProblem({ name: 'my_spotify_data.zip', size: 10 })).toBeUndefined()
    expect(uploadProblem({ name: 'Streaming_History_Audio_2020.JSON', size: 10 })).toBeUndefined()
  })
  it('rejects other types and empty files', () => {
    expect(uploadProblem({ name: 'notes.txt', size: 10 })).toMatch(/\.zip/)
    expect(uploadProblem({ name: 'a.zip', size: 0 })).toBe('The file is empty.')
  })
})

describe('formatBytes', () => {
  it.each([
    [0, '0 B'],
    [812, '812 B'],
    [4_200_000, '4.2 MB'],
    [150_000_000, '150 MB'],
    [2_500_000_000, '2.5 GB'],
  ])('%s -> %s', (n, want) => expect(formatBytes(n)).toBe(want))
})
