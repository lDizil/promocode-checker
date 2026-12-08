import { afterEach, describe, expect, it, vi } from 'vitest'

import { proxyApiRequest } from './api-proxy.ts'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('proxyApiRequest', () => {
  it('returns null for non-/api/v1/ requests without calling fetch', async () => {
    const fetchSpy = vi.fn<typeof fetch>()
    vi.stubGlobal('fetch', fetchSpy)

    await expect(proxyApiRequest(new Request('http://127.0.0.1:3011/'))).resolves.toBeNull()
    await expect(proxyApiRequest(new Request('http://127.0.0.1:3011/api/merchants'))).resolves.toBeNull()
    await expect(proxyApiRequest(new Request('http://127.0.0.1:3011/health'))).resolves.toBeNull()
    expect(fetchSpy).not.toHaveBeenCalled()
  })

  it('forwards GET and HEAD /api/v1/* requests with safe headers only', async () => {
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ items: [], limit: 100, offset: 0, has_more: false }), {
          status: 200,
          headers: {
            'content-type': 'application/json',
            'cache-control': 'public, max-age=60',
            etag: '"v1"',
            'last-modified': 'Tue, 08 Dec 2026 12:00:00 GMT',
            'content-encoding': 'gzip',
            'content-length': '999',
            'set-cookie': 'secret=1',
          },
        }),
      )
      .mockResolvedValueOnce(
        new Response(null, {
          status: 200,
          headers: { 'content-type': 'application/json' },
        }),
      )
    vi.stubGlobal('fetch', fetchMock)

    const request = new Request('http://127.0.0.1:3011/api/v1/merchants?limit=100&offset=0', {
      method: 'GET',
      headers: {
        accept: 'application/json',
        'accept-language': 'ru-RU',
        authorization: 'Bearer secret',
        cookie: 'session=abc',
        host: 'evil.example',
      },
    })

    const response = await proxyApiRequest(request, 'http://127.0.0.1:8080/')
    expect(response).not.toBeNull()
    expect(response?.status).toBe(200)
    expect(await response?.json()).toEqual({ items: [], limit: 100, offset: 0, has_more: false })

    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [target, init] = fetchMock.mock.calls[0]!
    expect(String(target)).toBe('http://127.0.0.1:8080/api/v1/merchants?limit=100&offset=0')
    expect(init?.method).toBe('GET')
    expect(init?.redirect).toBe('manual')
    const forwardedHeaders = new Headers(init?.headers)
    expect(forwardedHeaders.get('accept')).toBe('application/json')
    expect(forwardedHeaders.get('accept-language')).toBe('ru-RU')
    expect(forwardedHeaders.get('authorization')).toBeNull()
    expect(forwardedHeaders.get('cookie')).toBeNull()
    expect(forwardedHeaders.get('host')).toBeNull()

    expect(response?.headers.get('content-type')).toBe('application/json')
    expect(response?.headers.get('cache-control')).toBe('public, max-age=60')
    expect(response?.headers.get('etag')).toBe('"v1"')
    expect(response?.headers.get('last-modified')).toBe('Tue, 08 Dec 2026 12:00:00 GMT')
    expect(response?.headers.get('content-encoding')).toBeNull()
    expect(response?.headers.get('content-length')).toBeNull()
    expect(response?.headers.get('set-cookie')).toBeNull()

    const headResponse = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/promocodes', { method: 'HEAD' }),
      'http://127.0.0.1:8080',
    )
    expect(headResponse?.status).toBe(200)
    expect(fetchMock.mock.calls[1]?.[1]?.method).toBe('HEAD')
  })

  it('rejects path traversal with 404 (and normalized /health with null) without calling fetch', async () => {
    const fetchSpy = vi.fn<typeof fetch>()
    vi.stubGlobal('fetch', fetchSpy)

    const unnormalizedRequest = {
      url: 'http://127.0.0.1:3011/api/v1/../../health',
      method: 'GET',
      headers: new Headers(),
      signal: new AbortController().signal,
    } as Request
    const traversal = await proxyApiRequest(unnormalizedRequest, 'http://127.0.0.1:8080')
    expect(traversal?.status).toBe(404)

    const encodedUnnormalized = {
      url: 'http://127.0.0.1:3011/api/v1/%2e%2e/health',
      method: 'GET',
      headers: new Headers(),
      signal: new AbortController().signal,
    } as Request
    const encodedTraversal = await proxyApiRequest(encodedUnnormalized, 'http://127.0.0.1:8080')
    expect(encodedTraversal?.status).toBe(404)

    const slashEncodedTraversal = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/..%2f..%2fhealth'),
      'http://127.0.0.1:8080',
    )
    expect(slashEncodedTraversal?.status).toBe(404)

    // WHATWG Request resolves `/api/v1/../../health` to `/health` in its constructor.
    const whatwgNormalized = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/../../health'),
      'http://127.0.0.1:8080',
    )
    expect(whatwgNormalized).toBeNull()
    expect(fetchSpy).not.toHaveBeenCalled()
  })

  it('rejects non-GET/HEAD methods with 405 without calling fetch', async () => {
    const fetchSpy = vi.fn<typeof fetch>()
    vi.stubGlobal('fetch', fetchSpy)

    for (const method of ['POST', 'PATCH', 'DELETE']) {
      const response = await proxyApiRequest(
        new Request('http://127.0.0.1:3011/api/v1/merchants', { method }),
        'http://127.0.0.1:8080',
      )
      expect(response?.status).toBe(405)
      expect(response?.headers.get('allow')).toBe('GET, HEAD')
    }
    expect(fetchSpy).not.toHaveBeenCalled()
  })

  it('returns 502 on same-origin loop without calling fetch', async () => {
    const fetchSpy = vi.fn<typeof fetch>()
    vi.stubGlobal('fetch', fetchSpy)

    const response = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/merchants'),
      'http://127.0.0.1:3011',
    )
    expect(response?.status).toBe(502)
    expect(await response?.json()).toEqual({ error: 'invalid api origin' })
    expect(fetchSpy).not.toHaveBeenCalled()
  })

  it('returns 502 when upstream fetch fails', async () => {
    vi.stubGlobal('fetch', vi.fn<typeof fetch>().mockRejectedValue(new TypeError('connect ECONNREFUSED')))

    const response = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/merchants'),
      'http://127.0.0.1:8080',
    )
    expect(response?.status).toBe(502)
    expect(await response?.json()).toEqual({ error: 'upstream unavailable' })
  })
})
