import { isV1Uuid, minorToMajor, type V1CustomerType, type V1Platform, type V1PromoCode } from '@/common/catalog-v1.ts'

import type {
  AdminFarmCapabilityMerchantDto,
  AdminFarmCheckDiscountDto,
  AdminFarmCheckDto,
  AdminOfferType,
  AdminVerificationCapabilitiesDto,
  FarmCheckMethod,
  FarmCheckStatus,
  FarmCustomerType,
  FarmPlatform,
  StartAdminFarmCheckRequestDto,
} from '../api/admin.dto.ts'
import type { AdminMerchant, AdminOffer } from './admin.ts'

export const FARM_DEFAULT_REGION = 'RU-MOW'
export const FARM_CHECK_POLL_INTERVAL_MS = 2000

const MAX_REGION_LEN = 32
const REGION_FORBIDDEN_RE = /[\s\p{Cc}]/u

const RU_NUMBER_FORMATTER = new Intl.NumberFormat('ru-RU', {
  maximumFractionDigits: 2,
})

const CURRENCY_SYMBOLS: Record<string, string> = {
  RUB: '₽',
  USD: '$',
  EUR: '€',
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

export interface AdminVerificationCapabilities {
  enabled: boolean
  merchants: readonly AdminFarmCapabilityMerchant[]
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
  discount: AdminFarmCheckDiscountDto | null
  rejectReason: string | null
  rawReason: string | null
  inconclusiveReason: string | null
  conditionsNote: string | null
  createdAt: Date
  startedAt: Date | null
  finishedAt: Date | null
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

export interface FarmCheckTarget {
  id: string
  code: string
  title?: string
  merchantId?: string
  merchantName?: string
  merchantSlug?: string | null
  customerType?: V1CustomerType | null
  platform?: V1Platform | null
  verificationEnabled?: boolean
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
  tone: 'neutral' | 'success' | 'warning' | 'danger'
  badgeLabel: string
  detail: string | null
  capability: AdminFarmCapabilityMerchant | null
}

export interface FarmCapabilitiesSummary {
  tone: 'neutral' | 'success' | 'warning' | 'danger'
  badgeLabel: string
  detail: string | null
}

export const FARM_PLATFORM_LABELS: Record<FarmPlatform, string> = {
  web: 'Сайт (web)',
  mobile_web: 'Моб. сайт',
  app: 'Приложение',
}

export const FARM_CUSTOMER_TYPE_LABELS: Record<FarmCustomerType, string> = {
  all: 'Все',
  new: 'Новые',
  existing: 'Постоянные',
}

export const FARM_CHECK_STATUS_LABELS: Record<FarmCheckStatus, string> = {
  queued: 'В очереди',
  running: 'Выполняется',
  applied: 'Применился',
  rejected: 'Не подошёл по условиям',
  inconclusive: 'Не удалось проверить',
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

export function isFarmCheckActive(status: FarmCheckStatus): boolean {
  return status === 'queued' || status === 'running'
}

export function isFarmCheckDecisive(status: FarmCheckStatus): boolean {
  return status === 'applied' || status === 'rejected'
}

export function isFarmCheckTerminal(status: FarmCheckStatus): boolean {
  return status === 'applied' || status === 'rejected' || status === 'inconclusive'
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
    merchantId: offer.merchantId,
    merchantName: offer.merchantName,
    merchantSlug: resolveOfferMerchantSlug(offer.merchantSlug, offer.merchantId),
    customerType: offer.conditions.customer_type,
    platform: offer.conditions.platform,
    verificationEnabled: offer.verificationEnabled,
  }
}

export function promoCodeToFarmCheckTarget(promo: V1PromoCode, merchant: AdminMerchant): FarmCheckTarget {
  return {
    id: promo.id,
    code: promo.code,
    merchantId: merchant.id,
    merchantName: merchant.name,
    merchantSlug: merchant.slug,
    customerType: promo.conditions.customer_type,
    platform: promo.conditions.platform,
    verificationEnabled: promo.verification_enabled && merchant.effectiveVerificationEnabled,
  }
}

export function resolveDefaultFarmPlatform(platform?: V1Platform | FarmPlatform | null): FarmPlatform {
  if (platform === 'app' || platform === 'mobile_web' || platform === 'web') {
    return platform
  }
  return 'web'
}

export function resolveDefaultFarmCustomerType(customerType?: V1CustomerType | null): FarmCustomerType {
  if (customerType === 'new' || customerType === 'existing') {
    return customerType
  }
  return 'all'
}

export function createFarmCheckDraft(defaults?: {
  platform?: V1Platform | FarmPlatform | null
  customerType?: V1CustomerType | null
  region?: string | null
}): FarmCheckDraft {
  return {
    platform: resolveDefaultFarmPlatform(defaults?.platform),
    customerType: resolveDefaultFarmCustomerType(defaults?.customerType),
    region: defaults?.region?.trim() || FARM_DEFAULT_REGION,
    forceRefresh: false,
  }
}

export function validateFarmCheckDraft(draft: FarmCheckDraft): FarmCheckErrors {
  const errors: FarmCheckErrors = {}
  const trimmedRegion = draft.region.trim()
  if (trimmedRegion !== '') {
    if (Array.from(trimmedRegion).length > MAX_REGION_LEN || REGION_FORBIDDEN_RE.test(trimmedRegion)) {
      errors.region = `Код региона не должен содержать пробелов и превышать ${MAX_REGION_LEN} символа`
    }
  }
  return errors
}

export function hasFarmCheckErrors(errors: FarmCheckErrors): boolean {
  return Object.values(errors).some(Boolean)
}

export function buildStartFarmCheckRequest(draft: FarmCheckDraft): StartAdminFarmCheckRequestDto {
  const region = draft.region.trim()
  return {
    platform: draft.platform,
    customer_type: draft.customerType,
    ...(region !== '' ? { region } : {}),
    force_refresh: draft.forceRefresh,
  }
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

export function formatFarmCheckDiscount(discount: AdminFarmCheckDiscountDto | null | undefined): string | null {
  if (!discount) return null

  const parts: string[] = []
  if (typeof discount.percent === 'number' && Number.isFinite(discount.percent) && discount.percent > 0) {
    parts.push(`${RU_NUMBER_FORMATTER.format(discount.percent)}%`)
  }
  if (typeof discount.minor === 'number' && Number.isFinite(discount.minor) && discount.minor > 0) {
    const currency = discount.currency?.trim().toUpperCase() || 'RUB'
    const major = minorToMajor(discount.minor, currency)
    const symbol = CURRENCY_SYMBOLS[currency] ?? currency
    parts.push(`${RU_NUMBER_FORMATTER.format(major)} ${symbol}`)
  }

  if (parts.length === 0) return null
  if (parts.length === 2) return `Скидка ${parts[0]} (${parts[1]})`
  return `Скидка ${parts[0]}`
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

function normalizeLabel(value: string): string {
  return value.trim().toLowerCase().replaceAll('ё', 'е').replace(/\s+/g, ' ')
}

export function matchFarmMerchantCapability(
  capabilities: AdminVerificationCapabilities | null | undefined,
  target: { merchantSlug?: string | null; merchantName?: string | null },
): AdminFarmCapabilityMerchant | null {
  if (!capabilities || capabilities.merchants.length === 0) return null

  const slug = target.merchantSlug?.trim().toLowerCase()
  if (slug) {
    const bySlug = capabilities.merchants.find((m) => m.merchantSlug.trim().toLowerCase() === slug)
    if (bySlug) return bySlug
  }

  const name = target.merchantName ? normalizeLabel(target.merchantName) : ''
  if (name) {
    const byName = capabilities.merchants.find((m) => normalizeLabel(m.displayName) === name)
    if (byName) return byName
  }

  return null
}

export function describeMerchantFarmAvailability(params: {
  capabilities?: AdminVerificationCapabilities | null
  loading?: boolean
  error?: string | null
  merchantSlug?: string | null
  merchantName?: string | null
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

  const capability = matchFarmMerchantCapability(params.capabilities, {
    merchantSlug: params.merchantSlug,
    merchantName: params.merchantName,
  })

  if (!capability) {
    const availableNames = params.capabilities.merchants.filter((m) => m.available).map((m) => m.displayName)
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

  if (capability.circuitState === 'open') {
    return {
      kind: 'circuit_open',
      tone: 'warning',
      badgeLabel: 'Адаптер на паузе',
      detail: `Сработал circuit breaker · ${formatSessionsCount(capability.healthySessions)} · слотов: ${capability.onlineSlots}`,
      capability,
    }
  }

  if (!capability.available || capability.healthySessions === 0) {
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

  const available = params.capabilities.merchants.filter((m) => m.available)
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

export function formatFarmCheckErrorMessage(status: number, serverMessage?: string | null): string {
  const raw = serverMessage?.trim() ?? ''
  const lower = raw.toLowerCase()

  if (status === 401) {
    return raw || 'Сессия истекла'
  }
  if (status === 403) {
    return 'Недостаточно прав для запуска проверки на ферме'
  }
  if (status === 404) {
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
    return raw
  }
  if (status === 409) {
    if (lower.includes('archived')) {
      return 'Магазин находится в архиве — запуск проверки недоступен'
    }
    if (lower.includes('personal') || lower.includes('one-time')) {
      return 'Персональные и одноразовые промокоды не проверяются автоматически'
    }
    if (lower.includes('cannot be cancelled')) {
      return 'Проверку нельзя отменить: она уже выполняется или завершена'
    }
    if (lower.includes('conflict')) {
      return 'Конфликт состояния проверки — обновите страницу и попробуйте снова'
    }
    return raw || 'Операция недоступна в текущем состоянии ресурса'
  }
  if (status === 422) {
    if (lower.includes('not configured') || lower.includes('slug')) {
      return 'Для магазина не настроен slug для проверки на ферме'
    }
    return raw || 'Магазин не настроен для проверки на ферме'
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
    return raw || 'Проверка временно недоступна'
  }

  return raw || `Ошибка сервера (${status})`
}
