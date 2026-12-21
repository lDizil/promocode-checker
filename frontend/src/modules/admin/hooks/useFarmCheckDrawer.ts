import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'

import type { V1PromoCode } from '@/common/catalog-v1.ts'

import { getStaffOffer } from '../api/admin.api.ts'
import { isAdminApiError, type StartAdminFarmCheckRequestDto } from '../api/admin.dto.ts'
import { useCancelAdminFarmCheck, useStartAdminFarmCheck } from '../api/admin.mutations.ts'
import { adminQueries } from '../api/admin.queries.ts'
import {
  toAdminOffer,
  type AdminMerchant,
  type AdminOffer,
  type AdminSubmission,
  type StaffMerchant,
} from '../model/admin.ts'
import {
  getFarmCapabilitiesErrorMessage,
  isFarmCheckActive,
  isFarmCheckTerminal,
  offerToFarmCheckTarget,
  promoCodeToFarmCheckTarget,
  submissionToFarmCheckTarget,
  type AdminFarmCheck,
  type FarmCheckTarget,
} from '../model/farm-check.ts'
import {
  useAdminFarmCheckQuery,
  useAdminVerificationCapabilities,
  useHandleUnauthorizedQueryError,
  useStaffOffer,
} from './useAdminQueries.ts'

export interface UseFarmCheckDrawerOptions {
  merchantId?: string
  onTerminal?: (check: AdminFarmCheck, updatedOffer: AdminOffer | null) => void
}

export function useFarmCheckDrawer(options?: string | UseFarmCheckDrawerOptions) {
  const defaultMerchantId = typeof options === 'string' ? options : options?.merchantId
  const onTerminal = typeof options === 'string' ? undefined : options?.onTerminal

  const queryClient = useQueryClient()
  const capabilitiesQuery = useAdminVerificationCapabilities()

  const [target, setTarget] = useState<FarmCheckTarget | null>(null)
  const [openSeq, setOpenSeq] = useState(0)
  const [runSeq, setRunSeq] = useState(0)
  const [activeCheckId, setActiveCheckId] = useState<string | null>(null)
  const [baselineScore, setBaselineScore] = useState<number | null | undefined>(undefined)
  const [actionError, setActionError] = useState<string | null>(null)

  const activeMerchantId = target?.merchantId ?? defaultMerchantId
  const startMutation = useStartAdminFarmCheck(defaultMerchantId)
  const cancelMutation = useCancelAdminFarmCheck(activeMerchantId)

  // Fetch initial offer details only when opening a target without preloaded score (e.g. /admin/submissions).
  const initialOfferQuery = useStaffOffer(target && target.initialScore === undefined ? target.id : null)

  const checkQuery = useAdminFarmCheckQuery(activeCheckId, target !== null, activeMerchantId, target?.id)
  const check = checkQuery.data ?? null

  const canSyncTerminalOffer =
    target !== null && check !== null && check.offerId === target.id && isFarmCheckTerminal(check.status)

  const terminalSyncQuery = useQuery({
    queryKey: canSyncTerminalOffer
      ? [...adminQueries.farmCheckOfferSyncKey(target.id, check.id, check.status), runSeq]
      : [...adminQueries.farmCheckOfferSyncRoot(), 'idle'],
    queryFn: async () => {
      if (!target) return null
      try {
        const dto = await getStaffOffer(target.id)
        const mapped = toAdminOffer(dto)
        queryClient.setQueryData(adminQueries.offer(target.id).queryKey, dto)
        return mapped
      } catch (error) {
        if (isAdminApiError(error) && error.status === 404) {
          return null
        }
        throw error
      }
    },
    enabled: canSyncTerminalOffer,
    staleTime: Infinity,
    retry: false,
    refetchOnWindowFocus: false,
  })

  useHandleUnauthorizedQueryError(terminalSyncQuery.error)

  const onTerminalRef = useRef(onTerminal)
  useEffect(() => {
    onTerminalRef.current = onTerminal
  }, [onTerminal])

  const terminalNotifiedKeyRef = useRef<string | null>(null)
  useEffect(() => {
    if (!canSyncTerminalOffer || !target || !check) return
    if (terminalSyncQuery.isFetching) return
    const dedupeKey = `${openSeq}:${runSeq}:${check.id}:${check.status}`
    if (terminalNotifiedKeyRef.current === dedupeKey) return
    terminalNotifiedKeyRef.current = dedupeKey
    onTerminalRef.current?.(check, terminalSyncQuery.data ?? null)
  }, [canSyncTerminalOffer, check, openSeq, runSeq, target, terminalSyncQuery.data, terminalSyncQuery.isFetching])

  const effectiveTarget: FarmCheckTarget | null = target
    ? initialOfferQuery.data && initialOfferQuery.data.id === target.id
      ? {
          ...target,
          title: target.title ?? initialOfferQuery.data.title,
          merchantSiteUrl: target.merchantSiteUrl ?? initialOfferQuery.data.merchantSiteUrl,
          verificationEnabled: target.verificationEnabled ?? initialOfferQuery.data.verificationEnabled,
          verificationMessage: target.verificationMessage ?? initialOfferQuery.data.verificationMessage,
          initialScore: target.initialScore ?? initialOfferQuery.data.verification.score,
          initialCheckStatus: target.initialCheckStatus ?? initialOfferQuery.data.verification.checkStatus,
          initialMethod: target.initialMethod ?? initialOfferQuery.data.verification.method,
          initialLastCheckedAt: target.initialLastCheckedAt ?? initialOfferQuery.data.verification.lastCheckedAt,
        }
      : target
    : null

  const updatedOffer = canSyncTerminalOffer ? (terminalSyncQuery.data ?? null) : null
  const isSyncingOffer = canSyncTerminalOffer && terminalSyncQuery.isFetching

  const initialScore =
    baselineScore !== undefined
      ? baselineScore
      : effectiveTarget?.initialScore !== undefined
        ? effectiveTarget.initialScore
        : null

  const capabilities = capabilitiesQuery.data ?? null
  const capabilitiesError = capabilitiesQuery.isError ? getFarmCapabilitiesErrorMessage(capabilitiesQuery.error) : null

  const isActive = check !== null && isFarmCheckActive(check.status)
  const isRefreshing = checkQuery.isRefetching
  const isPollingPaused = Boolean(activeCheckId) && (isActive || check === null) && checkQuery.isError && !isRefreshing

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
    setBaselineScore(undefined)
    setTarget(nextTarget)
    setOpenSeq((seq) => seq + 1)
  }

  const openForOffer = (offer: AdminOffer) => {
    openForTarget(offerToFarmCheckTarget(offer))
  }

  const openForPromoCode = (promo: V1PromoCode, merchant: AdminMerchant, staffOffer?: AdminOffer | null) => {
    openForTarget(promoCodeToFarmCheckTarget(promo, merchant, staffOffer))
  }

  const openForSubmission = (
    submission: AdminSubmission,
    merchant?: Pick<StaffMerchant, 'siteUrl' | 'verificationEnabled'> | null,
    staffOffer?: AdminOffer | null,
  ) => {
    openForTarget(submissionToFarmCheckTarget(submission, merchant, staffOffer))
  }

  const onOpenChange = (open: boolean) => {
    if (!open) {
      setTarget(null)
      setActiveCheckId(null)
      setBaselineScore(undefined)
      setActionError(null)
    }
  }

  const onStart = (offerId: string, body: StartAdminFarmCheckRequestDto = {}) => {
    setActionError(null)
    const scoreBeforeRun = updatedOffer?.verification.score ?? initialScore
    startMutation.mutate(
      { offerId, body, merchantId: activeMerchantId },
      {
        onSuccess: (created) => {
          if (created.id !== activeCheckId || !created.cached) {
            setBaselineScore(scoreBeforeRun)
          }
          setActiveCheckId(created.id)
          setRunSeq((seq) => seq + 1)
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

  const onRefreshStatus = () => {
    if (!activeCheckId) return
    setActionError(null)
    void checkQuery.refetch()
  }

  const refreshCapabilities = () => {
    void capabilitiesQuery.refetch()
  }

  const bannerProps = {
    capabilities,
    loading: capabilitiesQuery.isPending,
    error: capabilitiesError,
    refreshing: capabilitiesQuery.isRefetching,
    onRefresh: refreshCapabilities,
  }

  const drawerProps = {
    target: effectiveTarget,
    open: target !== null,
    onOpenChange,
    capabilities,
    capabilitiesLoading: capabilitiesQuery.isPending,
    capabilitiesError,
    check,
    updatedOffer,
    initialScore,
    isSyncingOffer,
    isPollingPaused,
    isRefreshing,
    startPending: startMutation.isPending,
    cancelPending: cancelMutation.isPending,
    serverError,
    onStart,
    onCancel,
    onRefreshStatus,
  }

  return {
    openForOffer,
    openForPromoCode,
    openForSubmission,
    openForTarget,
    capabilities,
    capabilitiesLoading: capabilitiesQuery.isPending,
    capabilitiesError,
    refreshCapabilities,
    bannerProps,
    drawerProps,
  }
}
