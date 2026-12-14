import type { OfferDto } from '../api/offer.dto.ts'
import { formatFailReasonLabel } from '../modules/feedback/index.ts'

export type OfferType = OfferDto['type']
export type OfferLifecycle = OfferDto['lifecycle']
export type OfferAudience = OfferDto['audience'][number]
export type Requirement = OfferDto['conditions']['requirements'][number]
export type Availability = 'yes' | 'partial' | 'no'
export type VerificationMethod = NonNullable<OfferDto['verification']['method']>
export type SourceKind = NonNullable<OfferDto['source']>['kind']
export type CustomerType = OfferDto['conditions']['customer_type']
export type Platform = OfferDto['conditions']['platform']
export type CheckStatus = NonNullable<OfferDto['verification']['check_status']>

export interface CheckContext {
  customerType: CustomerType | null
  platform: Platform | null
}

/** How the card renders the offer; see DESIGN_SPEC 3.20 `type`. */
export type OfferKind = 'code' | 'sale' | 'cashback' | 'free'
export type ScoreLevel = 'high' | 'medium' | 'low' | 'unknown' | 'ended'

export interface OfferValue {
  amount: number
  currency: string | null
  kind: 'fixed' | 'percent' | 'credit' | 'quota'
  durationDays: number | null
  label: string | null
}

export interface OfferConditions {
  minOrder: number | null
  minOrderCurrency?: string | null
  customerType: CustomerType
  stackableWith: string[] | null
  platform: Platform
  categoriesInclude: string[]
  categoriesExclude: string[]
  requirements: Requirement[]
}

export interface Verification {
  lastCheckedAt: Date | null
  method: VerificationMethod | null
  score: number | null
  success7d: number
  fail7d: number
  checkStatus?: CheckStatus | null
  checkContext?: CheckContext | null
  enabled?: boolean
  unavailableMessage?: string | null
}

export interface OfferEligibility {
  region: string
  accountType: string
  accountRule: string
  duration: string
  requirementsNote: string | null
}

export interface OfferHowToGetStep {
  title: string
  description: string | null
}

export interface OfferFailReasonStat {
  reason: string
  count: number
}

export type OfferHistoryEventType = NonNullable<OfferDto['history'][number]['event_type']>

export interface OfferHistoryItem {
  date: Date
  title: string
  description: string | null
  state: 'done' | 'current'
  eventType?: OfferHistoryEventType
}

export interface OfferSource {
  kind: SourceKind
  name: string | null
  url: string | null
  seenAt?: Date | null
}

export interface Offer {
  id: string
  type: OfferType
  kind: OfferKind
  categorySlug: string
  merchant: { slug: string; name: string; logoUrl: string | null }
  title: string
  description: string | null
  mechanicText: string | null
  code: string | null
  value: OfferValue
  conditions: OfferConditions
  availability: { status: Availability; reason: string | null } | null
  startsAt: Date | null
  expiresAt: Date | null
  endedAt: Date | null
  afterEnd: string | null
  gotchas: string[]
  eligibility: OfferEligibility | null
  howToGet: OfferHowToGetStep[]
  failReasons: OfferFailReasonStat[]
  history: OfferHistoryItem[]
  changedNote: string | null
  audience: OfferAudience[]
  source: OfferSource | null
  targetUrl: string
  adMarking: { advertiser: string; inn: string; erid: string } | null
  verification: Verification
  lifecycle: OfferLifecycle
  isEnded: boolean
}

const FREE: Record<OfferType, boolean> = {
  promo_code: false,
  sale: false,
  cashback: false,
  free_credit: true,
  free_tier: true,
  trial: true,
  student: true,
  startup: true,
}

export function isFreeOffer(type: OfferType): boolean {
  return FREE[type]
}

function kindOf(type: OfferType): OfferKind {
  if (type === 'promo_code') return 'code'
  if (type === 'sale') return 'sale'
  if (type === 'cashback') return 'cashback'
  return 'free'
}

const toDate = (value: string | null): Date | null => (value === null ? null : new Date(value))

export function toOffer(dto: OfferDto): Offer {
  return {
    id: dto.id,
    type: dto.type,
    kind: kindOf(dto.type),
    categorySlug: dto.category_slug,
    merchant: { slug: dto.merchant.slug, name: dto.merchant.name, logoUrl: dto.merchant.logo_url },
    title: dto.title,
    description: dto.description_short,
    mechanicText: dto.mechanic_text,
    code: dto.code,
    value: {
      amount: dto.value.amount,
      currency: dto.value.currency,
      kind: dto.value.kind,
      durationDays: dto.value.duration_days,
      label: dto.value.label,
    },
    conditions: {
      minOrder: dto.conditions.min_order,
      minOrderCurrency: dto.conditions.min_order_currency,
      customerType: dto.conditions.customer_type,
      stackableWith: dto.conditions.stackable_with,
      platform: dto.conditions.platform,
      categoriesInclude: dto.conditions.categories_include,
      categoriesExclude: dto.conditions.categories_exclude,
      requirements: dto.conditions.requirements,
    },
    availability: dto.availability,
    startsAt: toDate(dto.starts_at),
    expiresAt: toDate(dto.expires_at),
    endedAt: toDate(dto.ended_at),
    afterEnd: dto.after_end,
    gotchas: dto.gotchas,
    eligibility: dto.eligibility
      ? {
          region: dto.eligibility.region,
          accountType: dto.eligibility.account_type,
          accountRule: dto.eligibility.account_rule,
          duration: dto.eligibility.duration,
          requirementsNote: dto.eligibility.requirements_note,
        }
      : null,
    howToGet: dto.how_to_get,
    failReasons: dto.fail_reasons.map((item) => ({
      reason: formatFailReasonLabel(item.reason),
      count: item.count,
    })),
    history: dto.history.map((item) => ({
      date: new Date(item.date),
      title: item.title,
      description: item.description,
      state: item.state,
      ...(item.event_type !== undefined ? { eventType: item.event_type } : {}),
    })),
    changedNote: dto.changed_note,
    audience: dto.audience,
    source: dto.source
      ? {
          kind: dto.source.kind,
          name: dto.source.name,
          url: dto.source.url || null,
          ...(dto.source.seen_at !== undefined ? { seenAt: toDate(dto.source.seen_at) } : {}),
        }
      : null,
    targetUrl: dto.target_url,
    adMarking: dto.ad_marking,
    verification: {
      lastCheckedAt: toDate(dto.verification.last_checked_at),
      method: dto.verification.method,
      score: dto.verification.score,
      success7d: dto.verification.success_7d,
      fail7d: dto.verification.fail_7d,
      checkStatus: dto.verification.check_status,
      checkContext: dto.verification.check_context
        ? {
            customerType: dto.verification.check_context.customer_type,
            platform: dto.verification.check_context.platform,
          }
        : null,
      enabled: dto.verification_enabled ?? dto.verification.verification_enabled,
      unavailableMessage: dto.verification_message ?? dto.verification.verification_message,
    },
    lifecycle: dto.lifecycle,
    isEnded: dto.lifecycle === 'ended' || dto.lifecycle === 'expired',
  }
}

/** DESIGN_SPEC 3.13: 70–100 high, 40–69 medium, 0–39 low; falls back to latest manual check status. */
export function scoreLevel(offer: Pick<Offer, 'isEnded' | 'verification'>): ScoreLevel {
  if (offer.isEnded) return 'ended'
  const { score, checkStatus } = offer.verification
  if (score !== null) {
    if (score >= 70) return 'high'
    if (score >= 40) return 'medium'
    return 'low'
  }
  if (checkStatus === 'applied') return 'high'
  if (checkStatus === 'rejected') return 'low'
  return 'unknown'
}

export type OfferSort = 'reliable' | 'value' | 'fresh' | 'expiring'

const byNullableDesc = (a: number | null, b: number | null) => (b ?? -1) - (a ?? -1)

function reliabilityRank(verification: Verification): number {
  if (verification.score !== null) return verification.score
  if (verification.checkStatus === 'applied') return -0.1
  if (verification.checkStatus === 'rejected') return -1
  return -0.5
}

export function sortOffers(offers: readonly Offer[], sort: OfferSort): Offer[] {
  switch (sort) {
    case 'reliable':
      return offers.toSorted((a, b) => reliabilityRank(b.verification) - reliabilityRank(a.verification))
    case 'value':
      return offers.toSorted((a, b) => b.value.amount - a.value.amount)
    case 'fresh':
      return offers.toSorted((a, b) =>
        byNullableDesc(
          a.verification.lastCheckedAt?.getTime() ?? null,
          b.verification.lastCheckedAt?.getTime() ?? null,
        ),
      )
    case 'expiring':
      return offers.toSorted(
        (a, b) =>
          (a.expiresAt?.getTime() ?? Number.POSITIVE_INFINITY) - (b.expiresAt?.getTime() ?? Number.POSITIVE_INFINITY),
      )
  }
}
