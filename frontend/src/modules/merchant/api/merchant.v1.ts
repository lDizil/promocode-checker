import type { V1Merchant, V1PromoCode } from '@/common/catalog-v1.ts'

import type { MerchantDto, MerchantListDto, MerchantSummaryDto } from './merchant.dto.ts'

const CATEGORY_LABELS: Record<string, string> = {
  food: 'Еда и продукты',
  marketplaces: 'Маркетплейсы',
  clothing: 'Одежда',
  subscriptions: 'Подписки',
  travel: 'Путешествия',
  free: 'Бесплатно',
}

export interface V1MerchantListFilter {
  category?: string
  featured?: boolean
}

function primaryCategory(promoCodes: readonly V1PromoCode[]): { category: string; category_slug: string } {
  const counts = new Map<string, number>()
  for (const promo of promoCodes) {
    const raw = promo.category.trim()
    if (!raw) continue
    counts.set(raw, (counts.get(raw) ?? 0) + 1)
  }

  let bestSlug = ''
  let bestCount = 0
  for (const [slug, count] of counts) {
    if (count > bestCount) {
      bestSlug = slug
      bestCount = count
    }
  }

  if (!bestSlug) return { category: 'Другое', category_slug: 'other' }
  return {
    category: CATEGORY_LABELS[bestSlug] ?? bestSlug,
    category_slug: bestSlug,
  }
}

function latestCheckTimestamp(promoCodes: readonly V1PromoCode[]): string | null {
  let bestIso: string | null = null
  let bestMs = Number.NEGATIVE_INFINITY
  for (const promo of promoCodes) {
    const ts = promo.latest_check?.finished_at
    if (!ts) continue
    const ms = Date.parse(ts)
    if (!Number.isNaN(ms) && ms > bestMs) {
      bestMs = ms
      bestIso = ts
    }
  }
  return bestIso
}

export function v1MerchantToDto(merchant: V1Merchant, promoCodes: readonly V1PromoCode[]): MerchantDto {
  const { category, category_slug } = primaryCategory(promoCodes)
  return {
    slug: merchant.id,
    name: merchant.name,
    logo_url: null,
    site_url: merchant.site_url,
    description: merchant.description ?? null,
    category,
    category_slug,
    updated_at: latestCheckTimestamp(promoCodes),
    how_to_apply: [],
    faq: [],
    last_working_code_at: null,
    verification_enabled: merchant.verification_enabled,
    verification_message: merchant.verification_message ?? null,
  }
}

export function v1MerchantsToListDto(
  merchants: readonly V1Merchant[],
  promoCodes: readonly V1PromoCode[],
  params?: V1MerchantListFilter,
): MerchantListDto {
  const promosByMerchant = new Map<string, V1PromoCode[]>()
  for (const promo of promoCodes) {
    const list = promosByMerchant.get(promo.merchant_id)
    if (list) list.push(promo)
    else promosByMerchant.set(promo.merchant_id, [promo])
  }

  let items: MerchantSummaryDto[] = merchants.map((merchant) => {
    const merchantPromos = promosByMerchant.get(merchant.id) ?? []
    const { category, category_slug } = primaryCategory(merchantPromos)
    return {
      slug: merchant.id,
      name: merchant.name,
      logo_url: null,
      category,
      category_slug,
      offer_count: merchantPromos.length,
      featured: true,
    }
  })

  if (params?.featured) {
    items = items.filter((item) => item.featured)
  }
  if (params?.category && params.category !== 'all') {
    const targetCategory = params.category
    items = items.filter(
      (item) => item.category_slug === targetCategory || item.category_slug.startsWith(`${targetCategory}/`),
    )
  }

  items = items.toSorted((a, b) => b.offer_count - a.offer_count || a.name.localeCompare(b.name, 'ru-RU'))

  return { items, total: items.length }
}
