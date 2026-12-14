import { useCallback, useState } from 'react'

import { useArchiveMerchant, useSetMerchantVerification, useSetMerchantVisibility } from '../api/admin.mutations.ts'

export function useAdminMerchantsActions() {
  const visibilityMutation = useSetMerchantVisibility()
  const verificationMutation = useSetMerchantVerification()
  const archiveMutation = useArchiveMerchant()

  const [pendingVisibility, setPendingVisibility] = useState<ReadonlySet<string>>(() => new Set())
  const [pendingVerification, setPendingVerification] = useState<ReadonlySet<string>>(() => new Set())

  const toggleVisibility = useCallback(
    (id: string, visible: boolean) => {
      setPendingVisibility((prev) => new Set(prev).add(id))
      visibilityMutation.mutate(
        { id, visible },
        {
          onSettled: () => {
            setPendingVisibility((prev) => {
              const next = new Set(prev)
              next.delete(id)
              return next
            })
          },
        },
      )
    },
    [visibilityMutation],
  )

  const toggleVerification = useCallback(
    (id: string, enabled: boolean) => {
      setPendingVerification((prev) => new Set(prev).add(id))
      verificationMutation.mutate(
        { id, enabled },
        {
          onSettled: () => {
            setPendingVerification((prev) => {
              const next = new Set(prev)
              next.delete(id)
              return next
            })
          },
        },
      )
    },
    [verificationMutation],
  )

  return {
    pendingVisibility,
    pendingVerification,
    toggleVisibility,
    toggleVerification,
    archiveMutation,
  }
}
