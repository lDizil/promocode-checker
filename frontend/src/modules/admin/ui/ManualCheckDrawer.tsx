import { useState, type FormEvent } from 'react'

import type { V1CustomerType, V1Platform } from '@/common/catalog-v1.ts'
import { Button, IconButton } from '@/common/ui/Button/index.ts'
import { Checkbox } from '@/common/ui/Checkbox/index.ts'
import { Drawer } from '@/common/ui/Drawer/index.ts'
import { FilterChip } from '@/common/ui/FilterChip/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { SegmentedControl } from '@/common/ui/SegmentedControl/index.ts'
import { TextField } from '@/common/ui/TextField/index.ts'

import type { AdminCheckStatus, ManualCheckRequestDto, OfferBenefitKindInput } from '../api/admin.dto.ts'
import {
  buildManualCheckRequest,
  createEmptyManualCheckDraft,
  hasManualCheckErrors,
  validateManualCheckDraft,
  type ManualCheckDraft,
  type ManualCheckErrors,
} from '../model/manual-check.ts'
import styles from './ManualCheckDrawer.module.css'

export interface ManualCheckTarget {
  id: string
  label: string
  merchantName?: string
  customerType?: V1CustomerType | null
  platform?: V1Platform | null
}

export interface ManualCheckDrawerProps {
  target: ManualCheckTarget | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onSubmit: (offerId: string, payload: ManualCheckRequestDto) => void
  pending?: boolean
  serverError?: string | null
}

const STATUS_OPTIONS: readonly { value: AdminCheckStatus; label: string }[] = [
  { value: 'applied', label: 'Сработал' },
  { value: 'rejected', label: 'Не сработал' },
  { value: 'inconclusive', label: 'Неясно' },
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

const DISCOUNT_KIND_OPTIONS: readonly { value: OfferBenefitKindInput; label: string }[] = [
  { value: 'percent', label: 'Процент' },
  { value: 'fixed', label: 'Сумма' },
  { value: 'free_shipping', label: 'Доставка' },
  { value: 'credit', label: 'Бонус/счёт' },
  { value: 'quota', label: 'Квота' },
]

function ManualCheckFormBody({
  target,
  onClose,
  onSubmit,
  pending,
  serverError,
}: {
  target: ManualCheckTarget
  onClose: () => void
  onSubmit: (offerId: string, payload: ManualCheckRequestDto) => void
  pending: boolean
  serverError?: string | null
}) {
  const [draft, setDraft] = useState<ManualCheckDraft>(() =>
    createEmptyManualCheckDraft({
      customerType: target.customerType,
      platform: target.platform,
    }),
  )
  const [errors, setErrors] = useState<ManualCheckErrors>({})

  const update = <Key extends keyof ManualCheckDraft>(key: Key, value: ManualCheckDraft[Key]) => {
    setDraft((prev) => ({ ...prev, [key]: value }))
    if (key in errors) {
      setErrors((prev) => ({ ...prev, [key]: undefined }))
    }
  }

  const handleSubmit = (event: FormEvent) => {
    event.preventDefault()
    const validation = validateManualCheckDraft(draft)
    setErrors(validation)
    if (hasManualCheckErrors(validation)) return
    onSubmit(target.id, buildManualCheckRequest(draft))
  }

  const needsCurrency =
    draft.discountKind === 'fixed' || draft.discountKind === 'credit' || draft.discountKind === 'quota'

  return (
    <form className={styles.form} onSubmit={handleSubmit} noValidate>
      <div className={styles.header}>
        <div className={styles.headerTitle}>
          <span className={`text-caption ${styles.overline}`}>
            Ручная проверка{target.merchantName ? ` · ${target.merchantName}` : ''}
          </span>
          <h2 className="text-h2">{target.label}</h2>
        </div>
        <IconButton
          type="button"
          icon={icons.X}
          label="Закрыть панель ручной проверки"
          variant="secondary"
          size="sm"
          onClick={onClose}
        />
      </div>

      <div className={styles.scrollBody}>
        <fieldset className={styles.group} disabled={pending}>
          <legend className="text-title">Результат проверки</legend>
          <SegmentedControl
            label="Статус проверки"
            value={draft.status}
            options={STATUS_OPTIONS}
            onChange={(value) => update('status', value as AdminCheckStatus)}
          />

          <TextField
            label="Время проверки (необязательно)"
            name="manual-checked-at"
            type="datetime-local"
            value={draft.checkedAt}
            onValueChange={(value) => update('checkedAt', value)}
            helper="Если оставить пустым, сервер запишет текущее время (UTC)."
            error={errors.checkedAt}
          />
        </fieldset>

        <fieldset className={styles.group} disabled={pending}>
          <legend className="text-title">Контекст проверки</legend>

          <div className={styles.fieldStack}>
            <span className="text-body-sm-strong">Тип покупателя</span>
            <div className={styles.chipRow} role="group" aria-label="Тип покупателя при проверке">
              {CUSTOMER_OPTIONS.map((opt) => (
                <FilterChip
                  key={opt.value}
                  selected={draft.customerType === opt.value}
                  disabled={pending}
                  onClick={() => update('customerType', opt.value)}
                >
                  {opt.label}
                </FilterChip>
              ))}
            </div>
          </div>

          <div className={styles.fieldStack}>
            <span className="text-body-sm-strong">Платформа</span>
            <div className={styles.chipRow} role="group" aria-label="Платформа проверки">
              {PLATFORM_OPTIONS.map((opt) => (
                <FilterChip
                  key={opt.value}
                  selected={draft.platform === opt.value}
                  disabled={pending}
                  onClick={() => update('platform', opt.value)}
                >
                  {opt.label}
                </FilterChip>
              ))}
            </div>
          </div>

          <div className={styles.twoCol}>
            <TextField
              label="Факт. мин. сумма заказа"
              name="manual-min-order"
              value={draft.minOrderMajor}
              onValueChange={(value) => update('minOrderMajor', value)}
              inputMode="decimal"
              placeholder="1500"
              helper="Заполняется парой с валютой"
              error={errors.minOrderMajor}
            />
            <TextField
              label="Валюта порога"
              name="manual-min-currency"
              kind="code"
              value={draft.minOrderCurrency}
              onValueChange={(value) => update('minOrderCurrency', value)}
              placeholder="RUB"
              maxLength={3}
              error={errors.minOrderCurrency}
            />
          </div>
        </fieldset>

        <fieldset className={styles.group} disabled={pending}>
          <legend className="text-title">Фактическая выгода и заметки</legend>

          <Checkbox
            label="Зафиксировать фактическую скидку / выгоду (discount)"
            name="manual-include-discount"
            checked={draft.includeDiscount}
            onCheckedChange={(checked) => update('includeDiscount', checked === true)}
          />

          {draft.includeDiscount && (
            <div className={styles.discountBox}>
              <div className={styles.chipRow} role="group" aria-label="Вид фактической выгоды">
                {DISCOUNT_KIND_OPTIONS.map((opt) => (
                  <FilterChip
                    key={opt.value}
                    selected={draft.discountKind === opt.value}
                    disabled={pending}
                    onClick={() => {
                      setDraft((prev) => ({
                        ...prev,
                        discountKind: opt.value,
                        discountCurrency:
                          opt.value === 'fixed' || opt.value === 'credit'
                            ? prev.discountCurrency || 'RUB'
                            : prev.discountCurrency,
                      }))
                      setErrors((prev) => ({
                        ...prev,
                        discountValue: undefined,
                        discountCurrency: undefined,
                        discountLabel: undefined,
                      }))
                    }}
                  >
                    {opt.label}
                  </FilterChip>
                ))}
              </div>

              {draft.discountKind !== 'free_shipping' && (
                <div className={styles.twoCol}>
                  <TextField
                    label={draft.discountKind === 'percent' ? 'Процент' : 'Значение'}
                    name="manual-discount-value"
                    value={draft.discountValue}
                    onValueChange={(value) => update('discountValue', value)}
                    inputMode="decimal"
                    placeholder={draft.discountKind === 'percent' ? '15' : '300'}
                    error={errors.discountValue}
                  />
                  {needsCurrency && (
                    <TextField
                      label="Валюта (ISO)"
                      name="manual-discount-currency"
                      kind="code"
                      value={draft.discountCurrency}
                      onValueChange={(value) => update('discountCurrency', value)}
                      placeholder="RUB"
                      maxLength={3}
                      error={errors.discountCurrency}
                    />
                  )}
                </div>
              )}

              <div className={styles.twoCol}>
                <TextField
                  label="Срок действия (дней)"
                  name="manual-discount-duration"
                  value={draft.discountDurationDays}
                  onValueChange={(value) => update('discountDurationDays', value)}
                  inputMode="numeric"
                  placeholder="30"
                  error={errors.discountDurationDays}
                />
                <TextField
                  label="Текстовая подпись выгоды"
                  name="manual-discount-label"
                  value={draft.discountLabel}
                  onValueChange={(value) => update('discountLabel', value)}
                  placeholder="Например, 10 ГБ трафика"
                  maxLength={120}
                  error={errors.discountLabel}
                />
              </div>
            </div>
          )}

          {draft.status !== 'applied' && (
            <TextField
              label="Код причины отказа / неопределённости (reason_code)"
              name="manual-reason-code"
              value={draft.reasonCode}
              onValueChange={(value) => update('reasonCode', value)}
              placeholder="Например, min_order или expired"
              maxLength={100}
              error={errors.reasonCode}
            />
          )}

          <TextField
            label="Заметка по условиям (conditions_note)"
            name="manual-conditions-note"
            value={draft.conditionsNote}
            onValueChange={(value) => update('conditionsNote', value)}
            placeholder="Уточнения по корзине или ограничениям товаров"
            multiline
            rows={2}
            maxLength={500}
            error={errors.conditionsNote}
          />

          <TextField
            label="Комментарий модератора (note)"
            name="manual-note"
            value={draft.note}
            onValueChange={(value) => update('note', value)}
            placeholder="Детали ручной проверки"
            multiline
            rows={2}
            maxLength={500}
            error={errors.note}
          />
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
        <Button type="submit" variant="primary" loading={pending}>
          Сохранить проверку
        </Button>
      </div>
    </form>
  )
}

export function ManualCheckDrawer({
  target,
  open,
  onOpenChange,
  onSubmit,
  pending = false,
  serverError,
}: ManualCheckDrawerProps) {
  return (
    <Drawer
      open={open && target !== null}
      onOpenChange={(next) => {
        if (!pending) onOpenChange(next)
      }}
      side="end"
      size="md"
      scroll="inner"
      label={target ? `Ручная проверка ${target.label}` : 'Ручная проверка оффера'}
    >
      {target && (
        <ManualCheckFormBody
          key={target.id}
          target={target}
          onClose={() => onOpenChange(false)}
          onSubmit={onSubmit}
          pending={pending}
          serverError={serverError}
        />
      )}
    </Drawer>
  )
}
