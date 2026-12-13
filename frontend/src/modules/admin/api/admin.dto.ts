import { z } from 'zod'

import {
  v1BenefitKindSchema,
  v1CurrencySchema,
  v1CustomerTypeSchema,
  v1PlatformSchema,
  v1PromoCodeSchema,
  v1SafeUrlSchema,
  v1UuidSchema,
} from '@/common/catalog-v1.ts'

export const adminMerchantVisibilityDto = z.enum(['visible', 'hidden', 'archived'])

export const adminMerchantDto = z
  .object({
    id: v1UuidSchema,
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
    principal: adminPrincipalDto,
  }),
  z.object({
    ok: z.literal(false),
    code: z.enum(['unauthorized', 'forbidden', 'unavailable', 'invalid']),
    message: z.string(),
  }),
])

export const adminPromoCodeListDto = z.array(v1PromoCodeSchema)

export type AdminMerchantVisibility = z.infer<typeof adminMerchantVisibilityDto>
export type AdminMerchantDto = z.infer<typeof adminMerchantDto>
export type AdminMerchantPageDto = z.infer<typeof adminMerchantPageDto>
export type AdminMerchantListFilterDto = z.infer<typeof adminMerchantListFilterDto>
export type MerchantPatchDto = z.infer<typeof merchantPatchDto>
export type PromoCodePatchDto = z.infer<typeof promoCodePatchDto>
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
