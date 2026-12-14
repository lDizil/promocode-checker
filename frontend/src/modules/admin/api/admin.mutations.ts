import { useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query'

import { toast } from '@/common/ui/Toast/index.ts'
import { merchantQueries } from '@/modules/merchant/index.ts'
import { offerQueries } from '@/modules/offer/index.ts'

import { toAdminMerchant } from '../model/admin.ts'
import {
  archiveAdminMerchant,
  hideAdminPromoCode,
  loginAdmin,
  logoutAdmin,
  setAdminMerchantVerification,
  setAdminMerchantVisibility,
  updateAdminMerchant,
  updateAdminPromoCode,
} from './admin.api.ts'
import {
  isAdminApiError,
  type AdminMerchantDto,
  type AdminMerchantPageDto,
  type AdminSession,
  type MerchantPatchDto,
  type PromoCodePatchDto,
} from './admin.dto.ts'
import { adminQueries } from './admin.queries.ts'

function setAdminSessionCache(queryClient: QueryClient, next: AdminSession): void {
  queryClient.setQueryData(adminQueries.session().queryKey, () => next)
}

function handleAdminMutationError(queryClient: QueryClient, error: unknown, fallbackMessage: string): void {
  if (isAdminApiError(error)) {
    if (error.status === 401) {
      setAdminSessionCache(queryClient, {
        authenticated: false,
        reason: 'expired',
      })
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      toast.error('Сессия истекла — войдите снова')
      return
    }
    if (error.status === 409) {
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      toast.error('Операция недоступна: магазин уже находится в архиве')
      return
    }
    toast.error(error.serverMessage || fallbackMessage)
    return
  }
  toast.error(fallbackMessage)
}

function patchMerchantInCaches(queryClient: QueryClient, updated: AdminMerchantDto): void {
  queryClient.setQueryData<AdminMerchantDto>(adminQueries.merchant(updated.id).queryKey, updated)
  queryClient.setQueriesData<AdminMerchantPageDto>({ queryKey: adminQueries.merchantsRoot() }, (page) => {
    if (!page) return page
    const index = page.items.findIndex((item) => item.id === updated.id)
    if (index === -1) return page
    const next = page.items.slice()
    next[index] = updated
    return { ...page, items: next }
  })
}

function invalidatePublicCatalog(queryClient: QueryClient): void {
  void queryClient.invalidateQueries({ queryKey: merchantQueries.all })
  void queryClient.invalidateQueries({ queryKey: offerQueries.all })
}

export function useAdminLogin() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (token: string) => loginAdmin(token),
    onSuccess: (result) => {
      if (result.ok) {
        setAdminSessionCache(queryClient, {
          authenticated: true,
          principal: result.principal,
        })
        void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      }
    },
  })
}

export function useAdminLogout() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: () => logoutAdmin(),
    onSuccess: () => {
      setAdminSessionCache(queryClient, {
        authenticated: false,
        reason: 'missing',
      })
      queryClient.removeQueries({ queryKey: adminQueries.merchantsRoot() })
      toast.info('Вы вышли из админки')
    },
    onError: () => {
      toast.error('Не удалось завершить сессию')
    },
  })
}

export function useSetMerchantVisibility() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ id, visible }: { id: string; visible: boolean }) => setAdminMerchantVisibility(id, visible),
    onSuccess: (updated) => {
      patchMerchantInCaches(queryClient, updated)
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantPromoCodes(updated.id).queryKey })
      invalidatePublicCatalog(queryClient)
      const merchant = toAdminMerchant(updated)
      toast.success(
        merchant.visible
          ? `Магазин «${merchant.name}» возвращён в каталог`
          : `Магазин «${merchant.name}» скрыт из каталога и поиска`,
      )
    },
    onError: (error, variables) => {
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchant(variables.id).queryKey })
      handleAdminMutationError(queryClient, error, 'Не удалось изменить видимость магазина')
    },
  })
}

export function useSetMerchantVerification() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ id, enabled }: { id: string; enabled: boolean }) => setAdminMerchantVerification(id, enabled),
    onSuccess: (updated) => {
      patchMerchantInCaches(queryClient, updated)
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      invalidatePublicCatalog(queryClient)
      const merchant = toAdminMerchant(updated)
      toast.success(
        merchant.verificationEnabled
          ? `Проверка промокодов для «${merchant.name}» возобновлена`
          : `Проверка для «${merchant.name}» временно отключена`,
      )
    },
    onError: (error, variables) => {
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchant(variables.id).queryKey })
      handleAdminMutationError(queryClient, error, 'Не удалось переключить проверку промокодов')
    },
  })
}

export function useArchiveMerchant() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => archiveAdminMerchant(id),
    onSuccess: (updated) => {
      patchMerchantInCaches(queryClient, updated)
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantPromoCodes(updated.id).queryKey })
      invalidatePublicCatalog(queryClient)
      toast.success(`Магазин «${updated.name}» переведён в архив (история проверок сохранена)`)
    },
    onError: (error, id) => {
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchant(id).queryKey })
      handleAdminMutationError(queryClient, error, 'Не удалось архивировать магазин')
    },
  })
}

export function useUpdateMerchant() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ id, patch }: { id: string; patch: MerchantPatchDto }) => updateAdminMerchant(id, patch),
    onSuccess: (_data, variables) => {
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchant(variables.id).queryKey })
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      invalidatePublicCatalog(queryClient)
      toast.success('Данные магазина обновлены')
    },
    onError: (error, variables) => {
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchant(variables.id).queryKey })
      handleAdminMutationError(queryClient, error, 'Не удалось сохранить данные магазина')
    },
  })
}

export function useUpdatePromoCode(merchantId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ id, patch }: { id: string; patch: PromoCodePatchDto }) => updateAdminPromoCode(id, patch),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantPromoCodes(merchantId).queryKey })
      invalidatePublicCatalog(queryClient)
      toast.success('Промокод обновлён')
    },
    onError: (error) => {
      handleAdminMutationError(queryClient, error, 'Не удалось обновить промокод')
    },
  })
}

export function useHidePromoCode(merchantId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => hideAdminPromoCode(id),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantPromoCodes(merchantId).queryKey })
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchant(merchantId).queryKey })
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      invalidatePublicCatalog(queryClient)
      toast.success('Промокод скрыт из каталога')
    },
    onError: (error) => {
      handleAdminMutationError(queryClient, error, 'Не удалось скрыть промокод')
    },
  })
}
