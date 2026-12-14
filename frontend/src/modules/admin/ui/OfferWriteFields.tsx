import { useId } from 'react'

import type { V1CustomerType, V1Platform } from '@/common/catalog-v1.ts'
import { Button } from '@/common/ui/Button/index.ts'
import { Checkbox } from '@/common/ui/Checkbox/index.ts'
import { FilterChip } from '@/common/ui/FilterChip/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { SegmentedControl } from '@/common/ui/SegmentedControl/index.ts'
import { TextField } from '@/common/ui/TextField/index.ts'

import type {
  AdminClockStart,
  AdminOfferAudience,
  AdminOfferAvailabilityStatus,
  AdminOfferPublicationStatus,
  AdminOfferRequirement,
  AdminOfferSourceKind,
  AdminOfferType,
  OfferBenefitKindInput,
} from '../api/admin.dto.ts'
import {
  ADMIN_KNOWN_CATEGORIES,
  OFFER_AUDIENCE_LABELS,
  OFFER_AVAILABILITY_LABELS,
  OFFER_REQUIREMENT_LABELS,
  OFFER_SOURCE_KIND_LABELS,
  OFFER_TYPE_LABELS,
  PUBLICATION_STATUS_LABELS,
  isFreeOfferType,
  type StaffMerchant,
} from '../model/admin.ts'
import type { OfferWriteDraft, OfferWriteErrors } from '../model/offer-write.ts'
import styles from './OfferWriteFields.module.css'

export interface OfferWriteFieldsProps {
  mode: 'publish-submission' | 'create-offer'
  draft: OfferWriteDraft
  errors: OfferWriteErrors
  merchants: readonly StaffMerchant[]
  pending?: boolean
  createMerchantLabel?: string
  onOpenCreateMerchant?: () => void
  onUpdate: <Key extends keyof OfferWriteDraft>(key: Key, value: OfferWriteDraft[Key]) => void
}

const OFFER_TYPES: readonly AdminOfferType[] = [
  'promo_code',
  'sale',
  'cashback',
  'free_credit',
  'free_tier',
  'trial',
  'student',
  'startup',
]

const PUBLICATION_OPTIONS: readonly { value: AdminOfferPublicationStatus; label: string }[] = [
  { value: 'published', label: PUBLICATION_STATUS_LABELS.published },
  { value: 'check_only', label: PUBLICATION_STATUS_LABELS.check_only },
  { value: 'pending', label: PUBLICATION_STATUS_LABELS.pending },
]

const BENEFIT_KIND_OPTIONS: readonly { value: OfferBenefitKindInput; label: string }[] = [
  { value: 'percent', label: 'Процент' },
  { value: 'fixed', label: 'Сумма' },
  { value: 'free_shipping', label: 'Доставка' },
  { value: 'credit', label: 'Грант / счёт' },
  { value: 'quota', label: 'Квота' },
]

const CUSTOMER_OPTIONS: readonly { value: V1CustomerType; label: string }[] = [
  { value: 'unknown', label: 'Не указано' },
  { value: 'all', label: 'Все' },
  { value: 'new', label: 'Новые' },
  { value: 'existing', label: 'Постоянные' },
]

const PLATFORM_OPTIONS: readonly { value: V1Platform; label: string }[] = [
  { value: 'unknown', label: 'Не указано' },
  { value: 'both', label: 'Везде' },
  { value: 'web', label: 'Сайт' },
  { value: 'app', label: 'Приложение' },
]

const STACKABLE_OPTIONS: readonly { value: OfferWriteDraft['stackableMode']; label: string }[] = [
  { value: 'unset', label: 'Не указано' },
  { value: 'none', label: 'Не суммируется' },
  { value: 'list', label: 'Суммируется с…' },
]

const REQUIREMENT_KEYS: readonly AdminOfferRequirement[] = [
  'card',
  'foreign_card',
  'phone',
  'kyc',
  'corporate_domain',
  'student_status',
]

const AUDIENCE_KEYS: readonly AdminOfferAudience[] = ['individual', 'student', 'business']

const AVAILABILITY_KEYS: readonly (AdminOfferAvailabilityStatus | '')[] = ['', 'yes', 'partial', 'no']

const CLOCK_START_KEYS: readonly { value: AdminClockStart | ''; label: string }[] = [
  { value: '', label: 'Не задано' },
  { value: 'registration', label: 'С регистрации' },
  { value: 'activation', label: 'С активации' },
]

const SOURCE_KIND_KEYS: readonly AdminOfferSourceKind[] = [
  'official_page',
  'partner_api',
  'partner_channel',
  'user_submission',
  'user_forward',
]

export function OfferWriteFields({
  mode,
  draft,
  errors,
  merchants,
  pending = false,
  createMerchantLabel = 'Создать магазин',
  onOpenCreateMerchant,
  onUpdate,
}: OfferWriteFieldsProps) {
  const merchantSelectId = useId()
  const merchantErrorId = useId()

  const toggleRequirement = (req: AdminOfferRequirement) => {
    const exists = draft.requirements.includes(req)
    onUpdate('requirements', exists ? draft.requirements.filter((item) => item !== req) : [...draft.requirements, req])
  }

  const toggleAudience = (aud: AdminOfferAudience) => {
    const exists = draft.audience.includes(aud)
    onUpdate('audience', exists ? draft.audience.filter((item) => item !== aud) : [...draft.audience, aud])
  }

  const addHowToGetStep = () => {
    const nextIdx = draft.howToGet.length + 1
    onUpdate('howToGet', [...draft.howToGet, { id: `step-${Date.now()}-${nextIdx}`, title: '', description: '' }])
  }

  const updateHowToGetStep = (id: string, field: 'title' | 'description', value: string) => {
    onUpdate(
      'howToGet',
      draft.howToGet.map((step) => (step.id === id ? { ...step, [field]: value } : step)),
    )
  }

  const removeHowToGetStep = (id: string) => {
    onUpdate(
      'howToGet',
      draft.howToGet.filter((step) => step.id !== id),
    )
  }

  const showCurrencyField =
    draft.benefitKind === 'fixed' || draft.benefitKind === 'credit' || draft.benefitKind === 'quota'

  return (
    <div className={styles.sections}>
      <fieldset className={styles.group} disabled={pending}>
        <legend className="text-title">Магазин и тип оффера</legend>

        <div className={styles.selectField}>
          <div className={styles.selectLabelRow}>
            <label htmlFor={merchantSelectId} className={`text-body-sm-strong ${styles.selectLabel}`}>
              Магазин в каталоге *
            </label>
            {onOpenCreateMerchant && (
              <Button type="button" variant="secondary" size="sm" icon={icons.Plus} onClick={onOpenCreateMerchant}>
                {createMerchantLabel}
              </Button>
            )}
          </div>
          <select
            id={merchantSelectId}
            name="offer-merchant-id"
            className={styles.selectControl}
            value={draft.merchantId}
            aria-invalid={errors.merchantId ? 'true' : undefined}
            aria-describedby={errors.merchantId ? merchantErrorId : undefined}
            onChange={(event) => onUpdate('merchantId', event.target.value)}
          >
            <option value="">— Выберите магазин —</option>
            {merchants.map((merchant) => (
              <option key={merchant.id} value={merchant.id}>
                {merchant.name}
              </option>
            ))}
          </select>
          {errors.merchantId && (
            <p id={merchantErrorId} className={`text-caption ${styles.selectError}`} role="alert">
              {errors.merchantId}
            </p>
          )}
        </div>

        {mode === 'create-offer' && (
          <div className={styles.fieldStack}>
            <span className="text-body-sm-strong">Статус публикации</span>
            <SegmentedControl
              label="Статус публикации оффера"
              value={draft.publicationStatus}
              options={PUBLICATION_OPTIONS}
              onChange={(value) => {
                const nextStatus = value as AdminOfferPublicationStatus
                onUpdate('publicationStatus', nextStatus)
                if (nextStatus === 'published') {
                  onUpdate('isPersonal', false)
                  onUpdate('isOneTime', false)
                }
              }}
            />
          </div>
        )}

        <div className={styles.fieldStack}>
          <span className="text-body-sm-strong">Тип оффера</span>
          <div className={styles.chipRow} role="group" aria-label="Тип оффера">
            {OFFER_TYPES.map((type) => (
              <FilterChip
                key={type}
                selected={draft.offerType === type}
                disabled={pending}
                onClick={() => {
                  onUpdate('offerType', type)
                  if (isFreeOfferType(type) && !draft.category.startsWith('free')) {
                    onUpdate('category', type === 'student' ? 'free/students' : 'free')
                  }
                }}
              >
                {OFFER_TYPE_LABELS[type]}
              </FilterChip>
            ))}
          </div>
        </div>

        <div className={styles.twoCol}>
          <TextField
            label={draft.offerType === 'promo_code' ? 'Промокод' : 'Промокод (если есть)'}
            name="offer-code"
            kind="code"
            value={draft.code}
            onValueChange={(value) => onUpdate('code', value)}
            placeholder={draft.offerType === 'promo_code' ? 'SAMOKAT300' : 'Без кода'}
            maxLength={64}
            error={errors.code}
            required={draft.offerType === 'promo_code'}
          />
          <TextField
            label="Категория (slug)"
            name="offer-category"
            value={draft.category}
            onValueChange={(value) => onUpdate('category', value)}
            placeholder="food или free/cloud"
            maxLength={64}
            error={errors.category}
            required
          />
        </div>

        <div className={styles.chipRow} role="group" aria-label="Популярные категории">
          {ADMIN_KNOWN_CATEGORIES.map((cat) => (
            <FilterChip
              key={cat.slug}
              selected={draft.category.trim() === cat.slug}
              disabled={pending}
              onClick={() => onUpdate('category', cat.slug)}
            >
              {cat.title}
            </FilterChip>
          ))}
        </div>

        {mode === 'create-offer' && draft.publicationStatus !== 'published' && (
          <div className={styles.subBox}>
            <p className={`text-caption ${styles.helperText}`}>
              Флаги ниже доступны только для неопубликованных записей (<code>check_only</code> / <code>pending</code>).
              В открытый каталог персональные и одноразовые коды не публикуются.
            </p>
            <Checkbox
              label="Персональный код (is_personal)"
              name="offer-is-personal"
              checked={draft.isPersonal}
              onCheckedChange={(checked) => onUpdate('isPersonal', checked === true)}
            />
            <Checkbox
              label="Одноразовый код (is_one_time)"
              name="offer-is-one-time"
              checked={draft.isOneTime}
              onCheckedChange={(checked) => onUpdate('isOneTime', checked === true)}
            />
          </div>
        )}

        {errors.personalPolicy && (
          <p className={`text-body-sm ${styles.errorBanner}`} role="alert">
            {errors.personalPolicy}
          </p>
        )}
      </fieldset>

      <fieldset className={styles.group} disabled={pending}>
        <legend className="text-title">Выгода (Benefit)</legend>

        <div className={styles.chipRow} role="group" aria-label="Вид выгоды">
          {BENEFIT_KIND_OPTIONS.map((opt) => (
            <FilterChip
              key={opt.value}
              selected={draft.benefitKind === opt.value}
              disabled={pending}
              onClick={() => {
                onUpdate('benefitKind', opt.value)
                if ((opt.value === 'fixed' || opt.value === 'credit') && draft.benefitCurrency.trim() === '') {
                  onUpdate('benefitCurrency', 'RUB')
                }
              }}
            >
              {opt.label}
            </FilterChip>
          ))}
        </div>

        {draft.benefitKind !== 'free_shipping' && (
          <div className={styles.twoCol}>
            <TextField
              label={draft.benefitKind === 'percent' ? 'Процент скидки' : 'Числовое значение'}
              name="offer-benefit-value"
              value={draft.benefitValue}
              onValueChange={(value) => onUpdate('benefitValue', value)}
              inputMode="decimal"
              placeholder={draft.benefitKind === 'percent' ? '15' : '400'}
              error={errors.benefitValue}
              required={
                draft.benefitKind === 'percent' || draft.benefitKind === 'credit' || draft.offerType === 'promo_code'
              }
            />
            {showCurrencyField && (
              <TextField
                label="Валюта (ISO)"
                name="offer-benefit-currency"
                kind="code"
                value={draft.benefitCurrency}
                onValueChange={(value) => onUpdate('benefitCurrency', value)}
                placeholder="RUB"
                maxLength={3}
                error={errors.benefitCurrency}
                required={draft.benefitKind === 'fixed' || draft.benefitKind === 'credit'}
              />
            )}
          </div>
        )}

        <div className={styles.twoCol}>
          <TextField
            label="Длительность выгоды (дней)"
            name="offer-benefit-duration"
            value={draft.benefitDurationDays}
            onValueChange={(value) => onUpdate('benefitDurationDays', value)}
            inputMode="numeric"
            placeholder="Например, 30 или 60"
            error={errors.benefitDurationDays}
          />
          <TextField
            label="Подпись выгоды (label)"
            name="offer-benefit-label"
            value={draft.benefitLabel}
            onValueChange={(value) => onUpdate('benefitLabel', value)}
            placeholder="Например, 4 000 ₽ на 60 дней"
            maxLength={120}
            error={errors.benefitLabel}
          />
        </div>
      </fieldset>

      <fieldset className={styles.group} disabled={pending}>
        <legend className="text-title">Условия применения</legend>

        <div className={styles.fieldStack}>
          <span className="text-body-sm-strong">Для каких клиентов</span>
          <div className={styles.chipRow} role="group" aria-label="Тип покупателя">
            {CUSTOMER_OPTIONS.map((opt) => (
              <FilterChip
                key={opt.value}
                selected={draft.customerType === opt.value}
                disabled={pending}
                onClick={() => onUpdate('customerType', opt.value)}
              >
                {opt.label}
              </FilterChip>
            ))}
          </div>
        </div>

        <div className={styles.fieldStack}>
          <span className="text-body-sm-strong">Платформа</span>
          <div className={styles.chipRow} role="group" aria-label="Платформа применения">
            {PLATFORM_OPTIONS.map((opt) => (
              <FilterChip
                key={opt.value}
                selected={draft.platform === opt.value}
                disabled={pending}
                onClick={() => onUpdate('platform', opt.value)}
              >
                {opt.label}
              </FilterChip>
            ))}
          </div>
        </div>

        <div className={styles.twoCol}>
          <TextField
            label="Мин. сумма заказа"
            name="offer-min-order-major"
            value={draft.minOrderMajor}
            onValueChange={(value) => onUpdate('minOrderMajor', value)}
            inputMode="decimal"
            placeholder="1500"
            helper="Оставьте пустым вместе с валютой, если порога нет"
            error={errors.minOrderMajor}
          />
          <TextField
            label="Валюта порога"
            name="offer-min-order-currency"
            kind="code"
            value={draft.minOrderCurrency}
            onValueChange={(value) => onUpdate('minOrderCurrency', value)}
            placeholder="RUB"
            maxLength={3}
            error={errors.minOrderCurrency}
          />
        </div>

        <div className={styles.twoCol}>
          <TextField
            label="Действует на товары / разделы (по строке)"
            name="offer-include-products"
            value={draft.includeProductsText}
            onValueChange={(value) => onUpdate('includeProductsText', value)}
            multiline
            rows={2}
            error={errors.includeProductsText}
          />
          <TextField
            label="Исключения (по строке)"
            name="offer-exclude-products"
            value={draft.excludeProductsText}
            onValueChange={(value) => onUpdate('excludeProductsText', value)}
            multiline
            rows={2}
            error={errors.excludeProductsText}
          />
        </div>

        <div className={styles.fieldStack}>
          <span className="text-body-sm-strong">Аудитория</span>
          <div className={styles.chipRow} role="group" aria-label="Аудитория оффера">
            {AUDIENCE_KEYS.map((aud) => (
              <FilterChip
                key={aud}
                selected={draft.audience.includes(aud)}
                disabled={pending}
                onClick={() => toggleAudience(aud)}
              >
                {OFFER_AUDIENCE_LABELS[aud]}
              </FilterChip>
            ))}
          </div>
        </div>

        <div className={styles.fieldStack}>
          <span className="text-body-sm-strong">Требования для получения</span>
          <div className={styles.chipRow} role="group" aria-label="Требования к пользователю">
            {REQUIREMENT_KEYS.map((req) => (
              <FilterChip
                key={req}
                selected={draft.requirements.includes(req)}
                disabled={pending}
                onClick={() => toggleRequirement(req)}
              >
                {OFFER_REQUIREMENT_LABELS[req]}
              </FilterChip>
            ))}
          </div>
        </div>

        <div className={styles.fieldStack}>
          <span className="text-body-sm-strong">Совместимость с другими акциями</span>
          <SegmentedControl
            label="Совместимость с акциями"
            value={draft.stackableMode}
            options={STACKABLE_OPTIONS}
            onChange={(value) => onUpdate('stackableMode', value as OfferWriteDraft['stackableMode'])}
          />
          {draft.stackableMode === 'list' && (
            <TextField
              label="С чем суммируется (по строке)"
              name="offer-stackable-with"
              value={draft.stackableWithText}
              onValueChange={(value) => onUpdate('stackableWithText', value)}
              placeholder={'Баллы лояльности\nКешбэк по СБП'}
              multiline
              rows={2}
              error={errors.stackableWithText}
            />
          )}
        </div>

        <div className={styles.twoCol}>
          <TextField
            label="Регионы действия (через запятую)"
            name="offer-region-allow"
            value={draft.regionAllowText}
            onValueChange={(value) => onUpdate('regionAllowText', value)}
            placeholder="RU, KZ"
            error={errors.regionAllowText}
          />
          <TextField
            label="Исключённые регионы (через запятую)"
            name="offer-region-deny"
            value={draft.regionDenyText}
            onValueChange={(value) => onUpdate('regionDenyText', value)}
            placeholder="US"
            error={errors.regionDenyText}
          />
        </div>
      </fieldset>

      <fieldset className={styles.group} disabled={pending}>
        <legend className="text-title">Сроки и источник</legend>

        <div className={styles.twoCol}>
          <TextField
            label="Действует с"
            name="offer-valid-from"
            type="datetime-local"
            value={draft.validFrom}
            onValueChange={(value) => onUpdate('validFrom', value)}
            error={errors.validFrom}
          />
          <TextField
            label="Действует до"
            name="offer-valid-until"
            type="datetime-local"
            value={draft.validUntil}
            onValueChange={(value) => onUpdate('validUntil', value)}
            error={errors.validUntil}
          />
        </div>

        {mode === 'create-offer' && (
          <div className={styles.fieldStack}>
            <span className="text-body-sm-strong">Тип источника</span>
            <div className={styles.chipRow} role="group" aria-label="Тип источника оффера">
              <FilterChip
                selected={draft.sourceKind === ''}
                disabled={pending}
                onClick={() => onUpdate('sourceKind', '')}
              >
                Не указан
              </FilterChip>
              {SOURCE_KIND_KEYS.map((kind) => (
                <FilterChip
                  key={kind}
                  selected={draft.sourceKind === kind}
                  disabled={pending}
                  onClick={() => onUpdate('sourceKind', kind)}
                >
                  {OFFER_SOURCE_KIND_LABELS[kind]}
                </FilterChip>
              ))}
            </div>
          </div>
        )}

        <div className={styles.twoCol}>
          <TextField
            label="Название источника"
            name="offer-source-name"
            value={draft.sourceName}
            onValueChange={(value) => onUpdate('sourceName', value)}
            placeholder="Официальный Telegram-канал"
            maxLength={200}
            error={errors.sourceName}
          />
          <TextField
            label="URL источника (HTTP/HTTPS)"
            name="offer-source-url"
            type="url"
            value={draft.sourceUrl}
            onValueChange={(value) => onUpdate('sourceUrl', value)}
            placeholder="https://t.me/..."
            maxLength={2048}
            error={errors.sourceUrl}
          />
        </div>

        <TextField
          label="Целевой URL перехода (target_url)"
          name="offer-target-url"
          type="url"
          value={draft.targetUrl}
          onValueChange={(value) => onUpdate('targetUrl', value)}
          placeholder="https://example.ru/promo (по умолчанию сайт магазина)"
          maxLength={2048}
          error={errors.targetUrl}
        />
      </fieldset>

      <fieldset className={styles.group} disabled={pending}>
        <legend className="text-title">Карточка витрины и условия Free-программ</legend>

        <TextField
          label="Заголовок карточки (title)"
          name="offer-title"
          value={draft.title}
          onValueChange={(value) => onUpdate('title', value)}
          placeholder="Генерируется автоматически, если оставить пустым"
          maxLength={300}
          error={errors.title}
        />

        <div className={styles.twoCol}>
          <TextField
            label="Краткое описание"
            name="offer-description-short"
            value={draft.descriptionShort}
            onValueChange={(value) => onUpdate('descriptionShort', value)}
            multiline
            rows={2}
            maxLength={1000}
            error={errors.descriptionShort}
          />
          <TextField
            label="Механика применения"
            name="offer-mechanic-text"
            value={draft.mechanicText}
            onValueChange={(value) => onUpdate('mechanicText', value)}
            multiline
            rows={2}
            maxLength={1000}
            error={errors.mechanicText}
          />
        </div>

        <div className={styles.fieldStack}>
          <span className="text-body-sm-strong">Доступность из РФ</span>
          <div className={styles.chipRow} role="group" aria-label="Доступность оффера из РФ">
            {AVAILABILITY_KEYS.map((status) => (
              <FilterChip
                key={status || 'default'}
                selected={draft.availableInRf === status}
                disabled={pending}
                onClick={() => onUpdate('availableInRf', status)}
              >
                {status === '' ? 'По умолчанию' : OFFER_AVAILABILITY_LABELS[status]}
              </FilterChip>
            ))}
          </div>
        </div>

        {draft.availableInRf !== '' && (
          <TextField
            label="Пояснение к доступности из РФ"
            name="offer-availability-reason"
            value={draft.availabilityReason}
            onValueChange={(value) => onUpdate('availabilityReason', value)}
            placeholder="Например, нужна зарубежная карта для верификации"
            maxLength={500}
            error={errors.availabilityReason}
          />
        )}

        <div className={styles.fieldStack}>
          <span className="text-body-sm-strong">Отсчёт срока (clock_start)</span>
          <div className={styles.chipRow} role="group" aria-label="Отсчёт срока действия">
            {CLOCK_START_KEYS.map((opt) => (
              <FilterChip
                key={opt.value || 'none'}
                selected={draft.clockStart === opt.value}
                disabled={pending}
                onClick={() => onUpdate('clockStart', opt.value)}
              >
                {opt.label}
              </FilterChip>
            ))}
          </div>
        </div>

        <TextField
          label="Что происходит после окончания (after_end)"
          name="offer-after-end"
          value={draft.afterEnd}
          onValueChange={(value) => onUpdate('afterEnd', value)}
          placeholder="Например, ресурсы замораживаются без автосписания"
          maxLength={500}
          error={errors.afterEnd}
        />

        <TextField
          label="Подводные камни / ограничения (gotchas, по одному в строке)"
          name="offer-gotchas"
          value={draft.gotchasText}
          onValueChange={(value) => onUpdate('gotchasText', value)}
          multiline
          rows={2}
          error={errors.gotchasText}
        />

        <Checkbox
          label="Заполнить карточку критериев участия (eligibility для free/student/startup)"
          name="offer-eligibility-enabled"
          checked={draft.eligibilityEnabled}
          onCheckedChange={(checked) => onUpdate('eligibilityEnabled', checked === true)}
        />

        {draft.eligibilityEnabled && (
          <div className={styles.subBox}>
            <div className={styles.twoCol}>
              <TextField
                label="Регион (region)"
                name="offer-eligibility-region"
                value={draft.eligibilityRegion}
                onValueChange={(value) => onUpdate('eligibilityRegion', value)}
                placeholder="РФ / Весь мир"
                maxLength={100}
                error={errors.eligibilityRegion}
                required
              />
              <TextField
                label="Тип аккаунта (account_type)"
                name="offer-eligibility-account-type"
                value={draft.eligibilityAccountType}
                onValueChange={(value) => onUpdate('eligibilityAccountType', value)}
                placeholder="Новый аккаунт"
                maxLength={100}
                error={errors.eligibilityAccountType}
                required
              />
            </div>
            <div className={styles.twoCol}>
              <TextField
                label="Правило участия (account_rule)"
                name="offer-eligibility-rule"
                value={draft.eligibilityAccountRule}
                onValueChange={(value) => onUpdate('eligibilityAccountRule', value)}
                placeholder="Один грант на номер телефона"
                maxLength={300}
                error={errors.eligibilityAccountRule}
                required
              />
              <TextField
                label="Длительность (duration)"
                name="offer-eligibility-duration"
                value={draft.eligibilityDuration}
                onValueChange={(value) => onUpdate('eligibilityDuration', value)}
                placeholder="60 дней"
                maxLength={100}
                error={errors.eligibilityDuration}
                required
              />
            </div>
            <TextField
              label="Примечание к требованиям"
              name="offer-eligibility-note"
              value={draft.eligibilityRequirementsNote}
              onValueChange={(value) => onUpdate('eligibilityRequirementsNote', value)}
              maxLength={500}
              error={errors.eligibilityRequirementsNote}
            />
          </div>
        )}

        <div className={styles.fieldStack}>
          <span className="text-body-sm-strong">Шаги получения (how_to_get)</span>
          {draft.howToGet.map((step, index) => (
            <div key={step.id} className={styles.stepCard}>
              <div className={styles.stepHeader}>
                <span className="text-body-sm-strong">Шаг #{index + 1}</span>
                <Button type="button" variant="danger-ghost" size="sm" onClick={() => removeHowToGetStep(step.id)}>
                  Удалить
                </Button>
              </div>
              <TextField
                label="Заголовок шага"
                name={`how-to-get-title-${step.id}`}
                value={step.title}
                onValueChange={(value) => updateHowToGetStep(step.id, 'title', value)}
                maxLength={300}
                required
              />
              <TextField
                label="Описание шага (необязательно)"
                name={`how-to-get-desc-${step.id}`}
                value={step.description}
                onValueChange={(value) => updateHowToGetStep(step.id, 'description', value)}
                multiline
                rows={2}
                maxLength={1000}
              />
            </div>
          ))}
          {draft.howToGet.length < 20 && (
            <div>
              <Button type="button" variant="secondary" size="sm" icon={icons.Plus} onClick={addHowToGetStep}>
                Добавить шаг получения
              </Button>
            </div>
          )}
          {errors.howToGet && (
            <p className={`text-body-sm ${styles.errorBanner}`} role="alert">
              {errors.howToGet}
            </p>
          )}
        </div>
      </fieldset>

      <fieldset className={styles.group} disabled={pending}>
        <legend className="text-title">Рекламная маркировка (ОРД / erid)</legend>
        <p className={`text-caption ${styles.helperText}`}>
          Заполняйте все три поля только для рекламных партнёрских размещений. Оставьте пустыми для редакционных
          офферов.
        </p>
        <div className={styles.threeCol}>
          <TextField
            label="Рекламодатель"
            name="offer-ad-advertiser"
            value={draft.adAdvertiser}
            onValueChange={(value) => onUpdate('adAdvertiser', value)}
            placeholder="ООО «Компания»"
            maxLength={200}
            error={errors.adAdvertiser}
          />
          <TextField
            label="ИНН (10 или 12 цифр)"
            name="offer-ad-inn"
            value={draft.adInn}
            onValueChange={(value) => onUpdate('adInn', value)}
            inputMode="numeric"
            placeholder="7811657720"
            maxLength={12}
            error={errors.adInn}
          />
          <TextField
            label="Токен erid"
            name="offer-ad-erid"
            value={draft.adErid}
            onValueChange={(value) => onUpdate('adErid', value)}
            placeholder="2VtzqvX9..."
            maxLength={100}
            error={errors.adErid}
          />
        </div>
      </fieldset>
    </div>
  )
}
