import { afterEach, describe, expect, it, vi } from 'vitest'

import type { V1Merchant, V1PromoCode } from '@/common/catalog-v1.ts'

import { searchResultsDto, searchSuggestResponseDto } from './search.dto.ts'
import { v1BuildSearchResultsDto, v1BuildSearchSuggestDto } from './search.v1.ts'

const MERCHANT: V1Merchant = {
  id: '6336e68e-dd21-41db-96a1-e0f8e01118a1',
  name: 'Demo Food',
  site_url: 'https://food.example',
  description: 'Локальные данные для примера',
  verification_enabled: true,
}

const PROMO_10: V1PromoCode = {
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
  verification_enabled: true,
}

const PROMO_SHIP: V1PromoCode = {
  id: '6db865f7-3193-4381-830c-62f6f90e4a77',
  merchant_id: MERCHANT.id,
  code: 'DEMOSHIP',
  category: 'food',
  benefit: { kind: 'free_shipping' },
  conditions: { customer_type: 'unknown', platform: 'unknown' },
  apply_url: '',
  verification_enabled: true,
}

function stubCatalogFetch() {
  return vi.fn<typeof fetch>().mockImplementation((input) => {
    const rawUrl = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url
    const url = new URL(rawUrl, 'http://localhost:3000')
    if (url.pathname === '/api/v1/merchants') {
      return Promise.resolve(
        new Response(JSON.stringify({ items: [MERCHANT], limit: 100, offset: 0, has_more: false }), { status: 200 }),
      )
    }
    if (url.pathname === '/api/v1/promocodes') {
      const search = url.searchParams.get('search')?.toLowerCase() ?? ''
      const merchantId = url.searchParams.get('merchant_id')
      const category = url.searchParams.get('category')
      let items = [PROMO_10, PROMO_SHIP]
      if (merchantId) items = items.filter((item) => item.merchant_id === merchantId)
      if (category) items = items.filter((item) => item.category === category)
      if (search) items = items.filter((item) => item.code.toLowerCase().includes(search))
      return Promise.resolve(
        new Response(JSON.stringify({ items, limit: 100, offset: 0, has_more: false }), { status: 200 }),
      )
    }
    return Promise.resolve(new Response(JSON.stringify({ error: 'not found' }), { status: 404 }))
  })
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('search.v1', () => {
  it('falls back to merchant_id lookup when a merchant matches phonetically', async () => {
    vi.stubGlobal('fetch', stubCatalogFetch())

    const results = searchResultsDto.parse(await v1BuildSearchResultsDto('демо'))
    expect(results.merchants.map((m) => m.name)).toEqual(['Demo Food'])
    expect(results.offers.map((o) => o.code)).toEqual(['DEMO10', 'DEMOSHIP'])

    const suggest = searchSuggestResponseDto.parse(await v1BuildSearchSuggestDto('демо'))
    expect(suggest.did_you_mean).toBeNull()
    expect(suggest.items.map((item) => item.kind)).toEqual(['merchant', 'query'])
    expect(suggest.items[0]?.offer_count).toBe(2)
  })

  it('suggests typo correction when nothing matches directly', async () => {
    vi.stubGlobal('fetch', stubCatalogFetch())

    const suggest = searchSuggestResponseDto.parse(await v1BuildSearchSuggestDto('дамо'))
    expect(suggest.items).toEqual([])
    expect(suggest.did_you_mean).toEqual({ name: 'Demo Food', slug: MERCHANT.id })
  })

  it('handles blank queries, category matching, and promo deduplication across query sources', async () => {
    const fetchSpy = stubCatalogFetch()
    vi.stubGlobal('fetch', fetchSpy)

    const emptySuggest = searchSuggestResponseDto.parse(await v1BuildSearchSuggestDto('   '))
    expect(emptySuggest).toEqual({ items: [], did_you_mean: null })
    expect(fetchSpy).not.toHaveBeenCalled()

    const emptyResults = searchResultsDto.parse(await v1BuildSearchResultsDto('   '))
    expect(emptyResults.query).toBe('')
    expect(emptyResults.merchants).toHaveLength(1)
    expect(emptyResults.offers.map((o) => o.code)).toEqual(['DEMO10', 'DEMOSHIP'])

    const categorySuggest = searchSuggestResponseDto.parse(await v1BuildSearchSuggestDto('еда'))
    expect(categorySuggest.items).toEqual([
      expect.objectContaining({
        kind: 'category',
        id: 'category:food',
        title: 'Еда и продукты',
        category_slug: 'food',
      }),
      expect.objectContaining({ kind: 'query', title: 'еда', offer_count: 2 }),
    ])

    const codeResults = searchResultsDto.parse(await v1BuildSearchResultsDto('demoship'))
    expect(codeResults.offers.map((o) => o.code)).toEqual(['DEMOSHIP'])
    expect(codeResults.offers[0]?.target_url).toBe('')
  })
})
