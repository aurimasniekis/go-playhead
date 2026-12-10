import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError, setCSRFToken, upload } from './client'

afterEach(() => vi.restoreAllMocks())

describe('api client', () => {
  it('maps the error envelope and field errors', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(JSON.stringify({ error: { code: 'validation_failed', message: 'Invalid', request_id: 'req_1', details: { fields: [{ field: 'name', location: 'body.name', message: 'required' }] } } }), { status: 422 }),
    )
    const err = (await api('/x', { method: 'POST', body: {} }).catch((e: unknown) => e)) as ApiError
    expect(err).toBeInstanceOf(ApiError)
    expect(err.code).toBe('validation_failed')
    expect(err.fieldErrors()).toEqual({ name: 'required' })
    expect(err.requestId).toBe('req_1')
  })
  it('sends the CSRF token and If-Match on writes', async () => {
    const f = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(null, { status: 204 }))
    setCSRFToken('tok')
    await api('/x', { method: 'PATCH', body: { a: 1 }, ifMatch: '"r2"' })
    const init = f.mock.calls[0]![1]!
    const h = init.headers as Record<string, string>
    expect(h['X-CSRF-Token']).toBe('tok')
    expect(h['If-Match']).toBe('"r2"')
  })
  it('reports network failures as a typed error', async () => {
    vi.spyOn(globalThis, 'fetch').mockRejectedValue(new TypeError('failed'))
    const err = (await api('/x').catch((e: unknown) => e)) as ApiError
    expect(err.code).toBe('network_error')
  })
})

describe('upload', () => {
  class FakeXHR {
    static last: FakeXHR
    status = 0
    responseText = ''
    withCredentials = false
    headers: Record<string, string> = {}
    method = ''
    url = ''
    sent: unknown
    upload: { onprogress?: (e: { lengthComputable: boolean; loaded: number; total: number }) => void } = {}
    onload?: () => void
    onerror?: () => void
    onabort?: () => void
    constructor() {
      FakeXHR.last = this
    }
    open(m: string, u: string) {
      this.method = m
      this.url = u
    }
    setRequestHeader(k: string, v: string) {
      this.headers[k] = v
    }
    getResponseHeader() {
      return 'req_9'
    }
    send(b: unknown) {
      this.sent = b
    }
    abort() {
      this.onabort?.()
    }
  }
  afterEach(() => vi.unstubAllGlobals())

  it('sends the raw body with credentials and the CSRF token, and reports progress', async () => {
    vi.stubGlobal('XMLHttpRequest', FakeXHR)
    setCSRFToken('tok')
    const file = new Blob(['abc'])
    const seen: number[] = []
    const p = upload<{ id: string }>('/imports', file, { query: { filename: 'a b.zip' }, onProgress: (f) => seen.push(f) })
    const x = FakeXHR.last
    x.upload.onprogress?.({ lengthComputable: true, loaded: 1, total: 4 })
    x.status = 201
    x.responseText = '{"id":"imp_1"}'
    x.onload?.()
    await expect(p).resolves.toEqual({ id: 'imp_1' })
    expect(x.url).toContain('/api/v1/imports?filename=a+b.zip')
    expect(x.withCredentials).toBe(true)
    expect(x.headers['X-CSRF-Token']).toBe('tok')
    expect(x.headers['Content-Type']).toBe('application/octet-stream')
    expect(x.sent).toBe(file)
    expect(seen).toEqual([0.25])
  })
  it('maps the error envelope', async () => {
    vi.stubGlobal('XMLHttpRequest', FakeXHR)
    const p = upload('/imports', new Blob(['x']))
    const x = FakeXHR.last
    x.status = 409
    x.responseText = '{"error":{"code":"conflict","message":"Already uploaded"}}'
    x.onload?.()
    const err = (await p.catch((e: unknown) => e)) as ApiError
    expect(err).toBeInstanceOf(ApiError)
    expect([err.status, err.code, err.message, err.requestId]).toEqual([409, 'conflict', 'Already uploaded', 'req_9'])
  })
})
