import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'

import { isAdminApiError, type AdminSession } from '../api/admin.dto.ts'
import { invalidateAfterFarmCheckOutcome } from '../api/admin.mutations.ts'
import { adminQueries } from '../api/admin.queries.ts'
import type { AdminMerchantFilter, AdminOfferFilter, AdminSubmissionFilter } from '../model/admin.ts'
import { getFarmCheckRefetchInterval, isFarmCheckDecisive } from '../model/farm-check.ts'

export function useAdminSession() {
  return useQuery(adminQueries.session())
}

export function useHandleUnauthorizedQueryError(error: unknown) {
  const queryClient = useQueryClient()
  useEffect(() => {
    if (isAdminApiError(error) && error.status === 401) {
      const next: AdminSession = { authenticated: false, reason: 'expired' }
      queryClient.setQueryData(adminQueries.session().queryKey, () => next)
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.submissionsRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.offersRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.verificationCapabilitiesRoot() })
      queryClient.removeQueries({ queryKey: adminQueries.farmCheckRoot() })
      queryClient.removeQueries({ queryKey: adminQueries.farmCheckOfferSyncRoot() })
    }
  }, [error, queryClient])
}

export function useAdminMerchants(filter: AdminMerchantFilter) {
  const query = useQuery(adminQueries.merchants(filter))
  useHandleUnauthorizedQueryError(query.error)
  return query
}

export function useStaffMerchants() {
  const query = useQuery(adminQueries.staffMerchants())
  useHandleUnauthorizedQueryError(query.error)
  return query
}

export function useAdminMerchantDetail(id: string) {
  const merchantQuery = useQuery(adminQueries.merchant(id))
  const promoCodesQuery = useQuery({
    ...adminQueries.merchantPromoCodes(id),
    enabled: merchantQuery.data?.effectiveVisible === true,
  })
  useHandleUnauthorizedQueryError(merchantQuery.error)
  useHandleUnauthorizedQueryError(promoCodesQuery.error)
  return { merchantQuery, promoCodesQuery }
}

export function useAdminSubmissions(filter: AdminSubmissionFilter) {
  const query = useQuery(adminQueries.submissions(filter))
  useHandleUnauthorizedQueryError(query.error)
  return query
}

export function useStaffOffers(filter: AdminOfferFilter) {
  const query = useQuery(adminQueries.offers(filter))
  useHandleUnauthorizedQueryError(query.error)
  return query
}

export function useStaffOffer(offerId: string | null) {
  const query = useQuery({
    ...adminQueries.offer(offerId ?? ''),
    enabled: Boolean(offerId),
  })
  useHandleUnauthorizedQueryError(query.error)
  return query
}

export function useAdminVerificationCapabilities(options?: { enabled?: boolean }) {
  const query = useQuery({
    ...adminQueries.verificationCapabilities(),
    enabled: options?.enabled ?? true,
  })
  useHandleUnauthorizedQueryError(query.error)
  return query
}

export function useAdminFarmCheckQuery(checkId: string | null, enabled = true, merchantId?: string, offerId?: string) {
  const queryClient = useQueryClient()

  const query = useQuery({
    ...adminQueries.farmCheck(checkId ?? ''),
    enabled: Boolean(checkId) && enabled,
    refetchInterval: (currentQuery) => getFarmCheckRefetchInterval(currentQuery.state),
    refetchIntervalInBackground: false,
  })

  useHandleUnauthorizedQueryError(query.error)

  useEffect(() => {
    const data = query.data
    if (!data || !isFarmCheckDecisive(data.status)) return
    invalidateAfterFarmCheckOutcome(queryClient, data.id, merchantId, offerId ?? data.offerId)
  }, [merchantId, offerId, query.data, queryClient])

  return query
}
