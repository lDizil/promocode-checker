import { useState, type FormEvent } from 'react'

import type { V1CustomerType, V1Platform } from '@/common/catalog-v1.ts'
import { Button, IconButton } from '@/common/ui/Button/index.ts'
import { Checkbox } from '@/common/ui/Checkbox/index.ts'
import { Drawer } from '@/common/ui/Drawer/index.ts'
import { FilterChip } from '@/common/ui/FilterChip/index.ts'
import { GotchaNote } from '@/common/ui/GotchaNote/index.ts'
import { Icon, icons } from '@/common/ui/Icon/index.ts'
import { Tag, type TagTone } from '@/common/ui/Tag/index.ts'
import { TextField } from '@/common/ui/TextField/index.ts'

import type { FarmCustomerType, FarmPlatform, StartAdminFarmCheckRequestDto } from '../api/admin.dto.ts'
import { VERIFICATION_METHOD_LABELS, formatAdminDateTime } from '../model/admin.ts'
import {
  FARM_CHECK_STATUS_LABELS,
  FARM_CUSTOMER_TYPE_LABELS,
  FARM_DEFAULT_REGION,
  FARM_PLATFORM_LABELS,
  buildStartFarmCheckRequest,
  createFarmCheckDraft,
  describeMerchantFarmAvailability,
  formatFarmCheckDiscount,
  formatFarmInconclusiveReason,
  formatFarmRejectReason,
  hasFarmCheckErrors,
  isFarmCheckActive,
  validateFarmCheckDraft,
  type AdminFarmCheck,
  type AdminVerificationCapabilities,
  type FarmCheckDraft,
  type FarmCheckErrors,
} from '../model/farm-check.ts'
import styles from './FarmCheckDrawer.module.css'

export interface FarmCheckTarget {
  id: string
  code: string
  title?: string
  merchantName?: string
  merchantSlug?: string | null
  customerType?: V1CustomerType | null
  platform?: V1Platform | null
  verificationEnabled?: boolean
}

export interface FarmCheckDrawerProps {
  target: FarmCheckTarget | null
  open: boolean
  onOpenChange: (open: boolean) => void
  capabilities?: AdminVerificationCapabilities | null
  capabilitiesLoading?: boolean
  capabilitiesError?: string | null
  check?: AdminFarmCheck | null
  startPending?: boolean
  cancelPending?: boolean
  serverError?: string | null
  onStart: (offerId: string, payload: StartAdminFarmCheckRequestDto) => void
  onCancel: (checkId: string) => void
}

const PLATFORM_OPTIONS: readonly { value: FarmPlatform; label: string }[] = [
  { value: 'web', label: FARM_PLATFORM_LABELS.web },
  { value: 'mobile_web', label: FARM_PLATFORM_LABELS.mobile_web },
  { value: 'app', label: FARM_PLATFORM_LABELS.app },
]

const CUSTOMER_OPTIONS: readonly { value: FarmCustomerType; label: string }[] = [
  { value: 'all', label: FARM_CUSTOMER_TYPE_LABELS.all },
  { value: 'new', label: FARM_CUSTOMER_TYPE_LABELS.new },
  { value: 'existing', label: FARM_CUSTOMER_TYPE_LABELS.existing },
]

function checkStatusTagTone(status: AdminFarmCheck['status']): TagTone {
  switch (status) {
    case 'queued':
      return 'warning'
    case 'running':
      return 'partner'
    case 'applied':
      return 'success'
    case 'rejected':
      return 'danger'
    case 'inconclusive':
      return 'neutral'
  }
}

function LiveFarmCheckPanel({
  check,
  cancelPending,
  onCancel,
}: {
  check: AdminFarmCheck
  cancelPending: boolean
  onCancel: (checkId: string) => void
}) {
  const discountLabel = formatFarmCheckDiscount(check.discount)
  const contextLine = `${FARM_PLATFORM_LABELS[check.platform]} · ${FARM_CUSTOMER_TYPE_LABELS[check.customerType]} · ${check.region}`

  return (
    <section
      className={styles.statusPanel}
      data-status={check.status}
      aria-label="Статус проверки на ферме"
      role="status"
      aria-live="polite"
    >
      <div className={styles.statusHeader}>
        <Tag tone={checkStatusTagTone(check.status)}>{FARM_CHECK_STATUS_LABELS[check.status]}</Tag>
        <span className={`text-caption ${styles.mutedText}`}>{contextLine}</span>
      </div>

      {check.status === 'queued' && (
        <div className={styles.statusBody}>
          <div className={styles.liveHeadingRow}>
            <Icon icon={icons.Clock} size={20} className={styles.statusIcon} />
            <p className={`text-title ${styles.statusHeading}`}>В очереди фермы…</p>
          </div>
          <p className={`text-body-sm ${styles.mutedText}`}>
            Задание ожидает свободный слот и тестовую сессию. Статус обновляется автоматически каждые 2 секунды.
          </p>
          {check.coalesced && (
            <p className={`text-caption ${styles.cacheHint}`}>
              Подключено к уже активной проверке этого кода с теми же параметрами.
            </p>
          )}
          <div className={styles.panelActions}>
            <Button
              type="button"
              variant="danger-ghost"
              size="sm"
              icon={icons.CircleX}
              loading={cancelPending}
              onClick={() => onCancel(check.id)}
            >
              Отменить проверку
            </Button>
          </div>
        </div>
      )}

      {check.status === 'running' && (
        <div className={styles.statusBody}>
          <div className={styles.liveHeadingRow}>
            <span className={styles.spinner} aria-hidden="true">
              <Icon icon={icons.LoaderCircle} size={20} />
            </span>
            <p className={`text-title ${styles.statusHeading}`}>Проверяется в корзине магазина…</p>
          </div>
          <div className={styles.progressTrack} aria-hidden="true">
            <div className={styles.progressBar} />
          </div>
          <p className={`text-body-sm ${styles.mutedText}`}>
            Воркер собирает эталонную корзину и применяет промокод без шагов оплаты.
            {check.startedAt ? ` Начато: ${formatAdminDateTime(check.startedAt)}.` : ''}
          </p>
          {check.coalesced && (
            <p className={`text-caption ${styles.cacheHint}`}>Подключено к уже выполняющейся проверке этого кода.</p>
          )}
        </div>
      )}

      {check.status === 'applied' && (
        <div className={styles.statusBody}>
          <div className={styles.liveHeadingRow}>
            <Icon icon={icons.Check} size={20} className={styles.successIcon} />
            <p className={`text-value ${styles.discountValue}`}>{discountLabel ?? 'Скидка подтверждена'}</p>
          </div>
          {check.conditionsNote && <p className={`text-body-sm ${styles.statusText}`}>{check.conditionsNote}</p>}
          {(check.cached || check.coalesced) && (
            <p className={`text-caption ${styles.cacheHint}`}>
              {check.cached
                ? 'Результат получен из свежего кеша проверки (отметьте «Игнорировать кеш» для нового прогона).'
                : 'Результат получен из параллельной проверки с теми же параметрами.'}
            </p>
          )}
        </div>
      )}

      {check.status === 'rejected' && (
        <div className={styles.statusBody}>
          <div className={styles.liveHeadingRow}>
            <Icon icon={icons.CircleX} size={20} className={styles.dangerIcon} />
            <p className={`text-title ${styles.statusHeading}`}>{formatFarmRejectReason(check.rejectReason)}</p>
          </div>
          {check.rawReason && (
            <div className={styles.rawReasonBox}>
              <span className={`text-caption ${styles.rawReasonLabel}`}>Ответ магазина</span>
              <p className={`text-body-sm ${styles.rawReasonText}`}>{check.rawReason}</p>
            </div>
          )}
          {check.conditionsNote && <p className={`text-body-sm ${styles.statusText}`}>{check.conditionsNote}</p>}
          {(check.cached || check.coalesced) && (
            <p className={`text-caption ${styles.cacheHint}`}>
              {check.cached
                ? 'Результат получен из свежего кеша проверки.'
                : 'Результат получен из параллельной проверки.'}
            </p>
          )}
        </div>
      )}

      {check.status === 'inconclusive' && (
        <div className={styles.statusBody}>
          <div className={styles.liveHeadingRow}>
            <Icon icon={icons.CircleHelp} size={20} className={styles.statusIcon} />
            <p className={`text-title ${styles.statusHeading}`}>
              {formatFarmInconclusiveReason(check.inconclusiveReason)}
            </p>
          </div>
          {check.rawReason && check.rawReason !== check.inconclusiveReason && (
            <div className={styles.rawReasonBox}>
              <span className={`text-caption ${styles.rawReasonLabel}`}>Техническая деталь</span>
              <p className={`text-body-sm ${styles.rawReasonText}`}>{check.rawReason}</p>
            </div>
          )}
          <GotchaNote tone="neutral" icon={icons.Info} showTitle={false}>
            Прошлый успешный статус и score не изменены
          </GotchaNote>
        </div>
      )}

      <dl className={styles.metaGrid}>
        <div className={styles.metaItem}>
          <dt className={`text-caption ${styles.mutedText}`}>Метод</dt>
          <dd className="text-body-sm">{VERIFICATION_METHOD_LABELS[check.method]}</dd>
        </div>
        <div className={styles.metaItem}>
          <dt className={`text-caption ${styles.mutedText}`}>Slug магазина</dt>
          <dd className={`text-body-sm ${styles.monoInline}`}>{check.merchantSlug}</dd>
        </div>
        {check.farmJobId && (
          <div className={styles.metaItem}>
            <dt className={`text-caption ${styles.mutedText}`}>Job ID</dt>
            <dd className={`text-body-sm ${styles.monoInline}`}>{check.farmJobId}</dd>
          </div>
        )}
        {check.finishedAt && (
          <div className={styles.metaItem}>
            <dt className={`text-caption ${styles.mutedText}`}>Завершено</dt>
            <dd className="text-body-sm">{formatAdminDateTime(check.finishedAt)}</dd>
          </div>
        )}
      </dl>
    </section>
  )
}

function FarmCheckDrawerBody({
  target,
  capabilities,
  capabilitiesLoading,
  capabilitiesError,
  check,
  startPending,
  cancelPending,
  serverError,
  onClose,
  onStart,
  onCancel,
}: {
  target: FarmCheckTarget
  capabilities?: AdminVerificationCapabilities | null
  capabilitiesLoading: boolean
  capabilitiesError?: string | null
  check?: AdminFarmCheck | null
  startPending: boolean
  cancelPending: boolean
  serverError?: string | null
  onClose: () => void
  onStart: (offerId: string, payload: StartAdminFarmCheckRequestDto) => void
  onCancel: (checkId: string) => void
}) {
  const availability = describeMerchantFarmAvailability({
    capabilities,
    loading: capabilitiesLoading,
    error: capabilitiesError,
    merchantSlug: target.merchantSlug,
    merchantName: target.merchantName,
  })

  const [draft, setDraft] = useState<FarmCheckDraft>(() =>
    createFarmCheckDraft({
      platform: target.platform,
      customerType: target.customerType,
      region: availability.capability?.regions[0] ?? FARM_DEFAULT_REGION,
    }),
  )
  const [errors, setErrors] = useState<FarmCheckErrors>({})

  const activeCheck = check && isFarmCheckActive(check.status)
  const verificationDisabled = target.verificationEnabled === false
  const farmDisabled = !capabilitiesLoading && !capabilitiesError && capabilities?.enabled === false
  const inputsDisabled = startPending
  const submitDisabled = startPending || Boolean(activeCheck) || verificationDisabled || farmDisabled
  const closeDisabled = startPending || cancelPending

  const update = <Key extends keyof FarmCheckDraft>(key: Key, value: FarmCheckDraft[Key]) => {
    setDraft((prev) => ({ ...prev, [key]: value }))
    if (key in errors) {
      setErrors((prev) => ({ ...prev, [key]: undefined }))
    }
  }

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault()
    if (submitDisabled) return
    const validation = validateFarmCheckDraft(draft)
    setErrors(validation)
    if (hasFarmCheckErrors(validation)) return
    onStart(target.id, buildStartFarmCheckRequest(draft))
  }

  const regionPresets = availability.capability?.regions ?? []

  return (
    <form className={styles.form} onSubmit={handleSubmit} noValidate>
      <div className={styles.header}>
        <div className={styles.headerTitle}>
          <span className={`text-caption ${styles.overline}`}>
            Проверка на ферме{target.merchantName ? ` · ${target.merchantName}` : ''}
          </span>
          <h2 className="text-h2">{target.code}</h2>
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
          disabled={closeDisabled}
          onClick={onClose}
        />
      </div>

      <div className={styles.scrollBody}>
        <div className={styles.capabilityCard}>
          <div className={styles.capabilityRow}>
            <Tag tone={availability.tone}>{availability.badgeLabel}</Tag>
            {target.merchantSlug && (
              <span className={`text-caption ${styles.monoInline}`}>slug: {target.merchantSlug}</span>
            )}
          </div>
          {availability.detail && <p className={`text-body-sm ${styles.mutedText}`}>{availability.detail}</p>}
        </div>

        {verificationDisabled && (
          <GotchaNote tone="warning" title="Проверка отключена для магазина" icon={icons.TriangleAlert}>
            Для этого магазина активен kill-switch («Проверка временно недоступна»). Запуск новых проверок заблокирован.
          </GotchaNote>
        )}

        {check && <LiveFarmCheckPanel check={check} cancelPending={cancelPending} onCancel={onCancel} />}

        {serverError && (
          <p className={`text-body-sm ${styles.serverError}`} role="alert">
            {serverError}
          </p>
        )}

        <fieldset className={styles.group} disabled={inputsDisabled}>
          <legend className="text-title">Параметры запуска</legend>

          <div className={styles.fieldStack}>
            <span className="text-body-sm-strong">Платформа</span>
            <div className={styles.chipRow} role="group" aria-label="Платформа проверки на ферме">
              {PLATFORM_OPTIONS.map((opt) => (
                <FilterChip
                  key={opt.value}
                  selected={draft.platform === opt.value}
                  disabled={inputsDisabled}
                  onClick={() => update('platform', opt.value)}
                >
                  {opt.label}
                </FilterChip>
              ))}
            </div>
          </div>

          <div className={styles.fieldStack}>
            <span className="text-body-sm-strong">Тип покупателя</span>
            <div className={styles.chipRow} role="group" aria-label="Тип покупателя для проверки на ферме">
              {CUSTOMER_OPTIONS.map((opt) => (
                <FilterChip
                  key={opt.value}
                  selected={draft.customerType === opt.value}
                  disabled={inputsDisabled}
                  onClick={() => update('customerType', opt.value)}
                >
                  {opt.label}
                </FilterChip>
              ))}
            </div>
          </div>

          <div className={styles.fieldStack}>
            <TextField
              label="Регион (необязательно)"
              name="farm-check-region"
              value={draft.region}
              onValueChange={(value) => update('region', value)}
              placeholder={FARM_DEFAULT_REGION}
              helper={`По умолчанию ${FARM_DEFAULT_REGION} (код региона без пробелов, до 32 символов).`}
              maxLength={32}
              error={errors.region}
            />

            {regionPresets.length > 0 && (
              <div className={styles.chipRow} role="group" aria-label="Доступные регионы магазина">
                {regionPresets.map((region) => (
                  <FilterChip
                    key={region}
                    selected={draft.region.trim() === region}
                    disabled={inputsDisabled}
                    onClick={() => update('region', region)}
                  >
                    {region}
                  </FilterChip>
                ))}
              </div>
            )}
          </div>

          <Checkbox
            label="Игнорировать кеш (перепроверить)"
            name="farm-check-force-refresh"
            checked={draft.forceRefresh}
            disabled={inputsDisabled}
            onCheckedChange={(checked) => update('forceRefresh', checked === true)}
          />
        </fieldset>
      </div>

      <div className={styles.footer}>
        <Button type="button" variant="secondary" disabled={closeDisabled} onClick={onClose}>
          Закрыть
        </Button>
        <Button type="submit" variant="primary" icon={icons.Zap} loading={startPending} disabled={submitDisabled}>
          {activeCheck ? 'Проверка выполняется…' : check ? 'Запустить повторно' : 'Запустить проверку на ферме'}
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
  startPending = false,
  cancelPending = false,
  serverError,
  onStart,
  onCancel,
}: FarmCheckDrawerProps) {
  return (
    <Drawer
      open={open && target !== null}
      onOpenChange={(next) => {
        if (!startPending && !cancelPending) onOpenChange(next)
      }}
      side="end"
      size="md"
      label={target ? `Проверка на ферме ${target.code}` : 'Проверка промокода на ферме'}
    >
      {target && (
        <FarmCheckDrawerBody
          key={target.id}
          target={target}
          capabilities={capabilities}
          capabilitiesLoading={capabilitiesLoading}
          capabilitiesError={capabilitiesError}
          check={check}
          startPending={startPending}
          cancelPending={cancelPending}
          serverError={serverError}
          onClose={() => onOpenChange(false)}
          onStart={onStart}
          onCancel={onCancel}
        />
      )}
    </Drawer>
  )
}
