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

function useHandleUnauthorizedQueryError(error: unknown) {
  const queryClient = useQueryClient()
  useEffect(() => {
    if (isAdminApiError(error) && error.status === 401) {
      const next: AdminSession = { authenticated: false, reason: 'expired' }
      queryClient.setQueryData(adminQueries.session().queryKey, () => next)
      queryClient.removeQueries({ queryKey: adminQueries.farmCheckRoot() })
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

export function useAdminVerificationCapabilities() {
  const query = useQuery(adminQueries.verificationCapabilities())
  useHandleUnauthorizedQueryError(query.error)
  return query
}

export function useAdminFarmCheckQuery(checkId: string | null, enabled = true, merchantId?: string) {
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
    invalidateAfterFarmCheckOutcome(queryClient, data.id, merchantId)
  }, [merchantId, query.data, queryClient])

  return query
}
