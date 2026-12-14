import { useEffect, useState } from 'react'

import type { SubmissionStatus } from '../api/admin.dto.ts'
import { useDebouncedValue } from './useDebouncedValue.ts'

export type SubmissionStatusFilterValue = SubmissionStatus | 'all'

export interface AdminSubmissionsSearchParams {
  q?: string
  status?: SubmissionStatusFilterValue
  personal?: 'only' | 'clean'
  merchantId?: string
  offset?: number
}

export function useAdminSubmissionsFilters(
  search: AdminSubmissionsSearchParams,
  onNavigate: (next: AdminSubmissionsSearchParams) => Promise<unknown>,
) {
  const urlQuery = search.q ?? ''
  const [draft, setDraft] = useState(() => ({ base: urlQuery, value: urlQuery }))
  const queryInput = draft.base === urlQuery ? draft.value : urlQuery
  const debouncedQuery = useDebouncedValue(queryInput.trim(), 250)

  const setQueryInput = (value: string) => {
    setDraft({ base: urlQuery, value })
  }

  useEffect(() => {
    if (debouncedQuery === urlQuery.trim()) return
    void onNavigate({
      ...search,
      q: debouncedQuery || undefined,
      offset: undefined,
    })
  }, [debouncedQuery, onNavigate, search, urlQuery])

  const statusTab: SubmissionStatusFilterValue = search.status ?? 'pending'
  const apiStatus: SubmissionStatus | undefined = statusTab === 'all' ? undefined : statusTab

  const setStatusTab = (next: SubmissionStatusFilterValue) => {
    void onNavigate({
      ...search,
      status: next === 'pending' ? undefined : next,
      offset: undefined,
    })
  }

  const personalSuspected: boolean | undefined =
    search.personal === 'only' ? true : search.personal === 'clean' ? false : undefined

  const setPersonalSuspected = (next: boolean | undefined) => {
    void onNavigate({
      ...search,
      personal: next === true ? 'only' : next === false ? 'clean' : undefined,
      offset: undefined,
    })
  }

  const setMerchantId = (merchantId: string | undefined) => {
    void onNavigate({
      ...search,
      merchantId: merchantId || undefined,
      offset: undefined,
    })
  }

  const setOffset = (offset: number) => {
    void onNavigate({
      ...search,
      offset: offset > 0 ? offset : undefined,
    })
  }

  const reset = () => {
    setDraft({ base: '', value: '' })
    void onNavigate({})
  }

  const hasFilters =
    urlQuery.trim() !== '' ||
    statusTab !== 'pending' ||
    search.personal !== undefined ||
    search.merchantId !== undefined

  return {
    queryInput,
    setQueryInput,
    statusTab,
    apiStatus,
    setStatusTab,
    personalSuspected,
    setPersonalSuspected,
    merchantId: search.merchantId,
    setMerchantId,
    offset: search.offset ?? 0,
    setOffset,
    reset,
    hasFilters,
  }
}
