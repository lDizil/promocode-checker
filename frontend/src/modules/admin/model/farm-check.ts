import { isV1Uuid, minorToMajor, type V1CustomerType, type V1Platform, type V1PromoCode } from '@/common/catalog-v1.ts'

import {
  isAdminApiError,
  type AdminCheckStatus,
  type AdminFarmCapabilityMerchantDto,
  type AdminFarmCheckDiscountDto,
  type AdminFarmCheckDto,
  type AdminMerchantVisibility,
  type AdminOfferType,
  type AdminVerificationCapabilitiesDto,
  type AdminVerificationMethod,
  type FarmCheckMethod,
  type FarmCheckStatus,
  type FarmCustomerType,
  type FarmPlatform,
  type StartAdminFarmCheckRequestDto,
} from '../api/admin.dto.ts'
import type { AdminMerchant, AdminOffer, AdminSubmission, StaffMerchant } from './admin.ts'

export const FARM_DEFAULT_REGION = 'RU-MOW'
export const FARM_CHECK_POLL_INTERVAL_MS = 1_500

const MAX_REGION_LEN = 32
const REGION_FORBIDDEN_RE = /[\s\p{Cc}]/u

const ALL_FARM_PLATFORMS: readonly FarmPlatform[] = ['web', 'mobile_web', 'app']
const ALL_FARM_CUSTOMER_TYPES: readonly FarmCustomerType[] = ['all', 'new', 'existing']

const RU_NUMBER_FORMATTER = new Intl.NumberFormat('ru-RU', {
  maximumFractionDigits: 2,
})

const CURRENCY_SYMBOLS: Readonly<Record<string, string>> = {
  RUB: '₽',
  USD: '$',
  EUR: '€',
  KZT: '₸',
  BYN: 'BYN',
}

const CANONICAL_SLUGS_BY_HOST: Readonly<Record<string, string>> = {
  'lavka.yandex.ru': 'yandex-lavka',
  'eda.yandex.ru': 'yandex-eda',
  'kuper.ru': 'kuper',
  'vkusvill.ru': 'vkusvill',
  'samokat.ru': 'samokat',
  'magnit.ru': 'magnit',
  '5ka.ru': 'pyaterochka',
  'ozon.ru': 'ozon',
  'wildberries.ru': 'wildberries',
}

export interface AdminFarmCapabilityMerchant {
  merchantSlug: string
  displayName: string
  platforms: readonly FarmPlatform[]
  customerTypes: readonly FarmCustomerType[]
  regions: readonly string[]
  available: boolean
  circuitState: string
  healthySessions: number
  onlineSlots: number
}

export type FarmMerchantCapability = AdminFarmCapabilityMerchant

export interface AdminVerificationCapabilities {
  enabled: boolean
  merchants: readonly AdminFarmCapabilityMerchant[]
}

export interface AdminFarmCheckDiscount {
  minor: number | null
  currency: string | null
  percent: number | null
}

export interface AdminFarmCheck {
  id: string
  offerId: string
  merchantSlug: string
  farmJobId: string | null
  method: FarmCheckMethod
  status: FarmCheckStatus
  cached: boolean
  coalesced: boolean
  platform: FarmPlatform
  customerType: FarmCustomerType
  region: string
  discount: AdminFarmCheckDiscount | null
  rejectReason: string | null
  rawReason: string | null
  inconclusiveReason: string | null
  conditionsNote: string | null
  createdAt: Date
  startedAt: Date | null
  finishedAt: Date | null
}

export type FarmCheckTone = 'neutral' | 'warning' | 'success' | 'danger'

export interface FarmCheckPresentation {
  statusLabel: string
  headline: string
  detail: string | null
  discountText: string | null
  reasonText: string | null
  tone: FarmCheckTone
  isActive: boolean
  isTerminal: boolean
  isDecisive: boolean
  canCancel: boolean
  isCancelled: boolean
}

export interface FarmCheckDraft {
  platform: FarmPlatform
  customerType: FarmCustomerType
  region: string
  forceRefresh: boolean
}

export interface FarmCheckErrors {
  region?: string
}

export interface FarmCheckEligibility {
  allowed: boolean
  reason: string | null
}

export interface FarmMerchantLookupTarget {
  slug?: string | null
  name?: string | null
  siteUrl?: string | null
}

export interface FarmMerchantEligibilityTarget {
  verificationEnabled: boolean
  verificationMessage?: string | null
  merchantArchivedAt?: Date | string | null
  merchantVisibilityStatus?: AdminMerchantVisibility
  merchantSlug?: string | null
  merchantName?: string | null
  merchantSiteUrl?: string | null
  /** True when merchantSlug comes from AdminMerchant.slug rather than public /api/v1/offers UUID fallback. */
  hasCanonicalMerchantSlug?: boolean
}

export interface FarmCheckEligibilityTarget extends FarmMerchantEligibilityTarget {
  offerType?: AdminOfferType
  code?: string | null
  isPersonal?: boolean
  isOneTime?: boolean
}

export type FarmEligibilityReasonCode =
  | 'ready'
  | 'not_promo_code'
  | 'empty_code'
  | 'personal_or_one_time'
  | 'merchant_archived'
  | 'verification_disabled'
  | 'farm_disabled'
  | 'capabilities_loading'
  | 'capabilities_unavailable'
  | 'merchant_not_configured'
  | 'adapter_unavailable'
  | 'circuit_open'
  | 'no_online_slots'
  | 'no_healthy_sessions'

export interface OfferFarmEligibility {
  canStart: boolean
  reasonCode: FarmEligibilityReasonCode
  reason: string | null
  capability: AdminFarmCapabilityMerchant | null
  advisory: string | null
}

export interface FarmCheckTarget {
  id: string
  code: string
  title?: string
  offerType?: AdminOfferType
  merchantId?: string
  merchantName?: string
  merchantSlug?: string | null
  merchantSiteUrl?: string | null
  hasCanonicalMerchantSlug?: boolean
  merchantVisibilityStatus?: AdminMerchantVisibility
  merchantArchivedAt?: Date | null
  customerType?: V1CustomerType | null
  platform?: V1Platform | null
  verificationEnabled?: boolean
  verificationMessage?: string | null
  initialScore?: number | null
  initialCheckStatus?: AdminCheckStatus | null
  initialMethod?: AdminVerificationMethod | null
  initialLastCheckedAt?: Date | null
}

export interface FarmCheckPollingState {
  data?: { status: FarmCheckStatus }
  error: unknown
  errorUpdateCount?: number
}

export type MerchantFarmAvailabilityKind =
  | 'loading'
  | 'error'
  | 'farm_disabled'
  | 'available'
  | 'no_sessions'
  | 'circuit_open'
  | 'no_adapter'

export interface MerchantFarmAvailability {
  kind: MerchantFarmAvailabilityKind
  tone: FarmCheckTone
  badgeLabel: string
  detail: string | null
  capability: AdminFarmCapabilityMerchant | null
}

export interface FarmCapabilitiesSummary {
  tone: FarmCheckTone
  badgeLabel: string
  detail: string | null
}

export interface FarmCapabilitiesStats {
  enabled: boolean
  totalMerchants: number
  availableMerchants: number
  unavailableMerchants: number
  totalOnlineSlots: number
  totalHealthySessions: number
}

export type FarmCheckErrorContext = 'capabilities' | 'start' | 'poll' | 'cancel'

export const FARM_PLATFORM_LABELS: Record<FarmPlatform, string> = {
  web: 'Сайт (web)',
  mobile_web: 'Мобильный сайт',
  app: 'Приложение',
}

export const FARM_CUSTOMER_TYPE_LABELS: Record<FarmCustomerType, string> = {
  all: 'Все клиенты',
  new: 'Новые клиенты',
  existing: 'Постоянные клиенты',
}

export const FARM_CHECK_STATUS_LABELS: Record<FarmCheckStatus, string> = {
  queued: 'В очереди',
  running: 'Проверяется',
  applied: 'Применился',
  rejected: 'Отклонён',
  inconclusive: 'Не удалось проверить',
}

export const FARM_CIRCUIT_STATE_LABELS: Record<string, string> = {
  closed: 'Штатно',
  half_open: 'Восстановление',
  open: 'Защита сработала (open)',
}

export const FARM_REJECT_REASON_LABELS: Record<string, string> = {
  expired: 'Срок действия промокода истёк',
  min_order: 'Не выполнена минимальная сумма заказа',
  products: 'Не действует на товары в тестовой корзине',
  new_customers: 'Только для новых покупателей или первого заказа',
  not_stackable: 'Не суммируется с другими скидками',
  smaller_discount: 'Фактическая скидка меньше заявленной',
  region_unavailable: 'Промокод недоступен в выбранном регионе',
  other: 'Магазин отклонил промокод по условиям акции',
}

export const FARM_INCONCLUSIVE_REASON_LABELS: Record<string, string> = {
  captcha: 'Магазин запросил капчу (антибот-проверка)',
  session_banned: 'Тестовая сессия заблокирована магазином',
  needs_reauth: 'Тестовой сессии требуется повторная авторизация',
  no_healthy_session: 'Нет доступной здоровой тестовой сессии',
  timeout: 'Превышено время ожидания ответа фермы',
  shop_unavailable: 'Сайт магазина или адаптер временно недоступен',
  cancelled: 'Проверка отменена оператором',
  internal_error: 'Внутренняя ошибка воркера проверки',
}

function normalizeLabel(value: string): string {
  return value.trim().toLowerCase().replaceAll('ё', 'е').replaceAll(/\s+/g, ' ')
}

function extractNormalizedHost(rawUrl: string): string {
  const trimmed = rawUrl.trim()
  if (trimmed === '') return ''
  try {
    const host = new URL(trimmed).hostname.trim().toLowerCase()
    return host.replace(/^www\./, '')
  } catch {
    return ''
  }
}

function toDiscountModel(dto: AdminFarmCheckDiscountDto | null | undefined): AdminFarmCheckDiscount | null {
  if (!dto) return null
  const minor = dto.minor ?? null
  const currency = dto.currency ?? null
  const percent = dto.percent ?? null
  if (minor === null && currency === null && percent === null) return null
  return { minor, currency, percent }
}

export function toAdminFarmCapabilityMerchant(dto: AdminFarmCapabilityMerchantDto): AdminFarmCapabilityMerchant {
  return {
    merchantSlug: dto.merchant_slug,
    displayName: dto.display_name,
    platforms: dto.platforms,
    customerTypes: dto.customer_types,
    regions: dto.regions,
    available: dto.available,
    circuitState: dto.circuit_state,
    healthySessions: dto.healthy_sessions,
    onlineSlots: dto.online_slots,
  }
}

export function toAdminVerificationCapabilities(dto: AdminVerificationCapabilitiesDto): AdminVerificationCapabilities {
  return {
    enabled: dto.enabled,
    merchants: dto.merchants.map(toAdminFarmCapabilityMerchant),
  }
}

export function toAdminFarmCheck(dto: AdminFarmCheckDto): AdminFarmCheck {
  return {
    id: dto.id,
    offerId: dto.offer_id,
    merchantSlug: dto.merchant_slug,
    farmJobId: dto.farm_job_id ?? null,
    method: dto.method,
    status: dto.status,
    cached: dto.cached,
    coalesced: dto.coalesced,
    platform: dto.platform,
    customerType: dto.customer_type,
    region: dto.region,
    discount: toDiscountModel(dto.discount),
    rejectReason: dto.reject_reason ?? null,
    rawReason: dto.raw_reason ?? null,
    inconclusiveReason: dto.inconclusive_reason ?? null,
    conditionsNote: dto.conditions_note ?? null,
    createdAt: new Date(dto.created_at),
    startedAt: dto.started_at ? new Date(dto.started_at) : null,
    finishedAt: dto.finished_at ? new Date(dto.finished_at) : null,
  }
}

export function isFarmCheckActive(status: FarmCheckStatus): boolean {
  return status === 'queued' || status === 'running'
}

export function isFarmCheckDecisive(status: FarmCheckStatus): boolean {
  return status === 'applied' || status === 'rejected'
}

export function isFarmCheckTerminal(status: FarmCheckStatus): boolean {
  return status === 'applied' || status === 'rejected' || status === 'inconclusive'
}

export function canCancelFarmCheck(check: Pick<AdminFarmCheck, 'status'> | null | undefined): boolean {
  return check?.status === 'queued'
}

export function isFarmCapabilityReady(
  capability: Pick<AdminFarmCapabilityMerchant, 'available' | 'circuitState' | 'onlineSlots' | 'healthySessions'>,
): boolean {
  return (
    capability.available &&
    capability.circuitState.trim().toLowerCase() !== 'open' &&
    capability.onlineSlots > 0 &&
    capability.healthySessions > 0
  )
}

export function getFarmCheckRefetchInterval(state: FarmCheckPollingState): number | false {
  if (state.error !== null && state.error !== undefined) {
    return false
  }
  const status = state.data?.status
  return status && isFarmCheckActive(status) ? FARM_CHECK_POLL_INTERVAL_MS : false
}

export function resolveOfferMerchantSlug(merchantSlug: string | null | undefined, merchantId: string): string | null {
  const trimmed = merchantSlug?.trim() ?? ''
  if (trimmed === '') return null
  if (trimmed.toLowerCase() === merchantId.trim().toLowerCase() || isV1Uuid(trimmed)) {
    return null
  }
  return trimmed
}

export function offerToFarmCheckTarget(offer: AdminOffer): FarmCheckTarget | null {
  if (!getOfferFarmCheckEligibility(offer).allowed || !offer.code) return null
  return {
    id: offer.id,
    code: offer.code,
    title: offer.title,
    offerType: offer.type,
    merchantId: offer.merchantId,
    merchantName: offer.merchantName,
    merchantSlug: resolveOfferMerchantSlug(offer.merchantSlug, offer.merchantId),
    merchantSiteUrl: offer.merchantSiteUrl,
    hasCanonicalMerchantSlug: false,
    customerType: offer.conditions.customer_type,
    platform: offer.conditions.platform,
    verificationEnabled: offer.verificationEnabled,
    verificationMessage: offer.verificationMessage,
    initialScore: offer.verification.score,
    initialCheckStatus: offer.verification.checkStatus,
    initialMethod: offer.verification.method,
    initialLastCheckedAt: offer.verification.lastCheckedAt,
  }
}

export function promoCodeToFarmCheckTarget(
  promo: V1PromoCode,
  merchant: AdminMerchant,
  staffOffer?: AdminOffer | null,
): FarmCheckTarget {
  return {
    id: promo.id,
    code: promo.code,
    title: staffOffer?.title,
    offerType: 'promo_code',
    merchantId: merchant.id,
    merchantName: merchant.name,
    merchantSlug: merchant.slug,
    merchantSiteUrl: merchant.siteUrl,
    hasCanonicalMerchantSlug: true,
    merchantVisibilityStatus: merchant.visibilityStatus,
    merchantArchivedAt: merchant.archivedAt,
    customerType: promo.conditions.customer_type,
    platform: promo.conditions.platform,
    verificationEnabled: promo.verification_enabled && merchant.effectiveVerificationEnabled,
    verificationMessage: merchant.verificationMessage ?? promo.verification_message ?? null,
    initialScore: staffOffer !== undefined ? (staffOffer?.verification.score ?? null) : undefined,
    initialCheckStatus: staffOffer?.verification.checkStatus ?? promo.latest_check?.status ?? null,
    initialMethod: staffOffer?.verification.method ?? promo.latest_check?.method ?? null,
    initialLastCheckedAt:
      staffOffer?.verification.lastCheckedAt ??
      (promo.latest_check?.finished_at ? new Date(promo.latest_check.finished_at) : null),
  }
}

export function submissionToFarmCheckTarget(
  submission: AdminSubmission,
  merchant?: Pick<StaffMerchant, 'siteUrl' | 'verificationEnabled'> | null,
  staffOffer?: AdminOffer | null,
): FarmCheckTarget | null {
  if (submission.status !== 'published' || !submission.promoCodeId || submission.code.trim() === '') {
    return null
  }
  return {
    id: submission.promoCodeId,
    code: submission.code,
    title: staffOffer?.title ?? submission.value,
    offerType: 'promo_code',
    merchantId: submission.merchantId ?? undefined,
    merchantName: submission.merchantName ?? submission.submittedMerchantName,
    merchantSlug: submission.merchantId
      ? resolveOfferMerchantSlug(submission.merchantSlug, submission.merchantId)
      : null,
    merchantSiteUrl: staffOffer?.merchantSiteUrl ?? merchant?.siteUrl ?? null,
    hasCanonicalMerchantSlug: false,
    customerType: submission.firstOrderOnly ? 'new' : 'all',
    platform: submission.appOnly ? 'app' : 'both',
    verificationEnabled: staffOffer?.verificationEnabled ?? merchant?.verificationEnabled,
    verificationMessage: staffOffer?.verificationMessage ?? null,
    initialScore: staffOffer !== undefined ? (staffOffer?.verification.score ?? null) : undefined,
    initialCheckStatus: staffOffer?.verification.checkStatus ?? null,
    initialMethod: staffOffer?.verification.method ?? null,
    initialLastCheckedAt: staffOffer?.verification.lastCheckedAt ?? null,
  }
}

export function getAvailableFarmPlatforms(capability?: AdminFarmCapabilityMerchant | null): readonly FarmPlatform[] {
  return capability && capability.platforms.length > 0 ? capability.platforms : ALL_FARM_PLATFORMS
}

export function getAvailableFarmCustomerTypes(
  capability?: AdminFarmCapabilityMerchant | null,
): readonly FarmCustomerType[] {
  return capability && capability.customerTypes.length > 0 ? capability.customerTypes : ALL_FARM_CUSTOMER_TYPES
}

export function getAvailableFarmRegions(capability?: AdminFarmCapabilityMerchant | null): readonly string[] {
  return capability && capability.regions.length > 0 ? capability.regions : [FARM_DEFAULT_REGION]
}

export function resolveDefaultFarmPlatform(
  platform?: V1Platform | FarmPlatform | null,
  capability?: AdminFarmCapabilityMerchant | null,
): FarmPlatform {
  const preferred: FarmPlatform =
    platform === 'app' || platform === 'mobile_web' || platform === 'web' ? platform : 'web'
  const supported = getAvailableFarmPlatforms(capability)
  return supported.includes(preferred) ? preferred : (supported[0] ?? 'web')
}

export function resolveDefaultFarmCustomerType(
  customerType?: V1CustomerType | null,
  capability?: AdminFarmCapabilityMerchant | null,
): FarmCustomerType {
  const preferred: FarmCustomerType = customerType === 'new' || customerType === 'existing' ? customerType : 'all'
  const supported = getAvailableFarmCustomerTypes(capability)
  if (supported.includes(preferred)) return preferred
  return supported.includes('all') ? 'all' : (supported[0] ?? 'all')
}

export function getDefaultFarmCheckParams(
  defaults?: {
    platform?: V1Platform | FarmPlatform | null
    customerType?: V1CustomerType | null
    region?: string | null
  },
  capability?: AdminFarmCapabilityMerchant | null,
): FarmCheckDraft {
  const supportedRegions = getAvailableFarmRegions(capability)
  const requestedRegion = defaults?.region?.trim() ?? ''
  const region =
    requestedRegion !== ''
      ? requestedRegion
      : supportedRegions.includes(FARM_DEFAULT_REGION)
        ? FARM_DEFAULT_REGION
        : (supportedRegions[0] ?? FARM_DEFAULT_REGION)

  return {
    platform: resolveDefaultFarmPlatform(defaults?.platform, capability),
    customerType: resolveDefaultFarmCustomerType(defaults?.customerType, capability),
    region,
    forceRefresh: false,
  }
}

export function createFarmCheckDraft(
  defaults?: {
    platform?: V1Platform | FarmPlatform | null
    customerType?: V1CustomerType | null
    region?: string | null
  },
  capability?: AdminFarmCapabilityMerchant | null,
): FarmCheckDraft {
  return getDefaultFarmCheckParams(defaults, capability)
}

export function validateFarmRegion(region: string): string | null {
  const trimmed = region.trim()
  if (trimmed === '') return null
  if (Array.from(trimmed).length > MAX_REGION_LEN || REGION_FORBIDDEN_RE.test(trimmed)) {
    return `Код региона не должен содержать пробелов и превышать ${MAX_REGION_LEN} символа`
  }
  return null
}

export function validateFarmCheckDraft(draft: FarmCheckDraft): FarmCheckErrors {
  const errors: FarmCheckErrors = {}
  const regionError = validateFarmRegion(draft.region)
  if (regionError) {
    errors.region = regionError
  }
  return errors
}

export function hasFarmCheckErrors(errors: FarmCheckErrors): boolean {
  return Object.values(errors).some(Boolean)
}

export function buildStartFarmCheckRequest(draft: Partial<FarmCheckDraft>): StartAdminFarmCheckRequestDto {
  const region = draft.region?.trim() ?? ''
  return {
    ...(draft.platform !== undefined ? { platform: draft.platform } : {}),
    ...(draft.customerType !== undefined ? { customer_type: draft.customerType } : {}),
    ...(region !== '' ? { region } : {}),
    ...(draft.forceRefresh !== undefined ? { force_refresh: draft.forceRefresh } : {}),
  }
}

export function formatFarmCircuitState(state: string): string {
  const normalized = state.trim().toLowerCase()
  if (!normalized) return 'Неизвестно'
  return FARM_CIRCUIT_STATE_LABELS[normalized] ?? state
}

export function formatFarmRejectReason(reason: string | null | undefined): string {
  const normalized = reason?.trim().toLowerCase() ?? ''
  if (normalized === '') return 'Причина отклонения не уточнена'
  return FARM_REJECT_REASON_LABELS[normalized] ?? `Причина: ${reason?.trim()}`
}

export function formatFarmInconclusiveReason(reason: string | null | undefined): string {
  const normalized = reason?.trim().toLowerCase() ?? ''
  if (normalized === '') return 'Не удалось получить однозначный результат проверки'
  return FARM_INCONCLUSIVE_REASON_LABELS[normalized] ?? `Причина: ${reason?.trim()}`
}

export function formatFarmDiscount(
  discount: AdminFarmCheckDiscount | AdminFarmCheckDiscountDto | null | undefined,
): string | null {
  if (!discount) return null

  const parts: string[] = []
  if (typeof discount.minor === 'number' && Number.isFinite(discount.minor) && discount.minor > 0) {
    const currency = discount.currency?.trim().toUpperCase() || 'RUB'
    const major = minorToMajor(discount.minor, currency)
    const symbol = CURRENCY_SYMBOLS[currency] ?? currency
    parts.push(`${RU_NUMBER_FORMATTER.format(major)}\u00A0${symbol}`)
  }

  if (typeof discount.percent === 'number' && Number.isFinite(discount.percent) && discount.percent > 0) {
    const percentText = `${RU_NUMBER_FORMATTER.format(discount.percent)}%`
    if (parts.length > 0) {
      parts.push(`(${percentText})`)
    } else {
      parts.push(percentText)
    }
  }

  return parts.length > 0 ? parts.join(' ') : null
}

export function formatFarmCheckDiscount(
  discount: AdminFarmCheckDiscount | AdminFarmCheckDiscountDto | null | undefined,
): string | null {
  const formatted = formatFarmDiscount(discount)
  return formatted ? `Скидка ${formatted}` : null
}

export function formatFarmCheckOutcome(check: AdminFarmCheck): FarmCheckPresentation {
  const statusLabel = FARM_CHECK_STATUS_LABELS[check.status]
  const isActive = isFarmCheckActive(check.status)
  const isTerminal = isFarmCheckTerminal(check.status)
  const isDecisive = isFarmCheckDecisive(check.status)
  const canCancel = canCancelFarmCheck(check)
  const isCancelled = check.status === 'inconclusive' && check.inconclusiveReason === 'cancelled'
  const discountText = formatFarmDiscount(check.discount)

  if (check.status === 'applied') {
    const headline = discountText ? `${statusLabel} · скидка ${discountText}` : statusLabel
    return {
      statusLabel,
      headline,
      detail: check.conditionsNote,
      discountText,
      reasonText: null,
      tone: 'success',
      isActive,
      isTerminal,
      isDecisive,
      canCancel,
      isCancelled,
    }
  }

  if (check.status === 'rejected') {
    const reasonText = check.rejectReason ? formatFarmRejectReason(check.rejectReason) : null
    const headline = reasonText ? `${statusLabel} · ${reasonText}` : statusLabel
    const rawDetail =
      check.rawReason && check.rawReason.trim() !== '' && check.rawReason.trim() !== reasonText
        ? check.rawReason.trim()
        : check.conditionsNote
    return {
      statusLabel,
      headline,
      detail: rawDetail,
      discountText: null,
      reasonText,
      tone: 'danger',
      isActive,
      isTerminal,
      isDecisive,
      canCancel,
      isCancelled,
    }
  }

  if (check.status === 'inconclusive') {
    const reasonText = check.inconclusiveReason ? formatFarmInconclusiveReason(check.inconclusiveReason) : null
    const headline = reasonText ? `${statusLabel} · ${reasonText}` : statusLabel
    return {
      statusLabel,
      headline,
      detail: check.rawReason ?? check.conditionsNote,
      discountText: null,
      reasonText,
      tone: 'warning',
      isActive,
      isTerminal,
      isDecisive,
      canCancel,
      isCancelled,
    }
  }

  return {
    statusLabel,
    headline: statusLabel,
    detail: null,
    discountText: null,
    reasonText: null,
    tone: check.status === 'running' ? 'warning' : 'neutral',
    isActive,
    isTerminal,
    isDecisive,
    canCancel,
    isCancelled,
  }
}

export function formatSessionsCount(count: number): string {
  const abs = Math.abs(Math.trunc(count))
  const mod100 = abs % 100
  const mod10 = abs % 10
  if (mod100 >= 11 && mod100 <= 14) return `${abs} сессий`
  if (mod10 === 1) return `${abs} сессия`
  if (mod10 >= 2 && mod10 <= 4) return `${abs} сессии`
  return `${abs} сессий`
}

export function findMerchantCapability(
  capabilities: AdminVerificationCapabilities | null | undefined,
  merchant: FarmMerchantLookupTarget,
  options?: { strictSlugOnly?: boolean },
): AdminFarmCapabilityMerchant | null {
  if (!capabilities || !capabilities.enabled || capabilities.merchants.length === 0) {
    return null
  }

  const rawSlug = merchant.slug?.trim().toLowerCase() ?? ''
  if (rawSlug !== '' && !isV1Uuid(rawSlug)) {
    const bySlug = capabilities.merchants.find((item) => item.merchantSlug.trim().toLowerCase() === rawSlug)
    if (bySlug) return bySlug
  }

  if (options?.strictSlugOnly) {
    return null
  }

  if (merchant.name) {
    const targetName = normalizeLabel(merchant.name)
    if (targetName !== '') {
      const byName = capabilities.merchants.find((item) => normalizeLabel(item.displayName) === targetName)
      if (byName) return byName
    }
  }

  if (merchant.siteUrl) {
    const host = extractNormalizedHost(merchant.siteUrl)
    const canonicalSlug = host ? CANONICAL_SLUGS_BY_HOST[host] : undefined
    if (canonicalSlug) {
      const byHost = capabilities.merchants.find((item) => item.merchantSlug.trim().toLowerCase() === canonicalSlug)
      if (byHost) return byHost
    }
  }

  return null
}

export function matchFarmMerchantCapability(
  capabilities: AdminVerificationCapabilities | null | undefined,
  target: {
    merchantSlug?: string | null
    merchantName?: string | null
    merchantSiteUrl?: string | null
    strictSlugOnly?: boolean
  },
): AdminFarmCapabilityMerchant | null {
  return findMerchantCapability(
    capabilities,
    { slug: target.merchantSlug, name: target.merchantName, siteUrl: target.merchantSiteUrl },
    { strictSlugOnly: target.strictSlugOnly },
  )
}

function resolveCapabilityAvailability(capability: AdminFarmCapabilityMerchant): {
  ready: boolean
  reasonCode: FarmEligibilityReasonCode
  reason: string | null
} {
  if (isFarmCapabilityReady(capability)) {
    return { ready: true, reasonCode: 'ready', reason: null }
  }
  if (capability.circuitState.trim().toLowerCase() === 'open') {
    return {
      ready: false,
      reasonCode: 'circuit_open',
      reason: 'Адаптер магазина приостановлен (circuit open)',
    }
  }
  if (capability.onlineSlots <= 0) {
    return {
      ready: false,
      reasonCode: 'no_online_slots',
      reason: 'Нет онлайн-слотов фермы для этого магазина',
    }
  }
  if (capability.healthySessions <= 0) {
    return {
      ready: false,
      reasonCode: 'no_healthy_sessions',
      reason: 'Нет активных сессий фермы для этого магазина',
    }
  }
  return {
    ready: false,
    reasonCode: 'adapter_unavailable',
    reason: 'Адаптер магазина на ферме временно недоступен',
  }
}

export function getMerchantFarmEligibility(
  target: FarmMerchantEligibilityTarget,
  capabilities: AdminVerificationCapabilities | null | undefined,
  options?: { capabilitiesLoading?: boolean; capabilitiesError?: boolean },
): OfferFarmEligibility {
  if (target.merchantVisibilityStatus === 'archived' || Boolean(target.merchantArchivedAt)) {
    return {
      canStart: false,
      reasonCode: 'merchant_archived',
      reason: 'Магазин находится в архиве',
      capability: null,
      advisory: null,
    }
  }

  if (!target.verificationEnabled) {
    return {
      canStart: false,
      reasonCode: 'verification_disabled',
      reason: target.verificationMessage?.trim() || 'Проверка временно недоступна',
      capability: null,
      advisory: null,
    }
  }

  if (options?.capabilitiesLoading && !capabilities) {
    return {
      canStart: false,
      reasonCode: 'capabilities_loading',
      reason: 'Загружаем состояние Checker Farm…',
      capability: null,
      advisory: null,
    }
  }

  if (options?.capabilitiesError && !capabilities) {
    return {
      canStart: false,
      reasonCode: 'capabilities_unavailable',
      reason: 'Checker Farm временно недоступна',
      capability: null,
      advisory: null,
    }
  }

  if (capabilities && !capabilities.enabled) {
    return {
      canStart: false,
      reasonCode: 'farm_disabled',
      reason: 'Checker Farm отключена в конфигурации сервера',
      capability: null,
      advisory: null,
    }
  }

  if (!capabilities) {
    return {
      canStart: true,
      reasonCode: 'ready',
      reason: null,
      capability: null,
      advisory: 'Статус адаптеров не загружен — доступность проверит сервер при запуске',
    }
  }

  const trimmedSlug = target.merchantSlug?.trim() ?? ''
  const hasRealCanonicalSlug = trimmedSlug !== '' && !isV1Uuid(trimmedSlug)

  if (target.hasCanonicalMerchantSlug) {
    if (!hasRealCanonicalSlug) {
      return {
        canStart: false,
        reasonCode: 'merchant_not_configured',
        reason: 'У магазина не настроен идентификатор (slug) для Checker Farm',
        capability: null,
        advisory: null,
      }
    }
    const strictCapability = findMerchantCapability(capabilities, { slug: trimmedSlug }, { strictSlugOnly: true })
    if (strictCapability) {
      const availability = resolveCapabilityAvailability(strictCapability)
      return {
        canStart: availability.ready,
        reasonCode: availability.reasonCode,
        reason: availability.reason,
        capability: strictCapability,
        advisory: null,
      }
    }
    return {
      canStart: false,
      reasonCode: 'adapter_unavailable',
      reason: 'Для этого магазина нет подключённого адаптера на Checker Farm',
      capability: null,
      advisory: null,
    }
  }

  const capability = findMerchantCapability(capabilities, {
    slug: target.merchantSlug,
    name: target.merchantName,
    siteUrl: target.merchantSiteUrl,
  })

  if (capability) {
    const availability = resolveCapabilityAvailability(capability)
    return {
      canStart: availability.ready,
      reasonCode: availability.reasonCode,
      reason: availability.reason,
      capability,
      advisory: null,
    }
  }

  if (hasRealCanonicalSlug) {
    return {
      canStart: false,
      reasonCode: 'adapter_unavailable',
      reason: 'Для этого магазина нет подключённого адаптера на Checker Farm',
      capability: null,
      advisory: null,
    }
  }

  // Real backend GET /api/v1/offers sends merchant UUID in merchant.slug.
  // When display_name/siteUrl fallback finds no adapter, keep start enabled and let backend decide (422/503/409).
  return {
    canStart: true,
    reasonCode: 'ready',
    reason: null,
    capability: null,
    advisory: 'Адаптер не сопоставлен автоматически — доступность проверит сервер при запуске',
  }
}

export function getFarmCheckEligibility(
  target: FarmCheckEligibilityTarget,
  capabilities: AdminVerificationCapabilities | null | undefined,
  options?: { capabilitiesLoading?: boolean; capabilitiesError?: boolean },
): OfferFarmEligibility {
  if (target.offerType !== undefined && target.offerType !== 'promo_code') {
    return {
      canStart: false,
      reasonCode: 'not_promo_code',
      reason: 'Проверка на ферме доступна только для промокодов',
      capability: null,
      advisory: null,
    }
  }

  if (!target.code || target.code.trim() === '') {
    return {
      canStart: false,
      reasonCode: 'empty_code',
      reason: 'У оффера отсутствует промокод для проверки',
      capability: null,
      advisory: null,
    }
  }

  if (target.isPersonal || target.isOneTime) {
    return {
      canStart: false,
      reasonCode: 'personal_or_one_time',
      reason: 'Персональные и одноразовые промокоды нельзя проверять автоматически (ADR-02)',
      capability: null,
      advisory: null,
    }
  }

  return getMerchantFarmEligibility(target, capabilities, options)
}

export function getFarmCapabilitiesErrorMessage(error: unknown): string | null {
  if (!error) return null
  if (isAdminApiError(error)) return error.serverMessage
  return 'Не удалось загрузить статус Checker Farm'
}

export function getFarmCapabilitiesStats(
  capabilities: AdminVerificationCapabilities | null | undefined,
): FarmCapabilitiesStats {
  if (!capabilities || !capabilities.enabled) {
    return {
      enabled: false,
      totalMerchants: 0,
      availableMerchants: 0,
      unavailableMerchants: 0,
      totalOnlineSlots: 0,
      totalHealthySessions: 0,
    }
  }

  let availableMerchants = 0
  let totalOnlineSlots = 0
  let totalHealthySessions = 0

  for (const merchant of capabilities.merchants) {
    if (isFarmCapabilityReady(merchant)) availableMerchants += 1
    totalOnlineSlots += merchant.onlineSlots
    totalHealthySessions += merchant.healthySessions
  }

  return {
    enabled: true,
    totalMerchants: capabilities.merchants.length,
    availableMerchants,
    unavailableMerchants: capabilities.merchants.length - availableMerchants,
    totalOnlineSlots,
    totalHealthySessions,
  }
}

export function describeMerchantFarmAvailability(params: {
  capabilities?: AdminVerificationCapabilities | null
  loading?: boolean
  error?: string | null
  merchantSlug?: string | null
  merchantName?: string | null
  merchantSiteUrl?: string | null
  hasCanonicalMerchantSlug?: boolean
}): MerchantFarmAvailability {
  if (params.loading) {
    return {
      kind: 'loading',
      tone: 'neutral',
      badgeLabel: 'Проверка статуса фермы…',
      detail: null,
      capability: null,
    }
  }

  if (params.error) {
    return {
      kind: 'error',
      tone: 'danger',
      badgeLabel: 'Ферма недоступна',
      detail: params.error,
      capability: null,
    }
  }

  if (!params.capabilities || !params.capabilities.enabled) {
    return {
      kind: 'farm_disabled',
      tone: 'neutral',
      badgeLabel: 'Ферма не подключена',
      detail: 'Автоматическая проверка отключена в конфигурации сервера.',
      capability: null,
    }
  }

  const trimmedSlug = params.merchantSlug?.trim() ?? ''
  const hasRealCanonicalSlug = trimmedSlug !== '' && !isV1Uuid(trimmedSlug)
  if (params.hasCanonicalMerchantSlug && !hasRealCanonicalSlug) {
    return {
      kind: 'no_adapter',
      tone: 'warning',
      badgeLabel: 'Не настроен slug для фермы',
      detail: 'У магазина не указан канонический идентификатор (slug) для Checker Farm.',
      capability: null,
    }
  }

  const capability = findMerchantCapability(
    params.capabilities,
    {
      slug: params.merchantSlug,
      name: params.merchantName,
      siteUrl: params.merchantSiteUrl,
    },
    { strictSlugOnly: params.hasCanonicalMerchantSlug },
  )

  if (!capability) {
    const availableNames = params.capabilities.merchants.filter(isFarmCapabilityReady).map((m) => m.displayName)
    return {
      kind: 'no_adapter',
      tone: 'warning',
      badgeLabel: 'Нет адаптера для магазина',
      detail:
        availableNames.length > 0
          ? `На ферме сейчас доступны: ${availableNames.join(', ')}.`
          : 'Для этого магазина не настроен адаптер или slug на ферме.',
      capability: null,
    }
  }

  if (capability.circuitState.trim().toLowerCase() === 'open') {
    return {
      kind: 'circuit_open',
      tone: 'warning',
      badgeLabel: 'Адаптер на паузе',
      detail: `Сработал circuit breaker · ${formatSessionsCount(capability.healthySessions)} · слотов: ${capability.onlineSlots}`,
      capability,
    }
  }

  if (!isFarmCapabilityReady(capability)) {
    return {
      kind: 'no_sessions',
      tone: 'warning',
      badgeLabel: 'Нет активных сессий для магазина',
      detail: `Сессий: ${capability.healthySessions} · слотов онлайн: ${capability.onlineSlots}`,
      capability,
    }
  }

  const platforms = capability.platforms.map((p) => FARM_PLATFORM_LABELS[p]).join(', ')
  const regions = capability.regions.length > 0 ? ` · регионы: ${capability.regions.join(', ')}` : ''
  return {
    kind: 'available',
    tone: 'success',
    badgeLabel: `Ферма подключена · ${formatSessionsCount(capability.healthySessions)}`,
    detail: `Слотов онлайн: ${capability.onlineSlots}${platforms ? ` · ${platforms}` : ''}${regions}`,
    capability,
  }
}

export function summarizeFarmCapabilities(params: {
  capabilities?: AdminVerificationCapabilities | null
  loading?: boolean
  error?: string | null
}): FarmCapabilitiesSummary {
  if (params.loading) {
    return {
      tone: 'neutral',
      badgeLabel: 'Ферма: проверка…',
      detail: null,
    }
  }

  if (params.error) {
    return {
      tone: 'danger',
      badgeLabel: 'Ферма: недоступна',
      detail: params.error,
    }
  }

  if (!params.capabilities || !params.capabilities.enabled) {
    return {
      tone: 'neutral',
      badgeLabel: 'Ферма: выключена',
      detail: 'Запуск проверок на ферме отключён в настройках бэкенда.',
    }
  }

  const available = params.capabilities.merchants.filter(isFarmCapabilityReady)
  if (available.length > 0) {
    const names = available.map((m) => m.displayName).join(', ')
    const totalSessions = available.reduce((acc, m) => acc + m.healthySessions, 0)
    return {
      tone: 'success',
      badgeLabel: `Ферма: онлайн (${names})`,
      detail: `${formatSessionsCount(totalSessions)} · готово адаптеров: ${available.length} из ${params.capabilities.merchants.length}`,
    }
  }

  if (params.capabilities.merchants.length === 0) {
    return {
      tone: 'warning',
      badgeLabel: 'Ферма: адаптеры не настроены',
      detail: 'Ферма отвечает, но ни один адаптер магазина ещё не зарегистрирован.',
    }
  }

  const configuredNames = params.capabilities.merchants.map((m) => m.displayName).join(', ')
  return {
    tone: 'warning',
    badgeLabel: 'Ферма: нет активных сессий',
    detail: `Настроены адаптеры: ${configuredNames}, но нет доступных сессий или онлайн-слотов.`,
  }
}

// Personal/one-time promo codes (ADR-02) are absent from public_offers and enforced by the backend with HTTP 409.
export function getOfferFarmCheckEligibility(offer: {
  type: AdminOfferType
  code: string | null
}): FarmCheckEligibility {
  if (offer.type !== 'promo_code') {
    return {
      allowed: false,
      reason: 'Проверка на ферме доступна только для промокодов',
    }
  }
  if (!offer.code || offer.code.trim() === '') {
    return {
      allowed: false,
      reason: 'У оффера не указан промокод для проверки',
    }
  }
  return { allowed: true, reason: null }
}

export function formatFarmCheckErrorMessage(
  status: number,
  serverMessage?: string | null,
  context: FarmCheckErrorContext = 'start',
): string {
  const raw = serverMessage?.trim() ?? ''
  const lower = raw.toLowerCase()

  if (status === 401) {
    return raw && /[А-Яа-яЁё]/.test(raw) ? raw : 'Сессия истекла — войдите снова'
  }
  if (status === 403) {
    return 'Недостаточно прав для запуска проверки на ферме'
  }
  if (status === 404) {
    if (context === 'poll' || context === 'cancel') return 'Проверка не найдена'
    if (lower === 'not found' || lower === 'offer not found') {
      return 'Оффер или проверка не найдены'
    }
    return raw || 'Ресурс не найден'
  }
  if (status === 400) {
    if (lower.includes('only promo_code')) {
      return 'На ферме можно проверять только промокоды с непустым кодом'
    }
    if (lower.includes('belong to a merchant')) {
      return 'Оффер должен быть привязан к магазину перед проверкой'
    }
    if (lower.includes('platform must be')) {
      return 'Некорректная платформа проверки (доступны web, mobile_web, app)'
    }
    if (lower.includes('customer_type must be')) {
      return 'Некорректный тип покупателя (доступны all, new, existing)'
    }
    if (lower.includes('region must be')) {
      return 'Некорректный код региона (до 32 символов без пробелов)'
    }
    if (lower === 'invalid input' || raw === '') {
      return 'Некорректные параметры проверки'
    }
    return /[А-Яа-яЁё]/.test(raw) ? raw : 'Некорректные параметры проверки'
  }
  if (status === 409) {
    if (lower.includes('archived')) {
      return 'Магазин находится в архиве — запуск проверки недоступен'
    }
    if (lower.includes('personal') || lower.includes('one-time')) {
      return 'Персональные и одноразовые промокоды нельзя проверять автоматически (ADR-02)'
    }
    if (lower.includes('cannot be cancelled') || context === 'cancel') {
      return 'Проверку нельзя отменить: она уже выполняется или завершена'
    }
    if (lower.includes('conflict')) {
      return 'Конфликт состояния проверки — обновите страницу и попробуйте снова'
    }
    return /[А-Яа-яЁё]/.test(raw) ? raw : 'Операция недоступна в текущем состоянии ресурса'
  }
  if (status === 422) {
    if (lower.includes('not configured') || lower.includes('slug')) {
      return 'Для магазина не настроен slug для проверки на ферме'
    }
    return /[А-Яа-яЁё]/.test(raw) ? raw : 'Магазин не настроен для проверки на ферме'
  }
  if (status === 429) {
    return 'Слишком много запросов к проверке на ферме. Подождите немного и попробуйте снова'
  }
  if (status === 503) {
    if (raw === 'Проверка временно недоступна') {
      return 'Проверка временно недоступна'
    }
    if (lower.includes('farm is disabled')) {
      return 'Ферма проверок отключена на сервере'
    }
    if (lower.includes('adapter is unavailable') || lower.includes('unavailable')) {
      return 'Адаптер магазина на ферме временно недоступен'
    }
    return /[А-Яа-яЁё]/.test(raw) ? raw : 'Проверка временно недоступна'
  }

  return /[А-Яа-яЁё]/.test(raw) ? raw : `Ошибка сервера (${status})`
}
