import { queryOptions } from '@tanstack/react-query'

import { createQueryKeys } from '@/common/query-keys.ts'

import { toPublicCheck, toPublicCheckMerchants } from '../model/check.ts'
import { getPublicCheck, getPublicCheckMerchants } from './check.api.ts'

const keys = createQueryKeys('check')

export const checkQueries = {
  all: keys.all,
  statusRoot: () => keys.of('status'),
  merchants: () =>
    queryOptions({
      queryKey: keys.of('merchants'),
      queryFn: ({ signal }) => getPublicCheckMerchants(signal),
      staleTime: 30_000,
      select: toPublicCheckMerchants,
    }),
  status: (checkId: string) =>
    queryOptions({
      queryKey: keys.of('status', checkId),
      queryFn: ({ signal }) => getPublicCheck(checkId, signal),
      // Seeded POST 202 responses stay fresh until the 2000ms poll interval fires (no duplicate t=0 GET).
      staleTime: 1_500,
      retry: false,
      refetchOnWindowFocus: false,
      select: toPublicCheck,
    }),
}
