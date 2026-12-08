import { queryOptions } from '@tanstack/react-query'

import { isMockApi } from '@/common/api-mode.ts'
import { apiGet } from '@/common/http.ts'
import { createQueryKeys } from '@/common/query-keys.ts'

import { toSearchResults, toSearchSuggest } from '../model/search.ts'
import { searchResultsDto, searchSuggestResponseDto } from './search.dto.ts'
import { v1BuildSearchResultsDto, v1BuildSearchSuggestDto } from './search.v1.ts'

const keys = createQueryKeys('search')

export const searchQueries = {
  all: keys.all,
  suggest: (q: string) => {
    const trimmed = q.trim()
    return queryOptions({
      queryKey: keys.of('suggest', trimmed),
      queryFn: ({ signal }) =>
        isMockApi
          ? apiGet(`/search/suggest?q=${encodeURIComponent(trimmed)}`, searchSuggestResponseDto, { signal })
          : v1BuildSearchSuggestDto(trimmed, signal),
      select: toSearchSuggest,
      enabled: trimmed.length > 0,
    })
  },
  results: (q: string) => {
    const trimmed = q.trim()
    return queryOptions({
      queryKey: keys.of('results', trimmed),
      queryFn: ({ signal }) =>
        isMockApi
          ? apiGet(`/search?q=${encodeURIComponent(trimmed)}`, searchResultsDto, { signal })
          : v1BuildSearchResultsDto(trimmed, signal),
      select: toSearchResults,
    })
  },
}
