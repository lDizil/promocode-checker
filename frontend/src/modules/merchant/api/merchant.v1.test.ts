import { afterEach, describe, expect, it, vi } from 'vitest'

import type { V1Merchant, V1PromoCode } from '@/common/catalog-v1.ts'
import { ApiError } from '@/common/http.ts'

import { merchantDto, merchantListDto } from './merchant.dto.ts'
import {
  fetchV1MerchantDetailDto,
  fetchV1MerchantListDto,
  v1ApiMerchantSchema,
  v1MerchantsToListDto,
  v1MerchantToDto,
  type V1ApiMerchant,
} from './merchant.v1.ts'

const MERCHANT_1: V1Merchant = {
  id: '6336e68e-dd21-41db-96a1-e0f8e01118a1',
  name: 'Demo Food',
  site_url: 'https://food.example',
  description: 'Локальные данные для примера',
  verification_enabled: true,
}

const MERCHANT_2: V1Merchant = {
  id: '11111111-1111-4111-8111-111111111111',
  name: 'Alpha Shop',
  site_url: '',
  verification_enabled: false,
  verification_message: 'Проверка временно недоступна',
}

const PROMO_1: V1PromoCode = {
  id: '50f3288e-21bc-49ef-876c-84b41028c081',
  merchant_id: MERCHANT_1.id,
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

const PROMO_2: V1PromoCode = {
  id: '6db865f7-3193-4381-830c-62f6f90e4a77',
  merchant_id: MERCHANT_1.id,
  code: 'DEMOSHIP',
  category: 'food',
  benefit: { kind: 'free_shipping' },
  conditions: { customer_type: 'unknown', platform: 'unknown' },
  apply_url: 'https://food.example',
  latest_check: {
    method: 'manual',
    status: 'inconclusive',
    finished_at: '2026-12-08T14:00:00Z',
    context: {},
  },
  verification_enabled: true,
}

describe('v1MerchantToDto', () => {
  it('maps v1 merchant and derives updated_at and category from promo codes', () => {
    const dto = v1MerchantToDto(MERCHANT_1, [PROMO_1, PROMO_2])
    expect(merchantDto.parse(dto)).toEqual({
      slug: MERCHANT_1.id,
      name: 'Demo Food',
      logo_url: null,
      site_url: 'https://food.example',
      description: 'Локальные данные для примера',
      category: 'Еда и продукты',
      category_slug: 'food',
      updated_at: '2026-12-08T14:00:00Z',
      how_to_apply: [],
      faq: [],
      last_working_code_at: null,
      verification_enabled: true,
      verification_message: null,
    })
  })

  it('handles merchants without promo codes, absent checks, and empty site_url', () => {
    const dto = v1MerchantToDto(MERCHANT_2, [])
    expect(merchantDto.parse(dto)).toMatchObject({
      slug: MERCHANT_2.id,
      site_url: '',
      description: null,
      category: 'Другое',
      category_slug: 'other',
      updated_at: null,
      verification_enabled: false,
      verification_message: 'Проверка временно недоступна',
    })

    const uncheckedPromo: V1PromoCode = {
      ...PROMO_2,
      merchant_id: MERCHANT_2.id,
      category: 'electronics',
      latest_check: undefined,
    }
    const uncheckedDto = v1MerchantToDto(MERCHANT_2, [uncheckedPromo])
    expect(merchantDto.parse(uncheckedDto)).toMatchObject({
      site_url: '',
      category: 'electronics',
      category_slug: 'electronics',
      updated_at: null,
    })
  })
})

describe('v1MerchantsToListDto', () => {
  it('sorts by offer_count desc then name asc and filters by category', () => {
    const list = v1MerchantsToListDto([MERCHANT_2, MERCHANT_1], [PROMO_1, PROMO_2])
    expect(merchantListDto.parse(list)).toEqual({
      items: [
        {
          slug: MERCHANT_1.id,
          name: 'Demo Food',
          logo_url: null,
          category: 'Еда и продукты',
          category_slug: 'food',
          offer_count: 2,
          featured: true,
        },
        {
          slug: MERCHANT_2.id,
          name: 'Alpha Shop',
          logo_url: null,
          category: 'Другое',
          category_slug: 'other',
          offer_count: 0,
          featured: true,
        },
      ],
      total: 2,
    })

    const filtered = v1MerchantsToListDto([MERCHANT_2, MERCHANT_1], [PROMO_1, PROMO_2], { category: 'food' })
    expect(filtered.items).toHaveLength(1)
    expect(filtered.items[0]?.slug).toBe(MERCHANT_1.id)

    const allCategory = v1MerchantsToListDto([MERCHANT_2, MERCHANT_1], [PROMO_1, PROMO_2], { category: 'all' })
    expect(allCategory.items).toHaveLength(2)

    const tiedMerchant: V1Merchant = {
      id: '22222222-2222-4222-8222-222222222222',
      name: 'Beta Shop',
      site_url: '',
      verification_enabled: true,
    }
    const tied = v1MerchantsToListDto([tiedMerchant, MERCHANT_2], [], { featured: true })
    expect(tied.items.map((item) => item.name)).toEqual(['Alpha Shop', 'Beta Shop'])
  })
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('live /api/v1/merchants endpoints', () => {
  const LIVE_MERCHANT: V1ApiMerchant = {
    id: '6336e68e-dd21-41db-96a1-e0f8e01118a1',
    slug: '6336e68e-dd21-41db-96a1-e0f8e01118a1',
    name: 'Самокат',
    site_url: 'https://samokat.ru/',
    description: 'Доставка продуктов за 15 минут',
    logo_url: '/brands/samokat.svg',
    category: 'Еда и продукты',
    category_slug: 'food',
    offer_count: 4,
    featured: true,
    updated_at: '2026-12-12T10:00:00Z',
    how_to_apply: ['Соберите корзину', 'Введите промокод'],
    faq: [{ question: 'Суммируются ли коды?', answer: 'Нет, один код на заказ.' }],
    last_working_code_at: '2026-12-10T08:30:00Z',
    verification_enabled: true,
  }

  const DISABLED_MERCHANT: V1ApiMerchant = {
    id: '11111111-1111-4111-8111-111111111111',
    name: 'Cloudflare',
    site_url: 'https://www.cloudflare.com/',
    logo_url: '',
    category_slug: 'free/hosting',
    offer_count: 1,
    featured: false,
    updated_at: null,
    how_to_apply: [],
    faq: [],
    last_working_code_at: null,
    verification_enabled: false,
    verification_message: 'Проверка временно недоступна',
  }

  it('paginates GET /api/v1/merchants with category and featured params without calling /v1/promocodes', async () => {
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            items: [LIVE_MERCHANT],
            limit: 100,
            offset: 0,
            has_more: true,
            total: 2,
          }),
          { status: 200 },
        ),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            items: [DISABLED_MERCHANT],
            limit: 100,
            offset: 100,
            has_more: false,
            total: 2,
          }),
          { status: 200 },
        ),
      )
    vi.stubGlobal('fetch', fetchMock)

    const list = merchantListDto.parse(await fetchV1MerchantListDto({ category: 'food', featured: true }))
    expect(fetchMock).toHaveBeenCalledTimes(2)

    const firstUrl = new URL(String(fetchMock.mock.calls[0]?.[0]), 'http://localhost:3000')
    expect(firstUrl.pathname).toBe('/api/v1/merchants')
    expect(firstUrl.searchParams.get('category')).toBe('food')
    expect(firstUrl.searchParams.get('featured')).toBe('true')
    expect(firstUrl.searchParams.get('limit')).toBe('100')

    expect(list).toEqual({
      total: 2,
      items: [
        {
          slug: LIVE_MERCHANT.id,
          name: 'Самокат',
          logo_url: '/brands/samokat.svg',
          category: 'Еда и продукты',
          category_slug: 'food',
          offer_count: 4,
          featured: true,
        },
        {
          slug: DISABLED_MERCHANT.id,
          name: 'Cloudflare',
          logo_url: null,
          category: 'Бесплатно › Хостинг',
          category_slug: 'free/hosting',
          offer_count: 1,
          featured: false,
        },
      ],
    })
  })

  it('maps GET /api/v1/merchants/{id} profile fields and guards non-UUID slugs with 404 before fetch', async () => {
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(new Response(JSON.stringify(LIVE_MERCHANT), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify(DISABLED_MERCHANT), { status: 200 }))
    vi.stubGlobal('fetch', fetchMock)

    await expect(fetchV1MerchantDetailDto('unknown-shop')).rejects.toBeInstanceOf(ApiError)
    await expect(fetchV1MerchantDetailDto('samokat')).rejects.toMatchObject({ name: 'ApiError', status: 404 })
    expect(fetchMock).not.toHaveBeenCalled()

    expect(v1ApiMerchantSchema.parse(LIVE_MERCHANT).id).toBe(LIVE_MERCHANT.id)

    const detail = merchantDto.parse(await fetchV1MerchantDetailDto(LIVE_MERCHANT.id))
    expect(detail).toEqual({
      slug: LIVE_MERCHANT.id,
      name: 'Самокат',
      logo_url: '/brands/samokat.svg',
      site_url: 'https://samokat.ru/',
      description: 'Доставка продуктов за 15 минут',
      category: 'Еда и продукты',
      category_slug: 'food',
      updated_at: '2026-12-12T10:00:00Z',
      how_to_apply: ['Соберите корзину', 'Введите промокод'],
      faq: [{ question: 'Суммируются ли коды?', answer: 'Нет, один код на заказ.' }],
      last_working_code_at: '2026-12-10T08:30:00Z',
      verification_enabled: true,
      verification_message: null,
    })

    const disabledDetail = merchantDto.parse(await fetchV1MerchantDetailDto(DISABLED_MERCHANT.id))
    expect(disabledDetail.logo_url).toBeNull()
    expect(disabledDetail.verification_enabled).toBe(false)
    expect(disabledDetail.verification_message).toBe('Проверка временно недоступна')
  })
})
