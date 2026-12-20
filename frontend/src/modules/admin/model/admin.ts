import type {
  AdminCheckStatus,
  AdminMerchantDto,
  AdminMerchantPageDto,
  AdminMerchantVisibility,
  AdminOfferAudience,
  AdminOfferAvailabilityStatus,
  AdminOfferDto,
  AdminOfferKind,
  AdminOfferLifecycle,
  AdminOfferPageDto,
  AdminOfferPublicationStatus,
  AdminOfferRequirement,
  AdminOfferSourceKind,
  AdminOfferType,
  AdminPrincipal,
  AdminRole,
  AdminSubmissionDto,
  AdminSubmissionPageDto,
  AdminVerificationMethod,
  StaffMerchantDto,
  SubmissionSourceKind,
  SubmissionStatus,
} from '../api/admin.dto.ts'

export interface AdminMerchant {
  id: string
  slug: string | null
  name: string
  siteUrl: string
  description: string | null
  visibilityStatus: AdminMerchantVisibility
  visible: boolean
  effectiveVisible: boolean
  verificationEnabled: boolean
  effectiveVerificationEnabled: boolean
  verificationMessage: string | null
  archivedAt: Date | null
  promoCodeCount: number
  promoCheckCount: number
}

export interface AdminMerchantPage {
  items: AdminMerchant[]
  limit: number
  offset: number
  hasMore: boolean
}

export interface AdminMerchantFilter {
  search?: string
  status?: AdminMerchantVisibility
  verificationEnabled?: boolean
  limit?: number
  offset?: number
}

export interface StaffMerchant {
  id: string
  name: string
  siteUrl: string
  category: string | null
  categorySlug: string | null
  verificationEnabled: boolean
}

export interface AdminSubmission {
  id: string
  status: SubmissionStatus
  merchantId: string | null
  merchantSlug: string | null
  submittedMerchantName: string
  merchantName: string | null
  code: string
  value: string
  firstOrderOnly: boolean
  minOrder: number | null
  minOrderMinor: number | null
  categoriesNote: string | null
  appOnly: boolean
  expiresAt: Date | null
  expiresAtIso: string | null
  sourceKind: SubmissionSourceKind
  sourceUrl: string | null
  selfChecked: boolean
  notPersonal: boolean
  isPersonalSuspected: boolean
  personalFlagReason: string | null
  rejectionReason: string | null
  promoCodeId: string | null
  moderatedAt: Date | null
  createdAt: Date
}

export interface AdminSubmissionPage {
  items: AdminSubmission[]
  total: number
  limit: number
  offset: number
  hasMore: boolean
}

export interface AdminSubmissionFilter {
  status?: SubmissionStatus
  merchantId?: string
  personalSuspected?: boolean
  search?: string
  limit?: number
  offset?: number
}

export interface AdminOffer {
  id: string
  type: AdminOfferType
  merchantId: string
  merchantSlug: string
  merchantName: string
  merchantSiteUrl: string
  title: string
  descriptionShort: string | null
  mechanicText: string | null
  code: string | null
  category: string
  categorySlug: string
  value: AdminOfferDto['value']
  conditions: AdminOfferDto['conditions']
  availability: AdminOfferDto['availability']
  startsAt: Date | null
  expiresAt: Date | null
  endedAt: Date | null
  clockStart: AdminOfferDto['clock_start']
  afterEnd: string | null
  gotchas: readonly string[]
  eligibility: AdminOfferDto['eligibility']
  howToGet: AdminOfferDto['how_to_get']
  audience: readonly AdminOfferAudience[]
  source: {
    kind: AdminOfferSourceKind
    name: string | null
    url: string | null
    seenAt: Date | null
  } | null
  applyUrl: string
  targetUrl: string
  adMarking: AdminOfferDto['ad_marking']
  verification: {
    lastCheckedAt: Date | null
    method: AdminVerificationMethod | null
    score: number | null
    success7d: number
    fail7d: number
    checkStatus: AdminCheckStatus | null
    checkContext: AdminOfferDto['verification']['check_context']
  }
  verificationEnabled: boolean
  verificationMessage: string | null
  lifecycle: AdminOfferLifecycle
}

export interface AdminOfferPage {
  items: AdminOffer[]
  total: number
  limit: number
  offset: number
  hasMore: boolean
}

export interface AdminOfferFilter {
  search?: string
  kind?: AdminOfferKind
  category?: string
  merchantId?: string
  includeEnded?: boolean
  limit?: number
  offset?: number
}

export interface GlobalFlagOverrides {
  visibilityOverriddenByGlobal: boolean
  verificationOverriddenByGlobal: boolean
}

export const ADMIN_MERCHANTS_PAGE_SIZE = 20
export const ADMIN_SUBMISSIONS_PAGE_SIZE = 20
export const ADMIN_OFFERS_PAGE_SIZE = 20

export const ADMIN_ROLE_LABELS: Record<AdminRole, string> = {
  admin: 'Администратор',
  editor: 'Редактор',
}

const MAX_ADMIN_CATEGORY_LEN = 64

export type AdminCategoryGroup = 'main' | 'free' | 'legacy'

export interface AdminCategoryOption {
  slug: string
  title: string
  group: AdminCategoryGroup
}

export const ADMIN_KNOWN_CATEGORIES: readonly AdminCategoryOption[] = [
  { slug: 'food', title: 'Еда и продукты', group: 'main' },
  { slug: 'marketplaces', title: 'Маркетплейсы', group: 'main' },
  { slug: 'clothing', title: 'Одежда', group: 'main' },
  { slug: 'subscriptions', title: 'Подписки', group: 'main' },
  { slug: 'travel', title: 'Путешествия', group: 'main' },
  { slug: 'free', title: 'Бесплатно', group: 'free' },
  { slug: 'free/cloud', title: 'Облака и VPS', group: 'free' },
  { slug: 'free/ai', title: 'ИИ-модели и API', group: 'free' },
  { slug: 'free/hosting', title: 'Хостинг', group: 'free' },
  { slug: 'free/tools', title: 'Инструменты', group: 'free' },
  { slug: 'free/students', title: 'Студентам', group: 'free' },
  { slug: 'other', title: 'Другое', group: 'main' },
]

const ADMIN_CATEGORY_BY_SLUG = new Map<string, string>(ADMIN_KNOWN_CATEGORIES.map((cat) => [cat.slug, cat.title]))

export function isKnownAdminCategorySlug(slug: string): boolean {
  return ADMIN_CATEGORY_BY_SLUG.has(slug.trim())
}

export function getAdminCategoryTitle(slug: string): string {
  const trimmed = slug.trim()
  if (trimmed === '') return 'Другое'
  return ADMIN_CATEGORY_BY_SLUG.get(trimmed) ?? trimmed
}

export function getAdminCategoryOptions(currentSlug?: string | null): readonly AdminCategoryOption[] {
  const trimmed = currentSlug?.trim() ?? ''
  if (trimmed === '' || ADMIN_CATEGORY_BY_SLUG.has(trimmed)) {
    return ADMIN_KNOWN_CATEGORIES
  }
  return [{ slug: trimmed, title: `${trimmed} (текущая)`, group: 'legacy' }, ...ADMIN_KNOWN_CATEGORIES]
}

export function validateAdminCategorySlug(
  raw: string,
  options: { required: boolean; allowedLegacyCategory?: string | null },
): string | undefined {
  const trimmed = raw.trim()
  if (trimmed === '') {
    return options.required ? 'Выберите категорию каталога' : undefined
  }
  if (raw.includes('\0') || Array.from(trimmed).length > MAX_ADMIN_CATEGORY_LEN) {
    return `Категория не должна превышать ${MAX_ADMIN_CATEGORY_LEN} символов`
  }
  const allowedLegacy = options.allowedLegacyCategory?.trim() ?? ''
  if (!isKnownAdminCategorySlug(trimmed) && (allowedLegacy === '' || trimmed !== allowedLegacy)) {
    return 'Выберите категорию из списка каталога'
  }
  return undefined
}

export const OFFER_TYPE_LABELS: Record<AdminOfferType, string> = {
  promo_code: 'Промокод',
  sale: 'Акция / скидка',
  cashback: 'Кешбэк',
  free_credit: 'Грант / бонусный счёт',
  free_tier: 'Бесплатный тариф',
  trial: 'Пробный период',
  student: 'Студенческая программа',
  startup: 'Программа для стартапов',
}

export const OFFER_KIND_LABELS: Record<AdminOfferKind, string> = {
  code: 'Промокоды',
  sale: 'Акции',
  cashback: 'Кешбэк',
  free: 'Бесплатно',
}

export const OFFER_SOURCE_KIND_LABELS: Record<AdminOfferSourceKind, string> = {
  partner_api: 'Партнёрский API',
  official_page: 'Официальная страница',
  partner_channel: 'Канал партнёра',
  user_submission: 'Заявка пользователя',
  user_forward: 'Переслал пользователь',
}

export const SUBMISSION_SOURCE_KIND_LABELS: Record<SubmissionSourceKind, string> = {
  telegram: 'Telegram',
  email: 'Рассылка / Email',
  site: 'Сайт магазина',
  blogger: 'Блогер / медиа',
  other: 'Другой источник',
}

export const SUBMISSION_STATUS_LABELS: Record<SubmissionStatus, string> = {
  pending: 'На модерации',
  published: 'Опубликована',
  rejected: 'Отклонена',
}

export const CHECK_STATUS_LABELS: Record<AdminCheckStatus, string> = {
  applied: 'Сработал',
  rejected: 'Не сработал',
  inconclusive: 'Неопределённо',
}

export const VERIFICATION_METHOD_LABELS: Record<AdminVerificationMethod, string> = {
  api: 'API',
  cart_test: 'Автопроверка корзины',
  crowd: 'Отзывы',
  manual: 'Ручная проверка',
}

export const PUBLICATION_STATUS_LABELS: Record<AdminOfferPublicationStatus, string> = {
  published: 'Опубликован',
  check_only: 'Только проверка',
  pending: 'Черновик (ожидает)',
}

export const OFFER_REQUIREMENT_LABELS: Record<AdminOfferRequirement, string> = {
  card: 'Банковская карта РФ',
  foreign_card: 'Зарубежная карта',
  phone: 'Номер телефона',
  kyc: 'Верификация (KYC)',
  corporate_domain: 'Корпоративная почта',
  student_status: 'Статус студента',
}

export const OFFER_AUDIENCE_LABELS: Record<AdminOfferAudience, string> = {
  individual: 'Физлица',
  student: 'Студенты',
  business: 'Бизнес',
}

export const OFFER_AVAILABILITY_LABELS: Record<AdminOfferAvailabilityStatus, string> = {
  yes: 'Доступно из РФ',
  partial: 'С ограничениями',
  no: 'Недоступно из РФ',
}

export const OFFER_LIFECYCLE_LABELS: Record<AdminOfferLifecycle, string> = {
  active: 'Активен',
  changed: 'Условия изменились',
  expired: 'Истёк',
  ended: 'Завершён',
}

const ADMIN_DATE_TIME_FORMATTER = new Intl.DateTimeFormat('ru-RU', {
  day: '2-digit',
  month: '2-digit',
  year: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
  timeZone: 'Europe/Moscow',
})

const ADMIN_DATE_FORMATTER = new Intl.DateTimeFormat('ru-RU', {
  day: '2-digit',
  month: '2-digit',
  year: 'numeric',
  timeZone: 'Europe/Moscow',
})

export function toAdminMerchant(dto: AdminMerchantDto): AdminMerchant {
  return {
    id: dto.id,
    slug: dto.slug ?? null,
    name: dto.name,
    siteUrl: dto.site_url,
    description: dto.description ?? null,
    visibilityStatus: dto.visibility_status,
    visible: dto.visible,
    effectiveVisible: dto.effective_visible,
    verificationEnabled: dto.verification_enabled,
    effectiveVerificationEnabled: dto.effective_verification_enabled,
    verificationMessage: dto.verification_message ?? null,
    archivedAt: dto.archived_at ? new Date(dto.archived_at) : null,
    promoCodeCount: dto.promo_code_count,
    promoCheckCount: dto.promo_check_count,
  }
}

export function toAdminMerchantPage(dto: AdminMerchantPageDto): AdminMerchantPage {
  return {
    items: dto.items.map(toAdminMerchant),
    limit: dto.limit,
    offset: dto.offset,
    hasMore: dto.has_more,
  }
}

export function toStaffMerchant(dto: StaffMerchantDto): StaffMerchant {
  return {
    id: dto.id,
    name: dto.name,
    siteUrl: dto.site_url,
    category: dto.category ?? null,
    categorySlug: dto.category_slug ?? null,
    verificationEnabled: dto.verification_enabled,
  }
}

export function toAdminSubmission(dto: AdminSubmissionDto): AdminSubmission {
  return {
    id: dto.id,
    status: dto.status,
    merchantId: dto.merchant_id,
    merchantSlug: dto.merchant_slug,
    submittedMerchantName: dto.submitted_merchant_name,
    merchantName: dto.merchant_name,
    code: dto.code,
    value: dto.value,
    firstOrderOnly: dto.first_order_only,
    minOrder: dto.min_order,
    minOrderMinor: dto.min_order_minor,
    categoriesNote: dto.categories_note,
    appOnly: dto.app_only,
    expiresAt: dto.expires_at ? new Date(dto.expires_at) : null,
    expiresAtIso: dto.expires_at,
    sourceKind: dto.source_kind,
    sourceUrl: dto.source_url,
    selfChecked: dto.self_checked === 'yes',
    notPersonal: dto.not_personal,
    isPersonalSuspected: dto.is_personal_suspected,
    personalFlagReason: dto.personal_flag_reason,
    rejectionReason: dto.rejection_reason,
    promoCodeId: dto.promo_code_id,
    moderatedAt: dto.moderated_at ? new Date(dto.moderated_at) : null,
    createdAt: new Date(dto.created_at),
  }
}

export function toAdminSubmissionPage(dto: AdminSubmissionPageDto): AdminSubmissionPage {
  return {
    items: dto.items.map(toAdminSubmission),
    total: dto.total,
    limit: dto.limit,
    offset: dto.offset,
    hasMore: dto.has_more,
  }
}

export function toAdminOffer(dto: AdminOfferDto): AdminOffer {
  return {
    id: dto.id,
    type: dto.type,
    merchantId: dto.merchant_id,
    merchantSlug: dto.merchant.slug,
    merchantName: dto.merchant.name,
    merchantSiteUrl: dto.merchant.site_url,
    title: dto.title,
    descriptionShort: dto.description_short,
    mechanicText: dto.mechanic_text,
    code: dto.code,
    category: dto.category,
    categorySlug: dto.category_slug,
    value: dto.value,
    conditions: dto.conditions,
    availability: dto.availability,
    startsAt: dto.starts_at ? new Date(dto.starts_at) : null,
    expiresAt: dto.expires_at ? new Date(dto.expires_at) : null,
    endedAt: dto.ended_at ? new Date(dto.ended_at) : null,
    clockStart: dto.clock_start,
    afterEnd: dto.after_end,
    gotchas: dto.gotchas,
    eligibility: dto.eligibility,
    howToGet: dto.how_to_get,
    audience: dto.audience,
    source: dto.source
      ? {
          kind: dto.source.kind,
          name: dto.source.name,
          url: dto.source.url,
          seenAt: dto.source.seen_at ? new Date(dto.source.seen_at) : null,
        }
      : null,
    applyUrl: dto.apply_url,
    targetUrl: dto.target_url,
    adMarking: dto.ad_marking,
    verification: {
      lastCheckedAt: dto.verification.last_checked_at ? new Date(dto.verification.last_checked_at) : null,
      method: dto.verification.method,
      score: dto.verification.score,
      success7d: dto.verification.success_7d,
      fail7d: dto.verification.fail_7d,
      checkStatus: dto.verification.check_status,
      checkContext: dto.verification.check_context,
    },
    verificationEnabled: dto.verification_enabled,
    verificationMessage: dto.verification_message ?? null,
    lifecycle: dto.lifecycle,
  }
}

export function toAdminOfferPage(dto: AdminOfferPageDto): AdminOfferPage {
  return {
    items: dto.items.map(toAdminOffer),
    total: dto.total,
    limit: dto.limit,
    offset: dto.offset,
    hasMore: dto.has_more,
  }
}

export function formatAdminOfferValue(value: AdminOfferDto['value']): string {
  if (value.label && value.label.trim() !== '') return value.label
  const raw = value.value ?? String(value.amount)
  if (value.kind === 'percent') return `−${raw}%`
  if (value.kind === 'credit') {
    const suffix = value.duration_days ? ` на ${value.duration_days} дн.` : ''
    return `${raw} ${value.currency ?? ''}${suffix}`.trim()
  }
  if (value.kind === 'quota') {
    const suffix = value.duration_days ? ` (${value.duration_days} дн.)` : ''
    return `${raw}${value.currency ? ` ${value.currency}` : ''}${suffix}`.trim()
  }
  return `−${raw} ${value.currency ?? ''}`.trim()
}

export function isFreeOfferType(offerType: AdminOfferType): boolean {
  return (
    offerType === 'free_credit' ||
    offerType === 'free_tier' ||
    offerType === 'trial' ||
    offerType === 'student' ||
    offerType === 'startup'
  )
}

export function isArchivedMerchant(merchant: Pick<AdminMerchant, 'visibilityStatus'>): boolean {
  return merchant.visibilityStatus === 'archived'
}

export function canMutateMerchant(merchant: Pick<AdminMerchant, 'visibilityStatus'>): boolean {
  return merchant.visibilityStatus !== 'archived'
}

export function getGlobalFlagOverrides(
  merchant: Pick<
    AdminMerchant,
    'visibilityStatus' | 'visible' | 'effectiveVisible' | 'verificationEnabled' | 'effectiveVerificationEnabled'
  >,
): GlobalFlagOverrides {
  if (merchant.visibilityStatus === 'archived') {
    return { visibilityOverriddenByGlobal: false, verificationOverriddenByGlobal: false }
  }
  return {
    visibilityOverriddenByGlobal: merchant.visible && !merchant.effectiveVisible,
    verificationOverriddenByGlobal: merchant.verificationEnabled && !merchant.effectiveVerificationEnabled,
  }
}

export function formatAdminDateTime(date: Date): string {
  return ADMIN_DATE_TIME_FORMATTER.format(date)
}

export function formatAdminDate(date: Date): string {
  return ADMIN_DATE_FORMATTER.format(date)
}

export function normalizeTokenInput(raw: string): string {
  const trimmed = raw.trim()
  if (/^bearer\s+/i.test(trimmed)) {
    return trimmed.replace(/^bearer\s+/i, '').trim()
  }
  return trimmed
}

function decodeBase64UrlJson(segment: string): Record<string, unknown> | null {
  try {
    const normalized = segment.replaceAll('-', '+').replaceAll('_', '/')
    const padded = normalized.padEnd(Math.ceil(normalized.length / 4) * 4, '=')
    const binary = atob(padded)
    const bytes = new Uint8Array(binary.length)
    for (let i = 0; i < binary.length; i++) {
      bytes[i] = binary.charCodeAt(i)
    }
    const text = new TextDecoder().decode(bytes)
    const parsed: unknown = JSON.parse(text)
    if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return null
    return parsed as Record<string, unknown>
  } catch {
    return null
  }
}

export function parsePrincipalHint(token: string): AdminPrincipal {
  const parts = token.split('.')
  if (parts.length !== 3) return { kind: 'static' }
  const payload = decodeBase64UrlJson(parts[1] ?? '')
  if (!payload || typeof payload['sub'] !== 'string' || payload['sub'].trim() === '') {
    return { kind: 'static' }
  }
  const exp = payload['exp']
  const expiresAt = typeof exp === 'number' && Number.isFinite(exp) ? new Date(exp * 1000).toISOString() : null
  return {
    kind: 'jwt',
    subject: payload['sub'].trim(),
    expiresAt,
  }
}

export function extractJwtCookieMaxAgeSeconds(token: string, nowMs: number = Date.now()): number | undefined {
  const parts = token.split('.')
  if (parts.length !== 3) return undefined
  const payload = decodeBase64UrlJson(parts[1] ?? '')
  if (!payload || typeof payload['exp'] !== 'number' || !Number.isFinite(payload['exp'])) {
    return undefined
  }
  const remaining = Math.floor(payload['exp'] - nowMs / 1000)
  if (remaining <= 0) return 0
  const SEVEN_DAYS_S = 60 * 60 * 24 * 7
  return Math.min(remaining, SEVEN_DAYS_S)
}
