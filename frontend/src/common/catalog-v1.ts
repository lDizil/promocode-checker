import { z } from 'zod'

import { ApiError, apiGet } from './http.ts'

const V1_UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i
const V1_PAGE_LIMIT = 100
const V1_MAX_OFFSET = 10_000

const ZERO_DECIMAL_CURRENCIES = new Set([
  'BIF',
  'CLP',
  'DJF',
  'GNF',
  'ISK',
  'JPY',
  'KMF',
  'KRW',
  'PYG',
  'RWF',
  'UGX',
  'VND',
  'VUV',
  'XAF',
  'XOF',
  'XPF',
])

const THREE_DECIMAL_CURRENCIES = new Set(['BHD', 'IQD', 'JOD', 'KWD', 'LYD', 'OMR', 'TND'])

export function isV1Uuid(value: string): boolean {
  return V1_UUID_RE.test(value)
}

export const v1UuidSchema = z.string().regex(V1_UUID_RE)
export const v1SafeUrlSchema = z.union([z.literal(''), z.url()])

export const v1BenefitKindSchema = z.enum(['percent', 'fixed', 'free_shipping'])
export const v1CurrencySchema = z.string().regex(/^[A-Z]{3}$/)
export const v1CustomerTypeSchema = z.enum(['unknown', 'all', 'new', 'existing'])
export const v1PlatformSchema = z.enum(['unknown', 'both', 'web', 'app'])

export const v1BenefitSchema = z
  .object({
    kind: v1BenefitKindSchema,
    value: z.string().optional(),
    currency: v1CurrencySchema.optional(),
  })
  .strict()

export const v1ConditionsSchema = z
  .object({
    customer_type: v1CustomerTypeSchema,
    platform: v1PlatformSchema,
    min_order_minor: z.number().int().nonnegative().optional(),
    min_order_currency: v1CurrencySchema.optional(),
    include_products: z.array(z.string()).optional(),
    exclude_products: z.array(z.string()).optional(),
  })
  .strict()

export const v1CheckContextSchema = z.object({
  customer_type: v1CustomerTypeSchema.optional(),
  platform: v1PlatformSchema.optional(),
})

export const v1LatestCheckSchema = z.object({
  method: z.literal('manual'),
  status: z.enum(['applied', 'rejected', 'inconclusive']),
  finished_at: z.iso.datetime({ offset: true }),
  context: v1CheckContextSchema,
})

export const v1MerchantSchema = z.object({
  id: v1UuidSchema,
  name: z.string(),
  site_url: v1SafeUrlSchema,
  description: z.string().optional(),
  verification_enabled: z.boolean(),
  verification_message: z.string().optional(),
})

export const v1MerchantPageSchema = z.object({
  items: z.array(v1MerchantSchema),
  limit: z.number().int(),
  offset: z.number().int(),
  has_more: z.boolean(),
})

export const v1PromoCodeSchema = z.object({
  id: v1UuidSchema,
  merchant_id: v1UuidSchema,
  code: z.string(),
  category: z.string(),
  benefit: v1BenefitSchema,
  conditions: v1ConditionsSchema,
  valid_from: z.iso.datetime({ offset: true }).optional(),
  valid_until: z.iso.datetime({ offset: true }).optional(),
  apply_url: v1SafeUrlSchema,
  source_url: v1SafeUrlSchema.optional(),
  latest_check: v1LatestCheckSchema.optional(),
  verification_enabled: z.boolean(),
  verification_message: z.string().optional(),
})

export const v1PromoCodePageSchema = z.object({
  items: z.array(v1PromoCodeSchema),
  limit: z.number().int(),
  offset: z.number().int(),
  has_more: z.boolean(),
})

export type V1BenefitKind = z.infer<typeof v1BenefitKindSchema>
export type V1CustomerType = z.infer<typeof v1CustomerTypeSchema>
export type V1Platform = z.infer<typeof v1PlatformSchema>
export type V1Benefit = z.infer<typeof v1BenefitSchema>
export type V1Conditions = z.infer<typeof v1ConditionsSchema>
export type V1CheckContext = z.infer<typeof v1CheckContextSchema>
export type V1LatestCheck = z.infer<typeof v1LatestCheckSchema>
export type V1Merchant = z.infer<typeof v1MerchantSchema>
export type V1MerchantPage = z.infer<typeof v1MerchantPageSchema>
export type V1PromoCode = z.infer<typeof v1PromoCodeSchema>
export type V1PromoCodePage = z.infer<typeof v1PromoCodePageSchema>

export interface V1PromoCodeListParams {
  merchantId?: string
  category?: string
  search?: string
}

export function minorToMajor(minor: number, currency: string): number {
  const code = currency.trim().toUpperCase()
  if (ZERO_DECIMAL_CURRENCIES.has(code)) return minor
  if (THREE_DECIMAL_CURRENCIES.has(code)) return minor / 1000
  return minor / 100
}

export async function fetchAllV1Merchants(signal?: AbortSignal): Promise<V1Merchant[]> {
  const items: V1Merchant[] = []
  let offset = 0

  while (offset < V1_MAX_OFFSET) {
    const page = await apiGet(`/v1/merchants?limit=${V1_PAGE_LIMIT}&offset=${offset}`, v1MerchantPageSchema, {
      signal,
    })
    items.push(...page.items)
    if (!page.has_more || page.items.length === 0) break
    offset += V1_PAGE_LIMIT
  }

  return items
}

export async function fetchV1Merchant(id: string, signal?: AbortSignal): Promise<V1Merchant> {
  if (!isV1Uuid(id)) {
    throw new ApiError(404, `/v1/merchants/${id}`)
  }
  return apiGet(`/v1/merchants/${encodeURIComponent(id)}`, v1MerchantSchema, { signal })
}

export async function fetchAllV1PromoCodes(
  params?: V1PromoCodeListParams,
  signal?: AbortSignal,
): Promise<V1PromoCode[]> {
  if (params?.merchantId !== undefined && !isV1Uuid(params.merchantId)) {
    throw new ApiError(404, `/v1/promocodes?merchant_id=${params.merchantId}`)
  }

  const category = params?.category?.replaceAll('\0', '').trim().slice(0, 64)
  const search = params?.search?.replaceAll('\0', '').trim().slice(0, 100)
  const items: V1PromoCode[] = []
  let offset = 0

  while (offset < V1_MAX_OFFSET) {
    const qs = new URLSearchParams({
      limit: String(V1_PAGE_LIMIT),
      offset: String(offset),
    })
    if (params?.merchantId) qs.set('merchant_id', params.merchantId)
    if (category) qs.set('category', category)
    if (search) qs.set('search', search)

    const page = await apiGet(`/v1/promocodes?${qs.toString()}`, v1PromoCodePageSchema, { signal })
    items.push(...page.items)
    if (!page.has_more || page.items.length === 0) break
    offset += V1_PAGE_LIMIT
  }

  return items
}

export async function fetchV1PromoCode(id: string, signal?: AbortSignal): Promise<V1PromoCode> {
  if (!isV1Uuid(id)) {
    throw new ApiError(404, `/v1/promocodes/${id}`)
  }
  return apiGet(`/v1/promocodes/${encodeURIComponent(id)}`, v1PromoCodeSchema, { signal })
}
