import { useEffect, useState } from 'react'

import type { AdminMerchantVisibility } from '../api/admin.dto.ts'
import { useDebouncedValue } from './useDebouncedValue.ts'

export interface AdminMerchantsSearchParams {
  q?: string
  status?: AdminMerchantVisibility
  verification?: 'on' | 'off'
  offset?: number
}

export function useAdminMerchantsFilters(
  search: AdminMerchantsSearchParams,
  onNavigate: (next: AdminMerchantsSearchParams) => Promise<unknown>,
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

  const setStatus = (status: AdminMerchantVisibility | undefined) => {
    void onNavigate({
      ...search,
      status,
      offset: undefined,
    })
  }

  const setVerification = (enabled: boolean | undefined) => {
    void onNavigate({
      ...search,
      verification: enabled === undefined ? undefined : enabled ? 'on' : 'off',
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

  return {
    queryInput,
    setQueryInput,
    status: search.status,
    verificationEnabled: search.verification === 'on' ? true : search.verification === 'off' ? false : undefined,
    offset: search.offset ?? 0,
    setStatus,
    setVerification,
    setOffset,
    reset,
  }
}
