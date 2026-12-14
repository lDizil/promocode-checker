import { useEffect, useState } from 'react'

import type { AdminOfferKind } from '../api/admin.dto.ts'
import { useDebouncedValue } from './useDebouncedValue.ts'

export interface AdminOffersSearchParams {
  q?: string
  kind?: AdminOfferKind
  category?: string
  merchantId?: string
  ended?: 'hide'
  offset?: number
}

export function useAdminOffersFilters(
  search: AdminOffersSearchParams,
  onNavigate: (next: AdminOffersSearchParams) => Promise<unknown>,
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

  const includeEnded = search.ended !== 'hide'

  const setKind = (kind: AdminOfferKind | undefined) => {
    void onNavigate({
      ...search,
      kind,
      offset: undefined,
    })
  }

  const setCategory = (category: string | undefined) => {
    void onNavigate({
      ...search,
      category: category?.trim() || undefined,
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

  const setIncludeEnded = (next: boolean) => {
    void onNavigate({
      ...search,
      ended: next ? undefined : 'hide',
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
    search.kind !== undefined ||
    Boolean(search.category?.trim()) ||
    search.merchantId !== undefined ||
    !includeEnded

  return {
    queryInput,
    setQueryInput,
    kind: search.kind,
    setKind,
    category: search.category,
    setCategory,
    merchantId: search.merchantId,
    setMerchantId,
    includeEnded,
    setIncludeEnded,
    offset: search.offset ?? 0,
    setOffset,
    reset,
    hasFilters,
  }
}
