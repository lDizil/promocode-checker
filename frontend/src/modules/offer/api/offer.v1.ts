import { z } from 'zod'

import {
  isV1Uuid,
  minorToMajor,
  v1CurrencySchema,
  v1CustomerTypeSchema,
  v1PlatformSchema,
  v1SafeUrlSchema,
  v1UuidSchema,
  type V1Merchant,
  type V1PromoCode,
} from '@/common/catalog-v1.ts'
import { ApiError, apiGet } from '@/common/http.ts'

import {
  adMarkingDto,
  availabilityDto,
  checkContextDto,
  eligibilityDto,
  failReasonStatDto,
  howToGetStepDto,
  offerHistoryEventTypeDto,
  offerTypeDto,
  requirementDto,
  sourceKindDto,
  type OfferDto,
  type OfferListDto,
  type RecentOffersDto,
} from './offer.dto.ts'

const V1_PAGE_LIMIT = 100
const V1_MAX_OFFSET = 10_000
const V1_OFFER_KINDS = new Set(['code', 'sale', 'cashback', 'free'])

const v1LogoUrlSchema = z.union([z.literal(''), z.url(), z.string().regex(/^\/[a-zA-Z0-9/._-]+$/)]).nullable()

export const v1ApiOfferMerchantSchema = z
  .object({
    id: v1UuidSchema,
    slug: z.string(),
    name: z.string(),
    site_url: v1SafeUrlSchema,
    logo_url: v1LogoUrlSchema,
  })
  .strict()

export const v1ApiOfferValueSchema = z
  .object({
    kind: z.enum(['fixed', 'percent', 'credit', 'quota']),
    amount: z.number(),
    value: z.string().nullable(),
    currency: v1CurrencySchema.nullable(),
    duration_days: z.number().int().positive().nullable(),
    label: z.string().nullable(),
  })
  .strict()

export const v1ApiOfferConditionsSchema = z
  .object({
    customer_type: v1CustomerTypeSchema,
    platform: v1PlatformSchema,
    min_order: z.number().nonnegative().nullable(),
    min_order_minor: z.number().int().nonnegative().nullable(),
    min_order_currency: v1CurrencySchema.nullable(),
    categories_include: z.array(z.string()),
    categories_exclude: z.array(z.string()),
    stackable_with: z.array(z.string()).nullable(),
    region_allow: z.array(z.string()),
    region_deny: z.array(z.string()),
    requirements: z.array(requirementDto),
  })
  .strict()

export const v1ApiOfferSourceSchema = z
  .object({
    kind: sourceKindDto,
    name: z.string().nullable(),
    url: v1SafeUrlSchema.nullable(),
    seen_at: z.iso.datetime({ offset: true }).nullable(),
  })
  .strict()

export const v1ApiOfferVerificationSchema = z
  .object({
    last_checked_at: z.iso.datetime({ offset: true }).nullable(),
    method: z.enum(['api', 'cart_test', 'crowd', 'manual']).nullable(),
    score: z.number().int().min(0).max(100).nullable(),
    success_7d: z.number().int().nonnegative(),
    fail_7d: z.number().int().nonnegative(),
    check_status: z.enum(['applied', 'rejected', 'inconclusive']).nullable(),
    check_context: checkContextDto.nullable(),
  })
  .strict()

export const v1ApiOfferHistoryItemSchema = z
  .object({
    id: v1UuidSchema,
    date: z.iso.datetime({ offset: true }),
    event_type: offerHistoryEventTypeDto,
    title: z.string(),
    description: z.string().nullable(),
    state: z.enum(['done', 'current']),
    old_values: z.record(z.string(), z.unknown()).optional(),
    new_values: z.record(z.string(), z.unknown()).optional(),
  })
  .strict()

export const v1ApiOfferSchema = z
  .object({
    id: v1UuidSchema,
    type: offerTypeDto,
    merchant_id: v1UuidSchema,
    merchant: v1ApiOfferMerchantSchema,
    title: z.string(),
    description_short: z.string().nullable(),
    mechanic_text: z.string().nullable(),
    code: z.string().nullable(),
    category: z.string(),
    category_slug: z.string(),
    value: v1ApiOfferValueSchema,
    conditions: v1ApiOfferConditionsSchema,
    availability: availabilityDto.nullable(),
    starts_at: z.iso.datetime({ offset: true }).nullable(),
    expires_at: z.iso.datetime({ offset: true }).nullable(),
    ended_at: z.iso.datetime({ offset: true }).nullable(),
    clock_start: z.enum(['registration', 'activation']).nullable(),
    after_end: z.string().nullable(),
    gotchas: z.array(z.string()),
    eligibility: eligibilityDto.nullable(),
    how_to_get: z.array(howToGetStepDto),
    fail_reasons: z.array(failReasonStatDto),
    audience: z.array(z.enum(['individual', 'student', 'business'])),
    source: v1ApiOfferSourceSchema.nullable(),
    apply_url: v1SafeUrlSchema,
    target_url: v1SafeUrlSchema,
    ad_marking: adMarkingDto.nullable(),
    verification: v1ApiOfferVerificationSchema,
    verification_enabled: z.boolean(),
    verification_message: z.string().optional(),
    lifecycle: z.enum(['active', 'changed', 'expired', 'ended']),
    changed_note: z.string().nullable(),
    history: z.array(v1ApiOfferHistoryItemSchema),
  })
  .strict()

export const v1ApiOfferPageSchema = z
  .object({
    items: z.array(v1ApiOfferSchema),
    total: z.number().int().nonnegative(),
    limit: z.number().int(),
    offset: z.number().int(),
    has_more: z.boolean(),
  })
  .strict()

export const v1ApiMerchantProfileSchema = z
  .object({
    id: v1UuidSchema,
    slug: z.string(),
    name: z.string(),
    site_url: v1SafeUrlSchema,
    logo_url: v1LogoUrlSchema,
    description: z.string().nullable(),
    category: z.string(),
    category_slug: z.string(),
    offer_count: z.number().int().nonnegative(),
    featured: z.boolean(),
    updated_at: z.iso.datetime({ offset: true }).nullable(),
    how_to_apply: z.array(z.string()),
    faq: z.array(z.object({ question: z.string(), answer: z.string() }).strict()),
    last_working_code_at: z.iso.datetime({ offset: true }).nullable(),
    verification_enabled: z.boolean(),
    verification_message: z.string().optional(),
  })
  .strict()

export const v1ApiMerchantOffersPageSchema = z
  .object({
    merchant: v1ApiMerchantProfileSchema,
    items: z.array(v1ApiOfferSchema),
    total: z.number().int().nonnegative(),
    limit: z.number().int(),
    offset: z.number().int(),
    has_more: z.boolean(),
  })
  .strict()

export const v1ApiRecentOffersResponseSchema = z
  .object({
    stats: z
      .object({
        verified_today: z.number().int().nonnegative(),
        merchants_count: z.number().int().nonnegative(),
      })
      .strict(),
    just_now: z.array(v1ApiOfferSchema),
    earlier_today: z.array(v1ApiOfferSchema),
  })
  .strict()

export type V1ApiOffer = z.infer<typeof v1ApiOfferSchema>
export type V1ApiOfferPage = z.infer<typeof v1ApiOfferPageSchema>
export type V1ApiMerchantOffersPage = z.infer<typeof v1ApiMerchantOffersPageSchema>
export type V1ApiRecentOffersResponse = z.infer<typeof v1ApiRecentOffersResponseSchema>

export interface V1OfferQueryFilter {
  category?: string
  kind?: string
  q?: string
  search?: string
  includeEnded?: boolean
}

export function v1ApiOfferToDto(raw: V1ApiOffer): OfferDto {
  const minOrderCurrency = raw.conditions.min_order_currency
  const minOrder =
    raw.conditions.min_order !== null
      ? raw.conditions.min_order
      : raw.conditions.min_order_minor !== null
        ? minorToMajor(raw.conditions.min_order_minor, minOrderCurrency ?? 'RUB')
        : null

  return {
    id: raw.id,
    type: raw.type,
    category_slug: raw.category_slug?.trim() || raw.category?.trim() || 'other',
    merchant: {
      slug: raw.merchant.slug?.trim() || raw.merchant.id,
      name: raw.merchant.name,
      logo_url: raw.merchant.logo_url || null,
    },
    title: raw.title,
    description_short: raw.description_short,
    mechanic_text: raw.mechanic_text,
    code: raw.code,
    value: {
      amount: raw.value.amount,
      currency: raw.value.currency,
      kind: raw.value.kind,
      duration_days: raw.value.duration_days,
      label: raw.value.label,
    },
    conditions: {
      min_order: minOrder,
      min_order_currency: minOrderCurrency,
      categories_include: raw.conditions.categories_include,
      categories_exclude: raw.conditions.categories_exclude,
      customer_type: raw.conditions.customer_type,
      stackable_with: raw.conditions.stackable_with,
      platform: raw.conditions.platform,
      region_allow: raw.conditions.region_allow,
      region_deny: raw.conditions.region_deny,
      requirements: raw.conditions.requirements,
    },
    availability: raw.availability,
    starts_at: raw.starts_at,
    expires_at: raw.expires_at,
    ended_at: raw.ended_at,
    after_end: raw.after_end,
    gotchas: raw.gotchas,
    eligibility: raw.eligibility,
    how_to_get: raw.how_to_get,
    fail_reasons: raw.fail_reasons,
    history: raw.history.map((item) => ({
      id: item.id,
      date: item.date,
      event_type: item.event_type,
      title: item.title,
      description: item.description,
      state: item.state,
    })),
    changed_note: raw.changed_note,
    audience: raw.audience.length > 0 ? raw.audience : ['individual'],
    source: raw.source
      ? {
          kind: raw.source.kind,
          name: raw.source.name,
          url: raw.source.url || null,
          seen_at: raw.source.seen_at,
        }
      : null,
    target_url: raw.target_url || raw.apply_url,
    ad_marking: raw.ad_marking,
    verification: {
      last_checked_at: raw.verification.last_checked_at,
      method: raw.verification.method,
      score: raw.verification.score,
      success_7d: raw.verification.success_7d,
      fail_7d: raw.verification.fail_7d,
      check_status: raw.verification.check_status,
      check_context: raw.verification.check_context,
      verification_enabled: raw.verification_enabled,
      verification_message: raw.verification_message ?? null,
    },
    verification_enabled: raw.verification_enabled,
    verification_message: raw.verification_message ?? null,
    lifecycle: raw.lifecycle,
  }
}

function normalizeOfferKindParam(rawKind?: string): string | null {
  if (!rawKind) return null
  const normalized = rawKind === 'promo_code' ? 'code' : rawKind.trim()
  if (!normalized || normalized === 'all') return null
  return V1_OFFER_KINDS.has(normalized) ? normalized : '__unsupported__'
}

export async function fetchV1RecentOffersDto(signal?: AbortSignal): Promise<RecentOffersDto> {
  const res = await apiGet('/v1/offers/recent', v1ApiRecentOffersResponseSchema, { signal })
  return {
    stats: res.stats,
    just_now: res.just_now.map(v1ApiOfferToDto),
    earlier_today: res.earlier_today.map(v1ApiOfferToDto),
  }
}

export async function fetchV1OffersListDto(params?: V1OfferQueryFilter, signal?: AbortSignal): Promise<OfferListDto> {
  const kind = normalizeOfferKindParam(params?.kind)
  if (kind === '__unsupported__') {
    return { items: [], total: 0 }
  }

  const category =
    params?.category && params.category !== 'all' ? params.category.replaceAll('\0', '').trim().slice(0, 64) : undefined
  const rawSearch = params?.search ?? params?.q
  const search = rawSearch ? rawSearch.replaceAll('\0', '').trim().slice(0, 100) : undefined

  const items: OfferDto[] = []
  let reportedTotal: number | undefined
  let offset = 0

  while (offset < V1_MAX_OFFSET) {
    const qs = new URLSearchParams({
      limit: String(V1_PAGE_LIMIT),
      offset: String(offset),
    })
    if (category) qs.set('category', category)
    if (kind) qs.set('kind', kind)
    if (search) qs.set('search', search)
    if (params?.includeEnded !== undefined) qs.set('include_ended', String(params.includeEnded))

    const page = await apiGet(`/v1/offers?${qs.toString()}`, v1ApiOfferPageSchema, { signal })
    if (reportedTotal === undefined) {
      reportedTotal = page.total
    }
    items.push(...page.items.map(v1ApiOfferToDto))
    if (!page.has_more || page.items.length === 0) break
    offset += V1_PAGE_LIMIT
  }

  return { items, total: reportedTotal ?? items.length }
}

export async function fetchV1MerchantOffersDto(slug: string, signal?: AbortSignal): Promise<OfferListDto> {
  if (!isV1Uuid(slug)) {
    throw new ApiError(404, `/v1/merchants/${slug}/offers`)
  }

  const items: OfferDto[] = []
  let reportedTotal: number | undefined
  let offset = 0

  while (offset < V1_MAX_OFFSET) {
    const qs = new URLSearchParams({
      limit: String(V1_PAGE_LIMIT),
      offset: String(offset),
    })
    const page = await apiGet(
      `/v1/merchants/${encodeURIComponent(slug)}/offers?${qs.toString()}`,
      v1ApiMerchantOffersPageSchema,
      { signal },
    )
    if (reportedTotal === undefined) {
      reportedTotal = page.total
    }
    items.push(...page.items.map(v1ApiOfferToDto))
    if (!page.has_more || page.items.length === 0) break
    offset += V1_PAGE_LIMIT
  }

  return { items, total: reportedTotal ?? items.length }
}

export async function fetchV1OfferDetailDto(id: string, signal?: AbortSignal): Promise<OfferDto> {
  if (!isV1Uuid(id)) {
    throw new ApiError(404, `/v1/offers/${id}`)
  }
  const raw = await apiGet(`/v1/offers/${encodeURIComponent(id)}`, v1ApiOfferSchema, { signal })
  return v1ApiOfferToDto(raw)
}

const TWO_HOURS_MS = 2 * 60 * 60 * 1000
const DAY_MS = 24 * 60 * 60 * 1000
const JUST_NOW_LIMIT = 4
const EARLIER_TODAY_LIMIT = 6

function safeHostname(rawUrl: string): string | null {
  try {
    const hostname = new URL(rawUrl).hostname.replace(/^www\./i, '')
    return hostname || null
  } catch {
    return null
  }
}

function mapV1Benefit(benefit: V1PromoCode['benefit']): OfferDto['value'] {
  if (benefit.kind === 'free_shipping') {
    return {
      amount: 0,
      currency: null,
      kind: 'fixed',
      duration_days: null,
      label: 'Бесплатная доставка',
    }
  }

  const parsed = Number(benefit.value ?? 0)
  const amount = Number.isFinite(parsed) ? parsed : 0

  if (benefit.kind === 'percent') {
    return {
      amount,
      currency: null,
      kind: 'percent',
      duration_days: null,
      label: null,
    }
  }

  return {
    amount,
    currency: benefit.currency ?? 'RUB',
    kind: 'fixed',
    duration_days: null,
    label: null,
  }
}

export function v1PromoCodeToOfferDto(promo: V1PromoCode, merchant?: V1Merchant): OfferDto {
  const minOrderCurrency = promo.conditions.min_order_currency ?? null
  const minOrder =
    promo.conditions.min_order_minor !== undefined
      ? minorToMajor(promo.conditions.min_order_minor, minOrderCurrency ?? 'RUB')
      : null

  return {
    id: promo.id,
    type: 'promo_code',
    category_slug: promo.category,
    merchant: {
      slug: promo.merchant_id,
      name: merchant?.name ?? 'Магазин',
      logo_url: null,
    },
    title: promo.benefit.kind === 'free_shipping' ? 'Бесплатная доставка' : `Промокод ${promo.code}`,
    description_short: null,
    mechanic_text: null,
    code: promo.code,
    value: mapV1Benefit(promo.benefit),
    conditions: {
      min_order: minOrder,
      min_order_currency: minOrderCurrency,
      categories_include: promo.conditions.include_products ?? [],
      categories_exclude: promo.conditions.exclude_products ?? [],
      customer_type: promo.conditions.customer_type,
      stackable_with: null,
      platform: promo.conditions.platform,
      region_allow: [],
      region_deny: [],
      requirements: [],
    },
    availability: null,
    starts_at: promo.valid_from ?? null,
    expires_at: promo.valid_until ?? null,
    ended_at: null,
    after_end: null,
    gotchas: [],
    eligibility: null,
    how_to_get: [],
    fail_reasons: [],
    history: [],
    changed_note: null,
    audience: ['individual'],
    source: promo.source_url
      ? { kind: 'official_page', name: safeHostname(promo.source_url), url: promo.source_url }
      : null,
    target_url: promo.apply_url,
    ad_marking: null,
    verification: promo.latest_check
      ? {
          last_checked_at: promo.latest_check.finished_at,
          method: promo.latest_check.method,
          score: null,
          success_7d: 0,
          fail_7d: 0,
          check_status: promo.latest_check.status,
          check_context: {
            customer_type: promo.latest_check.context.customer_type ?? null,
            platform: promo.latest_check.context.platform ?? null,
          },
          verification_enabled: promo.verification_enabled,
          verification_message: promo.verification_message ?? null,
        }
      : {
          last_checked_at: null,
          method: null,
          score: null,
          success_7d: 0,
          fail_7d: 0,
          check_status: null,
          check_context: null,
          verification_enabled: promo.verification_enabled,
          verification_message: promo.verification_message ?? null,
        },
    lifecycle: 'active',
  }
}

export function v1BuildRecentOffersDto(
  merchants: readonly V1Merchant[],
  promos: readonly V1PromoCode[],
  now: Date = new Date(),
): RecentOffersDto {
  const merchantMap = new Map(merchants.map((merchant) => [merchant.id, merchant]))
  const nowMs = now.getTime()

  let verifiedToday = 0
  for (const promo of promos) {
    if (!promo.latest_check) continue
    const checkedMs = Date.parse(promo.latest_check.finished_at)
    if (!Number.isNaN(checkedMs) && nowMs - checkedMs <= DAY_MS) {
      verifiedToday++
    }
  }

  const sorted = promos.toSorted((a, b) => {
    const aMs = a.latest_check ? Date.parse(a.latest_check.finished_at) : Number.NEGATIVE_INFINITY
    const bMs = b.latest_check ? Date.parse(b.latest_check.finished_at) : Number.NEGATIVE_INFINITY
    return (Number.isNaN(bMs) ? Number.NEGATIVE_INFINITY : bMs) - (Number.isNaN(aMs) ? Number.NEGATIVE_INFINITY : aMs)
  })

  const justNow: OfferDto[] = []
  const earlierToday: OfferDto[] = []

  for (const promo of sorted) {
    const dto = v1PromoCodeToOfferDto(promo, merchantMap.get(promo.merchant_id))
    const checkedMs = promo.latest_check ? Date.parse(promo.latest_check.finished_at) : Number.NaN
    const withinTwoHours = !Number.isNaN(checkedMs) && nowMs - checkedMs <= TWO_HOURS_MS

    if (withinTwoHours && justNow.length < JUST_NOW_LIMIT) {
      justNow.push(dto)
    } else if (earlierToday.length < EARLIER_TODAY_LIMIT) {
      earlierToday.push(dto)
    }
  }

  return {
    stats: {
      verified_today: verifiedToday,
      merchants_count: merchants.length,
    },
    just_now: justNow,
    earlier_today: earlierToday,
  }
}
