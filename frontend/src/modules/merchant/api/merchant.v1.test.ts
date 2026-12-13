import { describe, expect, it } from 'vitest'

import type { V1Merchant, V1PromoCode } from '@/common/catalog-v1.ts'

import { merchantDto, merchantListDto } from './merchant.dto.ts'
import { v1MerchantsToListDto, v1MerchantToDto } from './merchant.v1.ts'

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
