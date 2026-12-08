import { queryOptions } from '@tanstack/react-query'

import { isMockApi } from '@/common/api-mode.ts'
import { fetchAllV1Merchants, fetchAllV1PromoCodes, fetchV1Merchant, fetchV1PromoCode } from '@/common/catalog-v1.ts'
import { apiGet } from '@/common/http.ts'
import { createQueryKeys } from '@/common/query-keys.ts'

import { toOffer } from '../model/offer.ts'
import { offerDto, offerListDto, recentOffersDto } from './offer.dto.ts'
import { v1BuildRecentOffersDto, v1PromoCodeToOfferDto } from './offer.v1.ts'

const keys = createQueryKeys('offer')

export interface OfferListParams {
  category?: string
  kind?: string
  q?: string
}

function buildQuery(params?: OfferListParams): string {
  if (!params) return ''
  const search = new URLSearchParams()
  if (params.category) search.set('category', params.category)
  if (params.kind) search.set('kind', params.kind)
  if (params.q) search.set('q', params.q)
  const qs = search.toString()
  return qs ? `?${qs}` : ''
}

// The cache holds raw DTOs (JSON-serialisable for SSR dehydration); `select` maps to the domain.
export const offerQueries = {
  all: keys.all,
  recent: () =>
    queryOptions({
      queryKey: keys.of('recent'),
      queryFn: async ({ signal }) => {
        if (isMockApi) {
          return apiGet('/offers/recent', recentOffersDto, { signal })
        }
        const [merchants, promos] = await Promise.all([
          fetchAllV1Merchants(signal),
          fetchAllV1PromoCodes(undefined, signal),
        ])
        return v1BuildRecentOffersDto(merchants, promos)
      },
      select: (data) => ({
        stats: { verifiedToday: data.stats.verified_today, merchantsCount: data.stats.merchants_count },
        justNow: data.just_now.map(toOffer),
        earlierToday: data.earlier_today.map(toOffer),
      }),
    }),
  list: (params?: OfferListParams) =>
    queryOptions({
      queryKey: keys.of('list', params?.category ?? 'all', params?.kind ?? 'all', params?.q ?? ''),
      queryFn: async ({ signal }) => {
        if (isMockApi) {
          return apiGet(`/offers${buildQuery(params)}`, offerListDto, { signal })
        }
        if (params?.kind && params.kind !== 'promo_code' && params.kind !== 'free') {
          return { items: [], total: 0 }
        }
        const categoryParam = params?.category && params.category !== 'all' ? params.category : undefined
        const apiCategory = categoryParam === 'free' ? undefined : categoryParam
        const [merchants, promos] = await Promise.all([
          fetchAllV1Merchants(signal),
          fetchAllV1PromoCodes({ category: apiCategory, search: params?.q }, signal),
        ])
        const merchantMap = new Map(merchants.map((merchant) => [merchant.id, merchant]))
        const filtered =
          categoryParam === 'free' || params?.kind === 'free'
            ? promos.filter((promo) => promo.category === 'free' || promo.category.startsWith('free/'))
            : promos
        const items = filtered.map((promo) => v1PromoCodeToOfferDto(promo, merchantMap.get(promo.merchant_id)))
        return { items, total: items.length }
      },
      select: (data) => data.items.map(toOffer),
    }),
  byMerchant: (slug: string) =>
    queryOptions({
      queryKey: keys.of('by-merchant', slug),
      queryFn: async ({ signal }) => {
        if (isMockApi) {
          return apiGet(`/merchants/${encodeURIComponent(slug)}/offers`, offerListDto, { signal })
        }
        const [merchant, promos] = await Promise.all([
          fetchV1Merchant(slug, signal),
          fetchAllV1PromoCodes({ merchantId: slug }, signal),
        ])
        const items = promos.map((promo) => v1PromoCodeToOfferDto(promo, merchant))
        return { items, total: items.length }
      },
      select: (data) => data.items.map(toOffer),
    }),
  detail: (id: string) =>
    queryOptions({
      queryKey: keys.of('detail', id),
      queryFn: async ({ signal }) => {
        if (isMockApi) {
          return apiGet(`/offers/${encodeURIComponent(id)}`, offerDto, { signal })
        }
        const promo = await fetchV1PromoCode(id, signal)
        const merchant = await fetchV1Merchant(promo.merchant_id, signal)
        return v1PromoCodeToOfferDto(promo, merchant)
      },
      select: toOffer,
    }),
}
