import { z } from 'zod'

import { v1UuidSchema } from '@/common/catalog-v1.ts'
import { apiGet } from '@/common/http.ts'
import {
  v1ApiMerchantSummarySchema,
  v1ApiMerchantToSummaryDto,
  v1LogoUrlInputSchema,
} from '@/modules/merchant/index.ts'
import { v1ApiOfferSchema, v1ApiOfferToDto } from '@/modules/offer/index.ts'

import type { SearchResultsDto, SearchSuggestResponseDto } from './search.dto.ts'

const V1_SEARCH_LIMIT = 100
const V1_MAX_QUERY_LEN = 100

export const v1ApiSearchSuggestItemSchema = z
  .object({
    kind: z.enum(['merchant', 'category', 'query']),
    id: z.string(),
    title: z.string(),
    subtitle: z.string().nullable(),
    merchant_id: v1UuidSchema.nullable().optional(),
    slug: z.string().nullable(),
    logo_url: v1LogoUrlInputSchema,
    category_slug: z.string().nullable(),
    offer_count: z.number().int().nonnegative().nullable(),
  })
  .strict()

export const v1ApiDidYouMeanSchema = z
  .object({
    merchant_id: v1UuidSchema,
    name: z.string(),
    slug: z.string(),
  })
  .strict()

export const v1ApiSearchSuggestResponseSchema = z
  .object({
    items: z.array(v1ApiSearchSuggestItemSchema),
    did_you_mean: v1ApiDidYouMeanSchema.nullable(),
  })
  .strict()

export const v1ApiSearchResponseSchema = z
  .object({
    query: z.string(),
    merchants: z.array(v1ApiMerchantSummarySchema),
    offers: z.array(v1ApiOfferSchema),
    merchants_total: z.number().int().nonnegative(),
    offers_total: z.number().int().nonnegative(),
    limit: z.number().int(),
    offset: z.number().int(),
    has_more: z.boolean(),
  })
  .strict()

export type V1ApiSearchResponse = z.infer<typeof v1ApiSearchResponseSchema>
export type V1ApiSearchSuggestResponse = z.infer<typeof v1ApiSearchSuggestResponseSchema>

function sanitizeSearchQuery(rawQuery: string): string {
  return rawQuery.replaceAll('\0', '').trim().slice(0, V1_MAX_QUERY_LEN)
}

export async function fetchV1SearchResultsDto(rawQuery: string, signal?: AbortSignal): Promise<SearchResultsDto> {
  const trimmed = sanitizeSearchQuery(rawQuery)
  const qs = new URLSearchParams({ limit: String(V1_SEARCH_LIMIT) })
  if (trimmed) {
    qs.set('q', trimmed)
  }

  const response = await apiGet(`/v1/search?${qs.toString()}`, v1ApiSearchResponseSchema, { signal })
  return {
    query: response.query,
    merchants: response.merchants.map(v1ApiMerchantToSummaryDto),
    offers: response.offers.map(v1ApiOfferToDto),
    merchants_total: response.merchants_total,
    offers_total: response.offers_total,
  }
}

export async function fetchV1SearchSuggestDto(
  rawQuery: string,
  signal?: AbortSignal,
): Promise<SearchSuggestResponseDto> {
  const trimmed = sanitizeSearchQuery(rawQuery)
  if (!trimmed) {
    return { items: [], did_you_mean: null }
  }

  const qs = new URLSearchParams({ q: trimmed })
  const response = await apiGet(`/v1/search/suggest?${qs.toString()}`, v1ApiSearchSuggestResponseSchema, { signal })
  return {
    items: response.items.map((item) => ({
      kind: item.kind,
      id: item.id,
      title: item.title,
      subtitle: item.subtitle,
      merchant_id: item.merchant_id ?? null,
      slug: item.kind === 'merchant' ? item.slug?.trim() || item.merchant_id || null : item.slug,
      logo_url: item.logo_url || null,
      category_slug: item.category_slug,
      offer_count: item.offer_count,
    })),
    did_you_mean: response.did_you_mean
      ? {
          merchant_id: response.did_you_mean.merchant_id,
          name: response.did_you_mean.name,
          slug: response.did_you_mean.slug.trim() || response.did_you_mean.merchant_id,
        }
      : null,
  }
}

export const v1BuildSearchResultsDto = fetchV1SearchResultsDto
export const v1BuildSearchSuggestDto = fetchV1SearchSuggestDto
