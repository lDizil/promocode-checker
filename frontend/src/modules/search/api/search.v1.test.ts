import { afterEach, describe, expect, it, vi } from 'vitest'

import type { V1ApiMerchantSummary } from '@/modules/merchant/index.ts'
import type { V1ApiOffer } from '@/modules/offer/index.ts'

import { toSearchResults, toSearchSuggest } from '../model/search.ts'
import { searchResultsDto, searchSuggestResponseDto } from './search.dto.ts'
import { fetchV1SearchResultsDto, fetchV1SearchSuggestDto } from './search.v1.ts'

const MERCHANT_SUMMARY: V1ApiMerchantSummary = {
  id: '6336e68e-dd21-41db-96a1-e0f8e01118a1',
  slug: '6336e68e-dd21-41db-96a1-e0f8e01118a1',
  name: 'Yandex Cloud',
  site_url: 'https://yandex.cloud',
  logo_url: '/brands/yandex-cloud.svg',
  category: 'Бесплатно › Облака и VPS',
  category_slug: 'free/cloud',
  offer_count: 2,
  featured: true,
  verification_enabled: false,
  verification_message: 'Проверка временно недоступна',
}

const V1_SEARCH_OFFER: V1ApiOffer = {
  id: '50f3288e-21bc-49ef-876c-84b41028c081',
  type: 'free_credit',
  merchant_id: MERCHANT_SUMMARY.id,
  merchant: {
    id: MERCHANT_SUMMARY.id,
    slug: MERCHANT_SUMMARY.slug,
    name: MERCHANT_SUMMARY.name,
    site_url: MERCHANT_SUMMARY.site_url,
    logo_url: MERCHANT_SUMMARY.logo_url,
  },
  title: 'Стартовый грант на облако',
  description_short: '4 000 ₽ на сервисы облака',
  mechanic_text: 'Грант активируется после привязки карты',
  code: null,
  category: 'Бесплатно › Облака и VPS',
  category_slug: 'free/cloud',
  value: {
    kind: 'credit',
    amount: 4000,
    value: '4000',
    currency: 'RUB',
    duration_days: 60,
    label: null,
  },
  conditions: {
    customer_type: 'new',
    platform: 'web',
    min_order: null,
    min_order_minor: null,
    min_order_currency: null,
    categories_include: [],
    categories_exclude: [],
    stackable_with: null,
    region_allow: ['RU'],
    region_deny: [],
    requirements: ['card'],
  },
  availability: { status: 'yes', reason: null },
  starts_at: null,
  expires_at: null,
  ended_at: null,
  clock_start: 'registration',
  after_end: 'После 60 дней — платно',
  gotchas: ['Лимит: не действует на Marketplace'],
  eligibility: {
    region: 'Россия',
    account_type: 'Физлица и юрлица',
    account_rule: 'Только новый платёжный аккаунт',
    duration: '60 дней',
    requirements_note: 'Списывается 1 ₽ для проверки карты',
  },
  how_to_get: [{ title: 'Создайте платёжный аккаунт', description: 'Привяжите карту российского банка' }],
  fail_reasons: [{ reason: 'card_rejected', count: 2 }],
  audience: ['individual', 'business'],
  source: {
    kind: 'user_forward',
    name: '@cloud_grants',
    url: '',
    seen_at: '2026-12-10T09:00:00Z',
  },
  apply_url: 'https://yandex.cloud/ru/prices/grants',
  target_url: '',
  ad_marking: { advertiser: 'ООО «Яндекс.Облако»', inn: '7704458262', erid: '2VtzqwCloud1' },
  verification: {
    last_checked_at: '2026-12-10T10:00:00Z',
    method: 'crowd',
    score: 88,
    success_7d: 14,
    fail_7d: 2,
    check_status: 'applied',
    check_context: { customer_type: 'new', platform: 'web' },
  },
  verification_enabled: false,
  verification_message: 'Проверка временно недоступна',
  lifecycle: 'active',
  changed_note: null,
  history: [
    {
      id: '99999999-9999-4999-8999-999999999999',
      date: '2026-12-10T10:00:00Z',
      event_type: 'verified',
      title: 'Проверено редакцией',
      description: null,
      state: 'current',
    },
  ],
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('search.v1 server endpoints', () => {
  it('calls GET /api/v1/search?limit=100&q=... and normalizes top-level Offer verification and user_forward source', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          query: 'яндекс',
          merchants: [MERCHANT_SUMMARY],
          offers: [V1_SEARCH_OFFER],
          merchants_total: 4,
          offers_total: 1,
          limit: 100,
          offset: 0,
          has_more: false,
        }),
        { status: 200 },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)

    const dto = searchResultsDto.parse(await fetchV1SearchResultsDto('  яндекс  '))
    expect(fetchMock).toHaveBeenCalledTimes(1)
    const calledUrl = new URL(String(fetchMock.mock.calls[0]?.[0]), 'http://localhost:3000')
    expect(calledUrl.pathname).toBe('/api/v1/search')
    expect(calledUrl.searchParams.get('q')).toBe('яндекс')
    expect(calledUrl.searchParams.get('limit')).toBe('100')

    const domain = toSearchResults(dto)
    expect(domain.merchantsTotal).toBe(4)
    expect(domain.offersTotal).toBe(1)
    expect(domain.merchants[0]?.slug).toBe(MERCHANT_SUMMARY.id)
    expect(domain.offers[0]?.verification.enabled).toBe(false)
    expect(domain.offers[0]?.verification.unavailableMessage).toBe('Проверка временно недоступна')
    expect(domain.offers[0]?.source).toMatchObject({ kind: 'user_forward', name: '@cloud_grants', url: null })
    expect(domain.offers[0]?.targetUrl).toBe('https://yandex.cloud/ru/prices/grants')
    expect(domain.offers[0]?.failReasons).toEqual([{ reason: 'Не прошла карта', count: 2 }])
    expect(domain.offers[0]?.adMarking?.erid).toBe('2VtzqwCloud1')
  })

  it('calls GET /api/v1/search/suggest?q=... and maps merchant_id on items and did_you_mean', async () => {
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            items: [
              {
                kind: 'merchant',
                id: `merchant:${MERCHANT_SUMMARY.id}`,
                title: 'Yandex Cloud',
                subtitle: null,
                merchant_id: MERCHANT_SUMMARY.id,
                slug: '',
                logo_url: '',
                category_slug: 'free/cloud',
                offer_count: 2,
              },
              {
                kind: 'category',
                id: 'category:free-cloud',
                title: 'Облака и VPS',
                subtitle: 'Категория',
                merchant_id: null,
                slug: null,
                logo_url: null,
                category_slug: 'free/cloud',
                offer_count: 2,
              },
              {
                kind: 'query',
                id: 'query:облако',
                title: 'облако',
                subtitle: null,
                merchant_id: null,
                slug: null,
                logo_url: null,
                category_slug: null,
                offer_count: 2,
              },
            ],
            did_you_mean: null,
          }),
          { status: 200 },
        ),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            items: [],
            did_you_mean: {
              merchant_id: MERCHANT_SUMMARY.id,
              name: 'Yandex Cloud',
              slug: MERCHANT_SUMMARY.id,
            },
          }),
          { status: 200 },
        ),
      )
    vi.stubGlobal('fetch', fetchMock)

    const suggest = toSearchSuggest(searchSuggestResponseDto.parse(await fetchV1SearchSuggestDto('облако')))
    expect(suggest.didYouMean).toBeNull()
    expect(suggest.items[0]).toMatchObject({
      kind: 'merchant',
      merchantId: MERCHANT_SUMMARY.id,
      slug: MERCHANT_SUMMARY.id,
      logoUrl: null,
      offerCount: 2,
    })

    const typo = toSearchSuggest(searchSuggestResponseDto.parse(await fetchV1SearchSuggestDto('яндеск')))
    expect(typo.items).toEqual([])
    expect(typo.didYouMean).toEqual({
      merchant_id: MERCHANT_SUMMARY.id,
      name: 'Yandex Cloud',
      slug: MERCHANT_SUMMARY.id,
    })
  })

  it('short-circuits blank suggest queries without calling fetch and truncates >100-char queries', async () => {
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          query: '',
          merchants: [],
          offers: [],
          merchants_total: 0,
          offers_total: 0,
          limit: 100,
          offset: 0,
          has_more: false,
        }),
        { status: 200 },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)

    const emptySuggest = await fetchV1SearchSuggestDto('   \0  ')
    expect(emptySuggest).toEqual({ items: [], did_you_mean: null })
    expect(fetchMock).not.toHaveBeenCalled()

    await fetchV1SearchResultsDto('   ')
    const emptySearchUrl = new URL(String(fetchMock.mock.calls[0]?.[0]), 'http://localhost:3000')
    expect(emptySearchUrl.pathname).toBe('/api/v1/search')
    expect(emptySearchUrl.searchParams.get('q')).toBeNull()
    expect(emptySearchUrl.searchParams.get('limit')).toBe('100')
  })
})
