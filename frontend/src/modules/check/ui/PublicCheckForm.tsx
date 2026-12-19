import { Link } from '@tanstack/react-router'
import { useRef, useState, type FormEvent, type KeyboardEvent } from 'react'

import { Button } from '@/common/ui/Button/index.ts'
import { EmptyState } from '@/common/ui/EmptyState/index.ts'
import { FilterChip } from '@/common/ui/FilterChip/index.ts'
import { GotchaNote } from '@/common/ui/GotchaNote/index.ts'
import { Icon, icons } from '@/common/ui/Icon/index.ts'
import { Skeleton } from '@/common/ui/Skeleton/index.ts'
import { Tag } from '@/common/ui/Tag/index.ts'
import { TextField } from '@/common/ui/TextField/index.ts'
import { MerchantAvatar } from '@/modules/merchant/index.ts'

import type { CreatePublicCheckRequestDto } from '../api/check.dto.ts'
import {
  PUBLIC_CHECK_CUSTOMER_TYPE_LABELS,
  PUBLIC_CHECK_DEFAULT_REGION,
  PUBLIC_CHECK_PLATFORM_LABELS,
  buildCreatePublicCheckRequest,
  createPublicCheckDraft,
  getAvailableCustomerTypes,
  getAvailablePlatforms,
  hasPublicCheckErrors,
  isMerchantCheckable,
  reconcileDraftForMerchant,
  resolveEffectiveCheckDraft,
  validatePublicCheckDraft,
  type PublicCheckDraft,
  type PublicCheckErrorInfo,
  type PublicCheckFormErrors,
  type PublicCheckMerchant,
  type PublicCheckMerchants,
} from '../model/check.ts'
import styles from './PublicCheckForm.module.css'

export interface PublicCheckFormProps {
  merchantsData?: PublicCheckMerchants | null
  loading?: boolean
  loadError?: string | null
  onRetryLoad?: () => void
  initialMerchant?: string
  initialCode?: string
  pending?: boolean
  offline?: boolean
  submitError?: PublicCheckErrorInfo | null
  retrySecondsRemaining?: number
  onSubmit: (payload: CreatePublicCheckRequestDto) => void
  onClearError?: () => void
}

function formatMerchantPlatformsSummary(merchant: PublicCheckMerchant): string {
  if (merchant.platforms.length === 0) return PUBLIC_CHECK_PLATFORM_LABELS.web
  return merchant.platforms.map((platform) => PUBLIC_CHECK_PLATFORM_LABELS[platform]).join(' · ')
}

function PublicCheckFormSkeleton() {
  return (
    <div
      role="status"
      className={styles.skeletonWrap}
      aria-busy="true"
      aria-label="Загрузка доступных магазинов для проверки"
    >
      <div className={styles.skeletonGrid}>
        <Skeleton height={64} />
        <Skeleton height={64} />
      </div>
      <Skeleton height={52} />
      <Skeleton height={36} width={260} />
      <Skeleton height={48} width={200} />
    </div>
  )
}

export function PublicCheckForm({
  merchantsData,
  loading = false,
  loadError = null,
  onRetryLoad,
  initialMerchant,
  initialCode,
  pending = false,
  offline = false,
  submitError = null,
  retrySecondsRemaining = 0,
  onSubmit,
  onClearError,
}: PublicCheckFormProps) {
  const merchants = merchantsData?.items ?? []
  const [draft, setDraft] = useState<PublicCheckDraft>(() =>
    createPublicCheckDraft(merchants, { initialMerchant, initialCode }),
  )
  const [errors, setErrors] = useState<PublicCheckFormErrors>({})
  const [submittedOnce, setSubmittedOnce] = useState(false)
  const merchantButtonRefs = useRef<Map<string, HTMLButtonElement>>(new Map())

  if (loading) {
    return <PublicCheckFormSkeleton />
  }

  if (loadError) {
    return (
      <EmptyState
        illustration="plug"
        title="Не удалось загрузить магазины"
        description={loadError}
        actions={
          <>
            {onRetryLoad && (
              <Button type="button" variant="primary" icon={icons.RotateCcw} onClick={onRetryLoad}>
                Повторить
              </Button>
            )}
            <Button variant="secondary" render={<Link to="/catalog" />}>
              Перейти в каталог
            </Button>
          </>
        }
      />
    )
  }

  const farmEnabled = merchantsData?.enabled === true
  const checkableMerchants = merchants.filter(isMerchantCheckable)

  if (!farmEnabled || merchants.length === 0) {
    return (
      <EmptyState
        illustration="plug"
        title="Проверка временно недоступна"
        description="Автоматическая проверка промокодов в корзине сейчас отключена или ещё не настроена. Вы можете найти проверенные коды в каталоге или отправить свой код на модерацию."
        actions={
          <>
            <Button variant="primary" render={<Link to="/catalog" />}>
              Перейти в каталог
            </Button>
            <Button variant="secondary" render={<Link to="/submit" />}>
              Прислать код в каталог
            </Button>
          </>
        }
      />
    )
  }

  const effectiveDraft = resolveEffectiveCheckDraft(draft, merchants, initialMerchant)
  const selectedMerchant = merchants.find((m) => m.id === effectiveDraft.merchantId) ?? null
  const availablePlatforms = getAvailablePlatforms(selectedMerchant)
  const availableCustomerTypes = getAvailableCustomerTypes(selectedMerchant)

  const allMerchantsUnavailable = checkableMerchants.length === 0
  const isRateLimitCooldown = submitError?.kind === 'rate-limit' && retrySecondsRemaining > 0
  const regionPresets = selectedMerchant?.regions ?? []
  const tabbableMerchantId = effectiveDraft.merchantId || checkableMerchants[0]?.id || ''

  const updateDraft = (
    updater: (prev: PublicCheckDraft) => PublicCheckDraft,
    clearField?: keyof PublicCheckFormErrors,
  ) => {
    const next = updater(effectiveDraft)
    setDraft(next)
    if (submitError) {
      onClearError?.()
    }
    if (submittedOnce) {
      setErrors(validatePublicCheckDraft(next, merchants))
    } else if (clearField && errors[clearField]) {
      setErrors((prev) => ({ ...prev, [clearField]: undefined }))
    }
  }

  const handleMerchantSelect = (merchant: PublicCheckMerchant) => {
    if (!isMerchantCheckable(merchant) || pending) return
    updateDraft((prev) => reconcileDraftForMerchant(prev, merchant), 'merchantId')
  }

  const handleMerchantKeyDown = (event: KeyboardEvent<HTMLButtonElement>, merchantId: string) => {
    if (pending || checkableMerchants.length <= 1) return
    const currentIndex = checkableMerchants.findIndex((item) => item.id === merchantId)
    if (currentIndex < 0) return

    let nextIndex: number | null = null
    if (event.key === 'ArrowRight' || event.key === 'ArrowDown') {
      nextIndex = (currentIndex + 1) % checkableMerchants.length
    } else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') {
      nextIndex = (currentIndex - 1 + checkableMerchants.length) % checkableMerchants.length
    } else if (event.key === 'Home') {
      nextIndex = 0
    } else if (event.key === 'End') {
      nextIndex = checkableMerchants.length - 1
    }

    if (nextIndex === null) return
    event.preventDefault()
    const nextMerchant = checkableMerchants[nextIndex]!
    handleMerchantSelect(nextMerchant)
    merchantButtonRefs.current.get(nextMerchant.id)?.focus()
  }

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault()
    if (pending || allMerchantsUnavailable || isRateLimitCooldown || offline) return
    setSubmittedOnce(true)
    const validation = validatePublicCheckDraft(effectiveDraft, merchants)
    setErrors(validation)
    if (hasPublicCheckErrors(validation)) return
    onSubmit(buildCreatePublicCheckRequest(effectiveDraft))
  }

  const canSubmit = !pending && !allMerchantsUnavailable && !isRateLimitCooldown && !offline

  return (
    <form className={styles.form} onSubmit={handleSubmit} noValidate>
      <fieldset className={styles.fieldset} disabled={pending}>
        <legend className={`${styles.legend} text-body-sm-strong`}>Магазин с доступной проверкой</legend>
        <p className={`${styles.fieldsetHint} text-caption`}>
          Список формируется из магазинов, подключённых к автоматической проверке корзины
        </p>

        <div className={styles.merchantGrid} role="radiogroup" aria-label="Выбор магазина для проверки">
          {merchants.map((merchant) => {
            const checkable = isMerchantCheckable(merchant)
            const selected = checkable && effectiveDraft.merchantId === merchant.id
            const nameId = `check-merchant-name-${merchant.id}`
            const metaId = `check-merchant-meta-${merchant.id}`
            return (
              <button
                key={merchant.id}
                ref={(node) => {
                  if (node) {
                    merchantButtonRefs.current.set(merchant.id, node)
                  } else {
                    merchantButtonRefs.current.delete(merchant.id)
                  }
                }}
                type="button"
                role="radio"
                tabIndex={checkable ? (merchant.id === tabbableMerchantId ? 0 : -1) : -1}
                aria-checked={selected}
                aria-labelledby={nameId}
                aria-describedby={metaId}
                disabled={!checkable || pending}
                data-selected={selected ? 'true' : undefined}
                data-unavailable={!checkable ? 'true' : undefined}
                className={styles.merchantCard}
                onClick={() => handleMerchantSelect(merchant)}
                onKeyDown={(event) => handleMerchantKeyDown(event, merchant.id)}
              >
                <MerchantAvatar name={merchant.name} logoUrl={merchant.logoUrl} size={32} />
                <span className={styles.merchantBody}>
                  <span id={nameId} className={`${styles.merchantName} text-body-sm-strong`}>
                    {merchant.name}
                  </span>
                  {checkable ? (
                    <span id={metaId} className={`${styles.merchantMeta} text-caption`}>
                      {formatMerchantPlatformsSummary(merchant)}
                    </span>
                  ) : (
                    <span id={metaId} className={styles.unavailableTagWrap}>
                      <Tag tone="warning">Проверка временно недоступна</Tag>
                    </span>
                  )}
                </span>
                {selected && (
                  <span className={styles.selectedMark} aria-hidden="true">
                    <Icon icon={icons.Check} size={16} />
                  </span>
                )}
              </button>
            )
          })}
        </div>

        {errors.merchantId && (
          <p className={`${styles.error} text-caption`} role="alert">
            {errors.merchantId}
          </p>
        )}
      </fieldset>

      {allMerchantsUnavailable && (
        <GotchaNote
          tone="warning"
          title="Проверка временно недоступна"
          icon={icons.TriangleAlert}
          className={styles.unavailableNotice}
        >
          Сейчас у всех подключённых магазинов проверка на паузе. Попробуйте позже, загляните в{' '}
          <Link className={styles.unavailableLink} to="/catalog">
            каталог
          </Link>{' '}
          или{' '}
          <Link className={styles.unavailableLink} to="/submit">
            пришлите код
          </Link>{' '}
          на модерацию.
        </GotchaNote>
      )}

      <TextField
        label="Промокод"
        name="check-code"
        kind="code"
        placeholder="LAVKA300"
        maxLength={64}
        required
        disabled={pending || allMerchantsUnavailable}
        value={effectiveDraft.code}
        onValueChange={(value) => updateDraft((prev) => ({ ...prev, code: value }), 'code')}
        helper="От 2 до 64 символов: латинские буквы, цифры, дефис или подчёркивание"
        error={errors.code}
      />

      <fieldset className={styles.fieldset} disabled={pending || allMerchantsUnavailable}>
        <legend className={`${styles.legend} text-body-sm-strong`}>Где применять</legend>
        <div className={styles.chipRow} role="group" aria-label="Платформа проверки">
          {availablePlatforms.map((platform) => (
            <FilterChip
              key={platform}
              selected={effectiveDraft.platform === platform}
              disabled={pending || allMerchantsUnavailable}
              onClick={() => updateDraft((prev) => ({ ...prev, platform }))}
            >
              {PUBLIC_CHECK_PLATFORM_LABELS[platform]}
            </FilterChip>
          ))}
        </div>
      </fieldset>

      <fieldset className={styles.fieldset} disabled={pending || allMerchantsUnavailable}>
        <legend className={`${styles.legend} text-body-sm-strong`}>Для кого код</legend>
        <div className={styles.chipRow} role="group" aria-label="Тип покупателя">
          {availableCustomerTypes.map((customerType) => (
            <FilterChip
              key={customerType}
              selected={effectiveDraft.customerType === customerType}
              disabled={pending || allMerchantsUnavailable}
              onClick={() => updateDraft((prev) => ({ ...prev, customerType }))}
            >
              {PUBLIC_CHECK_CUSTOMER_TYPE_LABELS[customerType]}
            </FilterChip>
          ))}
        </div>
      </fieldset>

      <div className={styles.regionBlock}>
        <TextField
          label="Регион (необязательно)"
          name="check-region"
          placeholder={PUBLIC_CHECK_DEFAULT_REGION}
          maxLength={32}
          disabled={pending || allMerchantsUnavailable}
          value={effectiveDraft.region}
          onValueChange={(value) => updateDraft((prev) => ({ ...prev, region: value }), 'region')}
          helper={`По умолчанию ${PUBLIC_CHECK_DEFAULT_REGION}. Код региона без пробелов, до 32 символов.`}
          error={errors.region}
        />

        {regionPresets.length > 0 && (
          <div className={styles.chipRow} role="group" aria-label="Доступные регионы магазина">
            {regionPresets.map((region) => (
              <FilterChip
                key={region}
                selected={effectiveDraft.region.trim() === region}
                disabled={pending || allMerchantsUnavailable}
                onClick={() => updateDraft((prev) => ({ ...prev, region }), 'region')}
              >
                {region}
              </FilterChip>
            ))}
          </div>
        )}
      </div>

      {submitError && (
        <div
          className={styles.alertBox}
          data-tone={
            submitError.kind === 'personal-code' ||
            submitError.kind === 'rate-limit' ||
            submitError.kind === 'unavailable'
              ? 'warning'
              : 'danger'
          }
          role="alert"
        >
          <Icon
            icon={submitError.kind === 'personal-code' ? icons.ShieldAlert : icons.TriangleAlert}
            size={20}
            className={styles.alertIcon}
          />
          <div className={styles.alertBody}>
            {submitError.kind === 'personal-code' && (
              <p className="text-body-sm-strong">Персональный или одноразовый код</p>
            )}
            <p className="text-body-sm">{submitError.message}</p>
            {submitError.kind === 'personal-code' && (
              <p className={`${styles.alertHint} text-caption`}>
                Мы не проверяем и не публикуем личные коды, чтобы они не сгорели в тестовой корзине.
              </p>
            )}
          </div>
        </div>
      )}

      <div className={styles.submitRow}>
        <Button type="submit" variant="primary" size="lg" icon={icons.Zap} loading={pending} disabled={!canSubmit}>
          {pending ? 'Отправляем на проверку…' : 'Проверить код'}
        </Button>
      </div>
    </form>
  )
}
