import { isMockApi } from '@/common/api-mode.ts'
import { minorToMajor } from '@/common/catalog-v1.ts'
import { ApiError } from '@/common/http.ts'

import type {
  CreatePublicCheckRequestDto,
  PublicCheckCustomerType,
  PublicCheckDiscountDto,
  PublicCheckMerchantDto,
  PublicCheckMerchantsResponseDto,
  PublicCheckPlatform,
  PublicCheckResponseDto,
  PublicCheckStatus,
} from '../api/check.dto.ts'

export const PUBLIC_CHECK_DEFAULT_REGION = 'RU-MOW'
export const PUBLIC_CHECK_POLL_INTERVAL_MS = 2000
export const PUBLIC_CHECK_CODE_PATTERN = /^[A-Z0-9_-]{2,64}$/

const MAX_REGION_LEN = 32
const REGION_FORBIDDEN_RE = /[\s\p{Cc}]/u

const RU_NUMBER_FORMATTER = new Intl.NumberFormat('ru-RU', {
  maximumFractionDigits: 2,
})

const RU_DATE_TIME_FORMATTER = new Intl.DateTimeFormat('ru-RU', {
  day: '2-digit',
  month: '2-digit',
  year: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
})

const CURRENCY_SYMBOLS: Record<string, string> = {
  RUB: '₽',
  USD: '$',
  EUR: '€',
}

const DEFAULT_PLATFORMS: readonly PublicCheckPlatform[] = ['web', 'mobile_web', 'app']
const DEFAULT_CUSTOMER_TYPES: readonly PublicCheckCustomerType[] = ['all', 'new', 'existing']

export const PUBLIC_CHECK_PLATFORM_LABELS: Record<PublicCheckPlatform, string> = {
  web: 'На сайте',
  mobile_web: 'Мобильный сайт',
  app: 'В приложении',
}

export const PUBLIC_CHECK_CUSTOMER_TYPE_LABELS: Record<PublicCheckCustomerType, string> = {
  all: 'Для всех',
  new: 'Первый заказ',
  existing: 'Повторный заказ',
}

export const PUBLIC_CHECK_STATUS_LABELS: Record<PublicCheckStatus, string> = {
  queued: 'На проверке',
  running: 'На проверке',
  applied: 'Применился',
  rejected: 'Не подошёл по условиям',
  inconclusive: 'Не удалось проверить',
}

export const PUBLIC_CHECK_REJECT_REASON_LABELS: Record<string, string> = {
  expired: 'Срок действия промокода истёк',
  min_order: 'Не выполнена минимальная сумма заказа',
  products: 'Не действует на товары в тестовой корзине',
  new_customers: 'Только для новых покупателей или первого заказа',
  not_stackable: 'Не суммируется с другими скидками',
  smaller_discount: 'Фактическая скидка меньше заявленной',
  region_unavailable: 'Промокод недоступен в выбранном регионе',
  other: 'Магазин отклонил промокод по условиям акции',
}

export const PUBLIC_CHECK_INCONCLUSIVE_REASON_LABELS: Record<string, string> = {
  captcha: 'Магазин запросил капчу (антибот-проверка)',
  session_banned: 'Тестовая сессия временно ограничена магазином',
  needs_reauth: 'Тестовой сессии магазина требуется повторная авторизация',
  no_healthy_session: 'Свободные тестовые сессии магазина временно заняты',
  timeout: 'Магазин не успел ответить вовремя',
  shop_unavailable: 'Сайт магазина временно недоступен',
  cancelled: 'Проверка была отменена',
  internal_error: 'Технический сбой во время проверки',
}

export interface PublicCheckMerchant {
  id: string
  name: string
  slug: string
  siteUrl: string
  logoUrl: string | null
  verificationEnabled: boolean
  available: boolean
  platforms: readonly PublicCheckPlatform[]
  customerTypes: readonly PublicCheckCustomerType[]
  regions: readonly string[]
}

export interface PublicCheckMerchants {
  enabled: boolean
  items: readonly PublicCheckMerchant[]
}

export interface PublicCheck {
  id: string
  merchantId: string
  merchantName: string
  code: string
  offerId: string | null
  isInCatalog: boolean
  status: PublicCheckStatus
  cached: boolean
  coalesced: boolean
  platform: PublicCheckPlatform
  customerType: PublicCheckCustomerType
  region: string
  discount: PublicCheckDiscountDto | null
  rejectReason: string | null
  rawReason: string | null
  inconclusiveReason: string | null
  conditionsNote: string | null
  createdAt: Date
  startedAt: Date | null
  finishedAt: Date | null
}

export interface PublicCheckDraft {
  merchantId: string
  code: string
  platform: PublicCheckPlatform
  customerType: PublicCheckCustomerType
  region: string
}

export interface PublicCheckFormErrors {
  merchantId?: string
  code?: string
  region?: string
}

export interface PublicCheckPollingState {
  data?: { status: PublicCheckStatus }
  error: unknown
}

export type PublicCheckErrorKind =
  | 'rate-limit'
  | 'personal-code'
  | 'unavailable'
  | 'unsupported'
  | 'not-found'
  | 'validation'
  | 'forbidden'
  | 'generic'

export interface PublicCheckErrorInfo {
  kind: PublicCheckErrorKind
  message: string
  retryAfterSeconds: number | null
}

export interface SubmitPrefillSearch {
  m: string
  code: string
  value?: string
}

export interface CatalogOfferLinkParams {
  slug: string
  offerId: string
}

export function toPublicCheckMerchant(dto: PublicCheckMerchantDto): PublicCheckMerchant {
  return {
    id: dto.id,
    name: dto.name,
    slug: dto.slug,
    siteUrl: dto.site_url,
    logoUrl: dto.logo_url ? dto.logo_url : null,
    verificationEnabled: dto.verification_enabled,
    available: dto.available,
    platforms: dto.platforms,
    customerTypes: dto.customer_types,
    regions: dto.regions,
  }
}

export function toPublicCheckMerchants(dto: PublicCheckMerchantsResponseDto): PublicCheckMerchants {
  return {
    enabled: dto.enabled,
    items: dto.items.map(toPublicCheckMerchant),
  }
}

export function toPublicCheck(dto: PublicCheckResponseDto): PublicCheck {
  return {
    id: dto.id,
    merchantId: dto.merchant_id,
    merchantName: dto.merchant_name,
    code: dto.code,
    offerId: dto.offer_id ?? null,
    isInCatalog: dto.is_in_catalog,
    status: dto.status,
    cached: dto.cached,
    coalesced: dto.coalesced,
    platform: dto.platform,
    customerType: dto.customer_type,
    region: dto.region,
    discount: dto.discount ?? null,
    rejectReason: dto.reject_reason ?? null,
    rawReason: dto.raw_reason ?? null,
    inconclusiveReason: dto.inconclusive_reason ?? null,
    conditionsNote: dto.conditions_note ?? null,
    createdAt: new Date(dto.created_at),
    startedAt: dto.started_at ? new Date(dto.started_at) : null,
    finishedAt: dto.finished_at ? new Date(dto.finished_at) : null,
  }
}

export function isPublicCheckActive(status: PublicCheckStatus): boolean {
  return status === 'queued' || status === 'running'
}

export function isPublicCheckTerminal(status: PublicCheckStatus): boolean {
  return status === 'applied' || status === 'rejected' || status === 'inconclusive'
}

export function getPublicCheckRefetchInterval(state: PublicCheckPollingState): number | false {
  if (state.error !== null && state.error !== undefined) {
    return false
  }
  const status = state.data?.status
  return status && isPublicCheckActive(status) ? PUBLIC_CHECK_POLL_INTERVAL_MS : false
}

export function isMerchantCheckable(merchant: Pick<PublicCheckMerchant, 'verificationEnabled' | 'available'>): boolean {
  return merchant.verificationEnabled && merchant.available
}

export function getAvailablePlatforms(
  merchant: Pick<PublicCheckMerchant, 'platforms'> | null | undefined,
): readonly PublicCheckPlatform[] {
  if (!merchant || merchant.platforms.length === 0) return DEFAULT_PLATFORMS
  return merchant.platforms
}

export function getAvailableCustomerTypes(
  merchant: Pick<PublicCheckMerchant, 'customerTypes'> | null | undefined,
): readonly PublicCheckCustomerType[] {
  if (!merchant || merchant.customerTypes.length === 0) return DEFAULT_CUSTOMER_TYPES
  return merchant.customerTypes
}

export function selectDefaultMerchantId(merchants: readonly PublicCheckMerchant[], preferred?: string | null): string {
  const trimmed = preferred?.trim().toLowerCase() ?? ''
  if (trimmed) {
    const matched = merchants.find(
      (m) =>
        isMerchantCheckable(m) &&
        (m.id.toLowerCase() === trimmed || m.slug.toLowerCase() === trimmed || m.name.toLowerCase() === trimmed),
    )
    if (matched) return matched.id
  }
  const firstAvailable = merchants.find(isMerchantCheckable)
  return firstAvailable?.id ?? ''
}

export function createPublicCheckDraft(
  merchants: readonly PublicCheckMerchant[],
  options?: { initialMerchant?: string; initialCode?: string },
): PublicCheckDraft {
  const merchantId = selectDefaultMerchantId(merchants, options?.initialMerchant)
  const merchant = merchants.find((m) => m.id === merchantId) ?? null
  const platforms = getAvailablePlatforms(merchant)
  const customerTypes = getAvailableCustomerTypes(merchant)
  const defaultCustomerType: PublicCheckCustomerType = customerTypes.includes('all') ? 'all' : customerTypes[0]!

  return {
    merchantId,
    code: options?.initialCode ? options.initialCode.trim().toUpperCase().slice(0, 64) : '',
    platform: platforms[0]!,
    customerType: defaultCustomerType,
    region: merchant?.regions[0] ?? PUBLIC_CHECK_DEFAULT_REGION,
  }
}

export function reconcileDraftForMerchant(
  draft: PublicCheckDraft,
  merchant: PublicCheckMerchant | null | undefined,
): PublicCheckDraft {
  if (!merchant) {
    return { ...draft, merchantId: '' }
  }
  const platforms = getAvailablePlatforms(merchant)
  const customerTypes = getAvailableCustomerTypes(merchant)
  const platform = platforms.includes(draft.platform) ? draft.platform : platforms[0]!
  const customerType = customerTypes.includes(draft.customerType)
    ? draft.customerType
    : customerTypes.includes('all')
      ? 'all'
      : customerTypes[0]!
  const region =
    merchant.regions.length > 0 && (draft.region.trim() === '' || !merchant.regions.includes(draft.region.trim()))
      ? merchant.regions[0]!
      : draft.region

  return {
    ...draft,
    merchantId: merchant.id,
    platform,
    customerType,
    region,
  }
}

export function resolveEffectiveCheckDraft(
  draft: PublicCheckDraft,
  merchants: readonly PublicCheckMerchant[],
  initialMerchant?: string,
): PublicCheckDraft {
  const resolvedMerchantId =
    draft.merchantId && merchants.some((m) => m.id === draft.merchantId && isMerchantCheckable(m))
      ? draft.merchantId
      : selectDefaultMerchantId(merchants, initialMerchant)

  const selectedMerchant = merchants.find((m) => m.id === resolvedMerchantId) ?? null
  if (!selectedMerchant) {
    return { ...draft, merchantId: '' }
  }

  // When merchants finish loading asynchronously or the previously selected merchant disappears,
  // reconcile platform, customerType, AND region to the resolved merchant's capabilities.
  if (draft.merchantId !== resolvedMerchantId) {
    return reconcileDraftForMerchant(draft, selectedMerchant)
  }

  const platforms = getAvailablePlatforms(selectedMerchant)
  const customerTypes = getAvailableCustomerTypes(selectedMerchant)
  const platform = platforms.includes(draft.platform) ? draft.platform : platforms[0]!
  const customerType = customerTypes.includes(draft.customerType)
    ? draft.customerType
    : customerTypes.includes('all')
      ? 'all'
      : customerTypes[0]!

  return {
    ...draft,
    merchantId: resolvedMerchantId,
    platform,
    customerType,
  }
}

export function validatePublicCheckDraft(
  draft: PublicCheckDraft,
  merchants: readonly PublicCheckMerchant[],
): PublicCheckFormErrors {
  const errors: PublicCheckFormErrors = {}
  const merchant = merchants.find((m) => m.id === draft.merchantId)

  if (!draft.merchantId || !merchant) {
    errors.merchantId = 'Выберите магазин из доступного списка'
  } else if (!isMerchantCheckable(merchant)) {
    errors.merchantId = 'Для этого магазина проверка временно недоступна'
  }

  const normalizedCode = draft.code.trim().toUpperCase()
  if (!normalizedCode) {
    errors.code = 'Введите промокод'
  } else if (!PUBLIC_CHECK_CODE_PATTERN.test(normalizedCode)) {
    errors.code = 'Код — от 2 до 64 символов: латинские буквы, цифры, дефис или подчёркивание'
  }

  const trimmedRegion = draft.region.trim()
  if (trimmedRegion !== '') {
    if (Array.from(trimmedRegion).length > MAX_REGION_LEN || REGION_FORBIDDEN_RE.test(trimmedRegion)) {
      errors.region = `Код региона не должен содержать пробелов и превышать ${MAX_REGION_LEN} символа`
    }
  }

  return errors
}

export function hasPublicCheckErrors(errors: PublicCheckFormErrors): boolean {
  return Object.values(errors).some(Boolean)
}

export function buildCreatePublicCheckRequest(draft: PublicCheckDraft): CreatePublicCheckRequestDto {
  const region = draft.region.trim()
  return {
    merchant_id: draft.merchantId,
    code: draft.code.trim().toUpperCase(),
    platform: draft.platform,
    customer_type: draft.customerType,
    ...(region !== '' ? { region } : {}),
  }
}

export function formatPublicCheckDiscount(discount: PublicCheckDiscountDto | null | undefined): string | null {
  if (!discount) return null

  const parts: string[] = []
  if (typeof discount.percent === 'number' && Number.isFinite(discount.percent) && discount.percent > 0) {
    parts.push(`−${RU_NUMBER_FORMATTER.format(discount.percent)}%`)
  }
  if (typeof discount.minor === 'number' && Number.isFinite(discount.minor) && discount.minor > 0) {
    const currency = discount.currency?.trim().toUpperCase() || 'RUB'
    const major = minorToMajor(discount.minor, currency)
    const symbol = CURRENCY_SYMBOLS[currency] ?? currency
    parts.push(`−${RU_NUMBER_FORMATTER.format(major)}\u00a0${symbol}`)
  }

  if (parts.length === 0) return null
  if (parts.length === 2) return `${parts[0]} (${parts[1]})`
  return parts[0]!
}

export function formatPublicCheckRejectReason(reason: string | null | undefined): string {
  const normalized = reason?.trim().toLowerCase() ?? ''
  if (normalized === '') return 'Магазин отклонил промокод по условиям акции'
  return PUBLIC_CHECK_REJECT_REASON_LABELS[normalized] ?? `Причина отказа: ${reason?.trim()}`
}

export function formatPublicCheckInconclusiveReason(reason: string | null | undefined): string {
  const normalized = reason?.trim().toLowerCase() ?? ''
  if (normalized === '') return 'Не удалось получить однозначный результат проверки'
  return PUBLIC_CHECK_INCONCLUSIVE_REASON_LABELS[normalized] ?? `Причина: ${reason?.trim()}`
}

export function formatPublicCheckDateTime(date: Date): string {
  return RU_DATE_TIME_FORMATTER.format(date)
}

export function formatRetryCountdown(seconds: number): string {
  const safe = Math.max(1, Math.ceil(seconds))
  if (safe < 60) {
    return `${safe} сек.`
  }
  if (safe < 3600) {
    return `${Math.ceil(safe / 60)} мин.`
  }
  return `${Math.ceil(safe / 3600)} ч.`
}

export function formatRateLimitMessage(retryAfterSeconds: number | null): string {
  return retryAfterSeconds !== null && retryAfterSeconds > 0
    ? `Слишком много проверок. Попробуйте через ${formatRetryCountdown(retryAfterSeconds)}`
    : 'Достигнут лимит проверок. Попробуйте позже'
}

export function computeRemainingRetrySeconds(retryUntilMs: number | null, nowMs: number = Date.now()): number {
  if (retryUntilMs === null) return 0
  const diffMs = retryUntilMs - nowMs
  if (diffMs <= 0) return 0
  return Math.ceil(diffMs / 1000)
}

export function resolveActiveSubmitError(
  submitError: PublicCheckErrorInfo | null,
  retryUntilMs: number | null,
  nowMs: number = Date.now(),
): { error: PublicCheckErrorInfo | null; remainingSeconds: number } {
  if (!submitError) {
    return { error: null, remainingSeconds: 0 }
  }
  if (submitError.kind === 'rate-limit' && retryUntilMs !== null) {
    const remainingSeconds = computeRemainingRetrySeconds(retryUntilMs, nowMs)
    if (remainingSeconds <= 0) {
      return { error: null, remainingSeconds: 0 }
    }
    return {
      error: {
        ...submitError,
        retryAfterSeconds: remainingSeconds,
        message: formatRateLimitMessage(remainingSeconds),
      },
      remainingSeconds,
    }
  }
  return { error: submitError, remainingSeconds: 0 }
}

export function formatPublicCheckOfflineError(): PublicCheckErrorInfo {
  return {
    kind: 'unavailable',
    message: 'Нет соединения с интернетом. Проверьте сеть и попробуйте ещё раз',
    retryAfterSeconds: null,
  }
}

export function formatPublicCheckError(error: unknown, context: 'create' | 'poll' = 'create'): PublicCheckErrorInfo {
  if (error instanceof ApiError) {
    const raw = error.serverMessage?.trim() ?? ''
    const lower = raw.toLowerCase()

    if (error.status === 429) {
      const retry = error.retryAfterSeconds ?? null
      return { kind: 'rate-limit', message: formatRateLimitMessage(retry), retryAfterSeconds: retry }
    }

    if (error.status === 409) {
      if (lower.includes('персональн') || lower.includes('personal') || lower.includes('one-time')) {
        return {
          kind: 'personal-code',
          message: 'Персональные и одноразовые промокоды нельзя проверять автоматически',
          retryAfterSeconds: null,
        }
      }
      if (lower.includes('archived')) {
        return {
          kind: 'unavailable',
          message: 'Этот магазин сейчас недоступен для проверки',
          retryAfterSeconds: null,
        }
      }
      return {
        kind: 'generic',
        message: 'Не удалось запустить проверку. Обновите страницу и попробуйте снова',
        retryAfterSeconds: null,
      }
    }

    if (error.status === 503) {
      return {
        kind: 'unavailable',
        message:
          raw === 'Проверка временно недоступна'
            ? 'Проверка временно недоступна'
            : 'Проверка временно недоступна — попробуйте позже или выберите другой магазин',
        retryAfterSeconds: null,
      }
    }

    if (error.status === 422) {
      return {
        kind: 'unsupported',
        message: 'Автоматическая проверка для выбранного магазина или платформы сейчас недоступна',
        retryAfterSeconds: null,
      }
    }

    if (error.status === 404) {
      return {
        kind: 'not-found',
        message:
          context === 'poll'
            ? 'Проверка не найдена или больше недоступна'
            : 'Выбранный магазин не найден или скрыт из каталога',
        retryAfterSeconds: null,
      }
    }

    if (error.status === 403) {
      return {
        kind: 'forbidden',
        message: 'Запрос отклонён проверкой безопасности. Обновите страницу и попробуйте снова',
        retryAfterSeconds: null,
      }
    }

    if (error.status === 400) {
      if (lower.includes('code')) {
        return {
          kind: 'validation',
          message: 'Проверьте промокод: от 2 до 64 латинских букв, цифр, дефиса или подчёркивания',
          retryAfterSeconds: null,
        }
      }
      if (lower.includes('region')) {
        return {
          kind: 'validation',
          message: 'Некорректный код региона (до 32 символов без пробелов)',
          retryAfterSeconds: null,
        }
      }
      return {
        kind: 'validation',
        message: 'Проверьте введённые параметры и попробуйте ещё раз',
        retryAfterSeconds: null,
      }
    }
  }

  return {
    kind: 'generic',
    message:
      context === 'poll'
        ? 'Не удалось обновить статус проверки. Попробуйте повторить запрос'
        : 'Не удалось запустить проверку. Попробуйте ещё раз',
    retryAfterSeconds: null,
  }
}

export function buildSubmitPrefillParams(
  check: Pick<PublicCheck, 'merchantId' | 'merchantName' | 'code' | 'discount'>,
  options?: { mockMode?: boolean },
): SubmitPrefillSearch {
  const mockMode = options?.mockMode ?? isMockApi
  const discountLabel = formatPublicCheckDiscount(check.discount)
  return {
    // Live /api/v1/merchants uses merchant UUID as route/prefill slug; mock catalog matches by name or human slug.
    m: mockMode ? check.merchantName : check.merchantId,
    code: check.code,
    ...(discountLabel ? { value: discountLabel } : {}),
  }
}

export function resolveCatalogOfferParams(
  check: Pick<PublicCheck, 'merchantId' | 'offerId' | 'isInCatalog'>,
  merchantSlug?: string | null,
  options?: { mockMode?: boolean },
): CatalogOfferLinkParams | null {
  if (!check.isInCatalog || !check.offerId) return null
  const mockMode = options?.mockMode ?? isMockApi
  const slug = mockMode ? merchantSlug?.trim() || check.merchantId : check.merchantId
  return { slug, offerId: check.offerId }
}
