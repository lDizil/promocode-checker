import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'

import { isConnectionOnline } from '@/modules/network/index.ts'

import type { CreatePublicCheckRequestDto } from '../api/check.dto.ts'
import { createPublicCheckMutationOptions } from '../api/check.mutations.ts'
import { checkQueries } from '../api/check.queries.ts'
import {
  formatPublicCheckError,
  formatPublicCheckOfflineError,
  getPublicCheckRefetchInterval,
  isPublicCheckTerminal,
  resolveActiveSubmitError,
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
  const [retryUntilMs, setRetryUntilMs] = useState<number | null>(null)
  const [nowMs, setNowMs] = useState<number>(() => Date.now())
  const [pendingSeq, setPendingSeq] = useState<number | null>(null)
  const submittingRef = useRef(false)
  const requestSeqRef = useRef(0)

  const statusQuery = usePublicCheckStatusQuery(session?.initialCheck.id ?? null, {
    enabled: session !== null && !session.initialTerminal,
  })

  useEffect(() => {
    if (retryUntilMs === null) return
    const tick = () => {
      const current = Date.now()
      setNowMs(current)
      if (current >= retryUntilMs) {
        setRetryUntilMs(null)
        setSubmitError((prev) => (prev?.kind === 'rate-limit' ? null : prev))
      }
    }
    const timer = window.setInterval(tick, 1000)
    return () => {
      window.clearInterval(timer)
    }
  }, [retryUntilMs])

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

  const resolvedError = resolveActiveSubmitError(submitError, retryUntilMs, nowMs)

  const pollError: PublicCheckErrorInfo | null =
    session && !session.initialTerminal && statusQuery.isError
      ? formatPublicCheckError(statusQuery.error, 'poll')
      : null

  const startCheck = (payload: CreatePublicCheckRequestDto) => {
    if (!isConnectionOnline()) {
      setSubmitError(formatPublicCheckOfflineError())
      setRetryUntilMs(null)
      return
    }
    if (submittingRef.current) return

    const seq = ++requestSeqRef.current
    submittingRef.current = true
    setPendingSeq(seq)
    setSubmitError(null)
    setRetryUntilMs(null)

    createMutation.mutate(payload, {
      onSuccess: (dto) => {
        if (seq !== requestSeqRef.current) return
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
        if (seq !== requestSeqRef.current) return
        const info = isConnectionOnline() ? formatPublicCheckError(err, 'create') : formatPublicCheckOfflineError()
        setSubmitError(info)
        if (info.kind === 'rate-limit' && info.retryAfterSeconds && info.retryAfterSeconds > 0) {
          const current = Date.now()
          setNowMs(current)
          setRetryUntilMs(current + info.retryAfterSeconds * 1000)
        } else {
          setRetryUntilMs(null)
        }
      },
      onSettled: () => {
        if (seq !== requestSeqRef.current) return
        submittingRef.current = false
        setPendingSeq(null)
      },
    })
  }

  const resetCheck = () => {
    requestSeqRef.current += 1
    submittingRef.current = false
    setPendingSeq(null)
    void queryClient.cancelQueries({ queryKey: checkQueries.statusRoot() })
    setSession(null)
    setSubmitError(null)
    setRetryUntilMs(null)
    createMutation.reset()
  }

  const retryPoll = () => {
    void statusQuery.refetch()
  }

  const clearSubmitError = () => {
    setSubmitError(null)
    setRetryUntilMs(null)
  }

  return {
    merchantsQuery,
    activeCheck,
    activeMerchantSlug,
    submitPending: pendingSeq !== null,
    submitError: resolvedError.error,
    retrySecondsRemaining: resolvedError.remainingSeconds,
    pollError,
    startCheck,
    resetCheck,
    retryPoll,
    clearSubmitError,
  }
}
