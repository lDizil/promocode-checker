import { z } from 'zod'

import { v1CurrencySchema, v1SafeUrlSchema, v1UuidSchema } from '@/common/catalog-v1.ts'

export const publicCheckPlatformDto = z.enum(['web', 'mobile_web', 'app'])

export const publicCheckCustomerTypeDto = z.enum(['all', 'new', 'existing'])

export const publicCheckStatusDto = z.enum(['queued', 'running', 'applied', 'rejected', 'inconclusive'])

const publicCheckLogoUrlDto = z.union([z.literal(''), z.url(), z.string().regex(/^\/[a-zA-Z0-9/._-]+$/)]).nullable()

export const publicCheckMerchantDto = z
  .object({
    id: v1UuidSchema,
    name: z.string(),
    slug: z.string(),
    site_url: v1SafeUrlSchema,
    logo_url: publicCheckLogoUrlDto,
    verification_enabled: z.boolean(),
    available: z.boolean(),
    platforms: z.array(publicCheckPlatformDto),
    customer_types: z.array(publicCheckCustomerTypeDto),
    regions: z.array(z.string()),
  })
  .strict()

export const publicCheckMerchantsResponseDto = z
  .object({
    enabled: z.boolean(),
    items: z.array(publicCheckMerchantDto),
  })
  .strict()

export const createPublicCheckRequestDto = z
  .object({
    merchant_id: v1UuidSchema,
    code: z.string().min(2).max(64),
    platform: publicCheckPlatformDto.optional(),
    customer_type: publicCheckCustomerTypeDto.optional(),
    region: z.string().max(32).optional(),
  })
  .strict()

export const publicCheckDiscountDto = z
  .object({
    minor: z.number().int().nullable().optional(),
    currency: v1CurrencySchema.nullable().optional(),
    percent: z.number().nullable().optional(),
  })
  .strict()

export const publicCheckResponseDto = z
  .object({
    id: v1UuidSchema,
    merchant_id: v1UuidSchema,
    merchant_name: z.string(),
    code: z.string(),
    offer_id: v1UuidSchema.nullable().optional(),
    is_in_catalog: z.boolean(),
    status: publicCheckStatusDto,
    cached: z.boolean(),
    coalesced: z.boolean(),
    platform: publicCheckPlatformDto,
    customer_type: publicCheckCustomerTypeDto,
    region: z.string(),
    discount: publicCheckDiscountDto.nullable().optional(),
    reject_reason: z.string().nullable().optional(),
    raw_reason: z.string().nullable().optional(),
    inconclusive_reason: z.string().nullable().optional(),
    conditions_note: z.string().nullable().optional(),
    created_at: z.iso.datetime({ offset: true }),
    started_at: z.iso.datetime({ offset: true }).nullable().optional(),
    finished_at: z.iso.datetime({ offset: true }).nullable().optional(),
  })
  .strict()

export type PublicCheckPlatform = z.infer<typeof publicCheckPlatformDto>
export type PublicCheckCustomerType = z.infer<typeof publicCheckCustomerTypeDto>
export type PublicCheckStatus = z.infer<typeof publicCheckStatusDto>
export type PublicCheckMerchantDto = z.infer<typeof publicCheckMerchantDto>
export type PublicCheckMerchantsResponseDto = z.infer<typeof publicCheckMerchantsResponseDto>
export type CreatePublicCheckRequestDto = z.infer<typeof createPublicCheckRequestDto>
export type PublicCheckDiscountDto = z.infer<typeof publicCheckDiscountDto>
export type PublicCheckResponseDto = z.infer<typeof publicCheckResponseDto>
