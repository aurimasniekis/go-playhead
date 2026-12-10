const dateFmt = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', year: 'numeric' })
const dateTimeFmt = new Intl.DateTimeFormat('en-GB', { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' })

/** formatDate renders an unambiguous calendar date such as "15 Nov 2026". Accepts YYYY-MM-DD or ISO timestamps. */
export function formatDate(v: string | undefined | null): string {
  if (!v) return '—'
  const d = /^\d{4}-\d{2}-\d{2}$/.test(v) ? new Date(v + 'T12:00:00') : new Date(v)
  return Number.isNaN(d.getTime()) ? v : dateFmt.format(d)
}

export function formatDateTime(v: string | undefined | null): string {
  if (!v) return '—'
  const d = new Date(v)
  return Number.isNaN(d.getTime()) ? v : dateTimeFmt.format(d)
}

/** relativeTime renders "3 h ago" style text for freshness indicators. */
export function relativeTime(v: string | undefined | null, now = Date.now()): string {
  if (!v) return 'never'
  const s = Math.round((now - new Date(v).getTime()) / 1000)
  const abs = Math.abs(s)
  const unit = abs < 60 ? [s, 's'] : abs < 3600 ? [Math.round(s / 60), 'min'] : abs < 86400 ? [Math.round(s / 3600), 'h'] : [Math.round(s / 86400), 'd']
  return s >= 0 ? `${unit[0]} ${unit[1]} ago` : `in ${-Number(unit[0])} ${unit[1]}`
}

/** A readable client name from a user agent: "Safari on iPhone", "Chrome on macOS". */
export function clientName(ua?: string): string {
  if (!ua) return 'Unknown client'
  const browser = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : /curl|Go-http|python/i.test(ua) ? 'Script' : 'Browser'
  const os = /iPhone/.test(ua) ? 'iPhone' : /iPad/.test(ua) ? 'iPad' : /Android/.test(ua) ? 'Android' : /Mac OS X/.test(ua) ? 'macOS' : /Windows/.test(ua) ? 'Windows' : /Linux/.test(ua) ? 'Linux' : ''
  return os ? `${browser} on ${os}` : browser
}

/** formatClock renders a position or length as "3:07", or "1:02:03" from one hour up. */
export function formatClock(ms: number | undefined | null): string {
  if (ms === undefined || ms === null || !Number.isFinite(ms) || ms < 0) return '0:00'
  const total = Math.floor(ms / 1000)
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  const ss = String(s).padStart(2, '0')
  return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${ss}` : `${m}:${ss}`
}

/** formatListened renders how long something was listened to in words: "45 s", "3 min 7 s", "1 h 5 min". */
export function formatListened(ms: number | undefined | null): string {
  if (!ms || !Number.isFinite(ms) || ms < 1000) return '0 s'
  const total = Math.round(ms / 1000)
  const h = Math.floor(total / 3600)
  const m = Math.floor((total % 3600) / 60)
  const s = total % 60
  if (h > 0) return m > 0 ? `${h} h ${m} min` : `${h} h`
  if (m > 0) return s > 0 ? `${m} min ${s} s` : `${m} min`
  return `${s} s`
}

const timeFmt = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit' })

/** formatTime renders the local clock time of an ISO timestamp, such as "14:05". */
export function formatTime(v: string | undefined | null): string {
  if (!v) return '—'
  const d = new Date(v)
  return Number.isNaN(d.getTime()) ? v : timeFmt.format(d)
}
