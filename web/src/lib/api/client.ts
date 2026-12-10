/**
 * Minimal fetch wrapper for the PlayHead API. It sends the CSRF
 * token on state-changing requests, optional If-Match revisions, and turns
 * the error envelope into ApiError.
 */
export interface FieldError {
  field?: string
  location?: string
  message: string
}

export class ApiError extends Error {
  status: number
  code: string
  requestId?: string
  fields: FieldError[]
  details: unknown

  constructor(status: number, code: string, message: string, requestId?: string, details?: unknown) {
    super(message)
    this.status = status
    this.code = code
    this.requestId = requestId
    this.details = details
    const f = (details as { fields?: FieldError[] } | undefined)?.fields
    this.fields = Array.isArray(f) ? f : []
  }

  /** fieldErrors maps body field names to messages for inline display. */
  fieldErrors(): Record<string, string> {
    const out: Record<string, string> = {}
    for (const f of this.fields) {
      const key = f.field ?? f.location?.replace(/^body\./, '')
      if (key && !out[key]) out[key] = f.message
    }
    return out
  }
}

let csrf = ''
export function setCSRFToken(t: string) {
  csrf = t
}

/** csrfToken returns the current session's CSRF token for raw fetches (uploads). */
export function csrfToken() {
  return csrf
}

export interface RequestOptions {
  method?: string
  body?: unknown
  ifMatch?: string
  query?: Record<string, string | number | boolean | undefined | null>
  signal?: AbortSignal
  /**
   * `Idempotency-Key` for creates: one key per user intent, kept across
   * retries, so a create the server already applied answers 200 with the same
   * resource instead of making a second one.
   */
  idempotencyKey?: string
}

export const API_PREFIX = '/api/v1'

export async function api<T>(path: string, opts: RequestOptions = {}): Promise<T> {
  const method = opts.method ?? 'GET'
  const url = new URL(API_PREFIX + path, window.location.origin)
  for (const [k, v] of Object.entries(opts.query ?? {})) {
    if (v !== undefined && v !== null && v !== '') url.searchParams.set(k, String(v))
  }
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json'
  if (method !== 'GET' && method !== 'HEAD' && csrf) headers['X-CSRF-Token'] = csrf
  if (opts.ifMatch) headers['If-Match'] = opts.ifMatch
  if (opts.idempotencyKey) headers['Idempotency-Key'] = opts.idempotencyKey
  let res: Response
  try {
    res = await fetch(url, {
      method,
      headers,
      body: opts.body === undefined ? undefined : JSON.stringify(opts.body),
      credentials: 'same-origin',
      signal: opts.signal,
    })
  } catch (e) {
    if ((e as Error).name === 'AbortError') throw e
    throw new ApiError(0, 'network_error', 'PlayHead could not be reached. Check that the server is running and try again.')
  }
  if (res.status === 204) return undefined as T
  const text = await res.text()
  const data = text ? safeJSON(text) : undefined
  if (!res.ok) throw errorFromResponse(res.status, data, res.headers.get('X-Request-ID') ?? undefined)
  const etag = res.headers.get('ETag')
  if (etag && data && typeof data === 'object' && !Array.isArray(data)) {
    Object.defineProperty(data, '__etag', { value: etag, enumerable: false })
  }
  if (res.headers.get('Idempotent-Replayed') === 'true' && data && typeof data === 'object' && !Array.isArray(data)) {
    Object.defineProperty(data, '__replayed', { value: true, enumerable: false })
  }
  return data as T
}

/** errorFromResponse turns a failed response (its parsed body and request id header) into an ApiError. */
function errorFromResponse(status: number, data: unknown, headerRequestId?: string): ApiError {
  const e = (data as { error?: { code?: string; message?: string; request_id?: string; details?: unknown } } | undefined)?.error
  return new ApiError(status, e?.code ?? 'error', e?.message ?? `Request failed (HTTP ${status})`, e?.request_id ?? headerRequestId, e?.details)
}

export interface UploadOptions {
  method?: string
  query?: RequestOptions['query']
  /** Sent as `Content-Type`; default `application/octet-stream`. */
  contentType?: string
  /** Called as the browser sends the body, with 0..1. */
  onProgress?: (fraction: number) => void
  signal?: AbortSignal
}

/**
 * upload sends a file as the raw request body (not multipart, not JSON) and
 * resolves with the parsed JSON answer. It uses XMLHttpRequest because `fetch`
 * cannot report upload progress, and sends the same credentials, CSRF token and
 * error handling as `api()`.
 */
export function upload<T>(path: string, body: Blob, opts: UploadOptions = {}): Promise<T> {
  const url = new URL(API_PREFIX + path, window.location.origin)
  for (const [k, v] of Object.entries(opts.query ?? {})) {
    if (v !== undefined && v !== null && v !== '') url.searchParams.set(k, String(v))
  }
  return new Promise<T>((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open(opts.method ?? 'POST', url.toString())
    xhr.withCredentials = true
    xhr.setRequestHeader('Accept', 'application/json')
    xhr.setRequestHeader('Content-Type', opts.contentType ?? 'application/octet-stream')
    if (csrf) xhr.setRequestHeader('X-CSRF-Token', csrf)
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) opts.onProgress?.(Math.min(1, e.loaded / e.total))
    }
    xhr.onload = () => {
      const data = xhr.responseText ? safeJSON(xhr.responseText) : undefined
      if (xhr.status >= 200 && xhr.status < 300) resolve(data as T)
      else reject(errorFromResponse(xhr.status, data, xhr.getResponseHeader('X-Request-ID') ?? undefined))
    }
    xhr.onerror = () => reject(new ApiError(0, 'network_error', 'PlayHead could not be reached. Check that the server is running and try again.'))
    xhr.onabort = () => reject(new DOMException('Upload cancelled', 'AbortError'))
    if (opts.signal) {
      if (opts.signal.aborted) return reject(new DOMException('Upload cancelled', 'AbortError'))
      opts.signal.addEventListener('abort', () => xhr.abort(), { once: true })
    }
    xhr.send(body)
  })
}

function safeJSON(t: string): unknown {
  try {
    return JSON.parse(t)
  } catch {
    return undefined
  }
}

/** etagOf returns the ETag captured from the response that produced obj. */
export function etagOf(obj: unknown): string | undefined {
  return (obj as { __etag?: string } | undefined)?.__etag
}

/** wasReplayed tells a create the server had already applied (same Idempotency-Key: 200 with `Idempotent-Replayed`) from a new one. */
export function wasReplayed(obj: unknown): boolean {
  return (obj as { __replayed?: boolean } | undefined)?.__replayed === true
}

/** errorMessage returns a user-facing message with the request id for support. */
export function errorMessage(e: unknown): string {
  if (e instanceof ApiError) return e.requestId ? `${e.message} (request ${e.requestId})` : e.message
  return 'Something went wrong. Try again.'
}
