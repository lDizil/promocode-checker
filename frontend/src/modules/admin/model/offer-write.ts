import { isV1Uuid, minorToMajor, type V1CustomerType, type V1Platform } from '@/common/catalog-v1.ts'

import type {
  AdMarkingDto,
  AdminClockStart,
  AdminOfferAudience,
  AdminOfferAvailabilityStatus,
  AdminOfferPublicationStatus,
  AdminOfferRequirement,
  AdminOfferSourceKind,
  AdminOfferType,
  CreateOfferRequestDto,
  OfferBenefitInputDto,
  OfferBenefitKindInput,
  OfferConditionsInputDto,
  OfferEligibilityInputDto,
  OfferHowToGetStepInputDto,
  PublishSubmissionRequestDto,
  RejectSubmissionRequestDto,
} from '../api/admin.dto.ts'
import { validateAdminCategorySlug, type AdminSubmission } from './admin.ts'
import { isValidHttpUrl } from './merchant-patch.ts'
import { currencyDecimals, isoToLocalDateTimeInput, localDateTimeInputToIso, majorToMinor } from './promocode-patch.ts'

const ADMIN_OFFER_CODE_RE = /^[A-Z0-9_-]{2,64}$/
const DECIMAL_RE = /^[0-9]+(\.[0-9]+)?$/
const CURRENCY_RE = /^[A-Z]{3}$/
const INN_RE = /^\d{10}(\d{2})?$/

const MAX_BENEFIT_VALUE_LEN = 64
const MAX_BENEFIT_LABEL_LEN = 120
const MAX_TITLE_LEN = 300
const MAX_TEXT_LEN = 1000
const MAX_NOTE_LEN = 500
const MAX_SOURCE_NAME_LEN = 200
const MAX_PRODUCTS = 100
const MAX_PRODUCT_LEN = 200
const MAX_TAG_ITEMS = 50
const MAX_REGION_LEN = 32
const MAX_GOTCHAS = 30
const MAX_HOW_TO_GET_STEPS = 20
const MAX_ELIGIBILITY_SHORT_LEN = 100
const MAX_ELIGIBILITY_RULE_LEN = 300
const MAX_ADVERTISER_LEN = 200
const MAX_ERID_LEN = 100

export interface HowToGetStepDraft {
  id: string
  title: string
  description: string
}

export interface OfferWriteDraft {
  merchantId: string
  offerType: AdminOfferType
  publicationStatus: AdminOfferPublicationStatus
  code: string
  category: string
  isPersonal: boolean
  isOneTime: boolean

  benefitKind: OfferBenefitKindInput
  benefitValue: string
  benefitCurrency: string
  benefitDurationDays: string
  benefitLabel: string

  customerType: V1CustomerType
  platform: V1Platform
  minOrderMajor: string
  minOrderCurrency: string
  includeProductsText: string
  excludeProductsText: string
  stackableMode: 'unset' | 'none' | 'list'
  stackableWithText: string
  regionAllowText: string
  regionDenyText: string
  requirements: AdminOfferRequirement[]
  audience: AdminOfferAudience[]

  validFrom: string
  validUntil: string

  sourceKind: AdminOfferSourceKind | ''
  sourceName: string
  sourceUrl: string
  targetUrl: string

  title: string
  descriptionShort: string
  mechanicText: string
  availableInRf: AdminOfferAvailabilityStatus | ''
  availabilityReason: string
  clockStart: AdminClockStart | ''
  afterEnd: string
  gotchasText: string

  eligibilityEnabled: boolean
  eligibilityRegion: string
  eligibilityAccountType: string
  eligibilityAccountRule: string
  eligibilityDuration: string
  eligibilityRequirementsNote: string

  howToGet: HowToGetStepDraft[]

  adAdvertiser: string
  adInn: string
  adErid: string
}

export interface OfferWriteErrors {
  merchantId?: string
  code?: string
  category?: string
  personalPolicy?: string
  benefitValue?: string
  benefitCurrency?: string
  benefitDurationDays?: string
  benefitLabel?: string
  minOrderMajor?: string
  minOrderCurrency?: string
  includeProductsText?: string
  excludeProductsText?: string
  stackableWithText?: string
  regionAllowText?: string
  regionDenyText?: string
  validFrom?: string
  validUntil?: string
  sourceName?: string
  sourceUrl?: string
  targetUrl?: string
  title?: string
  descriptionShort?: string
  mechanicText?: string
  availabilityReason?: string
  afterEnd?: string
  gotchasText?: string
  eligibilityRegion?: string
  eligibilityAccountType?: string
  eligibilityAccountRule?: string
  eligibilityDuration?: string
  eligibilityRequirementsNote?: string
  howToGet?: string
  adAdvertiser?: string
  adInn?: string
  adErid?: string
}

function runeLength(value: string): number {
  return Array.from(value).length
}

export function parseLines(text: string): string[] {
  return text
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line !== '')
}

function parseCommaOrLines(text: string): string[] {
  return text
    .split(/[\n,]+/)
    .map((item) => item.trim())
    .filter((item) => item !== '')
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

function inferBenefitFromSubmissionValue(raw: string): {
  kind: OfferBenefitKindInput
  value: string
  currency: string
  label: string
} {
  const text = raw.trim()
  const lower = text.toLowerCase()
  if (lower.includes('бесплатн') && lower.includes('достав')) {
    return { kind: 'free_shipping', value: '', currency: '', label: '' }
  }
  const percentMatch = /(\d+(?:[.,]\d+)?)\s*%/.exec(text)
  if (percentMatch?.[1]) {
    const val = percentMatch[1].replace(',', '.')
    if (isPositiveDecimal(val) && isAtMost100(val)) {
      return { kind: 'percent', value: val, currency: '', label: '' }
    }
  }
  const amountMatch = /(\d+(?:[.,]\d+)?)\s*(?:₽|руб|rub|\$|usd|€|eur)?/i.exec(text)
  if (amountMatch?.[1]) {
    const val = amountMatch[1].replace(',', '.')
    if (isPositiveDecimal(val)) {
      const currency = /\$|usd/i.test(text) ? 'USD' : /€|eur/i.test(text) ? 'EUR' : 'RUB'
      return { kind: 'fixed', value: val, currency, label: '' }
    }
  }
  return { kind: 'percent', value: '', currency: '', label: text.slice(0, MAX_BENEFIT_LABEL_LEN) }
}

export function createEmptyOfferDraft(merchantId = ''): OfferWriteDraft {
  return {
    merchantId,
    offerType: 'promo_code',
    publicationStatus: 'published',
    code: '',
    category: 'food',
    isPersonal: false,
    isOneTime: false,

    benefitKind: 'percent',
    benefitValue: '',
    benefitCurrency: 'RUB',
    benefitDurationDays: '',
    benefitLabel: '',

    customerType: 'all',
    platform: 'both',
    minOrderMajor: '',
    minOrderCurrency: '',
    includeProductsText: '',
    excludeProductsText: '',
    stackableMode: 'unset',
    stackableWithText: '',
    regionAllowText: '',
    regionDenyText: '',
    requirements: [],
    audience: [],

    validFrom: '',
    validUntil: '',

    sourceKind: 'official_page',
    sourceName: '',
    sourceUrl: '',
    targetUrl: '',

    title: '',
    descriptionShort: '',
    mechanicText: '',
    availableInRf: '',
    availabilityReason: '',
    clockStart: '',
    afterEnd: '',
    gotchasText: '',

    eligibilityEnabled: false,
    eligibilityRegion: '',
    eligibilityAccountType: '',
    eligibilityAccountRule: '',
    eligibilityDuration: '',
    eligibilityRequirementsNote: '',

    howToGet: [],

    adAdvertiser: '',
    adInn: '',
    adErid: '',
  }
}

export function submissionToPublishDraft(submission: AdminSubmission): OfferWriteDraft {
  const inferred = inferBenefitFromSubmissionValue(submission.value)
  const minMajor =
    submission.minOrderMinor !== null
      ? String(minorToMajor(submission.minOrderMinor, 'RUB'))
      : submission.minOrder !== null
        ? String(submission.minOrder)
        : ''
  const minCurrency = minMajor !== '' ? 'RUB' : ''

  return {
    ...createEmptyOfferDraft(submission.merchantId ?? ''),
    offerType: 'promo_code',
    publicationStatus: 'published',
    code: submission.code,
    category: 'food',
    isPersonal: false,
    isOneTime: false,
    benefitKind: inferred.kind,
    benefitValue: inferred.value,
    benefitCurrency: inferred.currency || 'RUB',
    benefitLabel: inferred.label,
    customerType: submission.firstOrderOnly ? 'new' : 'all',
    platform: submission.appOnly ? 'app' : 'both',
    minOrderMajor: minMajor,
    minOrderCurrency: minCurrency,
    includeProductsText: submission.categoriesNote ?? '',
    validUntil: submission.expiresAtIso ? isoToLocalDateTimeInput(submission.expiresAtIso) : '',
    sourceKind: 'user_submission',
    sourceUrl: submission.sourceUrl ?? '',
    title: submission.value,
  }
}

function validateBenefitFields(
  draft: Pick<
    OfferWriteDraft,
    'offerType' | 'benefitKind' | 'benefitValue' | 'benefitCurrency' | 'benefitDurationDays' | 'benefitLabel'
  >,
  errors: OfferWriteErrors,
): void {
  const val = draft.benefitValue.trim().replace(',', '.')
  const curr = draft.benefitCurrency.trim().toUpperCase()
  const label = draft.benefitLabel.trim()
  const durRaw = draft.benefitDurationDays.trim()

  if (draft.benefitLabel.includes('\0') || runeLength(label) > MAX_BENEFIT_LABEL_LEN) {
    errors.benefitLabel = `Подпись выгоды не должна превышать ${MAX_BENEFIT_LABEL_LEN} символов`
  }

  if (durRaw !== '') {
    const durNum = Number(durRaw)
    if (!/^\d+$/.test(durRaw) || !Number.isSafeInteger(durNum) || durNum <= 0 || durNum > 2_147_483_647) {
      errors.benefitDurationDays = 'Укажите целое положительное число дней'
    }
  }

  if (draft.benefitKind === 'free_shipping') {
    return
  }

  if (draft.benefitKind === 'percent') {
    if (!isPositiveDecimal(val) || !isAtMost100(val)) {
      errors.benefitValue = 'Укажите процент больше 0 и не больше 100'
    }
    return
  }

  if (draft.benefitKind === 'credit') {
    if (!isPositiveDecimal(val)) {
      errors.benefitValue = 'Для бонусного счёта укажите сумму больше 0'
    }
    if (!CURRENCY_RE.test(curr)) {
      errors.benefitCurrency = 'Укажите 3-буквенный код валюты (например, RUB или USD)'
    }
    return
  }

  if (draft.benefitKind === 'quota') {
    if (val === '' && label === '') {
      errors.benefitLabel = 'Для квоты укажите числовое значение или текстовую подпись выгоды'
    } else if (val !== '' && !isNonNegativeDecimal(val)) {
      errors.benefitValue = 'Укажите неотрицательное десятичное число'
    }
    if (curr !== '' && !CURRENCY_RE.test(curr)) {
      errors.benefitCurrency = 'Код валюты должен состоять из 3 заглавных латинских букв'
    }
    return
  }

  // benefitKind === 'fixed'
  if (label === '' || draft.offerType === 'promo_code') {
    if (!isPositiveDecimal(val)) {
      errors.benefitValue = 'Укажите положительную сумму скидки'
    }
    if (!CURRENCY_RE.test(curr)) {
      errors.benefitCurrency = 'Укажите 3-буквенный код валюты (например, RUB)'
    }
  } else if (val !== '') {
    if (!isNonNegativeDecimal(val)) {
      errors.benefitValue = 'Укажите неотрицательное десятичное число'
    } else if (/[1-9]/.test(val) && !CURRENCY_RE.test(curr)) {
      errors.benefitCurrency = 'При сумме > 0 укажите 3-буквенный код валюты'
    } else if (curr !== '' && !CURRENCY_RE.test(curr)) {
      errors.benefitCurrency = 'Код валюты должен состоять из 3 заглавных латинских букв'
    }
  }
}

function validateTextListField(
  raw: string,
  items: readonly string[],
  maxItems: number,
  maxItemLen: number,
  label: string,
): string | undefined {
  if (raw.includes('\0')) return `${label}: недопустимый символ`
  if (items.length > maxItems) return `${label}: не более ${maxItems} элементов`
  for (const item of items) {
    if (runeLength(item) > maxItemLen) {
      return `${label}: элемент не должен превышать ${maxItemLen} символов`
    }
  }
  return undefined
}

function validateOfferWriteCommon(
  draft: OfferWriteDraft,
  options: { forbidPersonal: boolean; requireCode: boolean; allowedLegacyCategory?: string | null },
): OfferWriteErrors {
  const errors: OfferWriteErrors = {}

  if (!isV1Uuid(draft.merchantId.trim())) {
    errors.merchantId = 'Выберите магазин из списка или создайте новый'
  }

  if (options.forbidPersonal && (draft.isPersonal || draft.isOneTime)) {
    errors.personalPolicy = 'Персональные и одноразовые коды запрещено публиковать в открытый каталог'
  }

  const trimmedCode = draft.code.trim().toUpperCase()
  if (options.requireCode && trimmedCode === '') {
    errors.code = 'Для типа «Промокод» обязательно укажите код'
  } else if (trimmedCode !== '' && !ADMIN_OFFER_CODE_RE.test(trimmedCode)) {
    errors.code = 'Код: от 2 до 64 латинских букв, цифр, дефисов или подчёркиваний'
  }

  const categoryError = validateAdminCategorySlug(draft.category, {
    required: true,
    allowedLegacyCategory: options.allowedLegacyCategory,
  })
  if (categoryError) {
    errors.category = categoryError
  }

  validateBenefitFields(draft, errors)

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

  const incErr = validateTextListField(
    draft.includeProductsText,
    parseLines(draft.includeProductsText),
    MAX_PRODUCTS,
    MAX_PRODUCT_LEN,
    'Товары/категории',
  )
  if (incErr) errors.includeProductsText = incErr

  const excErr = validateTextListField(
    draft.excludeProductsText,
    parseLines(draft.excludeProductsText),
    MAX_PRODUCTS,
    MAX_PRODUCT_LEN,
    'Исключения',
  )
  if (excErr) errors.excludeProductsText = excErr

  if (draft.stackableMode === 'list') {
    const stackItems = parseLines(draft.stackableWithText)
    const stackErr = validateTextListField(
      draft.stackableWithText,
      stackItems,
      MAX_TAG_ITEMS,
      MAX_PRODUCT_LEN,
      'Совместимость',
    )
    if (stackErr) errors.stackableWithText = stackErr
  }

  const regAllowErr = validateTextListField(
    draft.regionAllowText,
    parseCommaOrLines(draft.regionAllowText),
    MAX_TAG_ITEMS,
    MAX_REGION_LEN,
    'Доступные регионы',
  )
  if (regAllowErr) errors.regionAllowText = regAllowErr

  const regDenyErr = validateTextListField(
    draft.regionDenyText,
    parseCommaOrLines(draft.regionDenyText),
    MAX_TAG_ITEMS,
    MAX_REGION_LEN,
    'Недоступные регионы',
  )
  if (regDenyErr) errors.regionDenyText = regDenyErr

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

  if (draft.sourceName.includes('\0') || runeLength(draft.sourceName) > MAX_SOURCE_NAME_LEN) {
    errors.sourceName = `Название источника не должно превышать ${MAX_SOURCE_NAME_LEN} символов`
  }

  if (draft.sourceUrl.trim() !== '' && !isValidHttpUrl(draft.sourceUrl)) {
    errors.sourceUrl = 'Нужен абсолютный HTTP(S)-адрес без логина и пароля (до 2048 символов)'
  }

  if (draft.targetUrl.trim() !== '' && !isValidHttpUrl(draft.targetUrl)) {
    errors.targetUrl = 'Нужен абсолютный HTTP(S)-адрес без логина и пароля (до 2048 символов)'
  }

  if (draft.title.includes('\0') || runeLength(draft.title) > MAX_TITLE_LEN) {
    errors.title = `Заголовок не должен превышать ${MAX_TITLE_LEN} символов`
  }
  if (draft.descriptionShort.includes('\0') || runeLength(draft.descriptionShort) > MAX_TEXT_LEN) {
    errors.descriptionShort = `Краткое описание не должно превышать ${MAX_TEXT_LEN} символов`
  }
  if (draft.mechanicText.includes('\0') || runeLength(draft.mechanicText) > MAX_TEXT_LEN) {
    errors.mechanicText = `Описание механики не должно превышать ${MAX_TEXT_LEN} символов`
  }

  if (draft.availabilityReason.includes('\0') || runeLength(draft.availabilityReason) > MAX_NOTE_LEN) {
    errors.availabilityReason = `Причина доступности не должна превышать ${MAX_NOTE_LEN} символов`
  } else if (draft.availabilityReason.trim() !== '' && draft.availableInRf === '') {
    errors.availabilityReason = 'Выберите статус доступности из РФ, чтобы указать пояснение'
  }

  if (draft.afterEnd.includes('\0') || runeLength(draft.afterEnd) > MAX_NOTE_LEN) {
    errors.afterEnd = `Поле «Что после окончания» не должно превышать ${MAX_NOTE_LEN} символов`
  }

  const gotchaErr = validateTextListField(
    draft.gotchasText,
    parseLines(draft.gotchasText),
    MAX_GOTCHAS,
    MAX_NOTE_LEN,
    'Подводные камни',
  )
  if (gotchaErr) errors.gotchasText = gotchaErr

  if (draft.eligibilityEnabled) {
    if (draft.eligibilityRegion.trim() === '') {
      errors.eligibilityRegion = 'Укажите регион программы'
    } else if (
      draft.eligibilityRegion.includes('\0') ||
      runeLength(draft.eligibilityRegion) > MAX_ELIGIBILITY_SHORT_LEN
    ) {
      errors.eligibilityRegion = `Не более ${MAX_ELIGIBILITY_SHORT_LEN} символов`
    }

    if (draft.eligibilityAccountType.trim() === '') {
      errors.eligibilityAccountType = 'Укажите тип аккаунта'
    } else if (
      draft.eligibilityAccountType.includes('\0') ||
      runeLength(draft.eligibilityAccountType) > MAX_ELIGIBILITY_SHORT_LEN
    ) {
      errors.eligibilityAccountType = `Не более ${MAX_ELIGIBILITY_SHORT_LEN} символов`
    }

    if (draft.eligibilityAccountRule.trim() === '') {
      errors.eligibilityAccountRule = 'Укажите правило для аккаунта'
    } else if (
      draft.eligibilityAccountRule.includes('\0') ||
      runeLength(draft.eligibilityAccountRule) > MAX_ELIGIBILITY_RULE_LEN
    ) {
      errors.eligibilityAccountRule = `Не более ${MAX_ELIGIBILITY_RULE_LEN} символов`
    }

    if (draft.eligibilityDuration.trim() === '') {
      errors.eligibilityDuration = 'Укажите срок действия программы'
    } else if (
      draft.eligibilityDuration.includes('\0') ||
      runeLength(draft.eligibilityDuration) > MAX_ELIGIBILITY_SHORT_LEN
    ) {
      errors.eligibilityDuration = `Не более ${MAX_ELIGIBILITY_SHORT_LEN} символов`
    }

    if (
      draft.eligibilityRequirementsNote.includes('\0') ||
      runeLength(draft.eligibilityRequirementsNote) > MAX_NOTE_LEN
    ) {
      errors.eligibilityRequirementsNote = `Примечание не должно превышать ${MAX_NOTE_LEN} символов`
    }
  }

  const nonEmptySteps = draft.howToGet.filter((s) => s.title.trim() !== '' || s.description.trim() !== '')
  if (nonEmptySteps.length > MAX_HOW_TO_GET_STEPS) {
    errors.howToGet = `Не более ${MAX_HOW_TO_GET_STEPS} шагов получения`
  } else {
    for (const step of nonEmptySteps) {
      if (step.title.includes('\0') || step.description.includes('\0')) {
        errors.howToGet = 'Шаги содержат недопустимые символы'
        break
      }
      if (step.title.trim() === '') {
        errors.howToGet = 'У каждого шага должен быть заполнен заголовок'
        break
      }
      if (runeLength(step.title) > MAX_TITLE_LEN || runeLength(step.description) > MAX_TEXT_LEN) {
        errors.howToGet = 'Превышена максимальная длина заголовка (300) или описания шага (1000)'
        break
      }
    }
  }

  const adv = draft.adAdvertiser.trim()
  const inn = draft.adInn.trim()
  const erid = draft.adErid.trim()
  if (adv !== '' || inn !== '' || erid !== '') {
    if (adv === '') {
      errors.adAdvertiser = 'Укажите рекламодателя'
    } else if (draft.adAdvertiser.includes('\0') || runeLength(draft.adAdvertiser) > MAX_ADVERTISER_LEN) {
      errors.adAdvertiser = `Не более ${MAX_ADVERTISER_LEN} символов`
    }
    if (!INN_RE.test(inn)) {
      errors.adInn = 'ИНН должен содержать ровно 10 или 12 цифр'
    }
    if (erid === '') {
      errors.adErid = 'Укажите токен маркировки (erid)'
    } else if (draft.adErid.includes('\0') || runeLength(draft.adErid) > MAX_ERID_LEN) {
      errors.adErid = `erid не должен превышать ${MAX_ERID_LEN} символов`
    }
  }

  return errors
}

export function validatePublishSubmissionDraft(
  draft: OfferWriteDraft,
  options?: { allowedLegacyCategory?: string | null },
): OfferWriteErrors {
  return validateOfferWriteCommon(draft, {
    forbidPersonal: true,
    requireCode: draft.offerType === 'promo_code',
    allowedLegacyCategory: options?.allowedLegacyCategory,
  })
}

export function validateCreateOfferDraft(
  draft: OfferWriteDraft,
  options?: { allowedLegacyCategory?: string | null },
): OfferWriteErrors {
  return validateOfferWriteCommon(draft, {
    forbidPersonal: draft.publicationStatus === 'published',
    requireCode: draft.offerType === 'promo_code',
    allowedLegacyCategory: options?.allowedLegacyCategory,
  })
}

export function hasOfferWriteErrors(errors: OfferWriteErrors): boolean {
  return Object.values(errors).some(Boolean)
}

export function buildOfferBenefitInput(
  draft: Pick<
    OfferWriteDraft,
    'benefitKind' | 'benefitValue' | 'benefitCurrency' | 'benefitDurationDays' | 'benefitLabel'
  >,
): OfferBenefitInputDto {
  const val = draft.benefitValue.trim().replace(',', '.')
  const curr = draft.benefitCurrency.trim().toUpperCase()
  const label = draft.benefitLabel.trim()
  const durRaw = draft.benefitDurationDays.trim()
  const durationDays = durRaw !== '' ? Number(durRaw) : undefined

  const base: OfferBenefitInputDto = {
    kind: draft.benefitKind,
    ...(durationDays !== undefined ? { duration_days: durationDays } : {}),
    ...(label !== '' ? { label } : {}),
  }

  if (draft.benefitKind === 'free_shipping') {
    return base
  }
  if (draft.benefitKind === 'percent') {
    return { ...base, value: val }
  }
  if (draft.benefitKind === 'credit') {
    return { ...base, value: val, currency: curr }
  }
  if (draft.benefitKind === 'quota') {
    return {
      ...base,
      ...(val !== '' ? { value: val } : {}),
      ...(curr !== '' ? { currency: curr } : {}),
    }
  }
  return {
    ...base,
    ...(val !== '' ? { value: val } : {}),
    ...(val !== '' && CURRENCY_RE.test(curr) && (/[1-9]/.test(val) || label === '') ? { currency: curr } : {}),
  }
}

function buildOfferConditionsInput(draft: OfferWriteDraft): OfferConditionsInputDto {
  const minMajor = draft.minOrderMajor.trim()
  const minCurr = draft.minOrderCurrency.trim().toUpperCase()
  const minMinor = minMajor !== '' && CURRENCY_RE.test(minCurr) ? majorToMinor(minMajor, minCurr) : null
  const includeProducts = parseLines(draft.includeProductsText)
  const excludeProducts = parseLines(draft.excludeProductsText)
  const regionAllow = parseCommaOrLines(draft.regionAllowText)
  const regionDeny = parseCommaOrLines(draft.regionDenyText)

  const stackableWith =
    draft.stackableMode === 'none'
      ? []
      : draft.stackableMode === 'list'
        ? parseLines(draft.stackableWithText)
        : undefined

  return {
    customer_type: draft.customerType,
    platform: draft.platform,
    ...(minMinor !== null ? { min_order_minor: minMinor, min_order_currency: minCurr } : {}),
    ...(includeProducts.length > 0 ? { include_products: includeProducts } : {}),
    ...(excludeProducts.length > 0 ? { exclude_products: excludeProducts } : {}),
    ...(stackableWith !== undefined ? { stackable_with: stackableWith } : {}),
    ...(regionAllow.length > 0 ? { region_allow: regionAllow } : {}),
    ...(regionDeny.length > 0 ? { region_deny: regionDeny } : {}),
    ...(draft.requirements.length > 0 ? { requirements: draft.requirements } : {}),
    ...(draft.audience.length > 0 ? { audience: draft.audience } : {}),
  }
}

function buildSharedOfferDetails(draft: OfferWriteDraft) {
  const title = draft.title.trim()
  const descriptionShort = draft.descriptionShort.trim()
  const mechanicText = draft.mechanicText.trim()
  const availabilityReason = draft.availabilityReason.trim()
  const afterEnd = draft.afterEnd.trim()
  const gotchas = parseLines(draft.gotchasText)
  const targetUrl = draft.targetUrl.trim()
  const sourceName = draft.sourceName.trim()

  const eligibility: OfferEligibilityInputDto | undefined = draft.eligibilityEnabled
    ? {
        region: draft.eligibilityRegion.trim(),
        account_type: draft.eligibilityAccountType.trim(),
        account_rule: draft.eligibilityAccountRule.trim(),
        duration: draft.eligibilityDuration.trim(),
        ...(draft.eligibilityRequirementsNote.trim() !== ''
          ? { requirements_note: draft.eligibilityRequirementsNote.trim() }
          : {}),
      }
    : undefined

  const howToGet: OfferHowToGetStepInputDto[] = draft.howToGet
    .filter((step) => step.title.trim() !== '')
    .map((step) => ({
      title: step.title.trim(),
      ...(step.description.trim() !== '' ? { description: step.description.trim() } : {}),
    }))

  const adv = draft.adAdvertiser.trim()
  const inn = draft.adInn.trim()
  const erid = draft.adErid.trim()
  const adMarking: AdMarkingDto | undefined =
    adv !== '' && inn !== '' && erid !== '' ? { advertiser: adv, inn, erid } : undefined

  return {
    ...(title !== '' ? { title } : {}),
    ...(descriptionShort !== '' ? { description_short: descriptionShort } : {}),
    ...(mechanicText !== '' ? { mechanic_text: mechanicText } : {}),
    ...(draft.availableInRf !== '' ? { available_in_rf: draft.availableInRf } : {}),
    ...(availabilityReason !== '' ? { availability_reason: availabilityReason } : {}),
    ...(draft.clockStart !== '' ? { clock_start: draft.clockStart } : {}),
    ...(afterEnd !== '' ? { after_end: afterEnd } : {}),
    ...(gotchas.length > 0 ? { gotchas } : {}),
    ...(eligibility !== undefined ? { eligibility } : {}),
    ...(howToGet.length > 0 ? { how_to_get: howToGet } : {}),
    ...(targetUrl !== '' ? { target_url: targetUrl } : {}),
    ...(sourceName !== '' ? { source_name: sourceName } : {}),
    ...(adMarking !== undefined ? { ad_marking: adMarking } : {}),
  }
}

export function buildPublishSubmissionRequest(draft: OfferWriteDraft): PublishSubmissionRequestDto {
  const code = draft.code.trim().toUpperCase()
  const validFrom = localDateTimeInputToIso(draft.validFrom)
  const validUntil = localDateTimeInputToIso(draft.validUntil)
  const sourceUrl = draft.sourceUrl.trim()

  return {
    merchant_id: draft.merchantId.trim(),
    offer_type: draft.offerType,
    code: code !== '' ? code : null,
    category: draft.category.trim(),
    benefit: buildOfferBenefitInput(draft),
    conditions: buildOfferConditionsInput(draft),
    ...(validFrom !== null ? { valid_from: validFrom } : {}),
    valid_until: validUntil,
    source_url: sourceUrl !== '' ? sourceUrl : null,
    is_personal: false,
    is_one_time: false,
    ...buildSharedOfferDetails(draft),
  }
}

export function buildCreateOfferRequest(draft: OfferWriteDraft): CreateOfferRequestDto {
  const code = draft.code.trim().toUpperCase()
  const validFrom = localDateTimeInputToIso(draft.validFrom)
  const validUntil = localDateTimeInputToIso(draft.validUntil)
  const sourceUrl = draft.sourceUrl.trim()

  return {
    merchant_id: draft.merchantId.trim(),
    offer_type: draft.offerType,
    ...(code !== '' ? { code } : {}),
    category: draft.category.trim(),
    benefit: buildOfferBenefitInput(draft),
    conditions: buildOfferConditionsInput(draft),
    ...(validFrom !== null ? { valid_from: validFrom } : {}),
    ...(validUntil !== null ? { valid_until: validUntil } : {}),
    ...(draft.sourceKind !== '' ? { source_kind: draft.sourceKind } : {}),
    ...(sourceUrl !== '' ? { source_url: sourceUrl } : {}),
    is_personal: draft.publicationStatus === 'published' ? false : draft.isPersonal,
    is_one_time: draft.publicationStatus === 'published' ? false : draft.isOneTime,
    publication_status: draft.publicationStatus,
    ...buildSharedOfferDetails(draft),
  }
}

export function validateRejectReason(reason: string): string | null {
  if (reason.includes('\0')) return 'Причина содержит недопустимый символ'
  const trimmed = reason.trim()
  if (trimmed === '') return 'Укажите причину отклонения заявки'
  if (runeLength(reason) > MAX_NOTE_LEN) {
    return `Причина не должна превышать ${MAX_NOTE_LEN} символов`
  }
  return null
}

export function buildRejectSubmissionRequest(reason: string): RejectSubmissionRequestDto {
  return { reason: reason.trim() }
}
