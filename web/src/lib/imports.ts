import type { ImportBatch } from '@/lib/api/types'
import { formatCount } from '@/lib/stats'

/** The file types Spotify's "Extended streaming history" export comes in. */
export const IMPORT_EXTENSIONS = ['.zip', '.json'] as const

/** uploadProblem says why a file cannot be uploaded, or undefined when it can. */
export function uploadProblem(file: Pick<File, 'name' | 'size'>): string | undefined {
  const name = file.name.toLowerCase()
  if (!IMPORT_EXTENSIONS.some((e) => name.endsWith(e))) return 'Only the .zip file from Spotify, or the .json files inside it, can be imported.'
  if (file.size === 0) return 'The file is empty.'
  return undefined
}

/** formatBytes renders a file size such as "812 B", "4.2 MB". */
export function formatBytes(n: number | undefined | null): string {
  if (!n || !Number.isFinite(n) || n < 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB']
  let v = n
  let i = 0
  while (v >= 1000 && i < units.length - 1) {
    v /= 1000
    i++
  }
  return `${i === 0 || v >= 100 ? Math.round(v) : Math.round(v * 10) / 10} ${units[i]}`
}

/** importPercent is the share of rows handled, 0..100; undefined while the total is not known. */
export function importPercent(b: Pick<ImportBatch, 'rows_done' | 'rows_total'>): number | undefined {
  if (!(b.rows_total > 0)) return undefined
  return Math.max(0, Math.min(100, Math.floor((b.rows_done / b.rows_total) * 100)))
}

/**
 * importSummary says what an import did, in words: "1,204 plays added, 37
 * matched plays PlayHead already had, 12 already imported, 3 skipped". Parts
 * that are zero are left out.
 */
export function importSummary(b: Pick<ImportBatch, 'rows_inserted' | 'rows_merged' | 'rows_duplicate' | 'rows_skipped'>): string {
  const parts: string[] = []
  if (b.rows_inserted > 0) parts.push(`${formatCount(b.rows_inserted)} ${b.rows_inserted === 1 ? 'play' : 'plays'} added`)
  if (b.rows_merged > 0) parts.push(b.rows_merged === 1 ? '1 matched a play PlayHead already had' : `${formatCount(b.rows_merged)} matched plays PlayHead already had`)
  if (b.rows_duplicate > 0) parts.push(`${formatCount(b.rows_duplicate)} already imported`)
  if (b.rows_skipped > 0) parts.push(`${formatCount(b.rows_skipped)} skipped`)
  return parts.length > 0 ? parts.join(', ') : 'No plays were found in this file'
}
