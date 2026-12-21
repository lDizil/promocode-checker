import { useState, type FormEvent } from 'react'

import type { V1BenefitKind, V1CustomerType, V1Platform, V1PromoCode } from '@/common/catalog-v1.ts'
import { Button, IconButton } from '@/common/ui/Button/index.ts'
import { Drawer } from '@/common/ui/Drawer/index.ts'
import { FilterChip } from '@/common/ui/FilterChip/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { SegmentedControl } from '@/common/ui/SegmentedControl/index.ts'
import { TextField } from '@/common/ui/TextField/index.ts'

import type { PromoCodePatchDto } from '../api/admin.dto.ts'
import {
  buildPromoCodePatch,
  hasPromoCodeEditErrors,
  promoCodeToDraft,
  validatePromoCodeDraft,
  type PromoCodeEditDraft,
  type PromoCodeEditErrors,
} from '../model/promocode-patch.ts'
import styles from './PromoCodeEditDrawer.module.css'

export interface PromoCodeEditDrawerProps {
  promo: V1PromoCode | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onSubmit: (id: string, patch: PromoCodePatchDto) => void
  pending?: boolean
  serverError?: string | null
}

const BENEFIT_OPTIONS: readonly { value: V1BenefitKind; label: string }[] = [
  { value: 'percent', label: 'Процент' },
  { value: 'fixed', label: 'Сумма' },
  { value: 'free_shipping', label: 'Доставка' },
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

function PromoCodeEditFormBody({
  promo,
  onClose,
  onSubmit,
  pending,
  serverError,
}: {
  promo: V1PromoCode
  onClose: () => void
  onSubmit: (id: string, patch: PromoCodePatchDto) => void
  pending: boolean
  serverError?: string | null
}) {
  const [draft, setDraft] = useState<PromoCodeEditDraft>(() => promoCodeToDraft(promo))
  const [errors, setErrors] = useState<PromoCodeEditErrors>({})
  const patch = buildPromoCodePatch(promo, draft)
  const dirty = patch !== null

  const update = <Key extends keyof PromoCodeEditDraft>(key: Key, value: PromoCodeEditDraft[Key]) => {
    setDraft((prev) => ({ ...prev, [key]: value }))
    if (key in errors) {
      setErrors((prev) => ({ ...prev, [key]: undefined }))
    }
  }

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault()
    const validation = validatePromoCodeDraft(draft)
    setErrors(validation)
    if (hasPromoCodeEditErrors(validation)) return
    const nextPatch = buildPromoCodePatch(promo, draft)
    if (nextPatch) onSubmit(promo.id, nextPatch)
  }

  return (
    <form className={styles.form} onSubmit={handleSubmit} noValidate>
      <div className={styles.header}>
        <div className={styles.headerTitle}>
          <span className={`text-caption ${styles.overline}`}>Редактирование промокода</span>
          <h2 className="text-h2">{promo.code}</h2>
        </div>
        <IconButton
          type="button"
          icon={icons.X}
          label="Закрыть панель"
          variant="secondary"
          size="sm"
          onClick={onClose}
        />
      </div>

      <div className={styles.scrollBody}>
        <fieldset className={styles.group} disabled={pending}>
          <legend className="text-title">Выгода</legend>
          <SegmentedControl
            label="Тип выгоды"
            value={draft.benefitKind}
            options={BENEFIT_OPTIONS}
            onChange={(value) => {
              const kind = value as V1BenefitKind
              setDraft((prev) => ({
                ...prev,
                benefitKind: kind,
                benefitCurrency: kind === 'fixed' ? prev.benefitCurrency || 'RUB' : prev.benefitCurrency,
              }))
              setErrors((prev) => ({ ...prev, benefitValue: undefined, benefitCurrency: undefined }))
            }}
          />

          {draft.benefitKind !== 'free_shipping' && (
            <div className={styles.twoCol}>
              <TextField
                label={draft.benefitKind === 'percent' ? 'Процент скидки' : 'Сумма скидки'}
                name="benefit-value"
                value={draft.benefitValue}
                onValueChange={(value) => update('benefitValue', value)}
                inputMode="decimal"
                placeholder={draft.benefitKind === 'percent' ? '15' : '300'}
                error={errors.benefitValue}
                required
              />
              {draft.benefitKind === 'fixed' && (
                <TextField
                  label="Валюта (ISO)"
                  name="benefit-currency"
                  kind="code"
                  value={draft.benefitCurrency}
                  onValueChange={(value) => update('benefitCurrency', value)}
                  placeholder="RUB"
                  maxLength={3}
                  error={errors.benefitCurrency}
                  required
                />
              )}
            </div>
          )}
        </fieldset>

        <fieldset className={styles.group} disabled={pending}>
          <legend className="text-title">Условия применения</legend>
          <div className={styles.fieldStack}>
            <span className="text-body-sm-strong">Для кого</span>
            <div className={styles.chipRow} role="group" aria-label="Тип покупателя">
              {CUSTOMER_OPTIONS.map((option) => (
                <FilterChip
                  key={option.value}
                  selected={draft.customerType === option.value}
                  disabled={pending}
                  onClick={() => update('customerType', option.value)}
                >
                  {option.label}
                </FilterChip>
              ))}
            </div>
          </div>

          <div className={styles.fieldStack}>
            <span className="text-body-sm-strong">Платформа</span>
            <div className={styles.chipRow} role="group" aria-label="Платформа применения">
              {PLATFORM_OPTIONS.map((option) => (
                <FilterChip
                  key={option.value}
                  selected={draft.platform === option.value}
                  disabled={pending}
                  onClick={() => update('platform', option.value)}
                >
                  {option.label}
                </FilterChip>
              ))}
            </div>
          </div>

          <div className={styles.twoCol}>
            <TextField
              label="Мин. сумма заказа"
              name="min-order-major"
              value={draft.minOrderMajor}
              onValueChange={(value) => update('minOrderMajor', value)}
              inputMode="decimal"
              placeholder="1500"
              helper="Оставьте оба поля пустыми, чтобы убрать порог"
              error={errors.minOrderMajor}
            />
            <TextField
              label="Валюта порога"
              name="min-order-currency"
              kind="code"
              value={draft.minOrderCurrency}
              onValueChange={(value) => update('minOrderCurrency', value)}
              placeholder="RUB"
              maxLength={3}
              error={errors.minOrderCurrency}
            />
          </div>

          <TextField
            label="Действует на товары (по одному в строке)"
            name="include-products"
            value={draft.includeProductsText}
            onValueChange={(value) => update('includeProductsText', value)}
            multiline
            rows={3}
            error={errors.includeProductsText}
          />

          <TextField
            label="Исключения (по одному в строке)"
            name="exclude-products"
            value={draft.excludeProductsText}
            onValueChange={(value) => update('excludeProductsText', value)}
            multiline
            rows={3}
            error={errors.excludeProductsText}
          />
        </fieldset>

        <fieldset className={styles.group} disabled={pending}>
          <legend className="text-title">Срок действия и ссылка</legend>
          <div className={styles.twoCol}>
            <TextField
              label="Действует с"
              name="valid-from"
              type="datetime-local"
              value={draft.validFrom}
              onValueChange={(value) => update('validFrom', value)}
              error={errors.validFrom}
            />
            <TextField
              label="Действует до"
              name="valid-until"
              type="datetime-local"
              value={draft.validUntil}
              onValueChange={(value) => update('validUntil', value)}
              error={errors.validUntil}
            />
          </div>

          <div className={styles.targetField}>
            <TextField
              label="Целевой URL промокода"
              name="target-url"
              type="url"
              value={draft.targetUrl}
              onValueChange={(value) => {
                setDraft((prev) => ({ ...prev, targetUrl: value, targetUrlTouched: true }))
                if (errors.targetUrl) setErrors((prev) => ({ ...prev, targetUrl: undefined }))
              }}
              placeholder="https://example.ru/promo"
              helper="Если очистить — будет использоваться сайт магазина (отправится null)."
              error={errors.targetUrl}
              maxLength={2048}
            />
            {draft.targetUrl !== '' && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className={styles.clearAction}
                onClick={() => setDraft((prev) => ({ ...prev, targetUrl: '', targetUrlTouched: true }))}
              >
                Очистить целевой URL
              </Button>
            )}
          </div>
        </fieldset>

        {serverError && (
          <p className={`text-body-sm ${styles.serverError}`} role="alert">
            {serverError}
          </p>
        )}
      </div>

      <div className={styles.footer}>
        <Button type="button" variant="secondary" disabled={pending} onClick={onClose}>
          Отмена
        </Button>
        <Button type="submit" variant="primary" loading={pending} disabled={!dirty}>
          Сохранить промокод
        </Button>
      </div>
    </form>
  )
}

export function PromoCodeEditDrawer({
  promo,
  open,
  onOpenChange,
  onSubmit,
  pending = false,
  serverError,
}: PromoCodeEditDrawerProps) {
  return (
    <Drawer
      open={open && promo !== null}
      onOpenChange={(next) => {
        if (!pending) onOpenChange(next)
      }}
      side="end"
      size="md"
      scroll="inner"
      label={promo ? `Редактирование промокода ${promo.code}` : 'Редактирование промокода'}
    >
      {promo && (
        <PromoCodeEditFormBody
          key={promo.id}
          promo={promo}
          onClose={() => onOpenChange(false)}
          onSubmit={onSubmit}
          pending={pending}
          serverError={serverError}
        />
      )}
    </Drawer>
  )
}
