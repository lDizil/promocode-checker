import {
  minorToMajor,
  type V1BenefitKind,
  type V1CustomerType,
  type V1Platform,
  type V1PromoCode,
} from '@/common/catalog-v1.ts'

import type { PromoCodePatchDto } from '../api/admin.dto.ts'
import { isValidHttpUrl } from './merchant-patch.ts'

const DECIMAL_RE = /^[0-9]+(\.[0-9]+)?$/
const CURRENCY_RE = /^[A-Z]{3}$/
const MAX_BENEFIT_VALUE_LEN = 64
const MAX_PRODUCTS = 100
const MAX_PRODUCT_NAME_LEN = 200

const ZERO_DECIMAL_CURRENCIES = new Set([
  'BIF',
  'CLP',
  'DJF',
  'GNF',
  'ISK',
  'JPY',
  'KMF',
  'KRW',
  'PYG',
  'RWF',
  'UGX',
  'VND',
  'VUV',
  'XAF',
  'XOF',
  'XPF',
])

const THREE_DECIMAL_CURRENCIES = new Set(['BHD', 'IQD', 'JOD', 'KWD', 'LYD', 'OMR', 'TND'])

export interface PromoCodeEditDraft {
  benefitKind: V1BenefitKind
  benefitValue: string
  benefitCurrency: string
  customerType: V1CustomerType
  platform: V1Platform
  minOrderMajor: string
  minOrderCurrency: string
  includeProductsText: string
  excludeProductsText: string
  validFrom: string
  validUntil: string
  targetUrl: string
  targetUrlTouched: boolean
}

export interface PromoCodeEditErrors {
  benefitValue?: string
  benefitCurrency?: string
  minOrderMajor?: string
  minOrderCurrency?: string
  includeProductsText?: string
  excludeProductsText?: string
  validFrom?: string
  validUntil?: string
  targetUrl?: string
}

export function currencyDecimals(currency: string): 0 | 2 | 3 {
  const code = currency.trim().toUpperCase()
  if (ZERO_DECIMAL_CURRENCIES.has(code)) return 0
  if (THREE_DECIMAL_CURRENCIES.has(code)) return 3
  return 2
}

/** Exact decimal-string conversion from major currency units to minor integer units without float rounding drift. */
export function majorToMinor(raw: string, currency: string): number | null {
  const trimmed = raw.trim().replace(',', '.')
  if (!DECIMAL_RE.test(trimmed)) return null
  const decimals = currencyDecimals(currency)
  const [wholePart = '0', fracPart = ''] = trimmed.split('.')
  if (fracPart.length > decimals) return null
  const paddedFrac = fracPart.padEnd(decimals, '0')
  const combined = `${wholePart}${paddedFrac}`.replace(/^0+(?=\d)/, '')
  const minor = Number(combined)
  if (!Number.isSafeInteger(minor) || minor < 0) return null
  return minor
}

function pad2(n: number): string {
  return String(n).padStart(2, '0')
}

export function isoToLocalDateTimeInput(iso?: string): string {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}T${pad2(date.getHours())}:${pad2(date.getMinutes())}`
}

export function localDateTimeInputToIso(value: string): string | null {
  const trimmed = value.trim()
  if (trimmed === '') return null
  const parsed = new Date(trimmed)
  if (Number.isNaN(parsed.getTime())) return null
  const year = parsed.getUTCFullYear()
  if (year < 1 || year > 9999) return null
  return parsed.toISOString()
}

export function parseProductLines(text: string): string[] {
  return text
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '')
}

export function promoCodeToDraft(promo: V1PromoCode): PromoCodeEditDraft {
  const minCurrency = promo.conditions.min_order_currency ?? ''
  const minMajor =
    promo.conditions.min_order_minor !== undefined && minCurrency
      ? String(minorToMajor(promo.conditions.min_order_minor, minCurrency))
      : ''

  return {
    benefitKind: promo.benefit.kind,
    benefitValue: promo.benefit.value ?? '',
    benefitCurrency: promo.benefit.currency ?? (promo.benefit.kind === 'fixed' ? 'RUB' : ''),
    customerType: promo.conditions.customer_type,
    platform: promo.conditions.platform,
    minOrderMajor: minMajor,
    minOrderCurrency: minCurrency,
    includeProductsText: (promo.conditions.include_products ?? []).join('\n'),
    excludeProductsText: (promo.conditions.exclude_products ?? []).join('\n'),
    validFrom: isoToLocalDateTimeInput(promo.valid_from),
    validUntil: isoToLocalDateTimeInput(promo.valid_until),
    targetUrl: promo.apply_url,
    targetUrlTouched: false,
  }
}

function validateProductLines(text: string): string | undefined {
  if (text.includes('\0')) return 'Список товаров содержит недопустимый символ'
  const lines = parseProductLines(text)
  if (lines.length > MAX_PRODUCTS) {
    return `Не больше ${MAX_PRODUCTS} позиций в списке`
  }
  for (const line of lines) {
    if (Array.from(line).length > MAX_PRODUCT_NAME_LEN) {
      return `Название товара не должно превышать ${MAX_PRODUCT_NAME_LEN} символов`
    }
  }
  return undefined
}

function isPositiveDecimal(value: string): boolean {
  if (!DECIMAL_RE.test(value) || value.length > MAX_BENEFIT_VALUE_LEN) return false
  return /[1-9]/.test(value)
}

function isAtMost100(value: string): boolean {
  const [whole = '0', frac = ''] = value.split('.')
  const wholeNum = Number(whole)
  if (!Number.isFinite(wholeNum) || wholeNum > 100) return false
  if (wholeNum === 100 && /[1-9]/.test(frac)) return false
  return true
}

export function validatePromoCodeDraft(draft: PromoCodeEditDraft): PromoCodeEditErrors {
  const errors: PromoCodeEditErrors = {}

  if (draft.benefitKind === 'percent') {
    const val = draft.benefitValue.trim().replace(',', '.')
    if (!isPositiveDecimal(val) || !isAtMost100(val)) {
      errors.benefitValue = 'Укажите процент больше 0 и не больше 100'
    }
  } else if (draft.benefitKind === 'fixed') {
    const val = draft.benefitValue.trim().replace(',', '.')
    if (!isPositiveDecimal(val)) {
      errors.benefitValue = 'Укажите положительную сумму выгоды'
    }
    const curr = draft.benefitCurrency.trim().toUpperCase()
    if (!CURRENCY_RE.test(curr)) {
      errors.benefitCurrency = 'Укажите 3-буквенный код валюты (например, RUB)'
    }
  }

  const minMajorTrimmed = draft.minOrderMajor.trim()
  const minCurrTrimmed = draft.minOrderCurrency.trim().toUpperCase()
  if (minMajorTrimmed !== '' || minCurrTrimmed !== '') {
    if (minCurrTrimmed === '' || !CURRENCY_RE.test(minCurrTrimmed)) {
      errors.minOrderCurrency = 'Укажите 3-буквенный код валюты (например, RUB)'
    }
    if (minMajorTrimmed === '') {
      errors.minOrderMajor = 'Укажите сумму мин. заказа или очистите валюту'
    } else if (CURRENCY_RE.test(minCurrTrimmed) && majorToMinor(minMajorTrimmed, minCurrTrimmed) === null) {
      const dec = currencyDecimals(minCurrTrimmed)
      errors.minOrderMajor =
        dec === 0 ? 'Укажите целое неотрицательное число' : `Укажите число ≥ 0 (до ${dec} знаков после точки)`
    }
  }

  const incErr = validateProductLines(draft.includeProductsText)
  if (incErr) errors.includeProductsText = incErr
  const excErr = validateProductLines(draft.excludeProductsText)
  if (excErr) errors.excludeProductsText = excErr

  const fromIso = draft.validFrom.trim() === '' ? null : localDateTimeInputToIso(draft.validFrom)
  const untilIso = draft.validUntil.trim() === '' ? null : localDateTimeInputToIso(draft.validUntil)
  if (draft.validFrom.trim() !== '' && !fromIso) {
    errors.validFrom = 'Некорректная дата начала'
  }
  if (draft.validUntil.trim() !== '' && !untilIso) {
    errors.validUntil = 'Некорректная дата окончания'
  }
  if (fromIso && untilIso && Date.parse(untilIso) < Date.parse(fromIso)) {
    errors.validUntil = 'Дата окончания не может быть раньше даты начала'
  }

  if (draft.targetUrlTouched && draft.targetUrl.trim() !== '' && !isValidHttpUrl(draft.targetUrl)) {
    errors.targetUrl = 'Нужен абсолютный HTTP(S)-адрес без логина и пароля (до 2048 символов)'
  }

  return errors
}

export function hasPromoCodeEditErrors(errors: PromoCodeEditErrors): boolean {
  return Object.values(errors).some(Boolean)
}

function sameStringArray(a: readonly string[] | undefined, b: readonly string[]): boolean {
  const left = a ?? []
  if (left.length !== b.length) return false
  return left.every((item, idx) => item === b[idx])
}

export function buildPromoCodePatch(initial: V1PromoCode, draft: PromoCodeEditDraft): PromoCodePatchDto | null {
  const patch: Partial<PromoCodePatchDto> = {}

  const nextBenefit: NonNullable<PromoCodePatchDto['benefit']> =
    draft.benefitKind === 'free_shipping'
      ? { kind: 'free_shipping' }
      : draft.benefitKind === 'percent'
        ? { kind: 'percent', value: draft.benefitValue.trim().replace(',', '.') }
        : {
            kind: 'fixed',
            value: draft.benefitValue.trim().replace(',', '.'),
            currency: draft.benefitCurrency.trim().toUpperCase(),
          }

  const benefitChanged =
    nextBenefit.kind !== initial.benefit.kind ||
    (nextBenefit.value ?? undefined) !== (initial.benefit.value ?? undefined) ||
    (nextBenefit.currency ?? undefined) !== (initial.benefit.currency ?? undefined)
  if (benefitChanged) {
    patch.benefit = nextBenefit
  }

  const minMajorTrimmed = draft.minOrderMajor.trim()
  const minCurrTrimmed = draft.minOrderCurrency.trim().toUpperCase()
  const nextMinMinor =
    minMajorTrimmed !== '' && CURRENCY_RE.test(minCurrTrimmed)
      ? majorToMinor(minMajorTrimmed, minCurrTrimmed)
      : undefined
  const nextInclude = parseProductLines(draft.includeProductsText)
  const nextExclude = parseProductLines(draft.excludeProductsText)

  const conditionsChanged =
    draft.customerType !== initial.conditions.customer_type ||
    draft.platform !== initial.conditions.platform ||
    (nextMinMinor ?? undefined) !== initial.conditions.min_order_minor ||
    (nextMinMinor !== undefined ? minCurrTrimmed : undefined) !== initial.conditions.min_order_currency ||
    !sameStringArray(initial.conditions.include_products, nextInclude) ||
    !sameStringArray(initial.conditions.exclude_products, nextExclude)

  if (conditionsChanged) {
    patch.conditions = {
      customer_type: draft.customerType,
      platform: draft.platform,
      ...(nextMinMinor !== undefined && nextMinMinor !== null
        ? { min_order_minor: nextMinMinor, min_order_currency: minCurrTrimmed }
        : {}),
      ...(nextInclude.length > 0 ? { include_products: nextInclude } : {}),
      ...(nextExclude.length > 0 ? { exclude_products: nextExclude } : {}),
    }
  }

  const initialFromInput = isoToLocalDateTimeInput(initial.valid_from)
  if (draft.validFrom.trim() !== initialFromInput) {
    patch.valid_from = draft.validFrom.trim() === '' ? null : localDateTimeInputToIso(draft.validFrom)
  }

  const initialUntilInput = isoToLocalDateTimeInput(initial.valid_until)
  if (draft.validUntil.trim() !== initialUntilInput) {
    patch.valid_until = draft.validUntil.trim() === '' ? null : localDateTimeInputToIso(draft.validUntil)
  }

  if (draft.targetUrlTouched) {
    const trimmedTarget = draft.targetUrl.trim()
    if (trimmedTarget === '') {
      patch.target_url = null
    } else if (trimmedTarget !== initial.apply_url) {
      patch.target_url = trimmedTarget
    }
  }

  if (
    patch.benefit === undefined &&
    patch.conditions === undefined &&
    patch.valid_from === undefined &&
    patch.valid_until === undefined &&
    patch.target_url === undefined
  ) {
    return null
  }
  return patch as PromoCodePatchDto
}
