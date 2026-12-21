import { queryOptions } from '@tanstack/react-query'

import { createQueryKeys } from '@/common/query-keys.ts'

import {
  ADMIN_MERCHANTS_PAGE_SIZE,
  ADMIN_OFFERS_PAGE_SIZE,
  ADMIN_SUBMISSIONS_PAGE_SIZE,
  toAdminMerchant,
  toAdminMerchantPage,
  toAdminOffer,
  toAdminOfferPage,
  toAdminSubmission,
  toAdminSubmissionPage,
  toStaffMerchant,
  type AdminMerchantFilter,
  type AdminOfferFilter,
  type AdminSubmissionFilter,
} from '../model/admin.ts'
import { FARM_CHECK_POLL_INTERVAL_MS, toAdminFarmCheck, toAdminVerificationCapabilities } from '../model/farm-check.ts'
import {
  getAdminFarmCheck,
  getAdminMerchant,
  getAdminSession,
  getAdminSubmission,
  getAdminVerificationCapabilities,
  getStaffOffer,
  listAdminMerchantPromoCodes,
  listAdminMerchants,
  listAdminSubmissions,
  listStaffMerchants,
  listStaffOffers,
} from './admin.api.ts'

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
  staffMerchantsRoot: () => keys.of('staff-merchants'),
  staffMerchants: () =>
    queryOptions({
      queryKey: keys.of('staff-merchants'),
      queryFn: () => listStaffMerchants(),
      select: (items) => items.map(toStaffMerchant),
      staleTime: 30_000,
      retry: false,
    }),
  merchant: (id: string) =>
    queryOptions({
      queryKey: keys.of('merchant', id),
      queryFn: () => getAdminMerchant(id),
      select: toAdminMerchant,
      retry: false,
    }),
  merchantPromoCodesRoot: () => keys.of('merchant-promocodes'),
  merchantPromoCodes: (merchantId: string) =>
    queryOptions({
      queryKey: keys.of('merchant-promocodes', merchantId),
      queryFn: () => listAdminMerchantPromoCodes(merchantId),
      retry: false,
    }),
  submissionsRoot: () => keys.of('submissions'),
  submissions: (filter: AdminSubmissionFilter) => {
    const limit = filter.limit ?? ADMIN_SUBMISSIONS_PAGE_SIZE
    const offset = filter.offset ?? 0
    const search = filter.search?.trim() || undefined
    return queryOptions({
      queryKey: keys.of('submissions', {
        limit,
        offset,
        status: filter.status ?? 'all',
        merchantId: filter.merchantId ?? 'all',
        personalSuspected: filter.personalSuspected ?? 'all',
        search: search ?? '',
      }),
      queryFn: () =>
        listAdminSubmissions({
          limit,
          offset,
          status: filter.status,
          merchant_id: filter.merchantId,
          personal_suspected: filter.personalSuspected,
          search,
        }),
      select: toAdminSubmissionPage,
      retry: false,
    })
  },
  submission: (id: string) =>
    queryOptions({
      queryKey: keys.of('submission', id),
      queryFn: () => getAdminSubmission(id),
      select: toAdminSubmission,
      retry: false,
    }),
  offersRoot: () => keys.of('offers'),
  offers: (filter: AdminOfferFilter) => {
    const limit = filter.limit ?? ADMIN_OFFERS_PAGE_SIZE
    const offset = filter.offset ?? 0
    const search = filter.search?.trim() || undefined
    const category = filter.category?.trim() || undefined
    const includeEnded = filter.includeEnded ?? true
    return queryOptions({
      queryKey: keys.of('offers', {
        limit,
        offset,
        kind: filter.kind ?? 'all',
        category: category ?? 'all',
        merchantId: filter.merchantId ?? 'all',
        includeEnded,
        search: search ?? '',
      }),
      queryFn: () =>
        listStaffOffers({
          limit,
          offset,
          kind: filter.kind,
          category,
          merchant_id: filter.merchantId,
          include_ended: includeEnded,
          search,
        }),
      select: toAdminOfferPage,
      retry: false,
    })
  },
  offer: (id: string) =>
    queryOptions({
      queryKey: keys.of('offer', id),
      queryFn: () => getStaffOffer(id),
      select: toAdminOffer,
      retry: false,
    }),
  verificationCapabilitiesRoot: () => keys.of('verification-capabilities'),
  verificationCapabilities: () =>
    queryOptions({
      queryKey: keys.of('verification-capabilities'),
      queryFn: () => getAdminVerificationCapabilities(),
      select: toAdminVerificationCapabilities,
      staleTime: 30_000,
      retry: false,
    }),
  farmCheckRoot: () => keys.of('farm-check'),
  farmCheck: (checkId: string) =>
    queryOptions({
      queryKey: keys.of('farm-check', checkId),
      queryFn: () => getAdminFarmCheck(checkId, true),
      select: toAdminFarmCheck,
      staleTime: FARM_CHECK_POLL_INTERVAL_MS,
      refetchOnWindowFocus: false,
      retry: false,
    }),
  farmCheckOfferSyncRoot: () => keys.of('farm-check-offer-sync'),
  farmCheckOfferSyncKey: (offerId: string, checkId: string, status: string) =>
    keys.of('farm-check-offer-sync', offerId, checkId, status),
}
