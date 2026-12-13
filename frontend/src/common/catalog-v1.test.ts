import { afterEach, describe, expect, it, vi } from 'vitest'

import {
  fetchAllV1Merchants,
  fetchAllV1PromoCodes,
  fetchV1Merchant,
  fetchV1PromoCode,
  isV1Uuid,
  minorToMajor,
  v1MerchantSchema,
  v1PromoCodeSchema,
  type V1Merchant,
  type V1PromoCode,
} from './catalog-v1.ts'
import { ApiContractError, ApiError } from './http.ts'

const DEMO_MERCHANT: V1Merchant = {
  id: '6336e68e-dd21-41db-96a1-e0f8e01118a1',
  name: 'Demo Food',
  site_url: 'https://food.example',
  description: 'Локальные данные для примера',
  verification_enabled: true,
}

const DEMO_MERCHANT_MINIMAL: V1Merchant = {
  id: '11111111-1111-4111-8111-111111111111',
  name: 'Minimal Shop',
  site_url: '',
  verification_enabled: false,
  verification_message: 'Проверка временно недоступна',
}

const DEMO_PROMO_10: V1PromoCode = {
  id: '50f3288e-21bc-49ef-876c-84b41028c081',
  merchant_id: DEMO_MERCHANT.id,
  code: 'DEMO10',
  category: 'food',
  benefit: { kind: 'percent', value: '10' },
  conditions: {
    customer_type: 'new',
    platform: 'web',
    min_order_minor: 100000,
    min_order_currency: 'RUB',
  },
  apply_url: 'https://food.example/demo10',
  latest_check: {
    method: 'manual',
    status: 'applied',
    finished_at: '2026-12-08T13:35:53.762255Z',
    context: { customer_type: 'new', platform: 'web' },
  },
  verification_enabled: true,
}

const DEMO_PROMO_SHIP: V1PromoCode = {
  id: '6db865f7-3193-4381-830c-62f6f90e4a77',
  merchant_id: DEMO_MERCHANT.id,
  code: 'DEMOSHIP',
  category: 'food',
  benefit: { kind: 'free_shipping' },
  conditions: { customer_type: 'unknown', platform: 'unknown' },
  apply_url: 'https://food.example',
  verification_enabled: false,
  verification_message: 'Проверка временно недоступна',
}

function requestUrl(input: RequestInfo | URL): URL {
  const raw = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url
  return new URL(raw, 'http://localhost:3000')
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('isV1Uuid', () => {
  it('accepts valid lowercase and uppercase UUIDs and rejects slugs or malformed strings', () => {
    expect(isV1Uuid(DEMO_MERCHANT.id)).toBe(true)
    expect(isV1Uuid(DEMO_PROMO_10.id)).toBe(true)
    expect(isV1Uuid('6336E68E-DD21-41DB-96A1-E0F8E01118A1')).toBe(true)

    expect(isV1Uuid('')).toBe(false)
    expect(isV1Uuid('samokat')).toBe(false)
    expect(isV1Uuid('unknown-shop')).toBe(false)
    expect(isV1Uuid('6336e68e-dd21-41db-96a1-e0f8e01118ag')).toBe(false)
    expect(isV1Uuid('6336e68e-dd21-41db-96a1-e0f8e01118a')).toBe(false)
    expect(isV1Uuid(` ${DEMO_MERCHANT.id} `)).toBe(false)
  })
})

describe('minorToMajor', () => {
  it('divides by 100 for standard currencies, 1 for zero-decimal, and 1000 for three-decimal', () => {
    expect(minorToMajor(100000, 'RUB')).toBe(1000)
    expect(minorToMajor(15050, 'RUB')).toBe(150.5)
    expect(minorToMajor(1050, 'USD')).toBe(10.5)
    expect(minorToMajor(1050, ' usd ')).toBe(10.5)

    expect(minorToMajor(500, 'JPY')).toBe(500)
    expect(minorToMajor(1200, 'KRW')).toBe(1200)

    expect(minorToMajor(1500, 'KWD')).toBe(1.5)
    expect(minorToMajor(2250, 'BHD')).toBe(2.25)
  })
})

describe('demo_catalog.sql OpenAPI schemas', () => {
  it('parses exact demo_catalog.sql payloads and empty URLs', () => {
    expect(v1MerchantSchema.parse(DEMO_MERCHANT)).toEqual(DEMO_MERCHANT)
    expect(v1MerchantSchema.parse(DEMO_MERCHANT_MINIMAL)).toEqual(DEMO_MERCHANT_MINIMAL)
    expect(v1PromoCodeSchema.parse(DEMO_PROMO_10)).toEqual(DEMO_PROMO_10)
    expect(v1PromoCodeSchema.parse(DEMO_PROMO_SHIP)).toEqual(DEMO_PROMO_SHIP)
    expect(
      v1PromoCodeSchema.parse({
        ...DEMO_PROMO_SHIP,
        benefit: { kind: 'fixed', value: '150.50', currency: 'RUB' },
        apply_url: '',
      }).apply_url,
    ).toBe('')
  })
})

describe('fetchAllV1Merchants', () => {
  it('loops across has_more pages until has_more is false', async () => {
    const merchant3: V1Merchant = {
      id: '22222222-2222-4222-8222-222222222222',
      name: 'Page Two Shop',
      site_url: 'https://two.example',
      verification_enabled: true,
    }
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({ items: [DEMO_MERCHANT, DEMO_MERCHANT_MINIMAL], limit: 100, offset: 0, has_more: true }),
          { status: 200 },
        ),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ items: [merchant3], limit: 100, offset: 100, has_more: true }), { status: 200 }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ items: [], limit: 100, offset: 200, has_more: false }), { status: 200 }),
      )
    vi.stubGlobal('fetch', fetchMock)

    const controller = new AbortController()
    const items = await fetchAllV1Merchants(controller.signal)

    expect(items).toEqual([DEMO_MERCHANT, DEMO_MERCHANT_MINIMAL, merchant3])
    expect(fetchMock).toHaveBeenCalledTimes(3)
    expect(requestUrl(fetchMock.mock.calls[0]![0]).search).toBe('?limit=100&offset=0')
    expect(requestUrl(fetchMock.mock.calls[1]![0]).search).toBe('?limit=100&offset=100')
    expect(requestUrl(fetchMock.mock.calls[2]![0]).search).toBe('?limit=100&offset=200')
    expect(fetchMock.mock.calls[0]![1]?.signal).toBe(controller.signal)
  })

  it('stops paginating when a page returns empty items even if has_more is true', async () => {
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(new Response(JSON.stringify({ items: [], limit: 100, offset: 0, has_more: true })))
    vi.stubGlobal('fetch', fetchMock)

    await expect(fetchAllV1Merchants()).resolves.toEqual([])
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})

describe('fetchV1Merchant & fetchV1PromoCode', () => {
  it('throws ApiError(404) immediately for non-UUID ids without calling fetch', async () => {
    const fetchSpy = vi.fn<typeof fetch>()
    vi.stubGlobal('fetch', fetchSpy)

    await expect(fetchV1Merchant('samokat')).rejects.toMatchObject({ name: 'ApiError', status: 404 })
    await expect(fetchV1Merchant('')).rejects.toBeInstanceOf(ApiError)
    await expect(fetchV1PromoCode('not-a-uuid')).rejects.toMatchObject({ name: 'ApiError', status: 404 })
    await expect(fetchV1PromoCode('DEMO10')).rejects.toBeInstanceOf(ApiError)
    expect(fetchSpy).not.toHaveBeenCalled()
  })

  it('fetches single UUID merchant and promo code resources and surfaces HTTP errors', async () => {
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(new Response(JSON.stringify(DEMO_MERCHANT), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify(DEMO_PROMO_10), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ error: 'not found' }), { status: 404 }))
    vi.stubGlobal('fetch', fetchMock)

    await expect(fetchV1Merchant(DEMO_MERCHANT.id)).resolves.toEqual(DEMO_MERCHANT)
    await expect(fetchV1PromoCode(DEMO_PROMO_10.id)).resolves.toEqual(DEMO_PROMO_10)
    await expect(fetchV1Merchant(DEMO_MERCHANT_MINIMAL.id)).rejects.toMatchObject({ name: 'ApiError', status: 404 })

    expect(requestUrl(fetchMock.mock.calls[0]![0]).pathname).toBe(`/api/v1/merchants/${DEMO_MERCHANT.id}`)
    expect(requestUrl(fetchMock.mock.calls[1]![0]).pathname).toBe(`/api/v1/promocodes/${DEMO_PROMO_10.id}`)
  })
})

describe('fetchAllV1PromoCodes', () => {
  it('throws ApiError(404) immediately when merchantId is not a UUID', async () => {
    const fetchSpy = vi.fn<typeof fetch>()
    vi.stubGlobal('fetch', fetchSpy)

    await expect(fetchAllV1PromoCodes({ merchantId: 'samokat' })).rejects.toMatchObject({
      name: 'ApiError',
      status: 404,
    })
    await expect(fetchAllV1PromoCodes({ merchantId: '' })).rejects.toBeInstanceOf(ApiError)
    expect(fetchSpy).not.toHaveBeenCalled()
  })

  it('strips NUL bytes, trims and truncates category/search params, omits blanks, and paginates', async () => {
    const longCategory = `\0  ${'c'.repeat(80)}  `
    const longSearch = `  ${'s'.repeat(120)}\0  `
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ items: [DEMO_PROMO_10], limit: 100, offset: 0, has_more: true }), {
          status: 200,
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ items: [DEMO_PROMO_SHIP], limit: 100, offset: 100, has_more: false }), {
          status: 200,
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ items: [], limit: 100, offset: 0, has_more: false }), { status: 200 }),
      )
    vi.stubGlobal('fetch', fetchMock)

    const items = await fetchAllV1PromoCodes({
      merchantId: DEMO_MERCHANT.id,
      category: longCategory,
      search: longSearch,
    })

    expect(items).toEqual([DEMO_PROMO_10, DEMO_PROMO_SHIP])
    const page1Params = requestUrl(fetchMock.mock.calls[0]![0]).searchParams
    expect(page1Params.get('limit')).toBe('100')
    expect(page1Params.get('offset')).toBe('0')
    expect(page1Params.get('merchant_id')).toBe(DEMO_MERCHANT.id)
    expect(page1Params.get('category')).toBe('c'.repeat(64))
    expect(page1Params.get('search')).toBe('s'.repeat(100))

    const page2Params = requestUrl(fetchMock.mock.calls[1]![0]).searchParams
    expect(page2Params.get('offset')).toBe('100')
    expect(page2Params.get('merchant_id')).toBe(DEMO_MERCHANT.id)

    await fetchAllV1PromoCodes({ category: '  \0 ', search: '   ' })
    const blankParams = requestUrl(fetchMock.mock.calls[2]![0]).searchParams
    expect(blankParams.has('category')).toBe(false)
    expect(blankParams.has('search')).toBe(false)
    expect(blankParams.has('merchant_id')).toBe(false)
  })
})

describe('strict ApiContractError enforcement', () => {
  it('rejects malformed payloads, invalid currency, unknown benefit kind, and unknown check status', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})

    const badPayloads: unknown[] = [
      // Malformed promo code page (missing items array)
      { items: 'not-an-array', limit: 100, offset: 0, has_more: false },
      // Strict extra field on benefit
      {
        items: [{ ...DEMO_PROMO_10, benefit: { kind: 'percent', value: '10', extra: true } }],
        limit: 100,
        offset: 0,
        has_more: false,
      },
      // Invalid currency (lowercase / wrong length)
      {
        items: [{ ...DEMO_PROMO_10, benefit: { kind: 'fixed', value: '150.50', currency: 'rub' } }],
        limit: 100,
        offset: 0,
        has_more: false,
      },
      {
        items: [{ ...DEMO_PROMO_10, conditions: { ...DEMO_PROMO_10.conditions, min_order_currency: 'EURO' } }],
        limit: 100,
        offset: 0,
        has_more: false,
      },
      // Unknown benefit kind
      {
        items: [{ ...DEMO_PROMO_10, benefit: { kind: 'cashback', value: '5' } }],
        limit: 100,
        offset: 0,
        has_more: false,
      },
      // Unknown check status
      {
        items: [
          {
            ...DEMO_PROMO_10,
            latest_check: {
              method: 'manual',
              status: 'pending',
              finished_at: '2026-12-08T13:35:53Z',
              context: {},
            },
          },
        ],
        limit: 100,
        offset: 0,
        has_more: false,
      },
      // Invalid apply_url
      {
        items: [{ ...DEMO_PROMO_10, apply_url: 'not-a-url' }],
        limit: 100,
        offset: 0,
        has_more: false,
      },
    ]

    const fetchMock = vi.fn<typeof fetch>()
    for (const payload of badPayloads) {
      fetchMock.mockResolvedValueOnce(new Response(JSON.stringify(payload), { status: 200 }))
    }
    fetchMock.mockResolvedValueOnce(
      new Response(JSON.stringify({ ...DEMO_MERCHANT, site_url: 'not-a-url' }), { status: 200 }),
    )
    fetchMock.mockResolvedValueOnce(new Response('{invalid-json', { status: 200 }))
    vi.stubGlobal('fetch', fetchMock)

    for (let i = 0; i < badPayloads.length; i++) {
      await expect(fetchAllV1PromoCodes()).rejects.toBeInstanceOf(ApiContractError)
    }
    await expect(fetchV1Merchant(DEMO_MERCHANT.id)).rejects.toBeInstanceOf(ApiContractError)
    await expect(fetchV1PromoCode(DEMO_PROMO_10.id)).rejects.toBeInstanceOf(SyntaxError)
  })
})
