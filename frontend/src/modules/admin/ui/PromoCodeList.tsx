import { minorToMajor, type V1PromoCode } from '@/common/catalog-v1.ts'
import { Button } from '@/common/ui/Button/index.ts'
import { EmptyState } from '@/common/ui/EmptyState/index.ts'
import { GotchaNote } from '@/common/ui/GotchaNote/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { Tag } from '@/common/ui/Tag/index.ts'

import {
  CHECK_STATUS_LABELS,
  VERIFICATION_METHOD_LABELS,
  canMutateMerchant,
  formatAdminDateTime,
  type AdminMerchant,
  type AdminOffer,
} from '../model/admin.ts'
import { getFarmCheckEligibility, type AdminVerificationCapabilities } from '../model/farm-check.ts'
import { FarmCheckActionButton } from './FarmCheckActionButton.tsx'
import { checkStatusTone, scoreTone } from './offer-badges.ts'
import styles from './PromoCodeList.module.css'

export interface PromoCodeListProps {
  merchant: AdminMerchant
  promoCodes: readonly V1PromoCode[]
  loading?: boolean
  capabilities?: AdminVerificationCapabilities | null
  capabilitiesLoading?: boolean
  capabilitiesError?: boolean
  offersById?: ReadonlyMap<string, AdminOffer>
  onEdit: (promo: V1PromoCode) => void
  onRequestHide: (promo: V1PromoCode) => void
  onManualCheck?: (promo: V1PromoCode) => void
  onFarmCheck?: (promo: V1PromoCode) => void
}

const CUSTOMER_TEXT: Record<V1PromoCode['conditions']['customer_type'], string> = {
  unknown: 'Клиент не указан',
  all: 'Все клиенты',
  new: 'Новые клиенты',
  existing: 'Постоянные клиенты',
}

const PLATFORM_TEXT: Record<V1PromoCode['conditions']['platform'], string> = {
  unknown: 'Платформа не указана',
  both: 'Сайт и приложение',
  web: 'Только сайт',
  app: 'Только приложение',
}

function formatBenefit(benefit: V1PromoCode['benefit']): string {
  if (benefit.kind === 'free_shipping') return 'Бесплатная доставка'
  if (benefit.kind === 'percent') return `−${benefit.value ?? '0'}%`
  return `−${benefit.value ?? '0'} ${benefit.currency ?? ''}`.trim()
}

function formatConditionsSummary(promo: V1PromoCode): string {
  const parts = [CUSTOMER_TEXT[promo.conditions.customer_type], PLATFORM_TEXT[promo.conditions.platform]]
  if (promo.conditions.min_order_minor !== undefined && promo.conditions.min_order_currency) {
    const major = minorToMajor(promo.conditions.min_order_minor, promo.conditions.min_order_currency)
    parts.push(`от ${major} ${promo.conditions.min_order_currency}`)
  }
  return parts.join(' · ')
}

export function PromoCodeList({
  merchant,
  promoCodes,
  loading = false,
  capabilities,
  capabilitiesLoading = false,
  capabilitiesError = false,
  offersById,
  onEdit,
  onRequestHide,
  onManualCheck,
  onFarmCheck,
}: PromoCodeListProps) {
  const mutable = canMutateMerchant(merchant)

  if (!merchant.effectiveVisible) {
    return (
      <GotchaNote tone="neutral" icon={icons.Info} showTitle={false}>
        {merchant.visibilityStatus === 'archived'
          ? `Магазин в архиве — список промокодов скрыт из публичного API каталога. В БД сохранено ${merchant.promoCodeCount} промокодов и ${merchant.promoCheckCount} проверок.`
          : `Магазин скрыт из публичного каталога, поэтому публичный GET /api/v1/promocodes не отдаёт его коды (в БД числится ${merchant.promoCodeCount} шт.). Верните магазин в каталог, чтобы редактировать промокоды.`}
      </GotchaNote>
    )
  }

  if (loading) {
    return <p className={`text-body-sm ${styles.loading}`}>Загрузка промокодов…</p>
  }

  if (promoCodes.length === 0) {
    return (
      <EmptyState
        illustration="empty-cart"
        title="Активных опубликованных промокодов нет"
        description={
          merchant.promoCodeCount > 0
            ? `В базе данных есть ${merchant.promoCodeCount} записей, но сейчас нет опубликованных и действующих промокодов, видимых в публичном каталоге.`
            : 'Для этого магазина ещё не опубликовано ни одного промокода.'
        }
      />
    )
  }

  return (
    <div className={styles.list}>
      {promoCodes.map((promo) => {
        const staffOffer = offersById?.get(promo.id)
        const verification = staffOffer?.verification
        const checkStatus = verification?.checkStatus ?? promo.latest_check?.status ?? null
        const checkMethod = verification?.method ?? promo.latest_check?.method ?? null
        const checkedAt =
          verification?.lastCheckedAt ??
          (promo.latest_check?.finished_at ? new Date(promo.latest_check.finished_at) : null)

        const farmEligibility = onFarmCheck
          ? getFarmCheckEligibility(
              {
                offerType: 'promo_code',
                code: promo.code,
                verificationEnabled: promo.verification_enabled && merchant.effectiveVerificationEnabled,
                verificationMessage: merchant.verificationMessage ?? promo.verification_message ?? null,
                merchantArchivedAt: merchant.archivedAt,
                merchantVisibilityStatus: merchant.visibilityStatus,
                merchantSlug: merchant.slug,
                merchantName: merchant.name,
                merchantSiteUrl: merchant.siteUrl,
                hasCanonicalMerchantSlug: true,
              },
              capabilities,
              { capabilitiesLoading, capabilitiesError },
            )
          : null

        return (
          <article key={promo.id} className={styles.item}>
            <div className={styles.main}>
              <div className={styles.topRow}>
                <span className={`text-code ${styles.code}`}>{promo.code}</span>
                <span className={`text-title ${styles.benefit}`}>{formatBenefit(promo.benefit)}</span>
                <Tag tone="neutral">{promo.category}</Tag>
                {verification !== undefined && (
                  <Tag tone={scoreTone(verification.score)}>
                    {verification.score !== null ? `Score ${verification.score}%` : 'Нет score'}
                  </Tag>
                )}
                {checkStatus && <Tag tone={checkStatusTone(checkStatus)}>{CHECK_STATUS_LABELS[checkStatus]}</Tag>}
                {(!promo.verification_enabled || !merchant.effectiveVerificationEnabled) && (
                  <Tag tone="warning">Проверка выкл</Tag>
                )}
              </div>

              <p className={`text-body-sm ${styles.meta}`}>{formatConditionsSummary(promo)}</p>

              {(checkMethod || checkedAt) && (
                <p className={`text-caption ${styles.subMeta}`}>
                  {checkMethod ? VERIFICATION_METHOD_LABELS[checkMethod] : 'Проверка'}
                  {checkedAt ? ` · ${formatAdminDateTime(checkedAt)}` : ''}
                </p>
              )}

              {(promo.valid_from || promo.valid_until || promo.apply_url) && (
                <p className={`text-caption ${styles.subMeta}`}>
                  {promo.valid_from ? `С ${formatAdminDateTime(new Date(promo.valid_from))}` : ''}
                  {promo.valid_from && promo.valid_until ? ' · ' : ''}
                  {promo.valid_until ? `До ${formatAdminDateTime(new Date(promo.valid_until))}` : ''}
                  {(promo.valid_from || promo.valid_until) && promo.apply_url ? ' · ' : ''}
                  {promo.apply_url}
                </p>
              )}
            </div>

            {mutable && (
              <div className={styles.actions}>
                {onFarmCheck && farmEligibility && (
                  <FarmCheckActionButton eligibility={farmEligibility} onClick={() => onFarmCheck(promo)} />
                )}
                {onManualCheck && (
                  <Button
                    type="button"
                    variant="secondary"
                    size="sm"
                    icon={icons.ShieldCheck}
                    onClick={() => onManualCheck(promo)}
                  >
                    Ручная проверка
                  </Button>
                )}
                <Button type="button" variant="secondary" size="sm" icon={icons.Pencil} onClick={() => onEdit(promo)}>
                  Редактировать
                </Button>
                <Button
                  type="button"
                  variant="danger-ghost"
                  size="sm"
                  icon={icons.Trash2}
                  onClick={() => onRequestHide(promo)}
                >
                  Скрыть
                </Button>
              </div>
            )}
          </article>
        )
      })}
    </div>
  )
}
