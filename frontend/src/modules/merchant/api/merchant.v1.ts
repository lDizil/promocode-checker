import { z } from 'zod'

import { isV1Uuid, v1SafeUrlSchema, v1UuidSchema, type V1Merchant, type V1PromoCode } from '@/common/catalog-v1.ts'
import { ApiError, apiGet } from '@/common/http.ts'

import { logoUrlDto, type MerchantDto, type MerchantListDto, type MerchantSummaryDto } from './merchant.dto.ts'

const V1_PAGE_LIMIT = 100
const V1_MAX_OFFSET = 10_000

const CATEGORY_LABELS: Record<string, string> = {
  food: 'Еда и продукты',
  marketplaces: 'Маркетплейсы',
  clothing: 'Одежда',
  subscriptions: 'Подписки',
  travel: 'Путешествия',
  free: 'Бесплатно',
  'free/cloud': 'Бесплатно › Облака и VPS',
  'free/ai': 'Бесплатно › ИИ-модели и API',
  'free/hosting': 'Бесплатно › Хостинг',
  'free/tools': 'Бесплатно › Инструменты',
  'free/students': 'Бесплатно › Студентам',
}

export interface V1MerchantListFilter {
  category?: string
  featured?: boolean
}

export const v1LogoUrlInputSchema = z.union([z.literal(''), logoUrlDto])

export const v1ApiMerchantFaqItemSchema = z
  .object({
    question: z.string(),
    answer: z.string(),
  })
  .strict()

export const v1ApiMerchantSchema = z
  .object({
    id: v1UuidSchema,
    name: z.string(),
    site_url: v1SafeUrlSchema,
    description: z.string().nullable().optional(),
    slug: z.string().optional(),
    logo_url: v1LogoUrlInputSchema.optional(),
    category: z.string().optional(),
    category_slug: z.string().optional(),
    offer_count: z.number().int().nonnegative().optional(),
    featured: z.boolean().optional(),
    updated_at: z.iso.datetime({ offset: true }).nullable().optional(),
    how_to_apply: z.array(z.string()).optional(),
    faq: z.array(v1ApiMerchantFaqItemSchema).optional(),
    last_working_code_at: z.iso.datetime({ offset: true }).nullable().optional(),
    verification_enabled: z.boolean(),
    verification_message: z.string().nullable().optional(),
  })
  .strict()

export const v1ApiMerchantPageSchema = z
  .object({
    items: z.array(v1ApiMerchantSchema),
    limit: z.number().int(),
    offset: z.number().int(),
    has_more: z.boolean(),
    total: z.number().int().nonnegative().optional(),
  })
  .strict()

export const v1ApiMerchantSummarySchema = z
  .object({
    id: v1UuidSchema,
    slug: z.string(),
    name: z.string(),
    site_url: v1SafeUrlSchema,
    logo_url: v1LogoUrlInputSchema,
    category: z.string(),
    category_slug: z.string(),
    offer_count: z.number().int().nonnegative(),
    featured: z.boolean(),
    verification_enabled: z.boolean(),
    verification_message: z.string().optional(),
  })
  .strict()

export type V1ApiMerchant = z.infer<typeof v1ApiMerchantSchema>
export type V1ApiMerchantPage = z.infer<typeof v1ApiMerchantPageSchema>
export type V1ApiMerchantSummary = z.infer<typeof v1ApiMerchantSummarySchema>

function normalizeLogoUrl(raw: string | null | undefined): string | null {
  return !raw ? null : raw
}

function normalizeMerchantCategory(
  rawCategory?: string,
  rawCategorySlug?: string,
): { category: string; category_slug: string } {
  const slug = rawCategorySlug?.trim() || ''
  const category = rawCategory?.trim() || ''
  if (slug) {
    return {
      category: category || CATEGORY_LABELS[slug] || (slug === 'other' ? 'Другое' : slug),
      category_slug: slug,
    }
  }
  if (category) {
    return {
      category: CATEGORY_LABELS[category] ?? category,
      category_slug: category in CATEGORY_LABELS ? category : 'other',
    }
  }
  return { category: 'Другое', category_slug: 'other' }
}

export function v1ApiMerchantToDto(merchant: V1ApiMerchant): MerchantDto {
  const { category, category_slug } = normalizeMerchantCategory(merchant.category, merchant.category_slug)
  return {
    slug: merchant.slug?.trim() || merchant.id,
    name: merchant.name,
    logo_url: normalizeLogoUrl(merchant.logo_url),
    site_url: merchant.site_url,
    description: merchant.description ?? null,
    category,
    category_slug,
    updated_at: merchant.updated_at ?? null,
    how_to_apply: merchant.how_to_apply ?? [],
    faq: merchant.faq ?? [],
    last_working_code_at: merchant.last_working_code_at ?? null,
    verification_enabled: merchant.verification_enabled,
    verification_message: merchant.verification_message ?? null,
  }
}

export function v1ApiMerchantToSummaryDto(merchant: V1ApiMerchant | V1ApiMerchantSummary): MerchantSummaryDto {
  const { category, category_slug } = normalizeMerchantCategory(merchant.category, merchant.category_slug)
  return {
    slug: merchant.slug?.trim() || merchant.id,
    name: merchant.name,
    logo_url: normalizeLogoUrl(merchant.logo_url),
    category,
    category_slug,
    offer_count: merchant.offer_count ?? 0,
    featured: merchant.featured ?? false,
  }
}

export async function fetchV1MerchantListDto(
  params?: V1MerchantListFilter,
  signal?: AbortSignal,
): Promise<MerchantListDto> {
  const category =
    params?.category && params.category !== 'all' ? params.category.replaceAll('\0', '').trim().slice(0, 64) : undefined
  const items: MerchantSummaryDto[] = []
  let reportedTotal: number | undefined
  let offset = 0

  while (offset < V1_MAX_OFFSET) {
    const qs = new URLSearchParams({
      limit: String(V1_PAGE_LIMIT),
      offset: String(offset),
    })
    if (category) qs.set('category', category)
    if (params?.featured) qs.set('featured', 'true')

    const page = await apiGet(`/v1/merchants?${qs.toString()}`, v1ApiMerchantPageSchema, { signal })
    if (reportedTotal === undefined && page.total !== undefined) {
      reportedTotal = page.total
    }
    items.push(...page.items.map(v1ApiMerchantToSummaryDto))
    if (!page.has_more || page.items.length === 0) break
    offset += V1_PAGE_LIMIT
  }

  return { items, total: reportedTotal ?? items.length }
}

export async function fetchV1MerchantDetailDto(slug: string, signal?: AbortSignal): Promise<MerchantDto> {
  if (!isV1Uuid(slug)) {
    throw new ApiError(404, `/v1/merchants/${slug}`)
  }
  const merchant = await apiGet(`/v1/merchants/${encodeURIComponent(slug)}`, v1ApiMerchantSchema, { signal })
  return v1ApiMerchantToDto(merchant)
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
