import { queryOptions } from '@tanstack/react-query'

import { isMockApi } from '@/common/api-mode.ts'
import { apiGet } from '@/common/http.ts'
import { createQueryKeys } from '@/common/query-keys.ts'

import { toMerchant, toMerchantSummary } from '../model/merchant.ts'
import { merchantDto, merchantListDto } from './merchant.dto.ts'
import { fetchV1MerchantDetailDto, fetchV1MerchantListDto } from './merchant.v1.ts'

const keys = createQueryKeys('merchant')

export interface MerchantListParams {
  category?: string
  featured?: boolean
}

function buildQuery(params?: MerchantListParams): string {
  if (!params) return ''
  const search = new URLSearchParams()
  if (params.category) search.set('category', params.category)
  if (params.featured) search.set('featured', 'true')
  const qs = search.toString()
  return qs ? `?${qs}` : ''
}

export const merchantQueries = {
  all: keys.all,
  list: (params?: MerchantListParams) =>
    queryOptions({
      queryKey: keys.of('list', params?.category ?? 'all', params?.featured ? 'featured' : 'all'),
      queryFn: async ({ signal }) => {
        if (isMockApi) {
          return apiGet(`/merchants${buildQuery(params)}`, merchantListDto, { signal })
        }
        return fetchV1MerchantListDto(params, signal)
      },
      select: (data) => data.items.map(toMerchantSummary),
    }),
  detail: (slug: string) =>
    queryOptions({
      queryKey: keys.of('detail', slug),
      queryFn: async ({ signal }) => {
        if (isMockApi) {
          return apiGet(`/merchants/${encodeURIComponent(slug)}`, merchantDto, { signal })
        }
        return fetchV1MerchantDetailDto(slug, signal)
      },
      select: toMerchant,
    }),
}
