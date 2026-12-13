import { queryOptions } from '@tanstack/react-query'

import { createQueryKeys } from '@/common/query-keys.ts'

import {
  ADMIN_MERCHANTS_PAGE_SIZE,
  toAdminMerchant,
  toAdminMerchantPage,
  type AdminMerchantFilter,
} from '../model/admin.ts'
import { getAdminMerchant, getAdminSession, listAdminMerchantPromoCodes, listAdminMerchants } from './admin.api.ts'

const keys = createQueryKeys('admin')

export const adminQueries = {
  all: keys.all,
  session: () =>
    queryOptions({
      queryKey: keys.of('session'),
      queryFn: () => getAdminSession(),
      staleTime: 30_000,
      retry: false,
    }),
  merchantsRoot: () => keys.of('merchants'),
  merchants: (filter: AdminMerchantFilter) => {
    const limit = filter.limit ?? ADMIN_MERCHANTS_PAGE_SIZE
    const offset = filter.offset ?? 0
    const search = filter.search?.trim() || undefined
    return queryOptions({
      queryKey: keys.of('merchants', {
        limit,
        offset,
        status: filter.status ?? 'all',
        verificationEnabled: filter.verificationEnabled ?? 'all',
        search: search ?? '',
      }),
      queryFn: () =>
        listAdminMerchants({
          limit,
          offset,
          status: filter.status,
          verification_enabled: filter.verificationEnabled,
          search,
        }),
      select: toAdminMerchantPage,
      retry: false,
    })
  },
  merchant: (id: string) =>
    queryOptions({
      queryKey: keys.of('merchant', id),
      queryFn: () => getAdminMerchant(id),
      select: toAdminMerchant,
      retry: false,
    }),
  merchantPromoCodes: (merchantId: string) =>
    queryOptions({
      queryKey: keys.of('merchant-promocodes', merchantId),
      queryFn: () => listAdminMerchantPromoCodes(merchantId),
      retry: false,
    }),
}
