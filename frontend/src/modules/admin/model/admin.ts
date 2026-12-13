import type {
  AdminMerchantDto,
  AdminMerchantPageDto,
  AdminMerchantVisibility,
  AdminPrincipal,
} from '../api/admin.dto.ts'

export interface AdminMerchant {
  id: string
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

export interface GlobalFlagOverrides {
  visibilityOverriddenByGlobal: boolean
  verificationOverriddenByGlobal: boolean
}

export const ADMIN_MERCHANTS_PAGE_SIZE = 20

const ADMIN_DATE_TIME_FORMATTER = new Intl.DateTimeFormat('ru-RU', {
  day: '2-digit',
  month: '2-digit',
  year: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
  timeZone: 'Europe/Moscow',
})

export function toAdminMerchant(dto: AdminMerchantDto): AdminMerchant {
  return {
    id: dto.id,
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

/**
 * Extracts display-only principal metadata from a token AFTER the backend has validated it.
 * Never used for authorization decisions.
 */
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
