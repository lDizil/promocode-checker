import { useState, type FormEvent } from 'react'

import { Button, IconButton } from '@/common/ui/Button/index.ts'
import { Checkbox } from '@/common/ui/Checkbox/index.ts'
import { Drawer } from '@/common/ui/Drawer/index.ts'
import { FilterChip } from '@/common/ui/FilterChip/index.ts'
import { GotchaNote } from '@/common/ui/GotchaNote/index.ts'
import { Icon, icons } from '@/common/ui/Icon/index.ts'
import { KeyValueGrid, type KeyValueItem } from '@/common/ui/KeyValueGrid/index.ts'
import { Tag } from '@/common/ui/Tag/index.ts'
import { TextField } from '@/common/ui/TextField/index.ts'

import type { FarmCustomerType, FarmPlatform, StartAdminFarmCheckRequestDto } from '../api/admin.dto.ts'
import { VERIFICATION_METHOD_LABELS, formatAdminDateTime, type AdminOffer } from '../model/admin.ts'
import {
  FARM_CUSTOMER_TYPE_LABELS,
  FARM_DEFAULT_REGION,
  FARM_PLATFORM_LABELS,
  buildStartFarmCheckRequest,
  formatFarmCheckOutcome,
  formatFarmCircuitState,
  getAvailableFarmCustomerTypes,
  getAvailableFarmPlatforms,
  getDefaultFarmCheckParams,
  getFarmCheckEligibility,
  validateFarmRegion,
  type AdminFarmCheck,
  type AdminVerificationCapabilities,
  type FarmCheckDraft,
  type FarmCheckTarget,
  type OfferFarmEligibility,
} from '../model/farm-check.ts'
import styles from './FarmCheckDrawer.module.css'
import { scoreTone } from './offer-badges.ts'

export type { FarmCheckTarget }

export interface FarmCheckDrawerProps {
  target: FarmCheckTarget | null
  open: boolean
  onOpenChange: (open: boolean) => void
  capabilities?: AdminVerificationCapabilities | null
  capabilitiesLoading?: boolean
  capabilitiesError?: string | null
  check?: AdminFarmCheck | null
  updatedOffer?: AdminOffer | null
  initialScore?: number | null
  isSyncingOffer?: boolean
  isPollingPaused?: boolean
  isRefreshing?: boolean
  startPending?: boolean
  cancelPending?: boolean
  serverError?: string | null
  onStart: (offerId: string, payload: StartAdminFarmCheckRequestDto) => void
  onCancel: (checkId: string) => void
  onRefreshStatus?: () => void
}

function formatScoreDelta(previous: number | null, current: number | null): string | null {
  if (previous === null || current === null) return null
  const delta = current - previous
  if (delta === 0) return 'без изменений'
  return delta > 0 ? `+${delta}` : `−${Math.abs(delta)}`
}

function buildCheckDetails(check: AdminFarmCheck): KeyValueItem[] {
  const items: KeyValueItem[] = [
    { label: 'Платформа', value: FARM_PLATFORM_LABELS[check.platform] },
    { label: 'Тип клиента', value: FARM_CUSTOMER_TYPE_LABELS[check.customerType] },
    { label: 'Регион', value: check.region },
    { label: 'Создана', value: formatAdminDateTime(check.createdAt) },
  ]
  if (check.startedAt) {
    items.push({ label: 'Начата', value: formatAdminDateTime(check.startedAt) })
  }
  if (check.finishedAt) {
    items.push({ label: 'Завершена', value: formatAdminDateTime(check.finishedAt) })
  }
  if (check.farmJobId) {
    items.push({
      label: 'Задача фермы',
      value: <code className={`text-caption ${styles.monoCode}`}>{check.farmJobId}</code>,
    })
  }
  return items
}

function FarmCheckDrawerBody({
  target,
  eligibility,
  check,
  updatedOffer,
  initialScore,
  isSyncingOffer,
  isPollingPaused,
  isRefreshing,
  startPending,
  cancelPending,
  serverError,
  onClose,
  onStart,
  onCancel,
  onRefreshStatus,
}: {
  target: FarmCheckTarget
  eligibility: OfferFarmEligibility
  check: AdminFarmCheck | null
  updatedOffer?: AdminOffer | null
  initialScore?: number | null
  isSyncingOffer: boolean
  isPollingPaused: boolean
  isRefreshing: boolean
  startPending: boolean
  cancelPending: boolean
  serverError?: string | null
  onClose: () => void
  onStart: (offerId: string, payload: StartAdminFarmCheckRequestDto) => void
  onCancel: (checkId: string) => void
  onRefreshStatus?: () => void
}) {
  const capability = eligibility.capability
  const supportedPlatforms = getAvailableFarmPlatforms(capability)
  const supportedCustomerTypes = getAvailableFarmCustomerTypes(capability)
  const supportedRegions = capability?.regions ?? []
  const defaults = getDefaultFarmCheckParams(
    {
      platform: target.platform,
      customerType: target.customerType,
    },
    capability,
  )

  const [platformOverride, setPlatformOverride] = useState<FarmPlatform | null>(null)
  const [customerTypeOverride, setCustomerTypeOverride] = useState<FarmCustomerType | null>(null)
  const [regionOverride, setRegionOverride] = useState<string | null>(null)
  const [forceRefresh, setForceRefresh] = useState(false)
  const [regionError, setRegionError] = useState<string | null>(null)

  const effectiveDraft: FarmCheckDraft = {
    platform: platformOverride && supportedPlatforms.includes(platformOverride) ? platformOverride : defaults.platform,
    customerType:
      customerTypeOverride && supportedCustomerTypes.includes(customerTypeOverride)
        ? customerTypeOverride
        : defaults.customerType,
    region: regionOverride ?? defaults.region,
    forceRefresh,
  }

  const outcome = check ? formatFarmCheckOutcome(check) : null
  const isActive = outcome?.isActive === true
  const inFlight = startPending || cancelPending || isRefreshing
  const submitDisabled = !eligibility.canStart || isActive || inFlight
  const pollingPaused = isActive && isPollingPaused && !inFlight

  const previousScore = initialScore !== undefined ? initialScore : (target.initialScore ?? null)
  const currentScore = updatedOffer ? updatedOffer.verification.score : previousScore
  const currentMethod = updatedOffer ? updatedOffer.verification.method : (target.initialMethod ?? null)
  const currentCheckedAt = updatedOffer
    ? updatedOffer.verification.lastCheckedAt
    : (target.initialLastCheckedAt ?? null)
  const scoreDelta = updatedOffer ? formatScoreDelta(previousScore, currentScore) : null

  const submitWith = (nextDraft: FarmCheckDraft) => {
    const validationError = validateFarmRegion(nextDraft.region)
    setRegionError(validationError)
    if (validationError) return
    onStart(target.id, buildStartFarmCheckRequest(nextDraft))
  }

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault()
    if (submitDisabled) return
    submitWith(effectiveDraft)
  }

  const handleForceRefresh = () => {
    if (submitDisabled) return
    setForceRefresh(true)
    submitWith({ ...effectiveDraft, forceRefresh: true })
  }

  return (
    <form className={styles.form} onSubmit={handleSubmit} noValidate>
      <div className={styles.header}>
        <div className={styles.headerTitle}>
          <span className={`text-caption ${styles.overline}`}>
            Проверка на ферме{target.merchantName ? ` · ${target.merchantName}` : ''}
          </span>
          <h2 className={`text-h2 ${styles.heading}`}>{target.code}</h2>
          {target.title && target.title !== target.code && (
            <span className={`text-caption ${styles.overline}`}>{target.title}</span>
          )}
        </div>
        <IconButton
          type="button"
          icon={icons.X}
          label="Закрыть панель проверки на ферме"
          variant="secondary"
          size="sm"
          disabled={inFlight}
          onClick={onClose}
        />
      </div>

      <div className={styles.scrollBody}>
        <div className={styles.scoreCard}>
          <div className={styles.scoreHead}>
            <span className={`text-caption ${styles.scoreLabel}`}>Шанс сработать (score)</span>
            <Tag tone={scoreTone(currentScore)}>{currentScore !== null ? `Score ${currentScore}%` : 'Нет score'}</Tag>
          </div>

          {outcome?.isDecisive && isSyncingOffer ? (
            <p className={`text-caption ${styles.scoreMeta}`}>Обновляем шанс сработать (score)…</p>
          ) : outcome?.isDecisive && updatedOffer ? (
            <div className={styles.scoreRow}>
              <p className={`text-body-sm-strong ${styles.scoreTransition}`}>
                Обновлён: {previousScore !== null ? `${previousScore}%` : '—'} →{' '}
                {currentScore !== null ? `${currentScore}%` : '—'}
              </p>
              {scoreDelta && (
                <Tag tone={scoreTone(currentScore)}>
                  <span className={styles.scoreDelta}>{scoreDelta}</span>
                </Tag>
              )}
            </div>
          ) : check?.status === 'inconclusive' ? (
            <p className={`text-caption ${styles.scoreMeta}`}>
              При статусе «Не удалось проверить» прошлый успешный статус и score не изменены.
            </p>
          ) : null}

          <p className={`text-caption ${styles.scoreMeta}`}>
            {currentMethod ? VERIFICATION_METHOD_LABELS[currentMethod] : 'Ещё не проверялся'}
            {currentCheckedAt ? ` · ${formatAdminDateTime(currentCheckedAt)}` : ''}
          </p>
        </div>

        {capability && (
          <div className={`text-caption ${styles.capabilityStrip}`}>
            <span>Адаптер: {capability.displayName}</span>
            <span aria-hidden="true">·</span>
            <span>Контур: {formatFarmCircuitState(capability.circuitState)}</span>
            <span aria-hidden="true">·</span>
            <span>Слоты: {capability.onlineSlots}</span>
            <span aria-hidden="true">·</span>
            <span>Сессии: {capability.healthySessions}</span>
          </div>
        )}

        {!eligibility.canStart && eligibility.reason && (
          <GotchaNote
            tone={eligibility.reasonCode === 'farm_disabled' ? 'neutral' : 'warning'}
            icon={eligibility.reasonCode === 'farm_disabled' ? icons.Info : icons.TriangleAlert}
            showTitle={false}
          >
            {eligibility.reason}
          </GotchaNote>
        )}

        {eligibility.canStart && eligibility.advisory && (
          <GotchaNote tone="neutral" icon={icons.Info} showTitle={false}>
            {eligibility.advisory}
          </GotchaNote>
        )}

        {check && outcome && (
          <section
            className={styles.statusCard}
            data-tone={outcome.tone}
            aria-label="Статус проверки на ферме"
            aria-live="polite"
            aria-atomic="true"
          >
            <div className={styles.statusHeader}>
              <div className={styles.tagRow}>
                <Tag tone={outcome.tone}>{outcome.statusLabel}</Tag>
                {check.cached && <Tag tone="neutral">Из кеша</Tag>}
                {check.coalesced && <Tag tone="neutral">Активная проверка</Tag>}
              </div>
              <p className={`text-title ${styles.headline}`}>{outcome.headline}</p>
            </div>

            {check.status === 'queued' && (
              <>
                {pollingPaused ? (
                  <p className={`text-body-sm ${styles.statusNote}`}>
                    Автообновление статуса приостановлено — нажмите «Обновить статус», чтобы проверить состояние
                    вручную.
                  </p>
                ) : (
                  <>
                    <p className={`text-body-sm ${styles.statusNote}`}>
                      Задание поставлено в очередь Checker Farm. Статус обновляется автоматически.
                    </p>
                    <div className={styles.progressRow}>
                      <Icon icon={icons.Clock} size={16} />
                      <progress className={styles.progress} aria-label="Проверка ожидает в очереди" />
                    </div>
                  </>
                )}
                {(outcome.canCancel || (pollingPaused && onRefreshStatus)) && (
                  <div className={styles.statusActions}>
                    {pollingPaused && onRefreshStatus && (
                      <Button
                        type="button"
                        variant="secondary"
                        size="sm"
                        icon={icons.RotateCcw}
                        loading={isRefreshing}
                        disabled={startPending || cancelPending}
                        onClick={onRefreshStatus}
                      >
                        Обновить статус
                      </Button>
                    )}
                    {outcome.canCancel && (
                      <Button
                        type="button"
                        variant="danger-ghost"
                        size="sm"
                        icon={icons.CircleX}
                        loading={cancelPending}
                        disabled={startPending || isRefreshing}
                        onClick={() => onCancel(check.id)}
                      >
                        Отменить проверку
                      </Button>
                    )}
                  </div>
                )}
              </>
            )}

            {check.status === 'running' && (
              <>
                {pollingPaused ? (
                  <>
                    <p className={`text-body-sm ${styles.statusNote}`}>
                      Автообновление статуса приостановлено — нажмите «Обновить статус», чтобы проверить состояние
                      вручную.
                    </p>
                    {onRefreshStatus && (
                      <div className={styles.statusActions}>
                        <Button
                          type="button"
                          variant="secondary"
                          size="sm"
                          icon={icons.RotateCcw}
                          loading={isRefreshing}
                          disabled={startPending || cancelPending}
                          onClick={onRefreshStatus}
                        >
                          Обновить статус
                        </Button>
                      </div>
                    )}
                  </>
                ) : (
                  <>
                    <p className={`text-body-sm ${styles.statusNote}`}>
                      Ферма применяет промокод в корзине магазина. Статус обновляется автоматически.
                    </p>
                    <div className={styles.progressRow}>
                      <Icon icon={icons.LoaderCircle} size={16} className={styles.spinnerIcon} />
                      <progress className={styles.progress} aria-label="Выполняется проверка на ферме" />
                    </div>
                  </>
                )}
              </>
            )}

            {check.status === 'applied' && outcome.discountText && (
              <div className={styles.discountBox}>
                <Icon icon={icons.Check} size={16} />
                <span className="text-body-sm-strong">Фактическая скидка: {outcome.discountText}</span>
              </div>
            )}

            {outcome.detail && <p className={`text-body-sm ${styles.statusNote}`}>{outcome.detail}</p>}

            {check.cached && outcome.isTerminal && (
              <div className={styles.cachedBox}>
                <span className={`text-caption ${styles.statusNote}`}>
                  Возвращён свежий результат из кеша проверки (TTL 6 ч).
                </span>
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  icon={icons.RotateCcw}
                  disabled={submitDisabled}
                  onClick={handleForceRefresh}
                >
                  Проверить без кеша
                </Button>
              </div>
            )}

            <KeyValueGrid items={buildCheckDetails(check)} />
          </section>
        )}

        {serverError && (
          <p className={`text-body-sm ${styles.serverError}`} role="alert">
            {serverError}
          </p>
        )}

        <fieldset className={styles.group} disabled={startPending}>
          <legend className="text-title">Параметры запуска</legend>

          <div className={styles.fieldStack}>
            <span className="text-body-sm-strong">Платформа</span>
            <div className={styles.chipRow} role="group" aria-label="Платформа проверки">
              {supportedPlatforms.map((platform) => (
                <FilterChip
                  key={platform}
                  selected={effectiveDraft.platform === platform}
                  disabled={startPending}
                  onClick={() => setPlatformOverride(platform)}
                >
                  {FARM_PLATFORM_LABELS[platform]}
                </FilterChip>
              ))}
            </div>
          </div>

          <div className={styles.fieldStack}>
            <span className="text-body-sm-strong">Тип клиента</span>
            <div className={styles.chipRow} role="group" aria-label="Тип клиента">
              {supportedCustomerTypes.map((customerType) => (
                <FilterChip
                  key={customerType}
                  selected={effectiveDraft.customerType === customerType}
                  disabled={startPending}
                  onClick={() => setCustomerTypeOverride(customerType)}
                >
                  {FARM_CUSTOMER_TYPE_LABELS[customerType]}
                </FilterChip>
              ))}
            </div>
          </div>

          <div className={styles.fieldStack}>
            {supportedRegions.length > 0 && (
              <div className={styles.chipRow} role="group" aria-label="Доступные регионы адаптера">
                {supportedRegions.map((region) => (
                  <FilterChip
                    key={region}
                    selected={effectiveDraft.region.trim().toUpperCase() === region.toUpperCase()}
                    disabled={startPending}
                    onClick={() => {
                      setRegionOverride(region)
                      setRegionError(null)
                    }}
                  >
                    {region}
                  </FilterChip>
                ))}
              </div>
            )}

            <TextField
              label="Регион (код)"
              name="farm-check-region"
              kind="code"
              value={effectiveDraft.region}
              onValueChange={(value) => {
                setRegionOverride(value)
                if (regionError) setRegionError(null)
              }}
              placeholder={FARM_DEFAULT_REGION}
              maxLength={32}
              disabled={startPending}
              helper={`По умолчанию ${FARM_DEFAULT_REGION}. Без пробелов, до 32 символов.`}
              error={regionError ?? undefined}
            />
          </div>

          <div className={styles.fieldStack}>
            <Checkbox
              label="Принудительно запустить заново (игнорировать кеш)"
              name="farm-check-force-refresh"
              checked={effectiveDraft.forceRefresh}
              disabled={startPending}
              onCheckedChange={(checked) => setForceRefresh(checked === true)}
            />
            <p className={`text-caption ${styles.forceHint}`}>
              Без этого флага при наличии свежего результата за последние 6 часов вернётся кешированная проверка.
            </p>
          </div>
        </fieldset>
      </div>

      <div className={styles.footer}>
        <Button type="button" variant="secondary" disabled={inFlight} onClick={onClose}>
          Закрыть
        </Button>
        <Button type="submit" variant="primary" icon={icons.Zap} loading={startPending} disabled={submitDisabled}>
          {isActive ? 'Проверка выполняется…' : outcome?.isTerminal ? 'Проверить ещё раз' : 'Запустить проверку'}
        </Button>
      </div>
    </form>
  )
}

export function FarmCheckDrawer({
  target,
  open,
  onOpenChange,
  capabilities,
  capabilitiesLoading = false,
  capabilitiesError,
  check = null,
  updatedOffer,
  initialScore,
  isSyncingOffer = false,
  isPollingPaused = false,
  isRefreshing = false,
  startPending = false,
  cancelPending = false,
  serverError,
  onStart,
  onCancel,
  onRefreshStatus,
}: FarmCheckDrawerProps) {
  const eligibility = target
    ? getFarmCheckEligibility(
        {
          offerType: target.offerType,
          code: target.code,
          verificationEnabled: target.verificationEnabled !== false,
          verificationMessage: target.verificationMessage,
          merchantArchivedAt: target.merchantArchivedAt,
          merchantVisibilityStatus: target.merchantVisibilityStatus,
          merchantSlug: target.merchantSlug,
          merchantName: target.merchantName,
          merchantSiteUrl: target.merchantSiteUrl,
          hasCanonicalMerchantSlug: target.hasCanonicalMerchantSlug,
        },
        capabilities,
        { capabilitiesLoading, capabilitiesError: Boolean(capabilitiesError) },
      )
    : null

  return (
    <Drawer
      open={open && target !== null}
      onOpenChange={(next) => {
        if (!startPending && !cancelPending && !isRefreshing) onOpenChange(next)
      }}
      side="end"
      size="md"
      scroll="inner"
      label={target ? `Проверка на ферме ${target.code}` : 'Проверка промокода на ферме'}
    >
      {target && eligibility && (
        <FarmCheckDrawerBody
          key={target.id}
          target={target}
          eligibility={eligibility}
          check={check}
          updatedOffer={updatedOffer}
          initialScore={initialScore}
          isSyncingOffer={isSyncingOffer}
          isPollingPaused={isPollingPaused}
          isRefreshing={isRefreshing}
          startPending={startPending}
          cancelPending={cancelPending}
          serverError={serverError}
          onClose={() => onOpenChange(false)}
          onStart={onStart}
          onCancel={onCancel}
          onRefreshStatus={onRefreshStatus}
        />
      )}
    </Drawer>
  )
}
