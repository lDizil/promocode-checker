import { createServerFn } from '@tanstack/react-start'
import { deleteCookie, getCookie, getRequestHeader, getRequestProtocol, setCookie } from '@tanstack/react-start/server'
import { z } from 'zod'

import { isMockApi } from '@/common/api-mode.ts'
import { v1PromoCodePageSchema, v1UuidSchema, type V1PromoCode } from '@/common/catalog-v1.ts'
import { logger } from '@/common/logger.ts'

import { extractJwtCookieMaxAgeSeconds, normalizeTokenInput, parsePrincipalHint } from '../model/admin.ts'
import {
  adminFarmCheckDto,
  adminMerchantDto,
  adminMerchantListFilterDto,
  adminMerchantPageDto,
  adminOfferDto,
  adminOfferListFilterDto,
  adminOfferPageDto,
  adminRoleDto,
  adminSubmissionDto,
  adminSubmissionListFilterDto,
  adminSubmissionPageDto,
  adminVerificationCapabilitiesDto,
  createMerchantRequestDto,
  createOfferRequestDto,
  manualCheckRequestDto,
  manualCheckResponseDto,
  merchantPatchDto,
  promoCodePatchDto,
  publishSubmissionRequestDto,
  publishSubmissionResponseDto,
  rejectSubmissionRequestDto,
  staffMerchantPageDto,
  startAdminFarmCheckRequestDto,
  type AdminActionResult,
  type AdminFarmCheckDto,
  type AdminLoginResult,
  type AdminMerchantDto,
  type AdminMerchantPageDto,
  type AdminOfferDto,
  type AdminOfferPageDto,
  type AdminRole,
  type AdminSession,
  type AdminSubmissionDto,
  type AdminSubmissionPageDto,
  type AdminVerificationCapabilitiesDto,
  type ManualCheckResponseDto,
  type PublishSubmissionResponseDto,
  type StaffMerchantDto,
} from './admin.dto.ts'

const ADMIN_COOKIE = 'admin_token'
const ADMIN_ROLE_COOKIE = 'admin_role'
const DEFAULT_API_ORIGIN = 'http://127.0.0.1:8080'
const V1_PAGE_LIMIT = 100
const V1_MAX_OFFSET = 10_000

const errorPayloadSchema = z.object({ error: z.string() })

function serverApiOrigin(): string {
  const configured = process.env['API_ORIGIN']?.trim()
  if (configured) return configured.replace(/\/+$/, '')
  return isMockApi ? `http://localhost:${process.env['PORT'] ?? '3000'}` : DEFAULT_API_ORIGIN
}

function isHttpsRequest(): boolean {
  const forwarded = getRequestHeader('x-forwarded-proto')?.split(',')[0]?.trim().toLowerCase()
  if (forwarded === 'https') return true
  try {
    return getRequestProtocol() === 'https'
  } catch {
    return false
  }
}

function cookieOptions(token: string) {
  const maxAge = extractJwtCookieMaxAgeSeconds(token)
  return {
    httpOnly: true,
    sameSite: 'strict' as const,
    secure: isHttpsRequest(),
    path: '/',
    ...(maxAge !== undefined ? { maxAge } : {}),
  }
}

function setAdminSessionCookies(token: string, role: AdminRole): void {
  const opts = cookieOptions(token)
  setCookie(ADMIN_COOKIE, token, opts)
  setCookie(ADMIN_ROLE_COOKIE, role, opts)
}

function setAdminRoleCookie(token: string, role: AdminRole): void {
  setCookie(ADMIN_ROLE_COOKIE, role, cookieOptions(token))
}

function clearAdminCookies(): void {
  deleteCookie(ADMIN_COOKIE, { path: '/' })
  deleteCookie(ADMIN_ROLE_COOKIE, { path: '/' })
}

function readStoredRole(): AdminRole | null {
  const raw = getCookie(ADMIN_ROLE_COOKIE)
  const parsed = adminRoleDto.safeParse(raw)
  return parsed.success ? parsed.data : null
}

async function readErrorMessage(response: Response, fallback: string): Promise<string> {
  try {
    const raw: unknown = await response.json()
    const parsed = errorPayloadSchema.safeParse(raw)
    if (parsed.success && parsed.data.error.trim() !== '') {
      return parsed.data.error.trim().slice(0, 300)
    }
  } catch {
    // Non-JSON error body from upstream/proxy; fall back to status label.
  }
  return fallback
}

async function backendFetch(
  path: string,
  token: string | null,
  init?: Omit<RequestInit, 'headers'> & { headers?: Record<string, string> },
): Promise<Response | null> {
  const headers: Record<string, string> = {
    accept: 'application/json',
    ...init?.headers,
  }
  if (token) {
    headers['authorization'] = `Bearer ${token}`
  }

  try {
    return await fetch(`${serverApiOrigin()}${path}`, {
      ...init,
      headers,
      redirect: 'manual',
    })
  } catch {
    return null
  }
}

function requireStoredToken(): string | null {
  const raw = getCookie(ADMIN_COOKIE)
  if (!raw || raw.trim() === '') return null
  return raw
}

function strictParse<Schema extends z.ZodType>(
  path: string,
  schema: Schema,
  data: unknown,
): AdminActionResult<z.output<Schema>> {
  const parsed = schema.safeParse(data)
  if (parsed.success) return { ok: true, data: parsed.data }
  logger.error('AdminApiContractError', { path, issues: parsed.error.issues })
  return { ok: false, status: 502, error: 'Ответ сервера не соответствует контракту OpenAPI' }
}

async function requestAdminJson<Schema extends z.ZodType>(
  path: string,
  schema: Schema,
  init?: { method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'; body?: unknown },
): Promise<AdminActionResult<z.output<Schema>>> {
  const token = requireStoredToken()
  if (!token) {
    return { ok: false, status: 401, error: 'Требуется авторизация' }
  }

  const response = await backendFetch(path, token, {
    method: init?.method ?? 'GET',
    ...(init?.body !== undefined
      ? { headers: { 'content-type': 'application/json' }, body: JSON.stringify(init.body) }
      : {}),
  })

  if (!response) {
    return { ok: false, status: 502, error: 'Бэкенд недоступен. Попробуйте позже' }
  }

  if (response.status === 401) {
    clearAdminCookies()
    return { ok: false, status: 401, error: await readErrorMessage(response, 'Сессия истекла') }
  }

  if (!response.ok) {
    return { ok: false, status: response.status, error: await readErrorMessage(response, `Ошибка ${response.status}`) }
  }

  let json: unknown
  try {
    json = await response.json()
  } catch {
    return { ok: false, status: 502, error: 'Сервер вернул некорректный JSON' }
  }
  return strictParse(path, schema, json)
}

async function requestPublicForStaffJson<Schema extends z.ZodType>(
  path: string,
  schema: Schema,
): Promise<AdminActionResult<z.output<Schema>>> {
  const token = requireStoredToken()
  if (!token) {
    return { ok: false, status: 401, error: 'Требуется авторизация' }
  }

  const response = await backendFetch(path, null, { method: 'GET' })
  if (!response) {
    return { ok: false, status: 502, error: 'Бэкенд недоступен. Попробуйте позже' }
  }
  if (!response.ok) {
    return { ok: false, status: response.status, error: await readErrorMessage(response, `Ошибка ${response.status}`) }
  }

  let json: unknown
  try {
    json = await response.json()
  } catch {
    return { ok: false, status: 502, error: 'Сервер вернул некорректный JSON' }
  }
  return strictParse(path, schema, json)
}

async function requestAdminNoContent(
  path: string,
  init: { method: 'PATCH' | 'DELETE'; body?: unknown },
): Promise<AdminActionResult<null>> {
  const token = requireStoredToken()
  if (!token) {
    return { ok: false, status: 401, error: 'Требуется авторизация' }
  }

  const response = await backendFetch(path, token, {
    method: init.method,
    ...(init.body !== undefined
      ? { headers: { 'content-type': 'application/json' }, body: JSON.stringify(init.body) }
      : {}),
  })

  if (!response) {
    return { ok: false, status: 502, error: 'Бэкенд недоступен. Попробуйте позже' }
  }

  if (response.status === 401) {
    clearAdminCookies()
    return { ok: false, status: 401, error: await readErrorMessage(response, 'Сессия истекла') }
  }

  if (!response.ok) {
    return { ok: false, status: response.status, error: await readErrorMessage(response, `Ошибка ${response.status}`) }
  }

  return { ok: true, data: null }
}

export const getAdminSessionServerFn = createServerFn({ method: 'GET' }).handler(async (): Promise<AdminSession> => {
  const token = requireStoredToken()
  if (!token) return { authenticated: false, reason: 'missing' }

  const storedRole = readStoredRole()

  // Rate-limit safety: Go increments AuthFailIPPolicy on every 401 OR 403.
  // When stored role is 'editor', probe ONLY StaffBearer (/api/v1/admin/submissions) to avoid 403s.
  if (storedRole === 'editor') {
    const subRes = await backendFetch('/api/v1/admin/submissions?limit=1', token, { method: 'GET' })
    if (!subRes) return { authenticated: false, reason: 'unavailable' }
    if (subRes.status === 200) {
      return { authenticated: true, role: 'editor', principal: parsePrincipalHint(token) }
    }
    if (subRes.status === 401) {
      clearAdminCookies()
      return { authenticated: false, reason: 'expired' }
    }
    if (subRes.status === 403) {
      clearAdminCookies()
      return { authenticated: false, reason: 'forbidden' }
    }
    return { authenticated: false, reason: 'unavailable' }
  }

  const adminRes = await backendFetch('/api/v1/admin/merchants?limit=1', token, { method: 'GET' })
  if (!adminRes) {
    return { authenticated: false, reason: 'unavailable' }
  }
  if (adminRes.status === 200) {
    if (storedRole !== 'admin') setAdminRoleCookie(token, 'admin')
    return { authenticated: true, role: 'admin', principal: parsePrincipalHint(token) }
  }
  if (adminRes.status === 401) {
    clearAdminCookies()
    return { authenticated: false, reason: 'expired' }
  }
  if (adminRes.status === 403) {
    // Check once whether the user was downgraded from admin to editor (or had no role cookie yet).
    const subRes = await backendFetch('/api/v1/admin/submissions?limit=1', token, { method: 'GET' })
    if (!subRes) return { authenticated: false, reason: 'unavailable' }
    if (subRes.status === 200) {
      setAdminRoleCookie(token, 'editor')
      return { authenticated: true, role: 'editor', principal: parsePrincipalHint(token) }
    }
    if (subRes.status === 401) {
      clearAdminCookies()
      return { authenticated: false, reason: 'expired' }
    }
    if (subRes.status === 403) {
      clearAdminCookies()
      return { authenticated: false, reason: 'forbidden' }
    }
    return { authenticated: false, reason: 'unavailable' }
  }
  return { authenticated: false, reason: 'unavailable' }
})

export const loginAdminServerFn = createServerFn({ method: 'POST' })
  .validator(z.object({ token: z.string() }))
  .handler(async ({ data }): Promise<AdminLoginResult> => {
    const token = normalizeTokenInput(data.token)
    if (token === '' || token.length > 4096) {
      return { ok: false, code: 'invalid', message: 'Введите непустой Bearer-токен' }
    }

    // Step 1: Probe StaffBearer endpoint first so invalid tokens fail once without extra probes.
    const staffProbe = await backendFetch('/api/v1/admin/submissions?limit=1', token, { method: 'GET' })
    if (!staffProbe) {
      return { ok: false, code: 'unavailable', message: 'Бэкенд недоступен. Проверьте подключение и попробуйте снова' }
    }
    if (staffProbe.status === 401) {
      return { ok: false, code: 'unauthorized', message: 'Недействительный или просроченный токен' }
    }
    if (staffProbe.status === 403) {
      return {
        ok: false,
        code: 'forbidden',
        message: 'Недостаточно прав: для входа в панель требуется роль editor или admin',
      }
    }
    if (staffProbe.status !== 200) {
      return {
        ok: false,
        code: 'unavailable',
        message: await readErrorMessage(staffProbe, `Сервер вернул ошибку ${staffProbe.status}`),
      }
    }

    // Step 2: Only after StaffBearer 200, probe AdminBearer ONCE to distinguish 'admin' vs 'editor'.
    const adminProbe = await backendFetch('/api/v1/admin/merchants?limit=1', token, { method: 'GET' })
    if (!adminProbe) {
      return { ok: false, code: 'unavailable', message: 'Бэкенд недоступен. Проверьте подключение и попробуйте снова' }
    }
    if (adminProbe.status === 200) {
      setAdminSessionCookies(token, 'admin')
      return { ok: true, role: 'admin', principal: parsePrincipalHint(token) }
    }
    if (adminProbe.status === 403) {
      setAdminSessionCookies(token, 'editor')
      return { ok: true, role: 'editor', principal: parsePrincipalHint(token) }
    }
    if (adminProbe.status === 401) {
      return { ok: false, code: 'unauthorized', message: 'Недействительный или просроченный токен' }
    }

    return {
      ok: false,
      code: 'unavailable',
      message: await readErrorMessage(adminProbe, `Сервер вернул ошибку ${adminProbe.status}`),
    }
  })

export const logoutAdminServerFn = createServerFn({ method: 'POST' }).handler((): { ok: true } => {
  clearAdminCookies()
  return { ok: true }
})

export const listAdminMerchantsServerFn = createServerFn({ method: 'GET' })
  .validator(adminMerchantListFilterDto)
  .handler(async ({ data }): Promise<AdminActionResult<AdminMerchantPageDto>> => {
    const qs = new URLSearchParams()
    if (data.limit !== undefined) qs.set('limit', String(data.limit))
    if (data.offset !== undefined) qs.set('offset', String(data.offset))
    if (data.status !== undefined) qs.set('status', data.status)
    if (data.verification_enabled !== undefined) qs.set('verification_enabled', String(data.verification_enabled))
    const search = data.search?.replaceAll('\0', '').trim().slice(0, 100)
    if (search) qs.set('search', search)
    const query = qs.toString()
    return requestAdminJson(`/api/v1/admin/merchants${query ? `?${query}` : ''}`, adminMerchantPageDto)
  })

export const listStaffMerchantsServerFn = createServerFn({ method: 'GET' }).handler(
  async (): Promise<AdminActionResult<StaffMerchantDto[]>> => {
    const token = requireStoredToken()
    if (!token) return { ok: false, status: 401, error: 'Требуется авторизация' }

    const items: StaffMerchantDto[] = []
    let offset = 0
    while (offset < V1_MAX_OFFSET) {
      const qs = new URLSearchParams({
        limit: String(V1_PAGE_LIMIT),
        offset: String(offset),
      })
      const path = `/api/v1/merchants?${qs.toString()}`
      const parsed = await requestPublicForStaffJson(path, staffMerchantPageDto)
      if (!parsed.ok) return parsed
      items.push(...parsed.data.items)
      if (!parsed.data.has_more || parsed.data.items.length === 0) break
      offset += V1_PAGE_LIMIT
    }
    return { ok: true, data: items }
  },
)

export const getAdminMerchantServerFn = createServerFn({ method: 'GET' })
  .validator(z.object({ id: v1UuidSchema }))
  .handler(async ({ data }): Promise<AdminActionResult<AdminMerchantDto>> => {
    return requestAdminJson(`/api/v1/admin/merchants/${encodeURIComponent(data.id)}`, adminMerchantDto)
  })

export const createAdminMerchantServerFn = createServerFn({ method: 'POST' })
  .validator(createMerchantRequestDto)
  .handler(async ({ data }): Promise<AdminActionResult<AdminMerchantDto>> => {
    return requestAdminJson('/api/v1/admin/merchants', adminMerchantDto, {
      method: 'POST',
      body: data,
    })
  })

export const setAdminMerchantVisibilityServerFn = createServerFn({ method: 'POST' })
  .validator(z.object({ id: v1UuidSchema, visible: z.boolean() }))
  .handler(async ({ data }): Promise<AdminActionResult<AdminMerchantDto>> => {
    return requestAdminJson(`/api/v1/admin/merchants/${encodeURIComponent(data.id)}/visibility`, adminMerchantDto, {
      method: 'PUT',
      body: { visible: data.visible },
    })
  })

export const setAdminMerchantVerificationServerFn = createServerFn({ method: 'POST' })
  .validator(z.object({ id: v1UuidSchema, enabled: z.boolean() }))
  .handler(async ({ data }): Promise<AdminActionResult<AdminMerchantDto>> => {
    return requestAdminJson(`/api/v1/admin/merchants/${encodeURIComponent(data.id)}/verification`, adminMerchantDto, {
      method: 'PUT',
      body: { enabled: data.enabled },
    })
  })

export const archiveAdminMerchantServerFn = createServerFn({ method: 'POST' })
  .validator(z.object({ id: v1UuidSchema }))
  .handler(async ({ data }): Promise<AdminActionResult<AdminMerchantDto>> => {
    return requestAdminJson(`/api/v1/admin/merchants/${encodeURIComponent(data.id)}/archive`, adminMerchantDto, {
      method: 'POST',
    })
  })

export const updateAdminMerchantServerFn = createServerFn({ method: 'POST' })
  .validator(z.object({ id: v1UuidSchema, patch: merchantPatchDto }))
  .handler(async ({ data }): Promise<AdminActionResult<null>> => {
    return requestAdminNoContent(`/api/v1/merchants/${encodeURIComponent(data.id)}`, {
      method: 'PATCH',
      body: data.patch,
    })
  })

export const listAdminMerchantPromoCodesServerFn = createServerFn({ method: 'GET' })
  .validator(z.object({ merchantId: v1UuidSchema }))
  .handler(async ({ data }): Promise<AdminActionResult<V1PromoCode[]>> => {
    const token = requireStoredToken()
    if (!token) return { ok: false, status: 401, error: 'Требуется авторизация' }

    const items: V1PromoCode[] = []
    let offset = 0
    while (offset < V1_MAX_OFFSET) {
      const qs = new URLSearchParams({
        merchant_id: data.merchantId,
        limit: String(V1_PAGE_LIMIT),
        offset: String(offset),
      })
      const path = `/api/v1/promocodes?${qs.toString()}`
      const parsed = await requestPublicForStaffJson(path, v1PromoCodePageSchema)
      if (!parsed.ok) return parsed
      items.push(...parsed.data.items)
      if (!parsed.data.has_more || parsed.data.items.length === 0) break
      offset += V1_PAGE_LIMIT
    }
    return { ok: true, data: items }
  })

export const updateAdminPromoCodeServerFn = createServerFn({ method: 'POST' })
  .validator(z.object({ id: v1UuidSchema, patch: promoCodePatchDto }))
  .handler(async ({ data }): Promise<AdminActionResult<null>> => {
    return requestAdminNoContent(`/api/v1/promocodes/${encodeURIComponent(data.id)}`, {
      method: 'PATCH',
      body: data.patch,
    })
  })

export const hideAdminPromoCodeServerFn = createServerFn({ method: 'POST' })
  .validator(z.object({ id: v1UuidSchema }))
  .handler(async ({ data }): Promise<AdminActionResult<null>> => {
    return requestAdminNoContent(`/api/v1/promocodes/${encodeURIComponent(data.id)}`, {
      method: 'DELETE',
    })
  })

export const listAdminSubmissionsServerFn = createServerFn({ method: 'GET' })
  .validator(adminSubmissionListFilterDto)
  .handler(async ({ data }): Promise<AdminActionResult<AdminSubmissionPageDto>> => {
    const qs = new URLSearchParams()
    if (data.limit !== undefined) qs.set('limit', String(data.limit))
    if (data.offset !== undefined) qs.set('offset', String(data.offset))
    if (data.status !== undefined) qs.set('status', data.status)
    if (data.merchant_id !== undefined) qs.set('merchant_id', data.merchant_id)
    if (data.personal_suspected !== undefined) qs.set('personal_suspected', String(data.personal_suspected))
    const search = data.search?.replaceAll('\0', '').trim().slice(0, 100)
    if (search) qs.set('search', search)
    const query = qs.toString()
    return requestAdminJson(`/api/v1/admin/submissions${query ? `?${query}` : ''}`, adminSubmissionPageDto)
  })

export const getAdminSubmissionServerFn = createServerFn({ method: 'GET' })
  .validator(z.object({ id: v1UuidSchema }))
  .handler(async ({ data }): Promise<AdminActionResult<AdminSubmissionDto>> => {
    return requestAdminJson(`/api/v1/admin/submissions/${encodeURIComponent(data.id)}`, adminSubmissionDto)
  })

export const publishAdminSubmissionServerFn = createServerFn({ method: 'POST' })
  .validator(z.object({ id: v1UuidSchema, body: publishSubmissionRequestDto }))
  .handler(async ({ data }): Promise<AdminActionResult<PublishSubmissionResponseDto>> => {
    return requestAdminJson(
      `/api/v1/admin/submissions/${encodeURIComponent(data.id)}/publish`,
      publishSubmissionResponseDto,
      {
        method: 'POST',
        body: data.body,
      },
    )
  })

export const rejectAdminSubmissionServerFn = createServerFn({ method: 'POST' })
  .validator(z.object({ id: v1UuidSchema, body: rejectSubmissionRequestDto }))
  .handler(async ({ data }): Promise<AdminActionResult<AdminSubmissionDto>> => {
    return requestAdminJson(`/api/v1/admin/submissions/${encodeURIComponent(data.id)}/reject`, adminSubmissionDto, {
      method: 'POST',
      body: data.body,
    })
  })

export const listStaffOffersServerFn = createServerFn({ method: 'GET' })
  .validator(adminOfferListFilterDto)
  .handler(async ({ data }): Promise<AdminActionResult<AdminOfferPageDto>> => {
    const qs = new URLSearchParams()
    if (data.limit !== undefined) qs.set('limit', String(data.limit))
    if (data.offset !== undefined) qs.set('offset', String(data.offset))
    if (data.merchant_id !== undefined) qs.set('merchant_id', data.merchant_id)
    if (data.kind !== undefined) qs.set('kind', data.kind)
    const category = data.category?.replaceAll('\0', '').trim().slice(0, 64)
    if (category) qs.set('category', category)
    if (data.include_ended !== undefined) qs.set('include_ended', String(data.include_ended))
    const search = data.search?.replaceAll('\0', '').trim().slice(0, 100)
    if (search) qs.set('search', search)
    const query = qs.toString()
    return requestPublicForStaffJson(`/api/v1/offers${query ? `?${query}` : ''}`, adminOfferPageDto)
  })

export const createAdminOfferServerFn = createServerFn({ method: 'POST' })
  .validator(createOfferRequestDto)
  .handler(async ({ data }): Promise<AdminActionResult<AdminOfferDto>> => {
    return requestAdminJson('/api/v1/admin/offers', adminOfferDto, {
      method: 'POST',
      body: data,
    })
  })

export const recordManualOfferCheckServerFn = createServerFn({ method: 'POST' })
  .validator(z.object({ offerId: v1UuidSchema, body: manualCheckRequestDto }))
  .handler(async ({ data }): Promise<AdminActionResult<ManualCheckResponseDto>> => {
    return requestAdminJson(
      `/api/v1/admin/offers/${encodeURIComponent(data.offerId)}/checks/manual`,
      manualCheckResponseDto,
      {
        method: 'POST',
        body: data.body,
      },
    )
  })

export const getStaffOfferServerFn = createServerFn({ method: 'GET' })
  .validator(z.object({ id: v1UuidSchema }))
  .handler(async ({ data }): Promise<AdminActionResult<AdminOfferDto>> => {
    return requestPublicForStaffJson(`/api/v1/offers/${encodeURIComponent(data.id)}`, adminOfferDto)
  })

export const getAdminVerificationCapabilitiesServerFn = createServerFn({ method: 'GET' }).handler(
  async (): Promise<AdminActionResult<AdminVerificationCapabilitiesDto>> => {
    return requestAdminJson('/api/v1/admin/verification/capabilities', adminVerificationCapabilitiesDto)
  },
)

export const startAdminFarmCheckServerFn = createServerFn({ method: 'POST' })
  .validator(z.object({ offerId: v1UuidSchema, body: startAdminFarmCheckRequestDto.optional() }))
  .handler(async ({ data }): Promise<AdminActionResult<AdminFarmCheckDto>> => {
    return requestAdminJson(`/api/v1/admin/offers/${encodeURIComponent(data.offerId)}/checks/farm`, adminFarmCheckDto, {
      method: 'POST',
      body: data.body ?? {},
    })
  })

export const getAdminFarmCheckServerFn = createServerFn({ method: 'GET' })
  .validator(z.object({ checkId: v1UuidSchema, refresh: z.boolean().optional() }))
  .handler(async ({ data }): Promise<AdminActionResult<AdminFarmCheckDto>> => {
    const query = data.refresh === false ? '' : '?refresh=true'
    return requestAdminJson(`/api/v1/admin/checks/${encodeURIComponent(data.checkId)}${query}`, adminFarmCheckDto)
  })

export const cancelAdminFarmCheckServerFn = createServerFn({ method: 'POST' })
  .validator(z.object({ checkId: v1UuidSchema }))
  .handler(async ({ data }): Promise<AdminActionResult<AdminFarmCheckDto>> => {
    return requestAdminJson(`/api/v1/admin/checks/${encodeURIComponent(data.checkId)}/cancel`, adminFarmCheckDto, {
      method: 'POST',
    })
  })
