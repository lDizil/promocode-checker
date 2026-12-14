import type { V1CustomerType, V1Platform } from '@/common/catalog-v1.ts'

import type { AdminCheckStatus, ManualCheckRequestDto, OfferBenefitKindInput } from '../api/admin.dto.ts'
import { buildOfferBenefitInput } from './offer-write.ts'
import { currencyDecimals, localDateTimeInputToIso, majorToMinor } from './promocode-patch.ts'

const DECIMAL_RE = /^[0-9]+(\.[0-9]+)?$/
const CURRENCY_RE = /^[A-Z]{3}$/
const MAX_BENEFIT_VALUE_LEN = 64
const MAX_BENEFIT_LABEL_LEN = 120
const MAX_NOTE_LEN = 500
const MAX_REASON_CODE_LEN = 100
const CLOCK_SKEW_GRACE_MS = 5_000

export interface ManualCheckDraft {
  status: AdminCheckStatus
  checkedAt: string
  customerType: V1CustomerType
  platform: V1Platform
  includeDiscount: boolean
  discountKind: OfferBenefitKindInput
  discountValue: string
  discountCurrency: string
  discountDurationDays: string
  discountLabel: string
  minOrderMajor: string
  minOrderCurrency: string
  conditionsNote: string
  reasonCode: string
  note: string
}

export interface ManualCheckErrors {
  checkedAt?: string
  discountValue?: string
  discountCurrency?: string
  discountDurationDays?: string
  discountLabel?: string
  minOrderMajor?: string
  minOrderCurrency?: string
  conditionsNote?: string
  reasonCode?: string
  note?: string
}

function runeLength(value: string): number {
  return Array.from(value).length
}

function isNonNegativeDecimal(value: string): boolean {
  return DECIMAL_RE.test(value) && value.length <= MAX_BENEFIT_VALUE_LEN
}

function isPositiveDecimal(value: string): boolean {
  return isNonNegativeDecimal(value) && /[1-9]/.test(value)
}

function isAtMost100(value: string): boolean {
  const [whole = '0', frac = ''] = value.split('.')
  const wholeNum = Number(whole)
  if (!Number.isFinite(wholeNum) || wholeNum > 100) return false
  if (wholeNum === 100 && /[1-9]/.test(frac)) return false
  return true
}

export function createEmptyManualCheckDraft(defaults?: {
  customerType?: V1CustomerType | null
  platform?: V1Platform | null
}): ManualCheckDraft {
  return {
    status: 'applied',
    checkedAt: '',
    customerType: defaults?.customerType ?? 'unknown',
    platform: defaults?.platform ?? 'unknown',
    includeDiscount: false,
    discountKind: 'percent',
    discountValue: '',
    discountCurrency: 'RUB',
    discountDurationDays: '',
    discountLabel: '',
    minOrderMajor: '',
    minOrderCurrency: '',
    conditionsNote: '',
    reasonCode: '',
    note: '',
  }
}

export function validateManualCheckDraft(draft: ManualCheckDraft, nowMs: number = Date.now()): ManualCheckErrors {
  const errors: ManualCheckErrors = {}

  if (draft.checkedAt.trim() !== '') {
    const iso = localDateTimeInputToIso(draft.checkedAt)
    if (!iso) {
      errors.checkedAt = 'Некорректная дата и время проверки'
    } else if (Date.parse(iso) > nowMs + CLOCK_SKEW_GRACE_MS) {
      errors.checkedAt = 'Время проверки не может быть в будущем'
    }
  }

  if (draft.includeDiscount) {
    const val = draft.discountValue.trim().replace(',', '.')
    const curr = draft.discountCurrency.trim().toUpperCase()
    const label = draft.discountLabel.trim()
    const durRaw = draft.discountDurationDays.trim()

    if (draft.discountLabel.includes('\0') || runeLength(label) > MAX_BENEFIT_LABEL_LEN) {
      errors.discountLabel = `Подпись скидки не должна превышать ${MAX_BENEFIT_LABEL_LEN} символов`
    }

    if (durRaw !== '') {
      const durNum = Number(durRaw)
      if (!/^\d+$/.test(durRaw) || !Number.isSafeInteger(durNum) || durNum <= 0 || durNum > 2_147_483_647) {
        errors.discountDurationDays = 'Укажите целое положительное число дней'
      }
    }

    if (draft.discountKind === 'percent') {
      if (!isPositiveDecimal(val) || !isAtMost100(val)) {
        errors.discountValue = 'Укажите процент больше 0 и не больше 100'
      }
    } else if (draft.discountKind === 'credit') {
      if (!isPositiveDecimal(val)) {
        errors.discountValue = 'Укажите положительную сумму'
      }
      if (!CURRENCY_RE.test(curr)) {
        errors.discountCurrency = 'Укажите 3-буквенный код валюты'
      }
    } else if (draft.discountKind === 'quota') {
      if (val === '' && label === '') {
        errors.discountLabel = 'Для квоты укажите числовое значение или подпись'
      } else if (val !== '' && !isNonNegativeDecimal(val)) {
        errors.discountValue = 'Укажите неотрицательное десятичное число'
      }
      if (curr !== '' && !CURRENCY_RE.test(curr)) {
        errors.discountCurrency = 'Код валюты должен состоять из 3 заглавных букв'
      }
    } else if (draft.discountKind === 'fixed') {
      if (label === '') {
        if (!isPositiveDecimal(val)) {
          errors.discountValue = 'Укажите положительную сумму скидки'
        }
        if (!CURRENCY_RE.test(curr)) {
          errors.discountCurrency = 'Укажите 3-буквенный код валюты (например, RUB)'
        }
      } else if (val !== '') {
        if (!isNonNegativeDecimal(val)) {
          errors.discountValue = 'Укажите неотрицательное десятичное число'
        } else if (/[1-9]/.test(val) && !CURRENCY_RE.test(curr)) {
          errors.discountCurrency = 'При сумме > 0 укажите 3-буквенный код валюты'
        }
      }
    }
  }

  const minMajor = draft.minOrderMajor.trim()
  const minCurr = draft.minOrderCurrency.trim().toUpperCase()
  if (minMajor !== '' || minCurr !== '') {
    if (!CURRENCY_RE.test(minCurr)) {
      errors.minOrderCurrency = 'Укажите 3-буквенный код валюты (например, RUB)'
    }
    if (minMajor === '') {
      errors.minOrderMajor = 'Укажите сумму мин. заказа или очистите валюту'
    } else if (CURRENCY_RE.test(minCurr) && majorToMinor(minMajor, minCurr) === null) {
      const dec = currencyDecimals(minCurr)
      errors.minOrderMajor =
        dec === 0 ? 'Укажите целое неотрицательное число' : `Укажите число ≥ 0 (до ${dec} знаков после точки)`
    }
  }

  if (draft.conditionsNote.includes('\0') || runeLength(draft.conditionsNote) > MAX_NOTE_LEN) {
    errors.conditionsNote = `Заметка об условиях не должна превышать ${MAX_NOTE_LEN} символов`
  }

  if (draft.reasonCode.includes('\0') || runeLength(draft.reasonCode) > MAX_REASON_CODE_LEN) {
    errors.reasonCode = `Код причины не должен превышать ${MAX_REASON_CODE_LEN} символов`
  }

  if (draft.note.includes('\0') || runeLength(draft.note) > MAX_NOTE_LEN) {
    errors.note = `Комментарий не должен превышать ${MAX_NOTE_LEN} символов`
  }

  return errors
}

export function hasManualCheckErrors(errors: ManualCheckErrors): boolean {
  return Object.values(errors).some(Boolean)
}

export function buildManualCheckRequest(draft: ManualCheckDraft): ManualCheckRequestDto {
  const checkedAtIso = draft.checkedAt.trim() === '' ? null : localDateTimeInputToIso(draft.checkedAt)
  const minMajor = draft.minOrderMajor.trim()
  const minCurr = draft.minOrderCurrency.trim().toUpperCase()
  const minMinor = minMajor !== '' && CURRENCY_RE.test(minCurr) ? majorToMinor(minMajor, minCurr) : null
  const conditionsNote = draft.conditionsNote.trim()
  const reasonCode = draft.reasonCode.trim()
  const note = draft.note.trim()

  const discount = draft.includeDiscount
    ? buildOfferBenefitInput({
        benefitKind: draft.discountKind,
        benefitValue: draft.discountValue,
        benefitCurrency: draft.discountCurrency,
        benefitDurationDays: draft.discountDurationDays,
        benefitLabel: draft.discountLabel,
      })
    : undefined

  return {
    status: draft.status,
    ...(checkedAtIso !== null ? { checked_at: checkedAtIso } : {}),
    customer_type: draft.customerType,
    platform: draft.platform,
    ...(discount !== undefined ? { discount } : {}),
    ...(minMinor !== null ? { min_order_minor: minMinor, min_order_currency: minCurr } : {}),
    ...(conditionsNote !== '' ? { conditions_note: conditionsNote } : {}),
    ...(reasonCode !== '' ? { reason_code: reasonCode } : {}),
    ...(note !== '' ? { note } : {}),
  }
}
