import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'

import type { CreatePublicCheckRequestDto } from '../api/check.dto.ts'
import { createPublicCheckMutationOptions } from '../api/check.mutations.ts'
import { checkQueries } from '../api/check.queries.ts'
import {
  formatPublicCheckError,
  formatRetryCountdown,
  getPublicCheckRefetchInterval,
  isPublicCheckTerminal,
  toPublicCheck,
  type PublicCheck,
  type PublicCheckErrorInfo,
} from '../model/check.ts'

export function usePublicCheckMerchantsQuery() {
  return useQuery(checkQueries.merchants())
}

export function useCreatePublicCheckMutation() {
  const queryClient = useQueryClient()
  return useMutation({
    ...createPublicCheckMutationOptions(),
    onMutate: async () => {
      await queryClient.cancelQueries({ queryKey: checkQueries.statusRoot() })
    },
    onSuccess: (dto) => {
      queryClient.setQueryData(checkQueries.status(dto.id).queryKey, dto)
    },
  })
}

export function usePublicCheckStatusQuery(checkId: string | null, options?: { enabled?: boolean }) {
  return useQuery({
    ...checkQueries.status(checkId ?? ''),
    enabled: Boolean(checkId) && (options?.enabled ?? true),
    refetchInterval: (currentQuery) => getPublicCheckRefetchInterval(currentQuery.state),
    refetchIntervalInBackground: false,
  })
}

interface ActivePublicCheckSession {
  initialCheck: PublicCheck
  initialCached: boolean
  initialCoalesced: boolean
  initialTerminal: boolean
}

export interface UsePublicCheckFlowResult {
  merchantsQuery: ReturnType<typeof usePublicCheckMerchantsQuery>
  activeCheck: PublicCheck | null
  activeMerchantSlug: string | null
  submitPending: boolean
  submitError: PublicCheckErrorInfo | null
  retrySecondsRemaining: number
  pollError: PublicCheckErrorInfo | null
  startCheck: (payload: CreatePublicCheckRequestDto) => void
  resetCheck: () => void
  retryPoll: () => void
  clearSubmitError: () => void
}

export function usePublicCheckFlow(): UsePublicCheckFlowResult {
  const queryClient = useQueryClient()
  const merchantsQuery = usePublicCheckMerchantsQuery()
  const createMutation = useCreatePublicCheckMutation()

  const [session, setSession] = useState<ActivePublicCheckSession | null>(null)
  const [submitError, setSubmitError] = useState<PublicCheckErrorInfo | null>(null)
  const [retrySecondsRemaining, setRetrySecondsRemaining] = useState(0)
  const submittingRef = useRef(false)

  const statusQuery = usePublicCheckStatusQuery(session?.initialCheck.id ?? null, {
    enabled: session !== null && !session.initialTerminal,
  })

  const hasRetryCountdown = retrySecondsRemaining > 0

  useEffect(() => {
    if (!hasRetryCountdown) return
    const timer = window.setInterval(() => {
      setRetrySecondsRemaining((prev) => (prev <= 1 ? 0 : prev - 1))
    }, 1000)
    return () => {
      window.clearInterval(timer)
    }
  }, [hasRetryCountdown])

  const activeCheck: PublicCheck | null = session
    ? statusQuery.data
      ? {
          ...statusQuery.data,
          cached: statusQuery.data.cached || session.initialCached,
          coalesced: statusQuery.data.coalesced || session.initialCoalesced,
        }
      : session.initialCheck
    : null

  const activeMerchantSlug =
    activeCheck && merchantsQuery.data
      ? (merchantsQuery.data.items.find((item) => item.id === activeCheck.merchantId)?.slug ?? null)
      : null

  const effectiveSubmitError: PublicCheckErrorInfo | null =
    submitError?.kind === 'rate-limit' && retrySecondsRemaining > 0
      ? {
          ...submitError,
          retryAfterSeconds: retrySecondsRemaining,
          message: `Слишком много проверок. Попробуйте через ${formatRetryCountdown(retrySecondsRemaining)}`,
        }
      : submitError

  const pollError: PublicCheckErrorInfo | null =
    session && !session.initialTerminal && statusQuery.isError
      ? formatPublicCheckError(statusQuery.error, 'poll')
      : null

  const startCheck = (payload: CreatePublicCheckRequestDto) => {
    if (submittingRef.current || createMutation.isPending) return
    submittingRef.current = true
    setSubmitError(null)
    setRetrySecondsRemaining(0)

    createMutation.mutate(payload, {
      onSuccess: (dto) => {
        const created = toPublicCheck(dto)
        setSession({
          initialCheck: created,
          initialCached: created.cached,
          initialCoalesced: created.coalesced,
          initialTerminal: isPublicCheckTerminal(created.status),
        })
        if (typeof window !== 'undefined') {
          window.scrollTo({ top: 0, behavior: 'instant' })
        }
      },
      onError: (err) => {
        const info = formatPublicCheckError(err, 'create')
        setSubmitError(info)
        setRetrySecondsRemaining(info.kind === 'rate-limit' && info.retryAfterSeconds ? info.retryAfterSeconds : 0)
      },
      onSettled: () => {
        submittingRef.current = false
      },
    })
  }

  const resetCheck = () => {
    submittingRef.current = false
    void queryClient.cancelQueries({ queryKey: checkQueries.statusRoot() })
    setSession(null)
    setSubmitError(null)
    setRetrySecondsRemaining(0)
    createMutation.reset()
  }

  const retryPoll = () => {
    void statusQuery.refetch()
  }

  const clearSubmitError = () => {
    setSubmitError(null)
    setRetrySecondsRemaining(0)
  }

  return {
    merchantsQuery,
    activeCheck,
    activeMerchantSlug,
    submitPending: createMutation.isPending,
    submitError: effectiveSubmitError,
    retrySecondsRemaining,
    pollError,
    startCheck,
    resetCheck,
    retryPoll,
    clearSubmitError,
  }
}
