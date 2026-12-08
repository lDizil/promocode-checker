import { fetchAllV1Merchants, fetchAllV1PromoCodes, type V1Merchant, type V1PromoCode } from '@/common/catalog-v1.ts'
import { v1MerchantsToListDto } from '@/modules/merchant/index.ts'
import { v1PromoCodeToOfferDto } from '@/modules/offer/index.ts'

import { findTypoSuggestion, normalizeSearchText, toSearchPhonetic } from '../model/search.ts'
import type { SearchResultsDto, SearchSuggestItemDto, SearchSuggestResponseDto } from './search.dto.ts'

interface V1CategoryEntry {
  id: string
  title: string
  slug: string
  aliases: readonly string[]
}

const V1_CATEGORIES: readonly V1CategoryEntry[] = [
  { id: 'category:food', title: 'Еда и продукты', slug: 'food', aliases: ['доставка еды', 'продукты'] },
  { id: 'category:marketplaces', title: 'Маркетплейсы', slug: 'marketplaces', aliases: ['магазины'] },
  { id: 'category:clothing', title: 'Одежда', slug: 'clothing', aliases: ['обувь', 'мода'] },
  { id: 'category:subscriptions', title: 'Подписки', slug: 'subscriptions', aliases: ['книги', 'сервисы'] },
  { id: 'category:travel', title: 'Путешествия', slug: 'travel', aliases: ['отели', 'туры'] },
  { id: 'category:free', title: 'Бесплатно', slug: 'free', aliases: ['гранты', 'free'] },
]

function textMatchesQuery(text: string | null | undefined, query: string): boolean {
  if (!text) return false
  const qNorm = normalizeSearchText(query)
  if (!qNorm) return false
  const tNorm = normalizeSearchText(text)
  if (tNorm.includes(qNorm)) return true
  const qPhonetic = toSearchPhonetic(qNorm)
  return qPhonetic.length > 0 && toSearchPhonetic(tNorm).includes(qPhonetic)
}

function anyMatchesQuery(candidates: readonly (string | null | undefined)[], query: string): boolean {
  return candidates.some((candidate) => textMatchesQuery(candidate, query))
}

function matchMerchants(merchants: readonly V1Merchant[], query: string): V1Merchant[] {
  return merchants.filter((merchant) => anyMatchesQuery([merchant.name, merchant.description], query))
}

function matchCategories(query: string): V1CategoryEntry[] {
  return V1_CATEGORIES.filter((category) =>
    anyMatchesQuery([category.title, category.slug, ...category.aliases], query),
  )
}

function mergePromos(groups: readonly (readonly V1PromoCode[])[]): V1PromoCode[] {
  const byId = new Map<string, V1PromoCode>()
  for (const group of groups) {
    for (const promo of group) {
      byId.set(promo.id, promo)
    }
  }
  return [...byId.values()]
}

export async function v1BuildSearchResultsDto(rawQuery: string, signal?: AbortSignal): Promise<SearchResultsDto> {
  const trimmed = rawQuery.trim()
  if (!trimmed) {
    const [merchants, promos] = await Promise.all([
      fetchAllV1Merchants(signal),
      fetchAllV1PromoCodes(undefined, signal),
    ])
    const merchantById = new Map(merchants.map((merchant) => [merchant.id, merchant]))
    return {
      query: '',
      merchants: v1MerchantsToListDto(merchants, promos).items,
      offers: promos.map((promo) => v1PromoCodeToOfferDto(promo, merchantById.get(promo.merchant_id))),
    }
  }

  const [merchants, searchPromos] = await Promise.all([
    fetchAllV1Merchants(signal),
    fetchAllV1PromoCodes({ search: trimmed }, signal),
  ])
  const matchedMerchants = matchMerchants(merchants, trimmed)
  const matchedCategories = matchCategories(trimmed)

  const [merchantPromoGroups, categoryPromoGroups] = await Promise.all([
    matchedMerchants.length > 0
      ? Promise.all(matchedMerchants.map((merchant) => fetchAllV1PromoCodes({ merchantId: merchant.id }, signal)))
      : Promise.resolve([]),
    matchedCategories.length > 0
      ? Promise.all(matchedCategories.map((category) => fetchAllV1PromoCodes({ category: category.slug }, signal)))
      : Promise.resolve([]),
  ])

  const combinedPromos = mergePromos([searchPromos, ...merchantPromoGroups, ...categoryPromoGroups])
  const merchantById = new Map(merchants.map((merchant) => [merchant.id, merchant]))

  return {
    query: trimmed,
    merchants: v1MerchantsToListDto(matchedMerchants, combinedPromos).items,
    offers: combinedPromos.map((promo) => v1PromoCodeToOfferDto(promo, merchantById.get(promo.merchant_id))),
  }
}

export async function v1BuildSearchSuggestDto(
  rawQuery: string,
  signal?: AbortSignal,
): Promise<SearchSuggestResponseDto> {
  const trimmed = rawQuery.trim()
  if (!trimmed) {
    return { items: [], did_you_mean: null }
  }

  const [merchants, searchPromos] = await Promise.all([
    fetchAllV1Merchants(signal),
    fetchAllV1PromoCodes({ search: trimmed }, signal),
  ])
  const matchedMerchants = matchMerchants(merchants, trimmed)
  const matchedCategories = matchCategories(trimmed)
  const topMerchants = matchedMerchants.slice(0, 4)

  const [merchantPromoGroups, categoryPromoGroups] = await Promise.all([
    topMerchants.length > 0
      ? Promise.all(topMerchants.map((merchant) => fetchAllV1PromoCodes({ merchantId: merchant.id }, signal)))
      : Promise.resolve([]),
    matchedCategories.length > 0
      ? Promise.all(
          matchedCategories.slice(0, 2).map((category) => fetchAllV1PromoCodes({ category: category.slug }, signal)),
        )
      : Promise.resolve([]),
  ])

  const combinedPromos = mergePromos([searchPromos, ...merchantPromoGroups, ...categoryPromoGroups])

  if (matchedMerchants.length === 0 && matchedCategories.length === 0 && combinedPromos.length === 0) {
    const didYouMean = findTypoSuggestion(
      trimmed,
      merchants.map((merchant) => ({ name: merchant.name, slug: merchant.id })),
    )
    return { items: [], did_you_mean: didYouMean }
  }

  const merchantSummaries = v1MerchantsToListDto(topMerchants, combinedPromos).items
  const merchantItems: SearchSuggestItemDto[] = merchantSummaries.map((merchant) => ({
    kind: 'merchant',
    id: `merchant:${merchant.slug}`,
    title: merchant.name,
    subtitle: null,
    slug: merchant.slug,
    logo_url: merchant.logo_url,
    category_slug: merchant.category_slug,
    offer_count: merchant.offer_count,
  }))

  const categoryItems: SearchSuggestItemDto[] = matchedCategories.slice(0, 2).map((category) => ({
    kind: 'category',
    id: category.id,
    title: category.title,
    subtitle: 'Категория',
    slug: null,
    logo_url: null,
    category_slug: category.slug,
    offer_count: null,
  }))

  const queryItem: SearchSuggestItemDto = {
    kind: 'query',
    id: `query:${trimmed}`,
    title: trimmed,
    subtitle: null,
    slug: null,
    logo_url: null,
    category_slug: null,
    offer_count: combinedPromos.length,
  }

  const items: SearchSuggestItemDto[] = [...merchantItems, ...categoryItems].slice(0, 5)
  items.push(queryItem)

  return { items, did_you_mean: null }
}
