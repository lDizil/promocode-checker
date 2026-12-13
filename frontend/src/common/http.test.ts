import { afterEach, describe, expect, it, vi } from 'vitest'
import { z } from 'zod'

import { apiGet, registerSsrRequestHeaderReader } from './http.ts'

afterEach(() => {
  registerSsrRequestHeaderReader(undefined)
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
})

describe('apiGet SSR x-forwarded-for forwarding', () => {
  it('forwards non-empty x-forwarded-for in SSR mode when reader is registered', async () => {
    vi.stubEnv('SSR', true)
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValue(new Response(JSON.stringify({ ok: true }), { status: 200 }))
    vi.stubGlobal('fetch', fetchMock)

    registerSsrRequestHeaderReader((name) => (name === 'x-forwarded-for' ? ' 203.0.113.45 ' : undefined))

    const res = await apiGet('/v1/merchants', z.object({ ok: z.boolean() }))
    expect(res).toEqual({ ok: true })
    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [, init] = fetchMock.mock.calls[0]!
    expect(new Headers(init?.headers).get('x-forwarded-for')).toBe('203.0.113.45')
  })

  it('omits empty x-forwarded-for and ignores reader errors', async () => {
    vi.stubEnv('SSR', true)
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(new Response(JSON.stringify({ ok: true }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ ok: true }), { status: 200 }))
    vi.stubGlobal('fetch', fetchMock)

    registerSsrRequestHeaderReader(() => '   ')
    await apiGet('/v1/merchants', z.object({ ok: z.boolean() }))
    expect(new Headers(fetchMock.mock.calls[0]?.[1]?.headers).get('x-forwarded-for')).toBeNull()

    registerSsrRequestHeaderReader(() => {
      throw new Error('no active request')
    })
    await apiGet('/v1/merchants', z.object({ ok: z.boolean() }))
    expect(new Headers(fetchMock.mock.calls[1]?.[1]?.headers).get('x-forwarded-for')).toBeNull()
  })
})
