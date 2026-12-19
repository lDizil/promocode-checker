import { Link } from '@tanstack/react-router'
import { useState } from 'react'

import type { V1PromoCode } from '@/common/catalog-v1.ts'
import { AlertDialog } from '@/common/ui/AlertDialog/index.ts'
import { BackLink } from '@/common/ui/BackLink/index.ts'
import { Button } from '@/common/ui/Button/index.ts'
import { EmptyState, ErrorState } from '@/common/ui/EmptyState/index.ts'
import { GotchaNote } from '@/common/ui/GotchaNote/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { SectionHeader } from '@/common/ui/SectionHeader/index.ts'
import { Skeleton } from '@/common/ui/Skeleton/index.ts'
import { Switch } from '@/common/ui/Switch/index.ts'
import {
  ArchiveMerchantDialog,
  CreateOfferDrawer,
  FarmCheckDrawer,
  ManualCheckDrawer,
  MerchantEditForm,
  MerchantStatusBadge,
  PromoCodeEditDrawer,
  PromoCodeList,
  canMutateMerchant,
  formatAdminDateTime,
  getGlobalFlagOverrides,
  isAdminApiError,
  useAdminFarmCheckQuery,
  useAdminMerchantDetail,
  useAdminMerchantsActions,
  useAdminVerificationCapabilities,
  useCancelAdminFarmCheck,
  useCreateOffer,
  useHidePromoCode,
  useRecordManualCheck,
  useStartAdminFarmCheck,
  useUpdateMerchant,
  useUpdatePromoCode,
  type FarmCheckTarget,
  type ManualCheckTarget,
  type StaffMerchant,
} from '@/modules/admin/index.ts'

import styles from './admin-merchant-detail.module.css'

export interface AdminMerchantDetailPageProps {
  merchantId: string
}

export function AdminMerchantDetailPage({ merchantId }: AdminMerchantDetailPageProps) {
  const { merchantQuery, promoCodesQuery } = useAdminMerchantDetail(merchantId)
  const capabilitiesQuery = useAdminVerificationCapabilities()
  const { pendingVisibility, pendingVerification, toggleVisibility, toggleVerification, archiveMutation } =
    useAdminMerchantsActions()
  const updateMerchantMutation = useUpdateMerchant()
  const updatePromoMutation = useUpdatePromoCode(merchantId)
  const hidePromoMutation = useHidePromoCode(merchantId)
  const createOfferMutation = useCreateOffer()
  const manualCheckMutation = useRecordManualCheck(merchantId)
  const startFarmCheckMutation = useStartAdminFarmCheck(merchantId)
  const cancelFarmCheckMutation = useCancelAdminFarmCheck()

  const [archiveOpen, setArchiveOpen] = useState(false)
  const [archiveError, setArchiveError] = useState<string | null>(null)
  const [editingPromo, setEditingPromo] = useState<V1PromoCode | null>(null)
  const [promoEditError, setPromoEditError] = useState<string | null>(null)
  const [hidingPromo, setHidingPromo] = useState<V1PromoCode | null>(null)
  const [hidePromoError, setHidePromoError] = useState<string | null>(null)
  const [merchantEditError, setMerchantEditError] = useState<string | null>(null)
  const [createOfferOpen, setCreateOfferOpen] = useState(false)
  const [createOfferError, setCreateOfferError] = useState<string | null>(null)
  const [manualCheckTarget, setManualCheckTarget] = useState<ManualCheckTarget | null>(null)
  const [manualCheckError, setManualCheckError] = useState<string | null>(null)
  const [farmCheckTarget, setFarmCheckTarget] = useState<FarmCheckTarget | null>(null)
  const [activeFarmCheckId, setActiveFarmCheckId] = useState<string | null>(null)
  const [farmCheckError, setFarmCheckError] = useState<string | null>(null)

  const farmCheckQuery = useAdminFarmCheckQuery(activeFarmCheckId, farmCheckTarget !== null, merchantId)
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

  if (merchantQuery.isPending) {
    return (
      <main className={styles.page} aria-busy="true" aria-label="Загрузка магазина">
        <Skeleton height={24} width={180} />
        <Skeleton height={48} width={320} />
        <Skeleton height={88} />
        <Skeleton height={260} />
      </main>
    )
  }

  if (merchantQuery.isError) {
    if (isAdminApiError(merchantQuery.error) && merchantQuery.error.status === 404) {
      return (
        <main className={styles.page}>
          <BackLink render={<Link to="/admin/merchants" />}>Все магазины</BackLink>
          <EmptyState
            illustration="empty-cart"
            title="Магазин не найден"
            description="Проверьте идентификатор или вернитесь к общему списку магазинов."
            actions={
              <Button variant="secondary" render={<Link to="/admin/merchants" />}>
                К списку магазинов
              </Button>
            }
          />
        </main>
      )
    }

    return (
      <main className={styles.page}>
        <BackLink render={<Link to="/admin/merchants" />}>Все магазины</BackLink>
        <ErrorState
          title="Не удалось загрузить данные магазина"
          description={
            isAdminApiError(merchantQuery.error) ? merchantQuery.error.serverMessage : 'Попробуйте повторить запрос.'
          }
          onRetry={() => void merchantQuery.refetch()}
        />
      </main>
    )
  }

  const merchant = merchantQuery.data
  const mutable = canMutateMerchant(merchant)
  const overrides = getGlobalFlagOverrides(merchant)
  const formResetKey = `${merchant.id}:${merchant.name}:${merchant.siteUrl}:${merchant.description ?? ''}`
  const singleMerchantOption: StaffMerchant[] = [
    {
      id: merchant.id,
      name: merchant.name,
      siteUrl: merchant.siteUrl,
      category: null,
      categorySlug: null,
      verificationEnabled: merchant.effectiveVerificationEnabled,
    },
  ]

  return (
    <main className={styles.page}>
      <div className={styles.topNav}>
        <BackLink render={<Link to="/admin/merchants" />}>Все магазины</BackLink>
      </div>

      <header className={styles.header}>
        <div className={styles.titleArea}>
          <MerchantStatusBadge merchant={merchant} />
          <h1 className="text-h1">{merchant.name}</h1>
          <p className={`text-caption ${styles.idLine}`}>
            ID: <code>{merchant.id}</code>
            {merchant.archivedAt ? ` · Архивирован ${formatAdminDateTime(merchant.archivedAt)}` : ''}
          </p>
        </div>

        <div className={styles.headerActions}>
          {merchant.effectiveVisible && (
            <Button
              variant="secondary"
              size="sm"
              external
              render={<Link to="/m/$slug" params={{ slug: merchant.id }} />}
            >
              Открыть на витрине
            </Button>
          )}
          {mutable && (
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
          )}
          {mutable && (
            <Button
              type="button"
              variant="danger-ghost"
              size="sm"
              icon={icons.Archive}
              onClick={() => {
                setArchiveError(null)
                setArchiveOpen(true)
              }}
            >
              В архив
            </Button>
          )}
        </div>
      </header>

      <dl className={styles.statsGrid} aria-label="Состояние магазина">
        <div className={styles.statCell}>
          <dt className={`text-caption ${styles.statLabel}`}>Статус каталога</dt>
          <dd className={`text-h2 ${styles.statValue}`}>
            {merchant.visibilityStatus === 'visible'
              ? 'Виден'
              : merchant.visibilityStatus === 'hidden'
                ? 'Скрыт'
                : 'В архиве'}
          </dd>
        </div>
        <div className={styles.statCell}>
          <dt className={`text-caption ${styles.statLabel}`}>Проверка кодов</dt>
          <dd className={`text-h2 ${styles.statValue}`}>
            {merchant.effectiveVerificationEnabled ? 'Включена' : 'Отключена'}
          </dd>
        </div>
        <div className={styles.statCell}>
          <dt className={`text-caption ${styles.statLabel}`}>Промокодов в БД</dt>
          <dd className={`text-h2 ${styles.statValue}`}>{merchant.promoCodeCount}</dd>
        </div>
        <div className={styles.statCell}>
          <dt className={`text-caption ${styles.statLabel}`}>Проверок в истории</dt>
          <dd className={`text-h2 ${styles.statValue}`}>{merchant.promoCheckCount}</dd>
        </div>
      </dl>

      {(overrides.visibilityOverriddenByGlobal || overrides.verificationOverriddenByGlobal) && (
        <GotchaNote tone="warning" title="Действует глобальный флаг" icon={icons.TriangleAlert}>
          {overrides.visibilityOverriddenByGlobal && overrides.verificationOverriddenByGlobal
            ? 'Локально магазин и проверка включены, но глобальные feature_flags скрывают каталог и отключают автопроверку.'
            : overrides.visibilityOverriddenByGlobal
              ? 'Локально магазин включён, но глобальный флаг visible=false скрывает его из каталога.'
              : 'Локально проверка включена, но глобальный флаг auto_check=false временно отключает проверки.'}
        </GotchaNote>
      )}

      <section className={styles.section} aria-labelledby="controls-title">
        <SectionHeader id="controls-title" title="Независимые переключатели" />
        <div className={styles.controlGrid}>
          <div className={styles.controlCard}>
            <div className={styles.controlText}>
              <span className="text-title">Видимость в каталоге и поиске</span>
              <p className={`text-body-sm ${styles.controlHint}`}>
                Скрытие убирает магазин и все его промокоды с витрины, не удаляя их из БД. Возврат доступен вручную в
                любой момент.
              </p>
            </div>
            <Switch
              label="Показывать магазин в каталоге"
              hideLabel
              checked={merchant.visible}
              disabled={!mutable}
              pending={pendingVisibility.has(merchant.id)}
              onCheckedChange={(next) => toggleVisibility(merchant.id, next)}
            />
          </div>

          <div className={styles.controlCard}>
            <div className={styles.controlText}>
              <span className="text-title">Проверка промокодов (kill-switch)</span>
              <p className={`text-body-sm ${styles.controlHint}`}>
                При отключении магазин остаётся в каталоге, новые задания проверки не запускаются, а пользователям
                показывается «Проверка временно недоступна».
              </p>
            </div>
            <Switch
              label="Включить проверку промокодов"
              hideLabel
              checked={merchant.verificationEnabled}
              disabled={!mutable}
              pending={pendingVerification.has(merchant.id)}
              onCheckedChange={(next) => toggleVerification(merchant.id, next)}
            />
          </div>
        </div>
      </section>

      <section className={styles.section} aria-labelledby="edit-merchant-title">
        <SectionHeader id="edit-merchant-title" title="Данные магазина" />
        <MerchantEditForm
          key={formResetKey}
          merchant={merchant}
          pending={updateMerchantMutation.isPending}
          serverError={merchantEditError}
          onSubmit={(patch) => {
            setMerchantEditError(null)
            updateMerchantMutation.mutate(
              { id: merchant.id, patch },
              {
                onError: (err) => {
                  setMerchantEditError(isAdminApiError(err) ? err.serverMessage : 'Не удалось сохранить изменения')
                },
              },
            )
          }}
        />
      </section>

      <section className={styles.section} aria-labelledby="merchant-promocodes-title">
        <SectionHeader id="merchant-promocodes-title" title="Промокоды магазина" />
        <PromoCodeList
          merchant={merchant}
          promoCodes={promoCodesQuery.data ?? []}
          loading={merchant.effectiveVisible && promoCodesQuery.isPending}
          onFarmCheck={(promo) => {
            setFarmCheckError(null)
            setActiveFarmCheckId(null)
            setFarmCheckTarget({
              id: promo.id,
              code: promo.code,
              merchantName: merchant.name,
              merchantSlug: merchant.slug,
              customerType: promo.conditions.customer_type,
              platform: promo.conditions.platform,
              verificationEnabled: promo.verification_enabled && merchant.effectiveVerificationEnabled,
            })
          }}
          onManualCheck={(promo) => {
            setManualCheckError(null)
            setManualCheckTarget({
              id: promo.id,
              label: promo.code,
              merchantName: merchant.name,
              customerType: promo.conditions.customer_type,
              platform: promo.conditions.platform,
            })
          }}
          onEdit={(promo) => {
            setPromoEditError(null)
            setEditingPromo(promo)
          }}
          onRequestHide={(promo) => {
            setHidePromoError(null)
            setHidingPromo(promo)
          }}
        />
      </section>

      <CreateOfferDrawer
        open={createOfferOpen}
        onOpenChange={(open) => {
          setCreateOfferOpen(open)
          if (!open) setCreateOfferError(null)
        }}
        merchants={singleMerchantOption}
        defaultMerchantId={merchant.id}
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

      <PromoCodeEditDrawer
        promo={editingPromo}
        open={editingPromo !== null}
        onOpenChange={(open) => {
          if (!open) {
            setEditingPromo(null)
            setPromoEditError(null)
          }
        }}
        pending={updatePromoMutation.isPending}
        serverError={promoEditError}
        onSubmit={(id, patch) => {
          setPromoEditError(null)
          updatePromoMutation.mutate(
            { id, patch },
            {
              onSuccess: () => {
                setEditingPromo(null)
                setPromoEditError(null)
              },
              onError: (err) => {
                setPromoEditError(isAdminApiError(err) ? err.serverMessage : 'Не удалось сохранить промокод')
              },
            },
          )
        }}
      />

      <AlertDialog
        open={hidingPromo !== null}
        onOpenChange={(open) => {
          if (!open) {
            setHidingPromo(null)
            setHidePromoError(null)
          }
        }}
        title={hidingPromo ? `Скрыть промокод ${hidingPromo.code}?` : 'Скрыть промокод?'}
        description="Промокод исчезнет из каталога и поиска. Обратной ручки возврата отдельного промокода в OpenAPI пока нет."
        confirmLabel="Скрыть промокод"
        confirmVariant="danger"
        pending={hidePromoMutation.isPending}
        error={hidePromoError}
        onConfirm={() => {
          if (!hidingPromo) return
          setHidePromoError(null)
          hidePromoMutation.mutate(hidingPromo.id, {
            onSuccess: () => {
              setHidingPromo(null)
              setHidePromoError(null)
            },
            onError: (err) => {
              setHidePromoError(isAdminApiError(err) ? err.serverMessage : 'Не удалось скрыть промокод')
            },
          })
        }}
      />

      <ArchiveMerchantDialog
        merchant={merchant}
        open={archiveOpen}
        onOpenChange={(open) => {
          setArchiveOpen(open)
          if (!open) setArchiveError(null)
        }}
        pending={archiveMutation.isPending}
        error={archiveError}
        onConfirm={(id) => {
          setArchiveError(null)
          archiveMutation.mutate(id, {
            onSuccess: () => {
              setArchiveOpen(false)
              setArchiveError(null)
            },
            onError: (err) => {
              setArchiveError(isAdminApiError(err) ? err.serverMessage : 'Не удалось архивировать магазин')
            },
          })
        }}
      />
    </main>
  )
}
