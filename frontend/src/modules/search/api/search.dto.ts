import { z } from 'zod'

import { merchantSummaryDto } from '@/modules/merchant/index.ts'
import { offerDto } from '@/modules/offer/index.ts'

const logoUrlDto = z.union([z.url(), z.string().regex(/^\/[a-zA-Z0-9/._-]+$/)]).nullable()

export const searchSuggestItemDto = z.object({
  kind: z.enum(['merchant', 'category', 'query']),
  id: z.string(),
  title: z.string(),
  subtitle: z.string().nullable(),
  merchant_id: z.string().nullable().optional(),
  slug: z.string().nullable(),
  logo_url: logoUrlDto,
  category_slug: z.string().nullable(),
  offer_count: z.number().int().nonnegative().nullable(),
})

export const didYouMeanDto = z.object({
  merchant_id: z.string().optional(),
  name: z.string(),
  slug: z.string(),
})

export const searchSuggestResponseDto = z.object({
  items: z.array(searchSuggestItemDto),
  did_you_mean: didYouMeanDto.nullable(),
})

export const searchResultsDto = z.object({
  query: z.string(),
  merchants: z.array(merchantSummaryDto),
  offers: z.array(offerDto),
  merchants_total: z.number().int().nonnegative().optional(),
  offers_total: z.number().int().nonnegative().optional(),
})

export type SearchSuggestItemDto = z.infer<typeof searchSuggestItemDto>
export type DidYouMeanDto = z.infer<typeof didYouMeanDto>
export type SearchSuggestResponseDto = z.infer<typeof searchSuggestResponseDto>
export type SearchResultsDto = z.infer<typeof searchResultsDto>
