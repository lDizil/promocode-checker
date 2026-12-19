import { useState } from 'react'

import type { V1PromoCode } from '@/common/catalog-v1.ts'

import { isAdminApiError, type StartAdminFarmCheckRequestDto } from '../api/admin.dto.ts'
import { useCancelAdminFarmCheck, useStartAdminFarmCheck } from '../api/admin.mutations.ts'
import type { AdminMerchant, AdminOffer } from '../model/admin.ts'
import { offerToFarmCheckTarget, promoCodeToFarmCheckTarget, type FarmCheckTarget } from '../model/farm-check.ts'
import { useAdminFarmCheckQuery, useAdminVerificationCapabilities } from './useAdminQueries.ts'

export function useFarmCheckDrawer(defaultMerchantId?: string) {
  const capabilitiesQuery = useAdminVerificationCapabilities()
  const startMutation = useStartAdminFarmCheck(defaultMerchantId)
  const cancelMutation = useCancelAdminFarmCheck()

  const [target, setTarget] = useState<FarmCheckTarget | null>(null)
  const [activeCheckId, setActiveCheckId] = useState<string | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)

  const activeMerchantId = target?.merchantId ?? defaultMerchantId
  const checkQuery = useAdminFarmCheckQuery(activeCheckId, target !== null, activeMerchantId)

  const capabilitiesError = capabilitiesQuery.isError
    ? isAdminApiError(capabilitiesQuery.error)
      ? capabilitiesQuery.error.serverMessage
      : 'Не удалось получить статус фермы'
    : null

  const serverError =
    actionError ??
    (checkQuery.isError
      ? isAdminApiError(checkQuery.error)
        ? checkQuery.error.serverMessage
        : 'Не удалось обновить статус проверки'
      : null)

  const openForTarget = (nextTarget: FarmCheckTarget | null) => {
    if (!nextTarget) return
    setActionError(null)
    setActiveCheckId(null)
    setTarget(nextTarget)
  }

  const openForOffer = (offer: AdminOffer) => {
    openForTarget(offerToFarmCheckTarget(offer))
  }

  const openForPromoCode = (promo: V1PromoCode, merchant: AdminMerchant) => {
    openForTarget(promoCodeToFarmCheckTarget(promo, merchant))
  }

  const onOpenChange = (open: boolean) => {
    if (!open) {
      setTarget(null)
      setActiveCheckId(null)
      setActionError(null)
    }
  }

  const onStart = (offerId: string, body: StartAdminFarmCheckRequestDto) => {
    setActionError(null)
    startMutation.mutate(
      { offerId, body, merchantId: activeMerchantId },
      {
        onSuccess: (created) => {
          setActiveCheckId(created.id)
          setActionError(null)
        },
        onError: (err) => {
          setActionError(isAdminApiError(err) ? err.serverMessage : 'Не удалось запустить проверку на ферме')
        },
      },
    )
  }

  const onCancel = (checkId: string) => {
    setActionError(null)
    cancelMutation.mutate(checkId, {
      onError: (err) => {
        setActionError(isAdminApiError(err) ? err.serverMessage : 'Не удалось отменить проверку')
      },
    })
  }

  const summaryProps = {
    capabilities: capabilitiesQuery.data,
    loading: capabilitiesQuery.isPending,
    error: capabilitiesError,
    onRetry: () => {
      void capabilitiesQuery.refetch()
    },
  }

  const drawerProps = {
    target,
    open: target !== null,
    onOpenChange,
    capabilities: capabilitiesQuery.data,
    capabilitiesLoading: capabilitiesQuery.isPending,
    capabilitiesError,
    check: checkQuery.data ?? null,
    startPending: startMutation.isPending,
    cancelPending: cancelMutation.isPending,
    serverError,
    onStart,
    onCancel,
  }

  return {
    openForOffer,
    openForPromoCode,
    summaryProps,
    drawerProps,
  }
}
