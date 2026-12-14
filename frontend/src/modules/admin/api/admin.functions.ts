import { createServerFn } from '@tanstack/react-start'
import { deleteCookie, getCookie, getRequestHeader, getRequestProtocol, setCookie } from '@tanstack/react-start/server'
import { z } from 'zod'

import { isMockApi } from '@/common/api-mode.ts'
import { v1PromoCodePageSchema, v1UuidSchema, type V1PromoCode } from '@/common/catalog-v1.ts'
import { logger } from '@/common/logger.ts'

import { extractJwtCookieMaxAgeSeconds, normalizeTokenInput, parsePrincipalHint } from '../model/admin.ts'
import {
  adminMerchantDto,
  adminMerchantListFilterDto,
  adminMerchantPageDto,
  merchantPatchDto,
  promoCodePatchDto,
  type AdminActionResult,
  type AdminLoginResult,
  type AdminMerchantDto,
  type AdminMerchantPageDto,
  type AdminSession,
} from './admin.dto.ts'

const ADMIN_COOKIE = 'admin_token'
const DEFAULT_API_ORIGIN = 'http://127.0.0.1:8080'
const V1_PROMO_LIMIT = 100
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

function setAdminTokenCookie(token: string): void {
  const maxAge = extractJwtCookieMaxAgeSeconds(token)
  setCookie(ADMIN_COOKIE, token, {
    httpOnly: true,
    sameSite: 'strict',
    secure: isHttpsRequest(),
    path: '/',
    ...(maxAge !== undefined ? { maxAge } : {}),
  })
}

function clearAdminTokenCookie(): void {
  deleteCookie(ADMIN_COOKIE, { path: '/' })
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
    clearAdminTokenCookie()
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
    clearAdminTokenCookie()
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

  const response = await backendFetch('/api/v1/admin/merchants?limit=1', token, { method: 'GET' })
  if (!response) {
    return { authenticated: false, reason: 'unavailable' }
  }
  if (response.status === 200) {
    return { authenticated: true, principal: parsePrincipalHint(token) }
  }
  if (response.status === 401) {
    clearAdminTokenCookie()
    return { authenticated: false, reason: 'expired' }
  }
  if (response.status === 403) {
    clearAdminTokenCookie()
    return { authenticated: false, reason: 'forbidden' }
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

    const response = await backendFetch('/api/v1/admin/merchants?limit=1', token, { method: 'GET' })
    if (!response) {
      return { ok: false, code: 'unavailable', message: 'Бэкенд недоступен. Проверьте подключение и попробуйте снова' }
    }

    if (response.status === 200) {
      setAdminTokenCookie(token)
      return { ok: true, principal: parsePrincipalHint(token) }
    }

    if (response.status === 401) {
      return { ok: false, code: 'unauthorized', message: 'Недействительный или просроченный токен' }
    }

    if (response.status === 403) {
      return {
        ok: false,
        code: 'forbidden',
        message: 'Недостаточно прав: для входа в админку требуется роль admin (режим editor откроется в BR-817)',
      }
    }

    return {
      ok: false,
      code: 'unavailable',
      message: await readErrorMessage(response, `Сервер вернул ошибку ${response.status}`),
    }
  })

export const logoutAdminServerFn = createServerFn({ method: 'POST' }).handler((): { ok: true } => {
  clearAdminTokenCookie()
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

export const getAdminMerchantServerFn = createServerFn({ method: 'GET' })
  .validator(z.object({ id: v1UuidSchema }))
  .handler(async ({ data }): Promise<AdminActionResult<AdminMerchantDto>> => {
    return requestAdminJson(`/api/v1/admin/merchants/${encodeURIComponent(data.id)}`, adminMerchantDto)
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
        limit: String(V1_PROMO_LIMIT),
        offset: String(offset),
      })
      const path = `/api/v1/promocodes?${qs.toString()}`
      const response = await backendFetch(path, null, { method: 'GET' })
      if (!response) return { ok: false, status: 502, error: 'Бэкенд недоступен' }
      if (!response.ok) {
        return {
          ok: false,
          status: response.status,
          error: await readErrorMessage(response, `Ошибка ${response.status}`),
        }
      }
      let json: unknown
      try {
        json = await response.json()
      } catch {
        return { ok: false, status: 502, error: 'Сервер вернул некорректный JSON' }
      }
      const parsed = strictParse(path, v1PromoCodePageSchema, json)
      if (!parsed.ok) return parsed
      items.push(...parsed.data.items)
      if (!parsed.data.has_more || parsed.data.items.length === 0) break
      offset += V1_PROMO_LIMIT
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
