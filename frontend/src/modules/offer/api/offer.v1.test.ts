import { afterEach, describe, expect, it, vi } from 'vitest'

import {
  fetchAllV1Merchants,
  fetchAllV1PromoCodes,
  fetchV1Merchant,
  fetchV1PromoCode,
  isV1Uuid,
  minorToMajor,
  v1MerchantPageSchema,
  v1PromoCodePageSchema,
  type V1Merchant,
  type V1PromoCode,
} from '@/common/catalog-v1.ts'
import { ApiError } from '@/common/http.ts'

import { offerDto, recentOffersDto } from './offer.dto.ts'
import { v1BuildRecentOffersDto, v1PromoCodeToOfferDto } from './offer.v1.ts'

const MERCHANT: V1Merchant = {
  id: '6336e68e-dd21-41db-96a1-e0f8e01118a1',
  name: 'Demo Food',
  site_url: 'https://food.example',
  description: 'Локальные данные для примера',
  verification_enabled: true,
}

const PROMO_PERCENT: V1PromoCode = {
  id: '50f3288e-21bc-49ef-876c-84b41028c081',
  merchant_id: MERCHANT.id,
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

const PROMO_FREE_SHIP: V1PromoCode = {
  id: '6db865f7-3193-4381-830c-62f6f90e4a77',
  merchant_id: MERCHANT.id,
  code: 'DEMOSHIP',
  category: 'food',
  benefit: { kind: 'free_shipping' },
  conditions: { customer_type: 'unknown', platform: 'unknown' },
  apply_url: 'https://food.example',
  verification_enabled: false,
  verification_message: 'Проверка временно недоступна',
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('catalog-v1 helpers', () => {
  it('validates v1 UUIDs and converts minor units per ISO currency decimals', () => {
    expect(isV1Uuid(MERCHANT.id)).toBe(true)
    expect(isV1Uuid('samokat')).toBe(false)
    expect(isV1Uuid('yandex-cloud-grant')).toBe(false)

    expect(minorToMajor(100000, 'RUB')).toBe(1000)
    expect(minorToMajor(1050, 'USD')).toBe(10.5)
    expect(minorToMajor(500, 'JPY')).toBe(500)
    expect(minorToMajor(1500, 'KWD')).toBe(1.5)
  })

  it('rejects non-UUID merchant and promo ids with 404 before calling fetch', async () => {
    const fetchSpy = vi.fn<typeof fetch>()
    vi.stubGlobal('fetch', fetchSpy)

    await expect(fetchV1Merchant('unknown-shop')).rejects.toMatchObject({ name: 'ApiError', status: 404 })
    await expect(fetchV1PromoCode('samokat300')).rejects.toMatchObject({ name: 'ApiError', status: 404 })
    await expect(fetchAllV1PromoCodes({ merchantId: 'samokat' })).rejects.toBeInstanceOf(ApiError)
    expect(fetchSpy).not.toHaveBeenCalled()
  })

  it('parses real backend demo JSON and paginates until has_more is false', async () => {
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ items: [MERCHANT], limit: 100, offset: 0, has_more: true }), { status: 200 }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ items: [], limit: 100, offset: 100, has_more: false }), { status: 200 }),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({ items: [PROMO_PERCENT, PROMO_FREE_SHIP], limit: 100, offset: 0, has_more: false }),
          {
            status: 200,
          },
        ),
      )
    vi.stubGlobal('fetch', fetchMock)

    expect(v1MerchantPageSchema.parse({ items: [MERCHANT], limit: 20, offset: 0, has_more: false }).items).toHaveLength(
      1,
    )
    expect(
      v1PromoCodePageSchema.parse({ items: [PROMO_PERCENT, PROMO_FREE_SHIP], limit: 20, offset: 0, has_more: false })
        .items,
    ).toHaveLength(2)

    const merchants = await fetchAllV1Merchants()
    expect(merchants).toEqual([MERCHANT])

    const promos = await fetchAllV1PromoCodes({ category: '  food  ', search: '  demo  ' })
    expect(promos).toHaveLength(2)
    expect(fetchMock).toHaveBeenCalledTimes(3)
  })
})

describe('v1PromoCodeToOfferDto', () => {
  it('maps percent, fixed, and free_shipping benefits without fabricating missing fields', () => {
    const percentDto = offerDto.parse(v1PromoCodeToOfferDto(PROMO_PERCENT, MERCHANT))
    expect(percentDto).toMatchObject({
      id: PROMO_PERCENT.id,
      type: 'promo_code',
      title: 'Промокод DEMO10',
      code: 'DEMO10',
      value: { amount: 10, currency: null, kind: 'percent', label: null },
      conditions: {
        min_order: 1000,
        min_order_currency: 'RUB',
        customer_type: 'new',
        platform: 'web',
        stackable_with: null,
      },
      source: null,
      verification: {
        last_checked_at: '2026-12-08T13:35:53.762255Z',
        method: 'manual',
        score: null,
        check_status: 'applied',
        check_context: { customer_type: 'new', platform: 'web' },
      },
      lifecycle: 'active',
    })

    const freeShipDto = offerDto.parse(v1PromoCodeToOfferDto(PROMO_FREE_SHIP, MERCHANT))
    expect(freeShipDto).toMatchObject({
      title: 'Бесплатная доставка',
      value: { amount: 0, currency: null, kind: 'fixed', label: 'Бесплатная доставка' },
      conditions: {
        min_order: null,
        min_order_currency: null,
        customer_type: 'unknown',
        platform: 'unknown',
        stackable_with: null,
      },
      source: null,
      verification: {
        last_checked_at: null,
        method: null,
        score: null,
        check_status: null,
        check_context: null,
        verification_enabled: false,
        verification_message: 'Проверка временно недоступна',
      },
    })

    const fixedDto = offerDto.parse(
      v1PromoCodeToOfferDto(
        {
          ...PROMO_FREE_SHIP,
          code: 'RUB150',
          benefit: { kind: 'fixed', value: '150.50', currency: 'RUB' },
          apply_url: '',
          source_url: 'https://www.food.example/promos',
        },
        MERCHANT,
      ),
    )
    expect(fixedDto.value).toEqual({
      amount: 150.5,
      currency: 'RUB',
      kind: 'fixed',
      duration_days: null,
      label: null,
    })
    expect(fixedDto.target_url).toBe('')
    expect(fixedDto.source).toEqual({
      kind: 'official_page',
      name: 'food.example',
      url: 'https://www.food.example/promos',
    })

    const decimalPercentDto = offerDto.parse(
      v1PromoCodeToOfferDto(
        {
          ...PROMO_PERCENT,
          code: 'PCT125',
          benefit: { kind: 'percent', value: '12.5' },
        },
        MERCHANT,
      ),
    )
    expect(decimalPercentDto.value).toEqual({
      amount: 12.5,
      currency: null,
      kind: 'percent',
      duration_days: null,
      label: null,
    })
  })

  it('maps latest_check applied, rejected, inconclusive, and absent states plus fallback merchant name', () => {
    const rejectedDto = offerDto.parse(
      v1PromoCodeToOfferDto({
        ...PROMO_FREE_SHIP,
        conditions: {
          customer_type: 'existing',
          platform: 'app',
          min_order_minor: 1500,
          min_order_currency: 'KWD',
          include_products: ['Кофе'],
          exclude_products: ['Алкоголь'],
        },
        valid_from: '2026-12-01T00:00:00Z',
        valid_until: '2026-12-31T23:59:59Z',
        latest_check: {
          method: 'manual',
          status: 'rejected',
          finished_at: '2026-12-08T12:00:00Z',
          context: { customer_type: 'existing', platform: 'app' },
        },
      }),
    )

    expect(rejectedDto.merchant).toEqual({ slug: MERCHANT.id, name: 'Магазин', logo_url: null })
    expect(rejectedDto.conditions.min_order).toBe(1.5)
    expect(rejectedDto.conditions.min_order_currency).toBe('KWD')
    expect(rejectedDto.conditions.categories_include).toEqual(['Кофе'])
    expect(rejectedDto.conditions.categories_exclude).toEqual(['Алкоголь'])
    expect(rejectedDto.starts_at).toBe('2026-12-01T00:00:00Z')
    expect(rejectedDto.expires_at).toBe('2026-12-31T23:59:59Z')
    expect(rejectedDto.verification).toMatchObject({
      check_status: 'rejected',
      check_context: { customer_type: 'existing', platform: 'app' },
    })

    const inconclusiveDto = offerDto.parse(
      v1PromoCodeToOfferDto(
        {
          ...PROMO_FREE_SHIP,
          latest_check: {
            method: 'manual',
            status: 'inconclusive',
            finished_at: '2026-12-08T11:00:00Z',
            context: {},
          },
        },
        MERCHANT,
      ),
    )
    expect(inconclusiveDto.verification).toMatchObject({
      check_status: 'inconclusive',
      check_context: { customer_type: null, platform: null },
    })
  })
})

describe('v1BuildRecentOffersDto', () => {
  it('computes stats and splits checked promos within 2h into just_now', () => {
    const now = new Date('2026-12-08T14:00:00Z')
    const recent = recentOffersDto.parse(v1BuildRecentOffersDto([MERCHANT], [PROMO_FREE_SHIP, PROMO_PERCENT], now))

    expect(recent.stats).toEqual({ verified_today: 1, merchants_count: 1 })
    expect(recent.just_now.map((item) => item.code)).toEqual(['DEMO10'])
    expect(recent.earlier_today.map((item) => item.code)).toEqual(['DEMOSHIP'])
  })

  it('places checks older than 2h into earlier_today and excludes checks older than 24h from verified_today', () => {
    const now = new Date('2026-12-08T14:00:00Z')
    const sixHoursAgo: V1PromoCode = {
      ...PROMO_FREE_SHIP,
      code: 'RECENT6H',
      latest_check: {
        method: 'manual',
        status: 'rejected',
        finished_at: '2026-12-08T08:00:00Z',
        context: {},
      },
    }
    const twoDaysAgo: V1PromoCode = {
      ...PROMO_FREE_SHIP,
      id: '77777777-7777-4777-8777-777777777777',
      code: 'OLD2D',
      latest_check: {
        method: 'manual',
        status: 'inconclusive',
        finished_at: '2026-12-06T12:00:00Z',
        context: {},
      },
    }

    const recent = recentOffersDto.parse(
      v1BuildRecentOffersDto([MERCHANT], [twoDaysAgo, sixHoursAgo, PROMO_PERCENT], now),
    )
    expect(recent.stats).toEqual({ verified_today: 2, merchants_count: 1 })
    expect(recent.just_now.map((item) => item.code)).toEqual(['DEMO10'])
    expect(recent.earlier_today.map((item) => item.code)).toEqual(['RECENT6H', 'OLD2D'])
  })
})
