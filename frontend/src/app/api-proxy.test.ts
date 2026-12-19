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

  it('rejects non-GET/HEAD methods on non-whitelisted paths with 405 without calling fetch', async () => {
    const fetchSpy = vi.fn<typeof fetch>()
    vi.stubGlobal('fetch', fetchSpy)

    for (const path of [
      '/api/v1/merchants',
      '/api/v1/admin/merchants',
      '/api/v1/guest/session/',
      '/api/v1/offers/not-a-uuid/feedback',
      '/api/v1/offers/11111111-1111-1111-1111-111111111111/feedback/',
      '/api/v1/offers/11111111-1111-1111-1111-111111111111/feedback/extra',
      '/api/v1/offers/11111111-1111-1111-1111-111111111111%2f11111111-1111-1111-1111-111111111111/feedback',
    ]) {
      for (const method of ['POST', 'PATCH', 'DELETE']) {
        const response = await proxyApiRequest(
          new Request(`http://127.0.0.1:3011${path}`, { method }),
          'http://127.0.0.1:8080',
        )
        expect(response?.status).toBe(405)
        expect(response?.headers.get('allow')).toBe('GET, HEAD')
      }
    }
    expect(fetchSpy).not.toHaveBeenCalled()
  })

  it('allows POST /api/v1/guest/session for same-origin and rejects non-POST with Allow: POST', async () => {
    const upstreamHeaders = new Headers({
      'content-type': 'application/json',
      'cache-control': 'no-store',
      'retry-after': '42',
      'ratelimit-limit': '30',
      'ratelimit-remaining': '0',
      'ratelimit-reset': '60',
      'ratelimit-policy': '30;w=60',
    })
    upstreamHeaders.append('set-cookie', 'pc_guest=token123; Path=/; HttpOnly; SameSite=Lax')
    upstreamHeaders.append('set-cookie', 'pc_guest_other=evil; Path=/')
    upstreamHeaders.append('set-cookie', 'session=secret; Path=/')

    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response(JSON.stringify({ expires_at: '2027-03-13T12:00:00Z' }), {
        status: 201,
        headers: upstreamHeaders,
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    for (const method of ['GET', 'HEAD', 'PUT', 'PATCH', 'DELETE']) {
      const badMethod = await proxyApiRequest(
        new Request('http://127.0.0.1:3011/api/v1/guest/session', { method }),
        'http://127.0.0.1:8080',
      )
      expect(badMethod?.status).toBe(405)
      expect(badMethod?.headers.get('allow')).toBe('POST')
    }
    expect(fetchMock).not.toHaveBeenCalled()

    const req = new Request('http://127.0.0.1:3011/api/v1/guest/session', {
      method: 'POST',
      headers: {
        accept: 'application/json',
        origin: 'http://127.0.0.1:3011',
        'sec-fetch-site': 'same-origin',
        'content-type': 'application/json',
        'x-forwarded-for': '1.2.3.4',
        authorization: 'Bearer admin-secret',
        cookie: 'theme=dark; pc_guest=first; other=x; pc_guest=second',
      },
    })

    const res = await proxyApiRequest(req, 'http://127.0.0.1:8080')
    expect(res?.status).toBe(201)
    expect(await res?.json()).toEqual({ expires_at: '2027-03-13T12:00:00Z' })

    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [target, init] = fetchMock.mock.calls[0]!
    expect(String(target)).toBe('http://127.0.0.1:8080/api/v1/guest/session')
    expect(init?.method).toBe('POST')
    expect(init?.body).toBeInstanceOf(Uint8Array)
    expect(init?.body).toHaveLength(0)

    const forwardedHeaders = new Headers(init?.headers)
    expect(forwardedHeaders.get('cookie')).toBe('pc_guest=first; pc_guest=second')
    expect(forwardedHeaders.get('content-type')).toBeNull()
    expect(forwardedHeaders.get('origin')).toBeNull()
    expect(forwardedHeaders.get('sec-fetch-site')).toBeNull()
    expect(forwardedHeaders.get('x-forwarded-for')).toBeNull()
    expect(forwardedHeaders.get('authorization')).toBeNull()

    expect(res?.headers.getSetCookie()).toEqual(['pc_guest=token123; Path=/; HttpOnly; SameSite=Lax'])
    expect(res?.headers.get('retry-after')).toBe('42')
    expect(res?.headers.get('ratelimit-limit')).toBe('30')
    expect(res?.headers.get('ratelimit-remaining')).toBe('0')
    expect(res?.headers.get('ratelimit-reset')).toBe('60')
    expect(res?.headers.get('ratelimit-policy')).toBe('30;w=60')
  })

  it('forwards non-empty POST body with content-type, upstream Allow header, and trusts same-origin Sec-Fetch-Site behind TLS proxy', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response(JSON.stringify({ error: 'method not allowed' }), {
        status: 405,
        headers: {
          'content-type': 'application/json',
          allow: 'POST, OPTIONS',
        },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const payload = JSON.stringify({ probe: true })
    const res = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/guest/session', {
        method: 'POST',
        headers: {
          origin: 'https://promocode.example',
          'sec-fetch-site': 'same-origin',
          'content-type': 'application/json',
        },
        body: payload,
      }),
      'http://127.0.0.1:8080',
    )

    expect(res?.status).toBe(405)
    expect(res?.headers.get('allow')).toBe('POST, OPTIONS')
    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [, init] = fetchMock.mock.calls[0]!
    const forwardedHeaders = new Headers(init?.headers)
    expect(forwardedHeaders.get('content-type')).toBe('application/json')
    expect(new TextDecoder().decode(init?.body as Uint8Array)).toBe(payload)
  })

  it('rejects cross-origin POST and payloads exceeding 64 KiB without calling fetch', async () => {
    const fetchSpy = vi.fn<typeof fetch>()
    vi.stubGlobal('fetch', fetchSpy)

    const badOrigin = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/guest/session', {
        method: 'POST',
        headers: { origin: 'https://evil.example' },
      }),
      'http://127.0.0.1:8080',
    )
    expect(badOrigin?.status).toBe(403)

    const badFetchSite = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/guest/session', {
        method: 'POST',
        headers: { 'sec-fetch-site': 'same-site' },
      }),
      'http://127.0.0.1:8080',
    )
    expect(badFetchSite?.status).toBe(403)

    const oversized = new Uint8Array(64 * 1024 + 1)
    const tooLarge = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/guest/session', {
        method: 'POST',
        body: oversized,
      }),
      'http://127.0.0.1:8080',
    )
    expect(tooLarge?.status).toBe(413)
    expect(await tooLarge?.json()).toEqual({ error: 'request body exceeds 64 KiB' })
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

  it('proxies same-origin POST /api/v1/submissions with 64 KiB bound, CSRF check, and pc_guest cookie isolation', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response(JSON.stringify({ id: 'sub-1', status: 'pending', merchant_name: 'Shop', merchant_slug: null }), {
        status: 201,
        headers: {
          'content-type': 'application/json',
          'set-cookie': 'pc_guest=tok-123; Path=/; HttpOnly; Secure; SameSite=Lax',
        },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const payload = JSON.stringify({
      merchant_name: 'Shop',
      merchant_slug: null,
      code: 'SAVE10',
      value: '10%',
      source_kind: 'site',
      not_personal: true,
    })
    const ok = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/submissions', {
        method: 'POST',
        headers: {
          origin: 'http://127.0.0.1:3011',
          'content-type': 'application/json',
          cookie: 'session=secret; pc_guest=prev-tok',
        },
        body: payload,
      }),
      'http://127.0.0.1:8080',
    )
    expect(ok?.status).toBe(201)
    expect(ok?.headers.get('set-cookie')).toContain('pc_guest=tok-123')
    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [, init] = fetchMock.mock.calls[0]!
    expect(new Headers(init?.headers).get('cookie')).toBe('pc_guest=prev-tok')

    const getRes = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/submissions'),
      'http://127.0.0.1:8080',
    )
    expect(getRes?.status).toBe(405)
    expect(getRes?.headers.get('allow')).toBe('POST')

    const badOrigin = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/submissions', {
        method: 'POST',
        headers: { origin: 'https://evil.example', 'content-type': 'application/json' },
        body: payload,
      }),
      'http://127.0.0.1:8080',
    )
    expect(badOrigin?.status).toBe(403)

    const tooLarge = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/submissions', {
        method: 'POST',
        headers: { origin: 'http://127.0.0.1:3011', 'content-type': 'application/json' },
        body: new Uint8Array(64 * 1024 + 1),
      }),
      'http://127.0.0.1:8080',
    )
    expect(tooLarge?.status).toBe(413)
  })

  it('allows POST /api/v1/offers/{id}/feedback for same-origin and preserves pc_guest isolation and 64 KiB cap', async () => {
    const offerId = '11111111-2222-3333-4444-555555555555'
    const feedbackPath = `/api/v1/offers/${offerId}/feedback`
    const payload = { offer_id: offerId, verdict: 'failed', reason: 'min_order', score: 58 }

    const upstreamHeaders = new Headers({
      'content-type': 'application/json',
      'cache-control': 'no-store',
      'retry-after': '12',
      'ratelimit-limit': '10',
      'ratelimit-remaining': '9',
      'ratelimit-reset': '360',
      'ratelimit-policy': '10;w=3600',
    })
    upstreamHeaders.append('set-cookie', 'pc_guest=lazy-token; Path=/; HttpOnly; SameSite=Lax')
    upstreamHeaders.append('set-cookie', 'other_cookie=drop; Path=/')

    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response(JSON.stringify(payload), {
        status: 200,
        headers: upstreamHeaders,
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    for (const method of ['GET', 'HEAD', 'PUT', 'PATCH', 'DELETE']) {
      const badMethod = await proxyApiRequest(
        new Request(`http://127.0.0.1:3011${feedbackPath}`, { method }),
        'http://127.0.0.1:8080',
      )
      expect(badMethod?.status).toBe(405)
      expect(badMethod?.headers.get('allow')).toBe('POST')
    }

    const crossOrigin = await proxyApiRequest(
      new Request(`http://127.0.0.1:3011${feedbackPath}`, {
        method: 'POST',
        headers: {
          origin: 'https://evil.example',
          'sec-fetch-site': 'cross-site',
          'content-type': 'application/json',
        },
        body: JSON.stringify({ verdict: 'worked' }),
      }),
      'http://127.0.0.1:8080',
    )
    expect(crossOrigin?.status).toBe(403)
    expect(fetchMock).not.toHaveBeenCalled()

    const oversized = new Uint8Array(64 * 1024 + 1)
    const tooLarge = await proxyApiRequest(
      new Request(`http://127.0.0.1:3011${feedbackPath}`, {
        method: 'POST',
        headers: {
          origin: 'http://127.0.0.1:3011',
          'content-type': 'application/json',
        },
        body: oversized,
      }),
      'http://127.0.0.1:8080',
    )
    expect(tooLarge?.status).toBe(413)
    expect(await tooLarge?.json()).toEqual({ error: 'request body exceeds 64 KiB' })
    expect(fetchMock).not.toHaveBeenCalled()

    const validReq = new Request(`http://127.0.0.1:3011${feedbackPath}`, {
      method: 'POST',
      headers: {
        accept: 'application/json',
        origin: 'http://127.0.0.1:3011',
        'sec-fetch-site': 'same-origin',
        'content-type': 'application/json',
        authorization: 'Bearer admin-secret',
        cookie: 'session=secret; pc_guest=existing-tok',
      },
      body: JSON.stringify({ verdict: 'failed', reason: 'min_order', comment: 'От 3000 ₽' }),
    })

    const res = await proxyApiRequest(validReq, 'http://127.0.0.1:8080')
    expect(res?.status).toBe(200)
    expect(await res?.json()).toEqual(payload)
    expect(fetchMock).toHaveBeenCalledTimes(1)

    const [upstreamTarget, upstreamInit] = fetchMock.mock.calls[0]!
    expect(String(upstreamTarget)).toBe(`http://127.0.0.1:8080${feedbackPath}`)
    const sentHeaders = upstreamInit?.headers as Headers
    expect(sentHeaders.get('cookie')).toBe('pc_guest=existing-tok')
    expect(sentHeaders.get('content-type')).toBe('application/json')
    expect(sentHeaders.get('authorization')).toBeNull()

    const setCookies = res?.headers.getSetCookie?.() ?? []
    expect(setCookies).toEqual(['pc_guest=lazy-token; Path=/; HttpOnly; SameSite=Lax'])
    expect(res?.headers.get('ratelimit-policy')).toBe('10;w=3600')
  })

  it('proxies same-origin POST /api/v1/checks with CSRF, 64 KiB cap, pc_guest isolation, and rate-limit headers', async () => {
    const checkId = '44444444-4444-4444-8444-444444444401'
    const merchantId = '55555555-5555-4555-8555-555555555501'
    const upstreamHeaders = new Headers({
      'content-type': 'application/json',
      'cache-control': 'no-store',
      'retry-after': '30',
      'ratelimit-limit': '15',
      'ratelimit-remaining': '14',
      'ratelimit-reset': '3600',
      'ratelimit-policy': '15;w=86400',
    })
    upstreamHeaders.append('set-cookie', 'pc_guest=check-tok-1; Path=/; HttpOnly; Secure; SameSite=Lax')
    upstreamHeaders.append('set-cookie', 'other=drop; Path=/')

    const rateLimitHeaders = new Headers({
      'content-type': 'application/json',
      'cache-control': 'no-store',
      'retry-after': '45',
      'ratelimit-limit': '5',
      'ratelimit-remaining': '0',
      'ratelimit-reset': '45',
      'ratelimit-policy': '5;w=3600',
    })

    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            id: checkId,
            merchant_id: merchantId,
            merchant_name: 'Яндекс Лавка',
            code: 'LAVKA300',
            is_in_catalog: false,
            status: 'queued',
            cached: false,
            coalesced: false,
            platform: 'web',
            customer_type: 'all',
            region: 'RU-MOW',
            created_at: '2026-12-19T12:00:00Z',
          }),
          { status: 202, headers: upstreamHeaders },
        ),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ error: 'rate limit exceeded', retry_after_seconds: 45 }), {
          status: 429,
          headers: rateLimitHeaders,
        }),
      )
    vi.stubGlobal('fetch', fetchMock)

    for (const method of ['GET', 'HEAD', 'PUT', 'PATCH', 'DELETE']) {
      const badMethod = await proxyApiRequest(
        new Request('http://127.0.0.1:3011/api/v1/checks', { method }),
        'http://127.0.0.1:8080',
      )
      expect(badMethod?.status).toBe(405)
      expect(badMethod?.headers.get('allow')).toBe('POST')
    }

    const trailingSlashPost = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/checks/', {
        method: 'POST',
        headers: { origin: 'http://127.0.0.1:3011', 'content-type': 'application/json' },
        body: '{}',
      }),
      'http://127.0.0.1:8080',
    )
    expect(trailingSlashPost?.status).toBe(405)
    expect(trailingSlashPost?.headers.get('allow')).toBe('GET, HEAD')

    const crossOrigin = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/checks', {
        method: 'POST',
        headers: {
          origin: 'https://evil.example',
          'sec-fetch-site': 'cross-site',
          'content-type': 'application/json',
        },
        body: JSON.stringify({ merchant_id: merchantId, code: 'LAVKA300' }),
      }),
      'http://127.0.0.1:8080',
    )
    expect(crossOrigin?.status).toBe(403)

    const badOriginWithoutFetchSite = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/checks', {
        method: 'POST',
        headers: {
          origin: 'https://evil.example',
          'content-type': 'application/json',
        },
        body: JSON.stringify({ merchant_id: merchantId, code: 'LAVKA300' }),
      }),
      'http://127.0.0.1:8080',
    )
    expect(badOriginWithoutFetchSite?.status).toBe(403)

    const tooLarge = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/checks', {
        method: 'POST',
        headers: {
          origin: 'http://127.0.0.1:3011',
          'sec-fetch-site': 'same-origin',
          'content-type': 'application/json',
        },
        body: new Uint8Array(64 * 1024 + 1),
      }),
      'http://127.0.0.1:8080',
    )
    expect(tooLarge?.status).toBe(413)
    expect(await tooLarge?.json()).toEqual({ error: 'request body exceeds 64 KiB' })
    expect(fetchMock).not.toHaveBeenCalled()

    const payload = JSON.stringify({
      merchant_id: merchantId,
      code: 'LAVKA300',
      platform: 'web',
      customer_type: 'all',
      region: 'RU-MOW',
    })
    const okRes = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/checks', {
        method: 'POST',
        headers: {
          accept: 'application/json',
          origin: 'http://127.0.0.1:3011',
          'sec-fetch-site': 'same-origin',
          'content-type': 'application/json',
          authorization: 'Bearer leak-attempt',
          cookie: 'session=secret; pc_guest=existing-guest',
        },
        body: payload,
      }),
      'http://127.0.0.1:8080',
    )
    expect(okRes?.status).toBe(202)
    expect(okRes?.headers.get('cache-control')).toBe('no-store')
    expect(okRes?.headers.getSetCookie?.() ?? []).toEqual([
      'pc_guest=check-tok-1; Path=/; HttpOnly; Secure; SameSite=Lax',
    ])
    expect(okRes?.headers.get('ratelimit-policy')).toBe('15;w=86400')

    const [upstreamTarget, upstreamInit] = fetchMock.mock.calls[0]!
    expect(String(upstreamTarget)).toBe('http://127.0.0.1:8080/api/v1/checks')
    const sentHeaders = new Headers(upstreamInit?.headers)
    expect(sentHeaders.get('cookie')).toBe('pc_guest=existing-guest')
    expect(sentHeaders.get('content-type')).toBe('application/json')
    expect(sentHeaders.get('authorization')).toBeNull()

    const limitedRes = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/checks', {
        method: 'POST',
        headers: {
          origin: 'http://127.0.0.1:3011',
          'sec-fetch-site': 'same-origin',
          'content-type': 'application/json',
        },
        body: payload,
      }),
      'http://127.0.0.1:8080',
    )
    expect(limitedRes?.status).toBe(429)
    expect(limitedRes?.headers.get('retry-after')).toBe('45')
    expect(limitedRes?.headers.get('ratelimit-limit')).toBe('5')
    expect(limitedRes?.headers.get('ratelimit-remaining')).toBe('0')
    expect(limitedRes?.headers.get('ratelimit-reset')).toBe('45')
    expect(limitedRes?.headers.get('ratelimit-policy')).toBe('5;w=3600')
    expect(limitedRes?.headers.get('cache-control')).toBe('no-store')
  })

  it('proxies GET /api/v1/checks/merchants and GET /api/v1/checks/{id} while rejecting POST on them', async () => {
    const checkId = '44444444-4444-4444-8444-444444444402'
    const statusHeaders = new Headers({
      'content-type': 'application/json',
      'cache-control': 'no-store',
    })
    statusHeaders.append('set-cookie', 'pc_guest=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax')
    statusHeaders.append('set-cookie', 'evil=1; Path=/')

    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ enabled: true, items: [] }), {
          status: 200,
          headers: { 'content-type': 'application/json', 'cache-control': 'no-store' },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ id: checkId, status: 'applied' }), {
          status: 200,
          headers: statusHeaders,
        }),
      )
    vi.stubGlobal('fetch', fetchMock)

    const merchantsRes = await proxyApiRequest(
      new Request('http://127.0.0.1:3011/api/v1/checks/merchants', { method: 'GET' }),
      'http://127.0.0.1:8080',
    )
    expect(merchantsRes?.status).toBe(200)
    expect(await merchantsRes?.json()).toEqual({ enabled: true, items: [] })

    const statusRes = await proxyApiRequest(
      new Request(`http://127.0.0.1:3011/api/v1/checks/${checkId}`, {
        method: 'GET',
        headers: {
          cookie: 'session=secret; pc_guest=broken-tok',
        },
      }),
      'http://127.0.0.1:8080',
    )
    expect(statusRes?.status).toBe(200)
    expect(statusRes?.headers.get('cache-control')).toBe('no-store')
    expect(statusRes?.headers.getSetCookie?.() ?? []).toEqual(['pc_guest=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax'])

    const [, statusInit] = fetchMock.mock.calls[1]!
    expect(new Headers(statusInit?.headers).get('cookie')).toBe('pc_guest=broken-tok')

    for (const path of ['/api/v1/checks/merchants', `/api/v1/checks/${checkId}`]) {
      const postNotAllowed = await proxyApiRequest(
        new Request(`http://127.0.0.1:3011${path}`, { method: 'POST', body: '{}' }),
        'http://127.0.0.1:8080',
      )
      expect(postNotAllowed?.status).toBe(405)
      expect(postNotAllowed?.headers.get('allow')).toBe('GET, HEAD')
    }
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })
})
