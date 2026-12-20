import { Button } from '@/common/ui/Button/index.ts'
import { GotchaNote } from '@/common/ui/GotchaNote/index.ts'
import { Icon, icons } from '@/common/ui/Icon/index.ts'
import { Skeleton } from '@/common/ui/Skeleton/index.ts'
import { Tag, type TagTone } from '@/common/ui/Tag/index.ts'

import {
  FARM_CUSTOMER_TYPE_LABELS,
  FARM_PLATFORM_LABELS,
  formatFarmCircuitState,
  getFarmCapabilitiesStats,
  isFarmCapabilityReady,
  type AdminVerificationCapabilities,
  type FarmMerchantCapability,
  type OfferFarmEligibility,
} from '../model/farm-check.ts'
import styles from './FarmCapabilitiesBanner.module.css'

export interface FarmMerchantFocus {
  merchantName: string
  merchantSlug: string | null
  eligibility: OfferFarmEligibility
}

export interface FarmCapabilitiesBannerProps {
  capabilities?: AdminVerificationCapabilities | null
  loading?: boolean
  error?: string | null
  refreshing?: boolean
  onRefresh?: () => void
  merchantFocus?: FarmMerchantFocus
  headingLevel?: 2 | 3
}

function capabilityTag(cap: FarmMerchantCapability): {
  tone: TagTone
  label: string
  showsCircuitState: boolean
} {
  const normalizedCircuit = cap.circuitState.trim().toLowerCase()
  if (normalizedCircuit === 'open') {
    return { tone: 'danger', label: formatFarmCircuitState(cap.circuitState), showsCircuitState: true }
  }
  if (!isFarmCapabilityReady(cap)) {
    return { tone: 'warning', label: 'Недоступен', showsCircuitState: false }
  }
  if (normalizedCircuit === 'half_open') {
    return { tone: 'warning', label: formatFarmCircuitState(cap.circuitState), showsCircuitState: true }
  }
  return { tone: 'success', label: 'Готов', showsCircuitState: false }
}

export function FarmCapabilitiesBanner({
  capabilities,
  loading = false,
  error = null,
  refreshing = false,
  onRefresh,
  merchantFocus,
  headingLevel = 2,
}: FarmCapabilitiesBannerProps) {
  const Heading = headingLevel === 2 ? 'h2' : 'h3'

  if (loading && !capabilities) {
    return (
      <div className={styles.banner} role="status" aria-busy="true" aria-label="Загрузка состояния Checker Farm">
        <Skeleton height={24} width={220} />
        <Skeleton height={44} />
      </div>
    )
  }

  if (error && !capabilities) {
    return (
      <div className={styles.errorBox} role="alert">
        <div className={styles.errorText}>
          <Icon icon={icons.TriangleAlert} size={20} />
          <div>
            <p className="text-body-sm-strong">Checker Farm временно недоступна</p>
            <p className="text-body-sm">{error}</p>
          </div>
        </div>
        {onRefresh && (
          <Button
            type="button"
            variant="secondary"
            size="sm"
            icon={icons.RotateCcw}
            loading={refreshing}
            onClick={onRefresh}
          >
            Повторить
          </Button>
        )}
      </div>
    )
  }

  const stats = getFarmCapabilitiesStats(capabilities)

  if (merchantFocus) {
    const { merchantName, merchantSlug, eligibility } = merchantFocus
    const cap = eligibility.capability
    const statusTone: TagTone = !stats.enabled
      ? 'neutral'
      : eligibility.canStart
        ? 'success'
        : cap?.circuitState.trim().toLowerCase() === 'open'
          ? 'danger'
          : 'warning'
    const statusText = !stats.enabled ? 'Ферма отключена' : eligibility.canStart ? 'Готов к проверке' : 'Недоступно'

    return (
      <div className={styles.banner}>
        <div className={styles.topRow}>
          <div className={styles.headingArea}>
            <div className={styles.titleRow}>
              <Icon icon={icons.Zap} size={20} className={styles.icon} />
              <Heading className={`text-title ${styles.title}`}>Checker Farm · {merchantName}</Heading>
              <Tag tone={statusTone}>{statusText}</Tag>
            </div>
            <p className={`text-body-sm ${styles.subtitle}`}>
              {merchantSlug ? `Slug адаптера: ${merchantSlug}` : 'Slug адаптера не задан у магазина'}
            </p>
          </div>

          {onRefresh && (
            <div className={styles.actions}>
              <Button
                type="button"
                variant="secondary"
                size="sm"
                icon={icons.RotateCcw}
                loading={refreshing}
                onClick={onRefresh}
              >
                Обновить
              </Button>
            </div>
          )}
        </div>

        {!eligibility.canStart && eligibility.reason && (
          <GotchaNote
            tone={stats.enabled ? 'warning' : 'neutral'}
            icon={stats.enabled ? icons.TriangleAlert : icons.Info}
            showTitle={false}
          >
            {eligibility.reason}
          </GotchaNote>
        )}

        {cap && (
          <div className={styles.focusDetails}>
            <dl className={styles.focusMeta} aria-label={`Параметры адаптера ${cap.displayName}`}>
              <div className={styles.focusPair}>
                <dt className={`text-caption ${styles.focusLabel}`}>Контур:</dt>
                <dd className={`text-caption ${styles.focusValue}`}>{formatFarmCircuitState(cap.circuitState)}</dd>
              </div>
              <div className={styles.focusPair}>
                <dt className={`text-caption ${styles.focusLabel}`}>Слоты онлайн:</dt>
                <dd className={`text-caption ${styles.focusValue}`}>{cap.onlineSlots}</dd>
              </div>
              <div className={styles.focusPair}>
                <dt className={`text-caption ${styles.focusLabel}`}>Активные сессии:</dt>
                <dd className={`text-caption ${styles.focusValue}`}>{cap.healthySessions}</dd>
              </div>
              <div className={styles.focusPair}>
                <dt className={`text-caption ${styles.focusLabel}`}>Платформы:</dt>
                <dd className={`text-caption ${styles.focusValue}`}>
                  {cap.platforms.map((item) => FARM_PLATFORM_LABELS[item]).join(', ') || '—'}
                </dd>
              </div>
              <div className={styles.focusPair}>
                <dt className={`text-caption ${styles.focusLabel}`}>Клиенты:</dt>
                <dd className={`text-caption ${styles.focusValue}`}>
                  {cap.customerTypes.map((item) => FARM_CUSTOMER_TYPE_LABELS[item]).join(', ') || '—'}
                </dd>
              </div>
              <div className={styles.focusPair}>
                <dt className={`text-caption ${styles.focusLabel}`}>Регионы:</dt>
                <dd className={`text-caption ${styles.focusValue}`}>{cap.regions.join(', ') || '—'}</dd>
              </div>
            </dl>
          </div>
        )}
      </div>
    )
  }

  if (!stats.enabled) {
    return (
      <div className={styles.banner}>
        <div className={styles.topRow}>
          <div className={styles.headingArea}>
            <div className={styles.titleRow}>
              <Icon icon={icons.Zap} size={20} className={styles.icon} />
              <Heading className={`text-title ${styles.title}`}>Checker Farm</Heading>
              <Tag tone="neutral">Отключена</Tag>
            </div>
            <p className={`text-body-sm ${styles.subtitle}`}>
              Автоматическая проверка промокодов на ферме отключена в конфигурации сервера. Ручная проверка остаётся
              доступной.
            </p>
          </div>

          {onRefresh && (
            <div className={styles.actions}>
              <Button
                type="button"
                variant="secondary"
                size="sm"
                icon={icons.RotateCcw}
                loading={refreshing}
                onClick={onRefresh}
              >
                Обновить статус
              </Button>
            </div>
          )}
        </div>
      </div>
    )
  }

  const allReady = stats.totalMerchants > 0 && stats.availableMerchants === stats.totalMerchants
  const noneReady = stats.availableMerchants === 0
  const bannerTone: TagTone = allReady ? 'success' : noneReady ? 'danger' : 'warning'
  const bannerLabel = allReady ? 'Ферма активна' : noneReady ? 'Нет готовых адаптеров' : 'Частично доступна'

  return (
    <div className={styles.banner}>
      <div className={styles.topRow}>
        <div className={styles.headingArea}>
          <div className={styles.titleRow}>
            <Icon icon={icons.Zap} size={20} className={styles.icon} />
            <Heading className={`text-title ${styles.title}`}>Checker Farm</Heading>
            <Tag tone={bannerTone}>{bannerLabel}</Tag>
          </div>
          <p className={`text-body-sm ${styles.subtitle}`}>
            Запуск автоматических проверок промокодов в корзине магазинов с обновлением шанса сработать (score).
          </p>
        </div>

        {onRefresh && (
          <div className={styles.actions}>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              icon={icons.RotateCcw}
              loading={refreshing}
              onClick={onRefresh}
            >
              Обновить статус
            </Button>
          </div>
        )}
      </div>

      {error && (
        <GotchaNote tone="warning" icon={icons.TriangleAlert} showTitle={false}>
          Показаны последние загруженные данные: {error}
        </GotchaNote>
      )}

      <dl className={styles.metrics} aria-label="Сводка ресурсов Checker Farm">
        <div className={styles.metric}>
          <dt className={`text-caption ${styles.metricLabel}`}>Магазинов готово:</dt>
          <dd className={`text-body-sm-strong ${styles.metricValue}`}>
            {stats.availableMerchants} из {stats.totalMerchants}
          </dd>
        </div>
        <div className={styles.metric}>
          <dt className={`text-caption ${styles.metricLabel}`}>Слотов онлайн:</dt>
          <dd className={`text-body-sm-strong ${styles.metricValue}`}>{stats.totalOnlineSlots}</dd>
        </div>
        <div className={styles.metric}>
          <dt className={`text-caption ${styles.metricLabel}`}>Активных сессий:</dt>
          <dd className={`text-body-sm-strong ${styles.metricValue}`}>{stats.totalHealthySessions}</dd>
        </div>
      </dl>

      {capabilities && capabilities.merchants.length > 0 && (
        <ul className={styles.merchantList} aria-label="Доступность адаптеров магазинов">
          {capabilities.merchants.map((merchant) => {
            const badge = capabilityTag(merchant)
            const normalizedCircuit = merchant.circuitState.trim().toLowerCase()
            const showExtraCircuit =
              !badge.showsCircuitState && normalizedCircuit !== '' && normalizedCircuit !== 'closed'
            return (
              <li key={merchant.merchantSlug} className={styles.merchantCard}>
                <div className={styles.merchantHead}>
                  <span className={`text-body-sm-strong ${styles.merchantName}`}>{merchant.displayName}</span>
                  <Tag tone={badge.tone}>{badge.label}</Tag>
                </div>
                <p className={`text-caption ${styles.merchantMeta}`}>
                  Слоты: {merchant.onlineSlots} · Сессии: {merchant.healthySessions}
                  {showExtraCircuit ? ` · ${formatFarmCircuitState(merchant.circuitState)}` : ''}
                </p>
                <p className={`text-caption ${styles.merchantMeta}`}>
                  {merchant.platforms.map((item) => FARM_PLATFORM_LABELS[item]).join(', ')} ·{' '}
                  {merchant.regions.join(', ')}
                </p>
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}
