import { afterEach, describe, expect, it, vi } from 'vitest'
import { z } from 'zod'

import { ApiError, apiGet, apiSend, registerSsrRequestHeaderReader } from './http.ts'

afterEach(() => {
  registerSsrRequestHeaderReader(undefined)
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
})

describe('apiGet SSR x-forwarded-for and pc_guest forwarding', () => {
  it('forwards non-empty x-forwarded-for and isolated pc_guest cookie in SSR mode when reader is registered', async () => {
    vi.stubEnv('SSR', true)
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValue(new Response(JSON.stringify({ ok: true }), { status: 200 }))
    vi.stubGlobal('fetch', fetchMock)

    registerSsrRequestHeaderReader((name) => {
      if (name === 'x-forwarded-for') return ' 203.0.113.45 '
      if (name === 'cookie') return 'admin_token=secret; pc_guest=tok-123; theme=dark'
      return undefined
    })

    const res = await apiGet('/v1/merchants', z.object({ ok: z.boolean() }))
    expect(res).toEqual({ ok: true })
    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [, init] = fetchMock.mock.calls[0]!
    const headers = new Headers(init?.headers)
    expect(headers.get('x-forwarded-for')).toBe('203.0.113.45')
    expect(headers.get('cookie')).toBe('pc_guest=tok-123')
  })

  it('omits empty x-forwarded-for, strips non-guest cookies, and ignores reader errors', async () => {
    vi.stubEnv('SSR', true)
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(new Response(JSON.stringify({ ok: true }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ ok: true }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ ok: true }), { status: 200 }))
    vi.stubGlobal('fetch', fetchMock)

    registerSsrRequestHeaderReader(() => '   ')
    await apiGet('/v1/merchants', z.object({ ok: z.boolean() }))
    expect(new Headers(fetchMock.mock.calls[0]?.[1]?.headers).get('x-forwarded-for')).toBeNull()

    registerSsrRequestHeaderReader((name) => (name === 'cookie' ? 'admin_token=secret; pc_guest_other=bad' : undefined))
    await apiGet('/v1/merchants', z.object({ ok: z.boolean() }))
    expect(new Headers(fetchMock.mock.calls[1]?.[1]?.headers).get('cookie')).toBeNull()

    registerSsrRequestHeaderReader(() => {
      throw new Error('no active request')
    })
    await apiGet('/v1/merchants', z.object({ ok: z.boolean() }))
    expect(new Headers(fetchMock.mock.calls[2]?.[1]?.headers).get('x-forwarded-for')).toBeNull()
  })
})

describe('ApiError parsing and apiSend', () => {
  it('parses JSON { error, retry_after_seconds } and Retry-After header on 409, 429, and 503', async () => {
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ error: 'feedback is not accepted for ended or expired offers' }), {
          status: 409,
          headers: { 'content-type': 'application/json' },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ error: 'rate limit exceeded', retry_after_seconds: 42 }), {
          status: 429,
          headers: { 'content-type': 'application/json', 'retry-after': '42' },
        }),
      )
      .mockResolvedValueOnce(
        new Response('gateway rate limited', {
          status: 429,
          headers: { 'retry-after': '15' },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ error: 'submission queue is full' }), {
          status: 503,
          headers: { 'content-type': 'application/json' },
        }),
      )
    vi.stubGlobal('fetch', fetchMock)

    await expect(apiSend('POST', '/v1/offers/123/feedback', { verdict: 'worked' }, z.unknown())).rejects.toMatchObject({
      name: 'ApiError',
      status: 409,
      path: '/v1/offers/123/feedback',
      serverMessage: 'feedback is not accepted for ended or expired offers',
      retryAfterSeconds: undefined,
    })

    await expect(apiSend('POST', '/v1/submissions', { code: 'TEST' }, z.unknown())).rejects.toMatchObject({
      name: 'ApiError',
      status: 429,
      path: '/v1/submissions',
      serverMessage: 'rate limit exceeded',
      retryAfterSeconds: 42,
    })

    await expect(apiGet('/v1/search?q=test', z.unknown())).rejects.toMatchObject({
      name: 'ApiError',
      status: 429,
      path: '/v1/search?q=test',
      serverMessage: undefined,
      retryAfterSeconds: 15,
    })

    await expect(apiSend('POST', '/v1/submissions', { code: 'TEST' }, z.unknown())).rejects.toMatchObject({
      name: 'ApiError',
      status: 503,
      serverMessage: 'submission queue is full',
    })

    const legacyConstructed = new ApiError(404, '/v1/merchants/unknown')
    expect(legacyConstructed.status).toBe(404)
    expect(legacyConstructed.path).toBe('/v1/merchants/unknown')
    expect(legacyConstructed.serverMessage).toBeUndefined()
    expect(legacyConstructed.retryAfterSeconds).toBeUndefined()
  })

  it('sends empty-body POST without content-type when body is undefined (e.g. /v1/guest/session)', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response(JSON.stringify({ expires_at: '2027-03-13T12:00:00Z' }), {
        status: 201,
        headers: { 'content-type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const session = await apiSend('POST', '/v1/guest/session', undefined, z.object({ expires_at: z.string() }))
    expect(session).toEqual({ expires_at: '2027-03-13T12:00:00Z' })

    const [, init] = fetchMock.mock.calls[0]!
    expect(init?.method).toBe('POST')
    expect(init?.credentials).toBe('same-origin')
    expect(init?.body).toBeUndefined()
    expect(new Headers(init?.headers).get('content-type')).toBeNull()
    expect(new Headers(init?.headers).get('accept')).toBe('application/json')
  })
})
