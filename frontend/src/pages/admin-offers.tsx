import { useState } from 'react'

import { Button } from '@/common/ui/Button/index.ts'
import { ErrorState } from '@/common/ui/EmptyState/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { Skeleton } from '@/common/ui/Skeleton/index.ts'
import {
  ADMIN_OFFERS_PAGE_SIZE,
  AdminOffersList,
  AdminOffersToolbar,
  CreateMerchantDrawer,
  CreateOfferDrawer,
  FarmCheckDrawer,
  FarmStatusSummary,
  ManualCheckDrawer,
  isAdminApiError,
  useAdminFarmCheckQuery,
  useAdminOffersFilters,
  useAdminVerificationCapabilities,
  useCancelAdminFarmCheck,
  useCreateMerchant,
  useCreateOffer,
  useRecordManualCheck,
  useStaffMerchants,
  useStaffOffers,
  useStartAdminFarmCheck,
  type AdminOffersSearchParams,
  type FarmCheckTarget,
  type ManualCheckTarget,
} from '@/modules/admin/index.ts'

import styles from './admin-offers.module.css'

export interface AdminOffersPageProps {
  search: AdminOffersSearchParams
  onSearchChange: (next: AdminOffersSearchParams) => Promise<unknown>
}

export function AdminOffersPage({ search, onSearchChange }: AdminOffersPageProps) {
  const filters = useAdminOffersFilters(search, onSearchChange)
  const merchantsQuery = useStaffMerchants()
  const offersQuery = useStaffOffers({
    search: search.q,
    kind: filters.kind,
    category: filters.category,
    merchantId: filters.merchantId,
    includeEnded: filters.includeEnded,
    limit: ADMIN_OFFERS_PAGE_SIZE,
    offset: filters.offset,
  })

  const capabilitiesQuery = useAdminVerificationCapabilities()
  const createMerchantMutation = useCreateMerchant()
  const createOfferMutation = useCreateOffer()
  const manualCheckMutation = useRecordManualCheck()
  const startFarmCheckMutation = useStartAdminFarmCheck()
  const cancelFarmCheckMutation = useCancelAdminFarmCheck()

  const [createMerchantOpen, setCreateMerchantOpen] = useState(false)
  const [createMerchantError, setCreateMerchantError] = useState<string | null>(null)
  const [createOfferOpen, setCreateOfferOpen] = useState(false)
  const [createOfferError, setCreateOfferError] = useState<string | null>(null)
  const [manualCheckTarget, setManualCheckTarget] = useState<ManualCheckTarget | null>(null)
  const [manualCheckError, setManualCheckError] = useState<string | null>(null)
  const [farmCheckTarget, setFarmCheckTarget] = useState<FarmCheckTarget | null>(null)
  const [activeFarmCheckId, setActiveFarmCheckId] = useState<string | null>(null)
  const [farmCheckError, setFarmCheckError] = useState<string | null>(null)

  const farmCheckQuery = useAdminFarmCheckQuery(activeFarmCheckId, farmCheckTarget !== null)
  const capabilitiesError = capabilitiesQuery.isError
    ? isAdminApiError(capabilitiesQuery.error)
      ? capabilitiesQuery.error.serverMessage
      : 'Не удалось получить статус фермы'
    : null
  const farmDrawerError =
    farmCheckError ??
    (farmCheckQuery.isError
      ? isAdminApiError(farmCheckQuery.error)
        ? farmCheckQuery.error.serverMessage
        : 'Не удалось обновить статус проверки'
      : null)

  return (
    <main className={styles.page}>
      <header className={styles.header}>
        <div className={styles.titleBlock}>
          <h1 className="text-h1">Офферы каталога</h1>
          <p className={`text-body-sm ${styles.subtitle}`}>
            Создание промокодов, акций, кешбэка и бесплатных программ, маркировка рекламы (erid) и ручные проверки.
          </p>
        </div>

        <div className={styles.headerActions}>
          <Button
            type="button"
            variant="secondary"
            size="sm"
            icon={icons.Store}
            onClick={() => {
              setCreateMerchantError(null)
              setCreateMerchantOpen(true)
            }}
          >
            Создать магазин
          </Button>
          <Button
            type="button"
            variant="primary"
            size="sm"
            icon={icons.Plus}
            onClick={() => {
              setCreateOfferError(null)
              setCreateOfferOpen(true)
            }}
          >
            Добавить оффер
          </Button>
        </div>
      </header>

      <FarmStatusSummary
        capabilities={capabilitiesQuery.data}
        loading={capabilitiesQuery.isPending}
        error={capabilitiesError}
        onRetry={() => void capabilitiesQuery.refetch()}
      />

      <AdminOffersToolbar
        search={filters.queryInput}
        onSearchChange={filters.setQueryInput}
        kind={filters.kind}
        onKindChange={filters.setKind}
        category={filters.category}
        onCategoryChange={filters.setCategory}
        merchantId={filters.merchantId}
        onMerchantIdChange={filters.setMerchantId}
        merchants={merchantsQuery.data ?? []}
        includeEnded={filters.includeEnded}
        onIncludeEndedChange={filters.setIncludeEnded}
        hasFilters={filters.hasFilters}
        onReset={filters.reset}
      />

      {offersQuery.isPending ? (
        <div className={styles.skeletons} aria-busy="true" aria-label="Загрузка списка офферов">
          <Skeleton height={72} />
          <Skeleton height={72} />
          <Skeleton height={72} />
          <Skeleton height={72} />
        </div>
      ) : offersQuery.isError ? (
        <ErrorState
          title="Не удалось загрузить офферы"
          description={
            isAdminApiError(offersQuery.error) ? offersQuery.error.serverMessage : 'Проверьте соединение с сервером.'
          }
          onRetry={() => void offersQuery.refetch()}
        />
      ) : (
        <AdminOffersList
          offers={offersQuery.data.items}
          total={offersQuery.data.total}
          limit={offersQuery.data.limit}
          offset={offersQuery.data.offset}
          hasMore={offersQuery.data.hasMore}
          hasFilters={filters.hasFilters}
          onManualCheck={(offer) => {
            setManualCheckError(null)
            setManualCheckTarget({
              id: offer.id,
              label: offer.code ?? offer.title,
              merchantName: offer.merchantName,
              customerType: offer.conditions.customer_type,
              platform: offer.conditions.platform,
            })
          }}
          onFarmCheck={(offer) => {
            if (!offer.code) return
            setFarmCheckError(null)
            setActiveFarmCheckId(null)
            setFarmCheckTarget({
              id: offer.id,
              code: offer.code,
              title: offer.title,
              merchantName: offer.merchantName,
              merchantSlug: offer.merchantSlug !== offer.merchantId ? offer.merchantSlug : null,
              customerType: offer.conditions.customer_type,
              platform: offer.conditions.platform,
              verificationEnabled: offer.verificationEnabled,
            })
          }}
          onPageChange={filters.setOffset}
          onResetFilters={filters.reset}
        />
      )}

      <CreateMerchantDrawer
        open={createMerchantOpen}
        onOpenChange={(open) => {
          setCreateMerchantOpen(open)
          if (!open) setCreateMerchantError(null)
        }}
        pending={createMerchantMutation.isPending}
        serverError={createMerchantError}
        onSubmit={(payload) => {
          setCreateMerchantError(null)
          createMerchantMutation.mutate(payload, {
            onSuccess: () => {
              setCreateMerchantOpen(false)
              setCreateMerchantError(null)
            },
            onError: (err) => {
              setCreateMerchantError(isAdminApiError(err) ? err.serverMessage : 'Не удалось создать магазин')
            },
          })
        }}
      />

      <CreateOfferDrawer
        open={createOfferOpen}
        onOpenChange={(open) => {
          setCreateOfferOpen(open)
          if (!open) setCreateOfferError(null)
        }}
        merchants={merchantsQuery.data ?? []}
        defaultMerchantId={filters.merchantId ?? ''}
        onCreateMerchant={(payload) => createMerchantMutation.mutateAsync(payload)}
        creatingMerchant={createMerchantMutation.isPending}
        pending={createOfferMutation.isPending}
        serverError={createOfferError}
        onSubmit={(payload) => {
          setCreateOfferError(null)
          createOfferMutation.mutate(payload, {
            onSuccess: () => {
              setCreateOfferOpen(false)
              setCreateOfferError(null)
            },
            onError: (err) => {
              setCreateOfferError(isAdminApiError(err) ? err.serverMessage : 'Не удалось создать оффер')
            },
          })
        }}
      />

      <ManualCheckDrawer
        target={manualCheckTarget}
        open={manualCheckTarget !== null}
        onOpenChange={(open) => {
          if (!open) {
            setManualCheckTarget(null)
            setManualCheckError(null)
          }
        }}
        pending={manualCheckMutation.isPending}
        serverError={manualCheckError}
        onSubmit={(offerId, body) => {
          setManualCheckError(null)
          manualCheckMutation.mutate(
            { offerId, body },
            {
              onSuccess: () => {
                setManualCheckTarget(null)
                setManualCheckError(null)
              },
              onError: (err) => {
                setManualCheckError(isAdminApiError(err) ? err.serverMessage : 'Не удалось сохранить ручную проверку')
              },
            },
          )
        }}
      />

      <FarmCheckDrawer
        target={farmCheckTarget}
        open={farmCheckTarget !== null}
        onOpenChange={(open) => {
          if (!open) {
            setFarmCheckTarget(null)
            setActiveFarmCheckId(null)
            setFarmCheckError(null)
          }
        }}
        capabilities={capabilitiesQuery.data}
        capabilitiesLoading={capabilitiesQuery.isPending}
        capabilitiesError={capabilitiesError}
        check={farmCheckQuery.data ?? null}
        startPending={startFarmCheckMutation.isPending}
        cancelPending={cancelFarmCheckMutation.isPending}
        serverError={farmDrawerError}
        onStart={(offerId, body) => {
          setFarmCheckError(null)
          startFarmCheckMutation.mutate(
            { offerId, body },
            {
              onSuccess: (created) => {
                setActiveFarmCheckId(created.id)
                setFarmCheckError(null)
              },
              onError: (err) => {
                setFarmCheckError(isAdminApiError(err) ? err.serverMessage : 'Не удалось запустить проверку на ферме')
              },
            },
          )
        }}
        onCancel={(checkId) => {
          setFarmCheckError(null)
          cancelFarmCheckMutation.mutate(checkId, {
            onError: (err) => {
              setFarmCheckError(isAdminApiError(err) ? err.serverMessage : 'Не удалось отменить проверку')
            },
          })
        }}
      />
    </main>
  )
}
