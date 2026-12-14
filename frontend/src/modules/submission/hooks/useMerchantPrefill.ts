import { useEffect, useRef } from 'react'

import { resolveMerchantPrefill } from '../model/schema.ts'

export function useMerchantPrefill(
  prefillSlug: string | undefined,
  merchants: readonly { slug: string; name: string }[],
  onPrefill: (prefill: { merchantName: string; merchantSlug: string | null }) => void,
): void {
  const prevSlug = useRef(prefillSlug)
  const onPrefillRef = useRef(onPrefill)

  useEffect(() => {
    onPrefillRef.current = onPrefill
  }, [onPrefill])

  useEffect(() => {
    if (prevSlug.current === prefillSlug) return
    prevSlug.current = prefillSlug
    onPrefillRef.current(resolveMerchantPrefill(prefillSlug, merchants))
  }, [prefillSlug, merchants])
}
