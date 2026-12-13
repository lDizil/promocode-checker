import { minorToMajor, type V1Merchant, type V1PromoCode } from '@/common/catalog-v1.ts'

import type { OfferDto, RecentOffersDto } from './offer.dto.ts'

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
