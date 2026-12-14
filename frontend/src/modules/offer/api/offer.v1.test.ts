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

import { toOffer } from '../model/offer.ts'
import { offerDto, offerListDto, recentOffersDto } from './offer.dto.ts'
import {
  fetchV1MerchantOffersDto,
  fetchV1OfferDetailDto,
  fetchV1OffersListDto,
  fetchV1RecentOffersDto,
  v1ApiOfferSchema,
  v1ApiOfferToDto,
  v1BuildRecentOffersDto,
  v1PromoCodeToOfferDto,
  type V1ApiOffer,
} from './offer.v1.ts'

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

describe('live /api/v1/offers* endpoints and OpenAPI Offer normalization', () => {
  const LIVE_PROMO_OFFER: V1ApiOffer = {
    id: '50f3288e-21bc-49ef-876c-84b41028c081',
    type: 'promo_code',
    merchant_id: MERCHANT.id,
    merchant: {
      id: MERCHANT.id,
      slug: MERCHANT.id,
      name: 'Самокат',
      site_url: 'https://samokat.ru/',
      logo_url: '/brands/samokat.svg',
    },
    title: 'Скидка 300 ₽ на первый заказ',
    description_short: 'Действует в приложении от 1 500 ₽',
    mechanic_text: null,
    code: 'SAMOKAT300',
    category: 'Еда и продукты',
    category_slug: 'food',
    value: {
      kind: 'fixed',
      amount: 300,
      value: '300.00',
      currency: 'RUB',
      duration_days: null,
      label: null,
    },
    conditions: {
      customer_type: 'new',
      platform: 'app',
      min_order: 1500,
      min_order_minor: 150000,
      min_order_currency: 'RUB',
      categories_include: ['Готовая еда'],
      categories_exclude: ['Алкоголь'],
      stackable_with: [],
      region_allow: ['RU'],
      region_deny: [],
      requirements: [],
    },
    availability: null,
    starts_at: '2026-12-01T00:00:00Z',
    expires_at: '2026-12-31T23:59:59Z',
    ended_at: null,
    clock_start: null,
    after_end: null,
    gotchas: ['Один код на устройство'],
    eligibility: null,
    how_to_get: [],
    fail_reasons: [
      { reason: 'min_order', count: 4 },
      { reason: 'new_customers', count: 2 },
    ],
    audience: ['individual'],
    source: {
      kind: 'user_forward',
      name: '@skidki_msk',
      url: '',
      seen_at: '2026-12-10T11:00:00Z',
    },
    apply_url: 'https://samokat.ru/promo',
    target_url: 'https://samokat.ru/',
    ad_marking: {
      advertiser: 'ООО «Умный ритейл»',
      inn: '7811657720',
      erid: '2VtzqvXYZ12',
    },
    verification: {
      last_checked_at: '2026-12-12T09:00:00Z',
      method: 'crowd',
      score: 86,
      success_7d: 41,
      fail_7d: 6,
      check_status: 'applied',
      check_context: { customer_type: 'new', platform: 'app' },
    },
    verification_enabled: false,
    verification_message: 'Проверка временно недоступна',
    lifecycle: 'active',
    changed_note: null,
    history: [
      {
        id: '88888888-8888-4888-8888-888888888888',
        date: '2026-12-05T10:00:00Z',
        event_type: 'terms_changed',
        title: 'Повышен порог заказа',
        description: 'С 1 000 ₽ до 1 500 ₽',
        state: 'done',
        old_values: { min_order_minor: 100000 },
        new_values: { min_order_minor: 150000 },
      },
      {
        id: '99999999-9999-4999-8999-999999999999',
        date: '2026-12-12T09:00:00Z',
        event_type: 'verified',
        title: 'Подтверждён пользователями',
        description: null,
        state: 'current',
      },
    ],
  }

  const LIVE_FREE_OFFER: V1ApiOffer = {
    ...LIVE_PROMO_OFFER,
    id: '6db865f7-3193-4381-830c-62f6f90e4a77',
    type: 'free_credit',
    code: null,
    category: 'Бесплатно › Облака и VPS',
    category_slug: 'free/cloud',
    title: 'Грант 4 000 ₽ на 60 дней',
    mechanic_text: 'Начисляется после привязки карты РФ',
    value: {
      kind: 'credit',
      amount: 4000,
      value: '4000',
      currency: 'RUB',
      duration_days: 60,
      label: null,
    },
    conditions: {
      ...LIVE_PROMO_OFFER.conditions,
      min_order: null,
      min_order_minor: null,
      min_order_currency: null,
      stackable_with: null,
      requirements: ['card', 'phone'],
    },
    availability: { status: 'partial', reason: 'нужна карта российского банка' },
    clock_start: 'registration',
    after_end: 'После 60 дней — платно по тарифу',
    eligibility: {
      region: 'Россия',
      account_type: 'Физлица и юрлица',
      account_rule: 'Только новые аккаунты',
      duration: '60 дней',
      requirements_note: 'Тестовое списание 11 ₽ возвращается сразу',
    },
    how_to_get: [{ title: 'Зарегистрируйтесь', description: 'Через Яндекс ID' }],
    audience: ['individual', 'business'],
    verification_enabled: true,
    verification_message: undefined,
    lifecycle: 'changed',
    changed_note: 'Минимальное тестовое списание выросло до 11 ₽',
  }

  it('normalizes top-level verification_enabled, user_forward source, enum fail_reasons, erid, and free offers', () => {
    expect(v1ApiOfferSchema.parse(LIVE_PROMO_OFFER).id).toBe(LIVE_PROMO_OFFER.id)

    const promoDto = offerDto.parse(v1ApiOfferToDto(LIVE_PROMO_OFFER))
    const promo = toOffer(promoDto)

    expect(promo.verification).toMatchObject({
      score: 86,
      success7d: 41,
      fail7d: 6,
      method: 'crowd',
      checkStatus: 'applied',
      enabled: false,
      unavailableMessage: 'Проверка временно недоступна',
    })
    expect(promo.source).toMatchObject({
      kind: 'user_forward',
      name: '@skidki_msk',
      url: null,
    })
    expect(promo.source?.seenAt?.toISOString()).toBe('2026-12-10T11:00:00.000Z')
    expect(promo.failReasons).toEqual([
      { reason: 'Не подошла сумма заказа', count: 4 },
      { reason: 'Только для новых клиентов', count: 2 },
    ])
    expect(promo.adMarking).toEqual({
      advertiser: 'ООО «Умный ритейл»',
      inn: '7811657720',
      erid: '2VtzqvXYZ12',
    })
    expect(promo.history[0]?.eventType).toBe('terms_changed')

    const free = toOffer(offerDto.parse(v1ApiOfferToDto(LIVE_FREE_OFFER)))
    expect(free.kind).toBe('free')
    expect(free.categorySlug).toBe('free/cloud')
    expect(free.verification.enabled).toBe(true)
    expect(free.verification.unavailableMessage).toBeNull()
    expect(free.eligibility?.accountRule).toBe('Только новые аккаунты')
    expect(free.howToGet).toEqual([{ title: 'Зарегистрируйтесь', description: 'Через Яндекс ID' }])
    expect(free.changedNote).toBe('Минимальное тестовое списание выросло до 11 ₽')
  })

  it('calls /api/v1/offers*, maps search/kind/category params, and guards non-UUID detail/merchant ids with 404', async () => {
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            stats: { verified_today: 18, merchants_count: 7 },
            just_now: [LIVE_PROMO_OFFER],
            earlier_today: [LIVE_FREE_OFFER],
          }),
          { status: 200 },
        ),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            items: [LIVE_FREE_OFFER],
            total: 1,
            limit: 100,
            offset: 0,
            has_more: false,
          }),
          { status: 200 },
        ),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            merchant: {
              id: MERCHANT.id,
              slug: MERCHANT.id,
              name: 'Самокат',
              site_url: 'https://samokat.ru/',
              logo_url: null,
              description: null,
              category: 'Еда и продукты',
              category_slug: 'food',
              offer_count: 1,
              featured: true,
              updated_at: null,
              how_to_apply: [],
              faq: [],
              last_working_code_at: null,
              verification_enabled: true,
            },
            items: [LIVE_PROMO_OFFER],
            total: 1,
            limit: 100,
            offset: 0,
            has_more: false,
          }),
          { status: 200 },
        ),
      )
      .mockResolvedValueOnce(new Response(JSON.stringify(LIVE_PROMO_OFFER), { status: 200 }))
    vi.stubGlobal('fetch', fetchMock)

    await expect(fetchV1OfferDetailDto('yandex-cloud-grant')).rejects.toMatchObject({ name: 'ApiError', status: 404 })
    await expect(fetchV1MerchantOffersDto('samokat')).rejects.toMatchObject({ name: 'ApiError', status: 404 })
    expect(fetchMock).not.toHaveBeenCalled()

    const recent = recentOffersDto.parse(await fetchV1RecentOffersDto())
    expect(recent.stats).toEqual({ verified_today: 18, merchants_count: 7 })
    expect(recent.just_now[0]?.id).toBe(LIVE_PROMO_OFFER.id)
    expect(recent.earlier_today[0]?.id).toBe(LIVE_FREE_OFFER.id)

    const list = offerListDto.parse(
      await fetchV1OffersListDto({ category: 'free/cloud', kind: 'promo_code', q: '  грант  ', includeEnded: true }),
    )
    expect(list.total).toBe(1)
    const listUrl = new URL(String(fetchMock.mock.calls[1]?.[0]), 'http://localhost:3000')
    expect(listUrl.pathname).toBe('/api/v1/offers')
    expect(listUrl.searchParams.get('category')).toBe('free/cloud')
    expect(listUrl.searchParams.get('kind')).toBe('code')
    expect(listUrl.searchParams.get('search')).toBe('грант')
    expect(listUrl.searchParams.get('q')).toBeNull()
    expect(listUrl.searchParams.get('include_ended')).toBe('true')

    const byMerchant = offerListDto.parse(await fetchV1MerchantOffersDto(MERCHANT.id))
    expect(byMerchant.items[0]?.id).toBe(LIVE_PROMO_OFFER.id)

    const detail = offerDto.parse(await fetchV1OfferDetailDto(LIVE_PROMO_OFFER.id))
    expect(detail.verification.verification_enabled).toBe(false)
  })
})
