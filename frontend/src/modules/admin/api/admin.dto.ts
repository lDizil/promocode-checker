import { z } from 'zod'

import {
  v1BenefitKindSchema,
  v1CheckContextSchema,
  v1CurrencySchema,
  v1CustomerTypeSchema,
  v1PlatformSchema,
  v1PromoCodeSchema,
  v1SafeUrlSchema,
  v1UuidSchema,
} from '@/common/catalog-v1.ts'

export const adminRoleDto = z.enum(['admin', 'editor'])

export const adminMerchantVisibilityDto = z.enum(['visible', 'hidden', 'archived'])

export const adminMerchantDto = z
  .object({
    id: v1UuidSchema,
    slug: z.string().optional(),
    name: z.string(),
    site_url: v1SafeUrlSchema,
    description: z.string().optional(),
    visibility_status: adminMerchantVisibilityDto,
    visible: z.boolean(),
    effective_visible: z.boolean(),
    verification_enabled: z.boolean(),
    effective_verification_enabled: z.boolean(),
    verification_message: z.string().optional(),
    archived_at: z.iso.datetime({ offset: true }).optional(),
    promo_code_count: z.number().int().nonnegative(),
    promo_check_count: z.number().int().nonnegative(),
  })
  .strict()

export const adminMerchantPageDto = z
  .object({
    items: z.array(adminMerchantDto),
    limit: z.number().int(),
    offset: z.number().int(),
    has_more: z.boolean(),
  })
  .strict()

export const adminMerchantListFilterDto = z.object({
  limit: z.number().int().min(1).max(100).optional(),
  offset: z.number().int().min(0).max(10_000).optional(),
  status: adminMerchantVisibilityDto.optional(),
  verification_enabled: z.boolean().optional(),
  search: z.string().max(100).optional(),
})

export const merchantFaqItemDto = z
  .object({
    question: z.string().min(1).max(300),
    answer: z.string().min(1).max(2000),
  })
  .strict()

export const createMerchantRequestDto = z
  .object({
    name: z.string().min(1).max(200),
    site_url: z.string().min(1).max(2048),
    slug: z.string().max(100).nullable().optional(),
    description: z.string().max(4000).nullable().optional(),
    category: z.string().max(64).nullable().optional(),
    logo_url: z.string().max(2048).nullable().optional(),
    featured: z.boolean().optional(),
    how_to_apply: z.array(z.string().min(1).max(500)).max(20).optional(),
    faq: z.array(merchantFaqItemDto).max(20).optional(),
    visible: z.boolean().optional(),
    verification_enabled: z.boolean().optional(),
  })
  .strict()

export const staffMerchantDto = z.object({
  id: v1UuidSchema,
  name: z.string(),
  site_url: v1SafeUrlSchema,
  category: z.string().optional(),
  category_slug: z.string().optional(),
  verification_enabled: z.boolean(),
})

export const staffMerchantPageDto = z.object({
  items: z.array(staffMerchantDto),
  limit: z.number().int(),
  offset: z.number().int(),
  has_more: z.boolean(),
  total: z.number().int().nonnegative().optional(),
})

export const merchantPatchDto = z
  .object({
    name: z.string().min(1).max(200).optional(),
    site_url: z.string().min(1).max(2048).optional(),
    description: z.string().max(4000).nullable().optional(),
  })
  .strict()
  .refine((patch) => patch.name !== undefined || patch.site_url !== undefined || patch.description !== undefined, {
    message: 'Патч магазина должен содержать хотя бы одно поле',
  })

const benefitPatchDto = z
  .object({
    kind: v1BenefitKindSchema,
    value: z
      .string()
      .max(64)
      .regex(/^[0-9]+(\.[0-9]+)?$/)
      .optional(),
    currency: v1CurrencySchema.optional(),
  })
  .strict()

const patchProductListDto = z.array(z.string().min(1).max(200)).max(100)

const conditionsPatchDto = z
  .object({
    customer_type: v1CustomerTypeSchema,
    platform: v1PlatformSchema,
    min_order_minor: z.number().int().nonnegative().optional(),
    min_order_currency: v1CurrencySchema.optional(),
    include_products: patchProductListDto.optional(),
    exclude_products: patchProductListDto.optional(),
  })
  .strict()

export const promoCodePatchDto = z
  .object({
    benefit: benefitPatchDto.optional(),
    conditions: conditionsPatchDto.optional(),
    valid_from: z.iso.datetime({ offset: true }).nullable().optional(),
    valid_until: z.iso.datetime({ offset: true }).nullable().optional(),
    target_url: z.string().min(1).max(2048).nullable().optional(),
  })
  .strict()
  .refine(
    (patch) =>
      patch.benefit !== undefined ||
      patch.conditions !== undefined ||
      patch.valid_from !== undefined ||
      patch.valid_until !== undefined ||
      patch.target_url !== undefined,
    { message: 'Патч промокода должен содержать хотя бы одно поле' },
  )

export const adminOfferTypeDto = z.enum([
  'promo_code',
  'sale',
  'cashback',
  'free_credit',
  'free_tier',
  'trial',
  'student',
  'startup',
])

export const adminOfferKindDto = z.enum(['code', 'sale', 'cashback', 'free'])

export const adminOfferValueKindDto = z.enum(['fixed', 'percent', 'credit', 'quota'])

export const offerBenefitKindInputDto = z.enum(['percent', 'fixed', 'free_shipping', 'credit', 'quota'])

export const adminOfferRequirementDto = z.enum([
  'card',
  'foreign_card',
  'phone',
  'kyc',
  'corporate_domain',
  'student_status',
])

export const adminOfferAudienceDto = z.enum(['individual', 'student', 'business'])

export const adminOfferAvailabilityStatusDto = z.enum(['yes', 'partial', 'no'])

export const adminClockStartDto = z.enum(['registration', 'activation'])

export const adminOfferSourceKindDto = z.enum([
  'partner_api',
  'official_page',
  'partner_channel',
  'user_submission',
  'user_forward',
])

export const adminVerificationMethodDto = z.enum(['api', 'cart_test', 'crowd', 'manual'])

export const adminCheckStatusDto = z.enum(['applied', 'rejected', 'inconclusive'])

export const adminOfferLifecycleDto = z.enum(['active', 'changed', 'expired', 'ended'])

export const adminOfferPublicationStatusDto = z.enum(['published', 'check_only', 'pending'])

export const submissionSourceKindDto = z.enum(['telegram', 'email', 'site', 'blogger', 'other'])

export const submissionSelfCheckedDto = z.enum(['yes', 'no'])

export const submissionStatusDto = z.enum(['pending', 'published', 'rejected'])

export const adMarkingDto = z
  .object({
    advertiser: z.string().min(1).max(200),
    inn: z.string().regex(/^\d{10}(\d{2})?$/),
    erid: z.string().min(1).max(100),
  })
  .strict()

export const offerBenefitInputDto = z
  .object({
    kind: offerBenefitKindInputDto,
    value: z.string().max(64).nullable().optional(),
    currency: v1CurrencySchema.nullable().optional(),
    duration_days: z.number().int().min(1).nullable().optional(),
    label: z.string().max(120).nullable().optional(),
  })
  .strict()

export const offerConditionsInputDto = z
  .object({
    customer_type: v1CustomerTypeSchema.optional(),
    platform: v1PlatformSchema.optional(),
    min_order_minor: z.number().int().nonnegative().nullable().optional(),
    min_order_currency: v1CurrencySchema.nullable().optional(),
    include_products: patchProductListDto.optional(),
    exclude_products: patchProductListDto.optional(),
    stackable_with: z.array(z.string().min(1).max(200)).max(50).nullable().optional(),
    region_allow: z.array(z.string().min(1).max(32)).max(50).optional(),
    region_deny: z.array(z.string().min(1).max(32)).max(50).optional(),
    requirements: z.array(adminOfferRequirementDto).optional(),
    audience: z.array(adminOfferAudienceDto).optional(),
  })
  .strict()

export const offerEligibilityInputDto = z
  .object({
    region: z.string().min(1).max(100),
    account_type: z.string().min(1).max(100),
    account_rule: z.string().min(1).max(300),
    duration: z.string().min(1).max(100),
    requirements_note: z.string().max(500).nullable().optional(),
  })
  .strict()

export const offerHowToGetStepInputDto = z
  .object({
    title: z.string().min(1).max(300),
    description: z.string().max(1000).nullable().optional(),
  })
  .strict()

export const adminOfferMerchantDto = z
  .object({
    id: v1UuidSchema,
    slug: z.string(),
    name: z.string(),
    site_url: z.string(),
    logo_url: z.string().nullable(),
  })
  .strict()

export const adminOfferValueDto = z
  .object({
    kind: adminOfferValueKindDto,
    amount: z.number(),
    value: z.string().nullable(),
    currency: v1CurrencySchema.nullable(),
    duration_days: z.number().int().min(1).nullable(),
    label: z.string().nullable(),
  })
  .strict()

export const adminOfferConditionsDto = z
  .object({
    customer_type: v1CustomerTypeSchema,
    platform: v1PlatformSchema,
    min_order: z.number().nullable(),
    min_order_minor: z.number().int().nonnegative().nullable(),
    min_order_currency: v1CurrencySchema.nullable(),
    categories_include: z.array(z.string()),
    categories_exclude: z.array(z.string()),
    stackable_with: z.array(z.string()).nullable(),
    region_allow: z.array(z.string()),
    region_deny: z.array(z.string()),
    requirements: z.array(adminOfferRequirementDto),
  })
  .strict()

export const adminOfferAvailabilityDto = z
  .object({
    status: adminOfferAvailabilityStatusDto,
    reason: z.string().nullable(),
  })
  .strict()

export const adminOfferSourceDto = z
  .object({
    kind: adminOfferSourceKindDto,
    name: z.string().nullable(),
    url: z.string().nullable(),
    seen_at: z.iso.datetime({ offset: true }).nullable(),
  })
  .strict()

export const adminOfferEligibilityDto = z
  .object({
    region: z.string(),
    account_type: z.string(),
    account_rule: z.string(),
    duration: z.string(),
    requirements_note: z.string().nullable(),
  })
  .strict()

export const adminOfferHowToGetStepDto = z
  .object({
    title: z.string(),
    description: z.string().nullable(),
  })
  .strict()

export const adminFailReasonStatDto = z
  .object({
    reason: z.string(),
    count: z.number().int().nonnegative(),
  })
  .strict()

export const adminOfferCheckContextDto = z
  .object({
    customer_type: v1CustomerTypeSchema.nullable(),
    platform: v1PlatformSchema.nullable(),
  })
  .strict()

export const adminOfferVerificationDto = z
  .object({
    last_checked_at: z.iso.datetime({ offset: true }).nullable(),
    method: adminVerificationMethodDto.nullable(),
    score: z.number().int().min(0).max(100).nullable(),
    success_7d: z.number().int().nonnegative(),
    fail_7d: z.number().int().nonnegative(),
    check_status: adminCheckStatusDto.nullable(),
    check_context: adminOfferCheckContextDto.nullable(),
  })
  .strict()

export type JsonValue = string | number | boolean | null | JsonValue[] | { [key: string]: JsonValue }

const jsonValueDto: z.ZodType<JsonValue> = z.lazy(() =>
  z.union([z.string(), z.number(), z.boolean(), z.null(), z.array(jsonValueDto), z.record(z.string(), jsonValueDto)]),
)

export const adminOfferHistoryItemDto = z
  .object({
    id: v1UuidSchema,
    date: z.iso.datetime({ offset: true }),
    event_type: z.enum(['created', 'terms_changed', 'verified', 'expired', 'ended', 'reactivated']),
    title: z.string(),
    description: z.string().nullable(),
    state: z.enum(['done', 'current']),
    old_values: z.record(z.string(), jsonValueDto).optional(),
    new_values: z.record(z.string(), jsonValueDto).optional(),
  })
  .strict()

export const adminAdMarkingResponseDto = z
  .object({
    advertiser: z.string(),
    inn: z.string(),
    erid: z.string(),
  })
  .strict()

export const adminOfferDto = z
  .object({
    id: v1UuidSchema,
    type: adminOfferTypeDto,
    merchant_id: v1UuidSchema,
    merchant: adminOfferMerchantDto,
    title: z.string(),
    description_short: z.string().nullable(),
    mechanic_text: z.string().nullable(),
    code: z.string().nullable(),
    category: z.string(),
    category_slug: z.string(),
    value: adminOfferValueDto,
    conditions: adminOfferConditionsDto,
    availability: adminOfferAvailabilityDto.nullable(),
    starts_at: z.iso.datetime({ offset: true }).nullable(),
    expires_at: z.iso.datetime({ offset: true }).nullable(),
    ended_at: z.iso.datetime({ offset: true }).nullable(),
    clock_start: adminClockStartDto.nullable(),
    after_end: z.string().nullable(),
    gotchas: z.array(z.string()),
    eligibility: adminOfferEligibilityDto.nullable(),
    how_to_get: z.array(adminOfferHowToGetStepDto),
    fail_reasons: z.array(adminFailReasonStatDto),
    audience: z.array(adminOfferAudienceDto),
    source: adminOfferSourceDto.nullable(),
    apply_url: z.string(),
    target_url: z.string(),
    ad_marking: adminAdMarkingResponseDto.nullable(),
    verification: adminOfferVerificationDto,
    verification_enabled: z.boolean(),
    verification_message: z.string().optional(),
    lifecycle: adminOfferLifecycleDto,
    changed_note: z.string().nullable(),
    history: z.array(adminOfferHistoryItemDto),
  })
  .strict()

export const adminOfferPageDto = z
  .object({
    items: z.array(adminOfferDto),
    total: z.number().int().nonnegative(),
    limit: z.number().int(),
    offset: z.number().int(),
    has_more: z.boolean(),
  })
  .strict()

export const adminOfferListFilterDto = z.object({
  limit: z.number().int().min(1).max(100).optional(),
  offset: z.number().int().min(0).max(10_000).optional(),
  merchant_id: v1UuidSchema.optional(),
  kind: adminOfferKindDto.optional(),
  category: z.string().max(64).optional(),
  include_ended: z.boolean().optional(),
  search: z.string().max(100).optional(),
})

export const adminSubmissionDto = z
  .object({
    id: v1UuidSchema,
    status: submissionStatusDto,
    merchant_id: v1UuidSchema.nullable(),
    merchant_slug: z.string().nullable(),
    submitted_merchant_name: z.string(),
    merchant_name: z.string().nullable(),
    code: z.string(),
    value: z.string(),
    first_order_only: z.boolean(),
    min_order: z.number().nullable(),
    min_order_minor: z.number().int().nullable(),
    categories_note: z.string().nullable(),
    app_only: z.boolean(),
    expires_at: z.iso.datetime({ offset: true }).nullable(),
    source_kind: submissionSourceKindDto,
    source_url: z.string().nullable(),
    self_checked: submissionSelfCheckedDto,
    not_personal: z.boolean(),
    is_personal_suspected: z.boolean(),
    personal_flag_reason: z.string().nullable(),
    rejection_reason: z.string().nullable(),
    promo_code_id: v1UuidSchema.nullable(),
    moderated_at: z.iso.datetime({ offset: true }).nullable(),
    created_at: z.iso.datetime({ offset: true }),
  })
  .strict()

export const adminSubmissionPageDto = z
  .object({
    items: z.array(adminSubmissionDto),
    total: z.number().int().nonnegative(),
    limit: z.number().int(),
    offset: z.number().int(),
    has_more: z.boolean(),
  })
  .strict()

export const adminSubmissionListFilterDto = z.object({
  limit: z.number().int().min(1).max(100).optional(),
  offset: z.number().int().min(0).max(10_000).optional(),
  status: submissionStatusDto.optional(),
  merchant_id: v1UuidSchema.optional(),
  personal_suspected: z.boolean().optional(),
  search: z.string().max(100).optional(),
})

export const publishSubmissionRequestDto = z
  .object({
    merchant_id: v1UuidSchema.nullable().optional(),
    offer_type: adminOfferTypeDto.optional(),
    code: z.string().max(64).nullable().optional(),
    category: z.string().min(1).max(64),
    benefit: offerBenefitInputDto,
    conditions: offerConditionsInputDto.nullable().optional(),
    valid_from: z.iso.datetime({ offset: true }).nullable().optional(),
    valid_until: z.iso.datetime({ offset: true }).nullable().optional(),
    source_url: z.string().max(2048).nullable().optional(),
    is_personal: z.boolean().optional(),
    is_one_time: z.boolean().optional(),
    title: z.string().max(300).nullable().optional(),
    description_short: z.string().max(1000).nullable().optional(),
    mechanic_text: z.string().max(1000).nullable().optional(),
    available_in_rf: adminOfferAvailabilityStatusDto.nullable().optional(),
    availability_reason: z.string().max(500).nullable().optional(),
    clock_start: adminClockStartDto.nullable().optional(),
    after_end: z.string().max(500).nullable().optional(),
    gotchas: z.array(z.string().min(1).max(500)).max(30).optional(),
    eligibility: offerEligibilityInputDto.nullable().optional(),
    how_to_get: z.array(offerHowToGetStepInputDto).max(20).optional(),
    target_url: z.string().max(2048).nullable().optional(),
    source_name: z.string().max(200).nullable().optional(),
    ad_marking: adMarkingDto.nullable().optional(),
  })
  .strict()

export const publishSubmissionResponseDto = z
  .object({
    submission: adminSubmissionDto,
    offer: adminOfferDto,
  })
  .strict()

export const rejectSubmissionRequestDto = z
  .object({
    reason: z.string().min(1).max(500),
  })
  .strict()

export const createOfferRequestDto = z
  .object({
    merchant_id: v1UuidSchema,
    offer_type: adminOfferTypeDto.optional(),
    code: z.string().max(64).nullable().optional(),
    category: z.string().min(1).max(64),
    benefit: offerBenefitInputDto,
    conditions: offerConditionsInputDto.nullable().optional(),
    valid_from: z.iso.datetime({ offset: true }).nullable().optional(),
    valid_until: z.iso.datetime({ offset: true }).nullable().optional(),
    source_kind: adminOfferSourceKindDto.nullable().optional(),
    source_url: z.string().max(2048).nullable().optional(),
    source_name: z.string().max(200).nullable().optional(),
    is_personal: z.boolean().optional(),
    is_one_time: z.boolean().optional(),
    publication_status: adminOfferPublicationStatusDto.optional(),
    title: z.string().max(300).nullable().optional(),
    description_short: z.string().max(1000).nullable().optional(),
    mechanic_text: z.string().max(1000).nullable().optional(),
    available_in_rf: adminOfferAvailabilityStatusDto.nullable().optional(),
    availability_reason: z.string().max(500).nullable().optional(),
    clock_start: adminClockStartDto.nullable().optional(),
    after_end: z.string().max(500).nullable().optional(),
    gotchas: z.array(z.string().min(1).max(500)).max(30).optional(),
    eligibility: offerEligibilityInputDto.nullable().optional(),
    how_to_get: z.array(offerHowToGetStepInputDto).max(20).optional(),
    target_url: z.string().max(2048).nullable().optional(),
    ad_marking: adMarkingDto.nullable().optional(),
  })
  .strict()

export const manualCheckRequestDto = z
  .object({
    status: adminCheckStatusDto,
    checked_at: z.iso.datetime({ offset: true }).nullable().optional(),
    customer_type: v1CustomerTypeSchema.optional(),
    platform: v1PlatformSchema.optional(),
    discount: offerBenefitInputDto.nullable().optional(),
    min_order_minor: z.number().int().nonnegative().nullable().optional(),
    min_order_currency: v1CurrencySchema.nullable().optional(),
    conditions_note: z.string().max(500).nullable().optional(),
    reason_code: z.string().max(100).nullable().optional(),
    note: z.string().max(500).nullable().optional(),
  })
  .strict()

export const manualCheckResponseDto = z
  .object({
    id: v1UuidSchema,
    offer_id: v1UuidSchema,
    method: z.literal('manual'),
    status: adminCheckStatusDto,
    checked_at: z.iso.datetime({ offset: true }),
    context: v1CheckContextSchema,
    discount: offerBenefitInputDto.nullable(),
    min_order_minor: z.number().int().nonnegative().nullable(),
    min_order_currency: v1CurrencySchema.nullable(),
    conditions_note: z.string().nullable(),
    reason_code: z.string().nullable(),
    note: z.string().nullable(),
  })
  .strict()

export const farmPlatformDto = z.enum(['web', 'mobile_web', 'app'])

export const farmCustomerTypeDto = z.enum(['all', 'new', 'existing'])

export const farmCheckMethodDto = z.enum(['manual', 'api', 'cart_test'])

export const farmCheckStatusDto = z.enum(['queued', 'running', 'applied', 'rejected', 'inconclusive'])

export const adminFarmCapabilityMerchantDto = z
  .object({
    merchant_slug: z.string(),
    display_name: z.string(),
    platforms: z.array(farmPlatformDto),
    customer_types: z.array(farmCustomerTypeDto),
    regions: z.array(z.string()),
    available: z.boolean(),
    circuit_state: z.string(),
    healthy_sessions: z.number().int().nonnegative(),
    online_slots: z.number().int().nonnegative(),
  })
  .strict()

export const adminVerificationCapabilitiesDto = z
  .object({
    enabled: z.boolean(),
    merchants: z.array(adminFarmCapabilityMerchantDto),
  })
  .strict()

export const startAdminFarmCheckRequestDto = z
  .object({
    platform: farmPlatformDto.optional(),
    customer_type: farmCustomerTypeDto.optional(),
    region: z.string().max(32).optional(),
    force_refresh: z.boolean().optional(),
  })
  .strict()

export const adminFarmCheckDiscountDto = z
  .object({
    minor: z.number().int().nullable().optional(),
    currency: v1CurrencySchema.nullable().optional(),
    percent: z.number().nullable().optional(),
  })
  .strict()

export const adminFarmCheckDto = z
  .object({
    id: v1UuidSchema,
    offer_id: v1UuidSchema,
    merchant_slug: z.string(),
    farm_job_id: z.string().nullable().optional(),
    method: farmCheckMethodDto,
    status: farmCheckStatusDto,
    cached: z.boolean(),
    coalesced: z.boolean(),
    platform: farmPlatformDto,
    customer_type: farmCustomerTypeDto,
    region: z.string(),
    discount: adminFarmCheckDiscountDto.nullable().optional(),
    reject_reason: z.string().nullable().optional(),
    raw_reason: z.string().nullable().optional(),
    inconclusive_reason: z.string().nullable().optional(),
    conditions_note: z.string().nullable().optional(),
    created_at: z.iso.datetime({ offset: true }),
    started_at: z.iso.datetime({ offset: true }).nullable().optional(),
    finished_at: z.iso.datetime({ offset: true }).nullable().optional(),
  })
  .strict()

export const adminPrincipalDto = z.discriminatedUnion('kind', [
  z.object({
    kind: z.literal('jwt'),
    subject: z.string(),
    expiresAt: z.iso.datetime({ offset: true }).nullable(),
  }),
  z.object({
    kind: z.literal('static'),
  }),
])

export const adminSessionDto = z.discriminatedUnion('authenticated', [
  z.object({
    authenticated: z.literal(true),
    role: adminRoleDto,
    principal: adminPrincipalDto,
  }),
  z.object({
    authenticated: z.literal(false),
    reason: z.enum(['missing', 'expired', 'forbidden', 'unavailable']).optional(),
  }),
])

export const adminLoginResultDto = z.discriminatedUnion('ok', [
  z.object({
    ok: z.literal(true),
    role: adminRoleDto,
    principal: adminPrincipalDto,
  }),
  z.object({
    ok: z.literal(false),
    code: z.enum(['unauthorized', 'forbidden', 'unavailable', 'invalid']),
    message: z.string(),
  }),
])

export const adminPromoCodeListDto = z.array(v1PromoCodeSchema)

export type AdminRole = z.infer<typeof adminRoleDto>
export type AdminMerchantVisibility = z.infer<typeof adminMerchantVisibilityDto>
export type AdminMerchantDto = z.infer<typeof adminMerchantDto>
export type AdminMerchantPageDto = z.infer<typeof adminMerchantPageDto>
export type AdminMerchantListFilterDto = z.infer<typeof adminMerchantListFilterDto>
export type MerchantFaqItemDto = z.infer<typeof merchantFaqItemDto>
export type CreateMerchantRequestDto = z.infer<typeof createMerchantRequestDto>
export type StaffMerchantDto = z.infer<typeof staffMerchantDto>
export type StaffMerchantPageDto = z.infer<typeof staffMerchantPageDto>
export type MerchantPatchDto = z.infer<typeof merchantPatchDto>
export type PromoCodePatchDto = z.infer<typeof promoCodePatchDto>
export type AdminOfferType = z.infer<typeof adminOfferTypeDto>
export type AdminOfferKind = z.infer<typeof adminOfferKindDto>
export type AdminOfferValueKind = z.infer<typeof adminOfferValueKindDto>
export type OfferBenefitKindInput = z.infer<typeof offerBenefitKindInputDto>
export type AdminOfferRequirement = z.infer<typeof adminOfferRequirementDto>
export type AdminOfferAudience = z.infer<typeof adminOfferAudienceDto>
export type AdminOfferAvailabilityStatus = z.infer<typeof adminOfferAvailabilityStatusDto>
export type AdminClockStart = z.infer<typeof adminClockStartDto>
export type AdminOfferSourceKind = z.infer<typeof adminOfferSourceKindDto>
export type AdminVerificationMethod = z.infer<typeof adminVerificationMethodDto>
export type AdminCheckStatus = z.infer<typeof adminCheckStatusDto>
export type AdminOfferLifecycle = z.infer<typeof adminOfferLifecycleDto>
export type AdminOfferPublicationStatus = z.infer<typeof adminOfferPublicationStatusDto>
export type SubmissionSourceKind = z.infer<typeof submissionSourceKindDto>
export type SubmissionSelfChecked = z.infer<typeof submissionSelfCheckedDto>
export type SubmissionStatus = z.infer<typeof submissionStatusDto>
export type AdMarkingDto = z.infer<typeof adMarkingDto>
export type OfferBenefitInputDto = z.infer<typeof offerBenefitInputDto>
export type OfferConditionsInputDto = z.infer<typeof offerConditionsInputDto>
export type OfferEligibilityInputDto = z.infer<typeof offerEligibilityInputDto>
export type OfferHowToGetStepInputDto = z.infer<typeof offerHowToGetStepInputDto>
export type AdminOfferDto = z.infer<typeof adminOfferDto>
export type AdminOfferPageDto = z.infer<typeof adminOfferPageDto>
export type AdminOfferListFilterDto = z.infer<typeof adminOfferListFilterDto>
export type AdminSubmissionDto = z.infer<typeof adminSubmissionDto>
export type AdminSubmissionPageDto = z.infer<typeof adminSubmissionPageDto>
export type AdminSubmissionListFilterDto = z.infer<typeof adminSubmissionListFilterDto>
export type PublishSubmissionRequestDto = z.infer<typeof publishSubmissionRequestDto>
export type PublishSubmissionResponseDto = z.infer<typeof publishSubmissionResponseDto>
export type RejectSubmissionRequestDto = z.infer<typeof rejectSubmissionRequestDto>
export type CreateOfferRequestDto = z.infer<typeof createOfferRequestDto>
export type ManualCheckRequestDto = z.infer<typeof manualCheckRequestDto>
export type ManualCheckResponseDto = z.infer<typeof manualCheckResponseDto>
export type FarmPlatform = z.infer<typeof farmPlatformDto>
export type FarmCustomerType = z.infer<typeof farmCustomerTypeDto>
export type FarmCheckMethod = z.infer<typeof farmCheckMethodDto>
export type FarmCheckStatus = z.infer<typeof farmCheckStatusDto>
export type AdminFarmCapabilityMerchantDto = z.infer<typeof adminFarmCapabilityMerchantDto>
export type AdminVerificationCapabilitiesDto = z.infer<typeof adminVerificationCapabilitiesDto>
export type StartAdminFarmCheckRequestDto = z.infer<typeof startAdminFarmCheckRequestDto>
export type AdminFarmCheckDiscountDto = z.infer<typeof adminFarmCheckDiscountDto>
export type AdminFarmCheckDto = z.infer<typeof adminFarmCheckDto>
export type AdminPrincipal = z.infer<typeof adminPrincipalDto>
export type AdminSession = z.infer<typeof adminSessionDto>
export type AdminLoginResult = z.infer<typeof adminLoginResultDto>

export type AdminActionResult<T> = { ok: true; data: T } | { ok: false; status: number; error: string }

export class AdminApiError extends Error {
  override readonly name = 'AdminApiError'
  constructor(
    readonly status: number,
    readonly serverMessage: string,
    readonly path: string,
  ) {
    super(serverMessage || `Admin API ${status} on ${path}`)
  }
}

export function isAdminApiError(error: unknown): error is AdminApiError {
  return error instanceof AdminApiError
}
