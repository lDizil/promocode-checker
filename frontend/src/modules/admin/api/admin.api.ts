import { v1PromoCodePageSchema, type V1PromoCode } from '@/common/catalog-v1.ts'
import { basePrefix } from '@/common/http.ts'

import { normalizeTokenInput, parsePrincipalHint } from '../model/admin.ts'
import {
  AdminApiError,
  adminMerchantDto,
  adminMerchantPageDto,
  type AdminActionResult,
  type AdminLoginResult,
  type AdminMerchantDto,
  type AdminMerchantListFilterDto,
  type AdminMerchantPageDto,
  type AdminSession,
  type MerchantPatchDto,
  type PromoCodePatchDto,
} from './admin.dto.ts'
import {
  archiveAdminMerchantServerFn,
  getAdminMerchantServerFn,
  getAdminSessionServerFn,
  hideAdminPromoCodeServerFn,
  listAdminMerchantPromoCodesServerFn,
  listAdminMerchantsServerFn,
  loginAdminServerFn,
  logoutAdminServerFn,
  setAdminMerchantVerificationServerFn,
  setAdminMerchantVisibilityServerFn,
  updateAdminMerchantServerFn,
  updateAdminPromoCodeServerFn,
} from './admin.functions.ts'

const isStaticDemo = import.meta.env.VITE_STATIC_DEMO === 'on'

// In-memory only for static demo builds (GitHub Pages without Node BFF); never persisted to Web Storage.
let staticDemoToken: string | null = null

function unwrap<T>(result: AdminActionResult<T>, path: string): T {
  if (result.ok) return result.data
  throw new AdminApiError(result.status, result.error, path)
}

async function staticDemoFetch(path: string, init?: RequestInit): Promise<Response> {
  const headers = new Headers(init?.headers)
  headers.set('accept', 'application/json')
  if (staticDemoToken) {
    headers.set('authorization', `Bearer ${staticDemoToken}`)
  }
  return fetch(`${basePrefix()}${path}`, { ...init, headers })
}

async function readDemoError(response: Response): Promise<string> {
  try {
    const payload = (await response.json()) as { error?: unknown }
    if (typeof payload.error === 'string' && payload.error.trim() !== '') return payload.error.trim()
  } catch {
    // Ignore non-JSON bodies
  }
  return `Ошибка ${response.status}`
}

export async function getAdminSession(): Promise<AdminSession> {
  if (!isStaticDemo) return getAdminSessionServerFn()
  if (!staticDemoToken) return { authenticated: false, reason: 'missing' }
  const res = await staticDemoFetch('/api/v1/admin/merchants?limit=1')
  if (res.status === 200) return { authenticated: true, principal: parsePrincipalHint(staticDemoToken) }
  staticDemoToken = null
  if (res.status === 403) return { authenticated: false, reason: 'forbidden' }
  return { authenticated: false, reason: 'expired' }
}

export async function loginAdmin(rawToken: string): Promise<AdminLoginResult> {
  if (!isStaticDemo) return loginAdminServerFn({ data: { token: rawToken } })
  const token = normalizeTokenInput(rawToken)
  if (!token) return { ok: false, code: 'invalid', message: 'Введите непустой Bearer-токен' }
  const res = await fetch(`${basePrefix()}/api/v1/admin/merchants?limit=1`, {
    headers: { accept: 'application/json', authorization: `Bearer ${token}` },
  })
  if (res.status === 200) {
    staticDemoToken = token
    return { ok: true, principal: parsePrincipalHint(token) }
  }
  if (res.status === 401) {
    return { ok: false, code: 'unauthorized', message: 'Недействительный или просроченный токен' }
  }
  if (res.status === 403) {
    return {
      ok: false,
      code: 'forbidden',
      message: 'Недостаточно прав: для входа в админку требуется роль admin (режим editor откроется в BR-817)',
    }
  }
  return { ok: false, code: 'unavailable', message: await readDemoError(res) }
}

export async function logoutAdmin(): Promise<void> {
  if (isStaticDemo) {
    staticDemoToken = null
    return
  }
  await logoutAdminServerFn()
}

export async function listAdminMerchants(filter: AdminMerchantListFilterDto): Promise<AdminMerchantPageDto> {
  if (!isStaticDemo) {
    return unwrap(await listAdminMerchantsServerFn({ data: filter }), '/api/v1/admin/merchants')
  }
  const qs = new URLSearchParams()
  if (filter.limit !== undefined) qs.set('limit', String(filter.limit))
  if (filter.offset !== undefined) qs.set('offset', String(filter.offset))
  if (filter.status !== undefined) qs.set('status', filter.status)
  if (filter.verification_enabled !== undefined) qs.set('verification_enabled', String(filter.verification_enabled))
  if (filter.search?.trim()) qs.set('search', filter.search.trim())
  const path = `/api/v1/admin/merchants${qs.toString() ? `?${qs.toString()}` : ''}`
  const res = await staticDemoFetch(path)
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
  return adminMerchantPageDto.parse(await res.json())
}

export async function getAdminMerchant(id: string): Promise<AdminMerchantDto> {
  const path = `/api/v1/admin/merchants/${encodeURIComponent(id)}`
  if (!isStaticDemo) {
    return unwrap(await getAdminMerchantServerFn({ data: { id } }), path)
  }
  const res = await staticDemoFetch(path)
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
  return adminMerchantDto.parse(await res.json())
}

export async function setAdminMerchantVisibility(id: string, visible: boolean): Promise<AdminMerchantDto> {
  const path = `/api/v1/admin/merchants/${encodeURIComponent(id)}/visibility`
  if (!isStaticDemo) {
    return unwrap(await setAdminMerchantVisibilityServerFn({ data: { id, visible } }), path)
  }
  const res = await staticDemoFetch(path, {
    method: 'PUT',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ visible }),
  })
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
  return adminMerchantDto.parse(await res.json())
}

export async function setAdminMerchantVerification(id: string, enabled: boolean): Promise<AdminMerchantDto> {
  const path = `/api/v1/admin/merchants/${encodeURIComponent(id)}/verification`
  if (!isStaticDemo) {
    return unwrap(await setAdminMerchantVerificationServerFn({ data: { id, enabled } }), path)
  }
  const res = await staticDemoFetch(path, {
    method: 'PUT',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ enabled }),
  })
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
  return adminMerchantDto.parse(await res.json())
}

export async function archiveAdminMerchant(id: string): Promise<AdminMerchantDto> {
  const path = `/api/v1/admin/merchants/${encodeURIComponent(id)}/archive`
  if (!isStaticDemo) {
    return unwrap(await archiveAdminMerchantServerFn({ data: { id } }), path)
  }
  const res = await staticDemoFetch(path, { method: 'POST' })
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
  return adminMerchantDto.parse(await res.json())
}

export async function updateAdminMerchant(id: string, patch: MerchantPatchDto): Promise<void> {
  const path = `/api/v1/merchants/${encodeURIComponent(id)}`
  if (!isStaticDemo) {
    unwrap(await updateAdminMerchantServerFn({ data: { id, patch } }), path)
    return
  }
  const res = await staticDemoFetch(path, {
    method: 'PATCH',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(patch),
  })
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
}

export async function listAdminMerchantPromoCodes(merchantId: string): Promise<V1PromoCode[]> {
  const path = `/api/v1/promocodes?merchant_id=${encodeURIComponent(merchantId)}`
  if (!isStaticDemo) {
    return unwrap(await listAdminMerchantPromoCodesServerFn({ data: { merchantId } }), path)
  }
  const res = await staticDemoFetch(`${path}&limit=100&offset=0`)
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
  return v1PromoCodePageSchema.parse(await res.json()).items
}

export async function updateAdminPromoCode(id: string, patch: PromoCodePatchDto): Promise<void> {
  const path = `/api/v1/promocodes/${encodeURIComponent(id)}`
  if (!isStaticDemo) {
    unwrap(await updateAdminPromoCodeServerFn({ data: { id, patch } }), path)
    return
  }
  const res = await staticDemoFetch(path, {
    method: 'PATCH',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(patch),
  })
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
}

export async function hideAdminPromoCode(id: string): Promise<void> {
  const path = `/api/v1/promocodes/${encodeURIComponent(id)}`
  if (!isStaticDemo) {
    unwrap(await hideAdminPromoCodeServerFn({ data: { id } }), path)
    return
  }
  const res = await staticDemoFetch(path, { method: 'DELETE' })
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
}
