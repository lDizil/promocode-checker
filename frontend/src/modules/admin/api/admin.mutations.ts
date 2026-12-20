import { useMutation, useQueryClient, type QueryClient } from '@tanstack/react-query'

import { createQueryKeys } from '@/common/query-keys.ts'
import { toast } from '@/common/ui/Toast/index.ts'

import { toAdminMerchant } from '../model/admin.ts'
import { isFarmCheckDecisive } from '../model/farm-check.ts'
import {
  archiveAdminMerchant,
  cancelAdminFarmCheck,
  createAdminMerchant,
  createAdminOffer,
  hideAdminPromoCode,
  loginAdmin,
  logoutAdmin,
  publishAdminSubmission,
  recordManualOfferCheck,
  rejectAdminSubmission,
  setAdminMerchantVerification,
  setAdminMerchantVisibility,
  startAdminFarmCheck,
  updateAdminMerchant,
  updateAdminPromoCode,
} from './admin.api.ts'
import {
  isAdminApiError,
  type AdminFarmCheckDto,
  type AdminMerchantDto,
  type AdminMerchantPageDto,
  type AdminSession,
  type CreateMerchantRequestDto,
  type CreateOfferRequestDto,
  type ManualCheckRequestDto,
  type MerchantPatchDto,
  type PromoCodePatchDto,
  type PublishSubmissionRequestDto,
  type RejectSubmissionRequestDto,
  type StaffMerchantDto,
  type StartAdminFarmCheckRequestDto,
} from './admin.dto.ts'
import { adminQueries } from './admin.queries.ts'

const publicMerchantKeys = createQueryKeys('merchant')
const publicOfferKeys = createQueryKeys('offer')

function setAdminSessionCache(queryClient: QueryClient, next: AdminSession): void {
  queryClient.setQueryData(adminQueries.session().queryKey, () => next)
}

function handleAdminMutationError(
  queryClient: QueryClient,
  error: unknown,
  fallbackMessage: string,
  conflictMessage = 'Операция недоступна: ресурс изменил состояние',
): void {
  if (isAdminApiError(error)) {
    if (error.status === 401) {
      setAdminSessionCache(queryClient, {
        authenticated: false,
        reason: 'expired',
      })
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.submissionsRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.offersRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.verificationCapabilitiesRoot() })
      queryClient.removeQueries({ queryKey: adminQueries.farmCheckRoot() })
      queryClient.removeQueries({ queryKey: adminQueries.farmCheckOfferSyncRoot() })
      toast.error('Сессия истекла — войдите снова')
      return
    }
    if (error.status === 409) {
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.submissionsRoot() })
      toast.error(conflictMessage)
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
  void queryClient.invalidateQueries({ queryKey: publicMerchantKeys.all })
  void queryClient.invalidateQueries({ queryKey: publicOfferKeys.all })
}

export function useAdminLogin() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (token: string) => loginAdmin(token),
    onSuccess: (result) => {
      if (result.ok) {
        setAdminSessionCache(queryClient, {
          authenticated: true,
          role: result.role,
          principal: result.principal,
        })
        if (result.role === 'admin') {
          void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
        }
        void queryClient.invalidateQueries({ queryKey: adminQueries.submissionsRoot() })
        void queryClient.invalidateQueries({ queryKey: adminQueries.offersRoot() })
        void queryClient.invalidateQueries({ queryKey: adminQueries.staffMerchantsRoot() })
        void queryClient.invalidateQueries({ queryKey: adminQueries.verificationCapabilitiesRoot() })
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
      queryClient.removeQueries({ queryKey: adminQueries.submissionsRoot() })
      queryClient.removeQueries({ queryKey: adminQueries.offersRoot() })
      queryClient.removeQueries({ queryKey: adminQueries.staffMerchantsRoot() })
      queryClient.removeQueries({ queryKey: adminQueries.verificationCapabilitiesRoot() })
      queryClient.removeQueries({ queryKey: adminQueries.farmCheckRoot() })
      queryClient.removeQueries({ queryKey: adminQueries.farmCheckOfferSyncRoot() })
      toast.info('Вы вышли из админки')
    },
    onError: () => {
      toast.error('Не удалось завершить сессию')
    },
  })
}

export function useCreateMerchant() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (body: CreateMerchantRequestDto) => createAdminMerchant(body),
    onSuccess: (created) => {
      queryClient.setQueryData<StaffMerchantDto[]>(adminQueries.staffMerchants().queryKey, (prev) => {
        const nextItem: StaffMerchantDto = {
          id: created.id,
          name: created.name,
          site_url: created.site_url,
          verification_enabled: created.effective_verification_enabled,
        }
        if (!prev) return [nextItem]
        if (prev.some((m) => m.id === created.id)) return prev
        return [nextItem, ...prev]
      })
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.staffMerchantsRoot() })
      invalidatePublicCatalog(queryClient)
      toast.success(`Магазин «${created.name}» создан`)
    },
    onError: (error) => {
      handleAdminMutationError(queryClient, error, 'Не удалось создать магазин')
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
      void queryClient.invalidateQueries({ queryKey: adminQueries.staffMerchantsRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.offersRoot() })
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
      handleAdminMutationError(
        queryClient,
        error,
        'Не удалось изменить видимость магазина',
        'Операция недоступна: магазин уже находится в архиве',
      )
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
      void queryClient.invalidateQueries({ queryKey: adminQueries.staffMerchantsRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.offersRoot() })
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
      handleAdminMutationError(
        queryClient,
        error,
        'Не удалось переключить проверку промокодов',
        'Операция недоступна: магазин уже находится в архиве',
      )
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
      void queryClient.invalidateQueries({ queryKey: adminQueries.staffMerchantsRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.offersRoot() })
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
      void queryClient.invalidateQueries({ queryKey: adminQueries.staffMerchantsRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.offersRoot() })
      invalidatePublicCatalog(queryClient)
      toast.success('Данные магазина обновлены')
    },
    onError: (error, variables) => {
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchant(variables.id).queryKey })
      handleAdminMutationError(
        queryClient,
        error,
        'Не удалось сохранить данные магазина',
        'Операция недоступна: магазин уже находится в архиве',
      )
    },
  })
}

export function useUpdatePromoCode(merchantId: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ id, patch }: { id: string; patch: PromoCodePatchDto }) => updateAdminPromoCode(id, patch),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantPromoCodes(merchantId).queryKey })
      void queryClient.invalidateQueries({ queryKey: adminQueries.offersRoot() })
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
      void queryClient.invalidateQueries({ queryKey: adminQueries.offersRoot() })
      invalidatePublicCatalog(queryClient)
      toast.success('Промокод скрыт из каталога')
    },
    onError: (error) => {
      handleAdminMutationError(queryClient, error, 'Не удалось скрыть промокод')
    },
  })
}

export function usePublishSubmission() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: PublishSubmissionRequestDto }) => publishAdminSubmission(id, body),
    onSuccess: (result) => {
      void queryClient.invalidateQueries({ queryKey: adminQueries.submissionsRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.offersRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      void queryClient.invalidateQueries({
        queryKey: adminQueries.merchantPromoCodes(result.offer.merchant_id).queryKey,
      })
      invalidatePublicCatalog(queryClient)
      toast.success(`Заявка ${result.submission.code} опубликована в каталог`)
    },
    onError: (error) => {
      handleAdminMutationError(
        queryClient,
        error,
        'Не удалось опубликовать заявку',
        'Заявка уже была обработана другим модератором (или магазин в архиве)',
      )
    },
  })
}

export function useRejectSubmission() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: RejectSubmissionRequestDto }) => rejectAdminSubmission(id, body),
    onSuccess: (updated) => {
      void queryClient.invalidateQueries({ queryKey: adminQueries.submissionsRoot() })
      toast.success(`Заявка ${updated.code} отклонена`)
    },
    onError: (error) => {
      handleAdminMutationError(
        queryClient,
        error,
        'Не удалось отклонить заявку',
        'Заявка уже была обработана другим модератором',
      )
    },
  })
}

export function useCreateOffer() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (body: CreateOfferRequestDto) => createAdminOffer(body),
    onSuccess: (offer) => {
      void queryClient.invalidateQueries({ queryKey: adminQueries.offersRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchant(offer.merchant_id).queryKey })
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantPromoCodes(offer.merchant_id).queryKey })
      invalidatePublicCatalog(queryClient)
      toast.success(`Оффер «${offer.code ?? offer.title}» создан`)
    },
    onError: (error) => {
      handleAdminMutationError(
        queryClient,
        error,
        'Не удалось создать оффер',
        'Невозможно создать оффер: магазин находится в архиве или такой код уже есть',
      )
    },
  })
}

export function useRecordManualCheck(merchantId?: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ offerId, body }: { offerId: string; body: ManualCheckRequestDto }) =>
      recordManualOfferCheck(offerId, body),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: adminQueries.offersRoot() })
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantPromoCodesRoot() })
      if (merchantId) {
        void queryClient.invalidateQueries({ queryKey: adminQueries.merchant(merchantId).queryKey })
      }
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      invalidatePublicCatalog(queryClient)
      toast.success('Ручная проверка сохранена')
    },
    onError: (error) => {
      handleAdminMutationError(
        queryClient,
        error,
        'Не удалось сохранить ручную проверку',
        'Операция недоступна: магазин находится в архиве',
      )
    },
  })
}

const invalidatedFarmChecks = new WeakMap<QueryClient, Set<string>>()

export function invalidateAfterFarmCheckOutcome(
  queryClient: QueryClient,
  checkId: string,
  merchantId?: string,
  offerId?: string,
): boolean {
  let seen = invalidatedFarmChecks.get(queryClient)
  if (!seen) {
    seen = new Set<string>()
    invalidatedFarmChecks.set(queryClient, seen)
  }
  if (seen.has(checkId)) {
    return false
  }
  seen.add(checkId)

  void queryClient.invalidateQueries({ queryKey: adminQueries.offersRoot() })
  if (offerId) {
    void queryClient.invalidateQueries({ queryKey: adminQueries.offer(offerId).queryKey })
  }
  void queryClient.invalidateQueries({ queryKey: adminQueries.merchantPromoCodesRoot() })
  if (merchantId) {
    void queryClient.invalidateQueries({ queryKey: adminQueries.merchant(merchantId).queryKey })
  }
  void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
  invalidatePublicCatalog(queryClient)
  return true
}

export function useStartAdminFarmCheck(defaultMerchantId?: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: ({ offerId, body }: { offerId: string; body: StartAdminFarmCheckRequestDto; merchantId?: string }) =>
      startAdminFarmCheck(offerId, body),
    onSuccess: async (result, variables) => {
      const checkQueryKey = adminQueries.farmCheck(result.id).queryKey
      await queryClient.cancelQueries({ queryKey: checkQueryKey })
      queryClient.setQueryData<AdminFarmCheckDto>(checkQueryKey, result)
      if (isFarmCheckDecisive(result.status) || result.cached) {
        invalidateAfterFarmCheckOutcome(
          queryClient,
          result.id,
          variables.merchantId ?? defaultMerchantId,
          result.offer_id,
        )
      }
    },
    onError: (error) => {
      handleAdminMutationError(
        queryClient,
        error,
        'Не удалось запустить проверку на ферме',
        isAdminApiError(error) ? error.serverMessage : 'Операция недоступна для этого промокода',
      )
    },
  })
}

export function useCancelAdminFarmCheck(defaultMerchantId?: string) {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (checkId: string) => cancelAdminFarmCheck(checkId),
    onMutate: async (checkId) => {
      await queryClient.cancelQueries({ queryKey: adminQueries.farmCheck(checkId).queryKey })
    },
    onSuccess: async (result) => {
      const checkQueryKey = adminQueries.farmCheck(result.id).queryKey
      await queryClient.cancelQueries({ queryKey: checkQueryKey })
      queryClient.setQueryData<AdminFarmCheckDto>(checkQueryKey, result)
      void queryClient.invalidateQueries({ queryKey: adminQueries.merchantsRoot() })
      if (defaultMerchantId) {
        void queryClient.invalidateQueries({ queryKey: adminQueries.merchant(defaultMerchantId).queryKey })
      }
      toast.info('Проверка на ферме отменена')
    },
    onError: async (error, checkId) => {
      if (isAdminApiError(error) && error.status === 409) {
        // Check already moved from queued to running or terminal; refetch authoritative state with ?refresh=true.
        try {
          const refreshed = await queryClient.fetchQuery({
            ...adminQueries.farmCheck(checkId),
            staleTime: 0,
          })
          if (isFarmCheckDecisive(refreshed.status)) {
            invalidateAfterFarmCheckOutcome(queryClient, refreshed.id, defaultMerchantId, refreshed.offer_id)
          }
        } catch {
          // Error banner / polling state handles secondary fetch failures cleanly.
        }
      }
      handleAdminMutationError(
        queryClient,
        error,
        'Не удалось отменить проверку',
        isAdminApiError(error) ? error.serverMessage : 'Проверку нельзя отменить в текущем состоянии',
      )
    },
  })
}
