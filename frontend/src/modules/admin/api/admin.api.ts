import { v1PromoCodePageSchema, type V1PromoCode } from '@/common/catalog-v1.ts'
import { basePrefix } from '@/common/http.ts'

import { normalizeTokenInput, parsePrincipalHint } from '../model/admin.ts'
import { formatFarmCheckErrorMessage, type FarmCheckErrorContext } from '../model/farm-check.ts'
import {
  AdminApiError,
  adminFarmCheckDto,
  adminMerchantDto,
  adminMerchantPageDto,
  adminOfferDto,
  adminOfferPageDto,
  adminSubmissionDto,
  adminSubmissionPageDto,
  adminVerificationCapabilitiesDto,
  manualCheckResponseDto,
  publishSubmissionResponseDto,
  staffMerchantPageDto,
  type AdminActionResult,
  type AdminFarmCheckDto,
  type AdminLoginResult,
  type AdminMerchantDto,
  type AdminMerchantListFilterDto,
  type AdminMerchantPageDto,
  type AdminOfferDto,
  type AdminOfferListFilterDto,
  type AdminOfferPageDto,
  type AdminRole,
  type AdminSession,
  type AdminSubmissionDto,
  type AdminSubmissionListFilterDto,
  type AdminSubmissionPageDto,
  type AdminVerificationCapabilitiesDto,
  type CreateMerchantRequestDto,
  type CreateOfferRequestDto,
  type ManualCheckRequestDto,
  type ManualCheckResponseDto,
  type MerchantPatchDto,
  type PromoCodePatchDto,
  type PublishSubmissionRequestDto,
  type PublishSubmissionResponseDto,
  type RejectSubmissionRequestDto,
  type StaffMerchantDto,
  type StartAdminFarmCheckRequestDto,
} from './admin.dto.ts'
import {
  archiveAdminMerchantServerFn,
  cancelAdminFarmCheckServerFn,
  createAdminMerchantServerFn,
  createAdminOfferServerFn,
  getAdminFarmCheckServerFn,
  getAdminMerchantServerFn,
  getAdminSessionServerFn,
  getAdminSubmissionServerFn,
  getAdminVerificationCapabilitiesServerFn,
  getStaffOfferServerFn,
  hideAdminPromoCodeServerFn,
  listAdminMerchantPromoCodesServerFn,
  listAdminMerchantsServerFn,
  listAdminSubmissionsServerFn,
  listStaffMerchantsServerFn,
  listStaffOffersServerFn,
  loginAdminServerFn,
  logoutAdminServerFn,
  publishAdminSubmissionServerFn,
  recordManualOfferCheckServerFn,
  rejectAdminSubmissionServerFn,
  setAdminMerchantVerificationServerFn,
  setAdminMerchantVisibilityServerFn,
  startAdminFarmCheckServerFn,
  updateAdminMerchantServerFn,
  updateAdminPromoCodeServerFn,
} from './admin.functions.ts'

const isStaticDemo = import.meta.env.VITE_STATIC_DEMO === 'on'

// In-memory only for static demo builds (GitHub Pages without Node BFF); never persisted to Web Storage.
let staticDemoToken: string | null = null
let staticDemoRole: AdminRole | null = null

function unwrap<T>(result: AdminActionResult<T>, path: string): T {
  if (result.ok) return result.data
  throw new AdminApiError(result.status, result.error, path)
}

function unwrapFarm<T>(result: AdminActionResult<T>, path: string, context: FarmCheckErrorContext): T {
  if (result.ok) return result.data
  throw new AdminApiError(result.status, formatFarmCheckErrorMessage(result.status, result.error, context), path)
}

async function staticDemoFetch(path: string, init?: RequestInit, includeAuth = true): Promise<Response> {
  const headers = new Headers(init?.headers)
  headers.set('accept', 'application/json')
  if (includeAuth && staticDemoToken) {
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

  if (staticDemoRole === 'editor') {
    const subRes = await staticDemoFetch('/api/v1/admin/submissions?limit=1')
    if (subRes.status === 200) {
      return { authenticated: true, role: 'editor', principal: parsePrincipalHint(staticDemoToken) }
    }
    staticDemoToken = null
    staticDemoRole = null
    if (subRes.status === 403) return { authenticated: false, reason: 'forbidden' }
    return { authenticated: false, reason: 'expired' }
  }

  const res = await staticDemoFetch('/api/v1/admin/merchants?limit=1')
  if (res.status === 200) {
    staticDemoRole = 'admin'
    return { authenticated: true, role: 'admin', principal: parsePrincipalHint(staticDemoToken) }
  }
  if (res.status === 403) {
    const subRes = await staticDemoFetch('/api/v1/admin/submissions?limit=1')
    if (subRes.status === 200) {
      staticDemoRole = 'editor'
      return { authenticated: true, role: 'editor', principal: parsePrincipalHint(staticDemoToken) }
    }
    staticDemoToken = null
    staticDemoRole = null
    if (subRes.status === 403) return { authenticated: false, reason: 'forbidden' }
    return { authenticated: false, reason: 'expired' }
  }
  staticDemoToken = null
  staticDemoRole = null
  return { authenticated: false, reason: 'expired' }
}

export async function loginAdmin(rawToken: string): Promise<AdminLoginResult> {
  if (!isStaticDemo) return loginAdminServerFn({ data: { token: rawToken } })
  const token = normalizeTokenInput(rawToken)
  if (!token) return { ok: false, code: 'invalid', message: 'Введите непустой Bearer-токен' }

  const staffRes = await fetch(`${basePrefix()}/api/v1/admin/submissions?limit=1`, {
    headers: { accept: 'application/json', authorization: `Bearer ${token}` },
  })
  if (staffRes.status === 401) {
    return { ok: false, code: 'unauthorized', message: 'Недействительный или просроченный токен' }
  }
  if (staffRes.status === 403) {
    return {
      ok: false,
      code: 'forbidden',
      message: 'Недостаточно прав: для входа в панель требуется роль editor или admin',
    }
  }
  if (staffRes.status !== 200) {
    return { ok: false, code: 'unavailable', message: await readDemoError(staffRes) }
  }

  const adminRes = await fetch(`${basePrefix()}/api/v1/admin/merchants?limit=1`, {
    headers: { accept: 'application/json', authorization: `Bearer ${token}` },
  })
  if (adminRes.status === 200) {
    staticDemoToken = token
    staticDemoRole = 'admin'
    return { ok: true, role: 'admin', principal: parsePrincipalHint(token) }
  }
  if (adminRes.status === 403) {
    staticDemoToken = token
    staticDemoRole = 'editor'
    return { ok: true, role: 'editor', principal: parsePrincipalHint(token) }
  }
  if (adminRes.status === 401) {
    return { ok: false, code: 'unauthorized', message: 'Недействительный или просроченный токен' }
  }
  return { ok: false, code: 'unavailable', message: await readDemoError(adminRes) }
}

export async function logoutAdmin(): Promise<void> {
  if (isStaticDemo) {
    staticDemoToken = null
    staticDemoRole = null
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

export async function listStaffMerchants(): Promise<StaffMerchantDto[]> {
  if (!isStaticDemo) {
    return unwrap(await listStaffMerchantsServerFn(), '/api/v1/merchants')
  }
  if (!staticDemoToken) throw new AdminApiError(401, 'Требуется авторизация', '/api/v1/merchants')
  const path = '/api/v1/merchants?limit=100&offset=0'
  const res = await staticDemoFetch(path, undefined, false)
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
  return staffMerchantPageDto.parse(await res.json()).items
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

export async function createAdminMerchant(body: CreateMerchantRequestDto): Promise<AdminMerchantDto> {
  const path = '/api/v1/admin/merchants'
  if (!isStaticDemo) {
    return unwrap(await createAdminMerchantServerFn({ data: body }), path)
  }
  const res = await staticDemoFetch(path, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(body),
  })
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
  const res = await staticDemoFetch(`${path}&limit=100&offset=0`, undefined, false)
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

export async function listAdminSubmissions(filter: AdminSubmissionListFilterDto): Promise<AdminSubmissionPageDto> {
  if (!isStaticDemo) {
    return unwrap(await listAdminSubmissionsServerFn({ data: filter }), '/api/v1/admin/submissions')
  }
  const qs = new URLSearchParams()
  if (filter.limit !== undefined) qs.set('limit', String(filter.limit))
  if (filter.offset !== undefined) qs.set('offset', String(filter.offset))
  if (filter.status !== undefined) qs.set('status', filter.status)
  if (filter.merchant_id !== undefined) qs.set('merchant_id', filter.merchant_id)
  if (filter.personal_suspected !== undefined) qs.set('personal_suspected', String(filter.personal_suspected))
  if (filter.search?.trim()) qs.set('search', filter.search.trim())
  const path = `/api/v1/admin/submissions${qs.toString() ? `?${qs.toString()}` : ''}`
  const res = await staticDemoFetch(path)
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
  return adminSubmissionPageDto.parse(await res.json())
}

export async function getAdminSubmission(id: string): Promise<AdminSubmissionDto> {
  const path = `/api/v1/admin/submissions/${encodeURIComponent(id)}`
  if (!isStaticDemo) {
    return unwrap(await getAdminSubmissionServerFn({ data: { id } }), path)
  }
  const res = await staticDemoFetch(path)
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
  return adminSubmissionDto.parse(await res.json())
}

export async function publishAdminSubmission(
  id: string,
  body: PublishSubmissionRequestDto,
): Promise<PublishSubmissionResponseDto> {
  const path = `/api/v1/admin/submissions/${encodeURIComponent(id)}/publish`
  if (!isStaticDemo) {
    return unwrap(await publishAdminSubmissionServerFn({ data: { id, body } }), path)
  }
  const res = await staticDemoFetch(path, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
  return publishSubmissionResponseDto.parse(await res.json())
}

export async function rejectAdminSubmission(id: string, body: RejectSubmissionRequestDto): Promise<AdminSubmissionDto> {
  const path = `/api/v1/admin/submissions/${encodeURIComponent(id)}/reject`
  if (!isStaticDemo) {
    return unwrap(await rejectAdminSubmissionServerFn({ data: { id, body } }), path)
  }
  const res = await staticDemoFetch(path, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
  return adminSubmissionDto.parse(await res.json())
}

export async function listStaffOffers(filter: AdminOfferListFilterDto): Promise<AdminOfferPageDto> {
  if (!isStaticDemo) {
    return unwrap(await listStaffOffersServerFn({ data: filter }), '/api/v1/offers')
  }
  if (!staticDemoToken) throw new AdminApiError(401, 'Требуется авторизация', '/api/v1/offers')
  const qs = new URLSearchParams()
  if (filter.limit !== undefined) qs.set('limit', String(filter.limit))
  if (filter.offset !== undefined) qs.set('offset', String(filter.offset))
  if (filter.merchant_id !== undefined) qs.set('merchant_id', filter.merchant_id)
  if (filter.kind !== undefined) qs.set('kind', filter.kind)
  if (filter.category?.trim()) qs.set('category', filter.category.trim())
  if (filter.include_ended !== undefined) qs.set('include_ended', String(filter.include_ended))
  if (filter.search?.trim()) qs.set('search', filter.search.trim())
  const path = `/api/v1/offers${qs.toString() ? `?${qs.toString()}` : ''}`
  const res = await staticDemoFetch(path, undefined, false)
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
  return adminOfferPageDto.parse(await res.json())
}

export async function createAdminOffer(body: CreateOfferRequestDto): Promise<AdminOfferDto> {
  const path = '/api/v1/admin/offers'
  if (!isStaticDemo) {
    return unwrap(await createAdminOfferServerFn({ data: body }), path)
  }
  const res = await staticDemoFetch(path, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
  return adminOfferDto.parse(await res.json())
}

export async function recordManualOfferCheck(
  offerId: string,
  body: ManualCheckRequestDto,
): Promise<ManualCheckResponseDto> {
  const path = `/api/v1/admin/offers/${encodeURIComponent(offerId)}/checks/manual`
  if (!isStaticDemo) {
    return unwrap(await recordManualOfferCheckServerFn({ data: { offerId, body } }), path)
  }
  const res = await staticDemoFetch(path, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
  return manualCheckResponseDto.parse(await res.json())
}

export async function getStaffOffer(id: string): Promise<AdminOfferDto> {
  const path = `/api/v1/offers/${encodeURIComponent(id)}`
  if (!isStaticDemo) {
    return unwrap(await getStaffOfferServerFn({ data: { id } }), path)
  }
  if (!staticDemoToken) throw new AdminApiError(401, 'Требуется авторизация', path)
  const res = await staticDemoFetch(path, undefined, false)
  if (!res.ok) throw new AdminApiError(res.status, await readDemoError(res), path)
  return adminOfferDto.parse(await res.json())
}

export async function getAdminVerificationCapabilities(): Promise<AdminVerificationCapabilitiesDto> {
  const path = '/api/v1/admin/verification/capabilities'
  if (!isStaticDemo) {
    return unwrapFarm(await getAdminVerificationCapabilitiesServerFn(), path, 'capabilities')
  }
  const res = await staticDemoFetch(path)
  if (!res.ok) {
    throw new AdminApiError(
      res.status,
      formatFarmCheckErrorMessage(res.status, await readDemoError(res), 'capabilities'),
      path,
    )
  }
  return adminVerificationCapabilitiesDto.parse(await res.json())
}

export async function startAdminFarmCheck(
  offerId: string,
  body?: StartAdminFarmCheckRequestDto,
): Promise<AdminFarmCheckDto> {
  const path = `/api/v1/admin/offers/${encodeURIComponent(offerId)}/checks/farm`
  if (!isStaticDemo) {
    return unwrapFarm(await startAdminFarmCheckServerFn({ data: { offerId, body } }), path, 'start')
  }
  const res = await staticDemoFetch(path, {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(body ?? {}),
  })
  if (!res.ok) {
    throw new AdminApiError(
      res.status,
      formatFarmCheckErrorMessage(res.status, await readDemoError(res), 'start'),
      path,
    )
  }
  return adminFarmCheckDto.parse(await res.json())
}

export async function getAdminFarmCheck(checkId: string, refresh = true): Promise<AdminFarmCheckDto> {
  const path = `/api/v1/admin/checks/${encodeURIComponent(checkId)}${refresh ? '?refresh=true' : ''}`
  if (!isStaticDemo) {
    return unwrapFarm(await getAdminFarmCheckServerFn({ data: { checkId, refresh } }), path, 'poll')
  }
  const res = await staticDemoFetch(path)
  if (!res.ok) {
    throw new AdminApiError(res.status, formatFarmCheckErrorMessage(res.status, await readDemoError(res), 'poll'), path)
  }
  return adminFarmCheckDto.parse(await res.json())
}

export async function cancelAdminFarmCheck(checkId: string): Promise<AdminFarmCheckDto> {
  const path = `/api/v1/admin/checks/${encodeURIComponent(checkId)}/cancel`
  if (!isStaticDemo) {
    return unwrapFarm(await cancelAdminFarmCheckServerFn({ data: { checkId } }), path, 'cancel')
  }
  const res = await staticDemoFetch(path, { method: 'POST' })
  if (!res.ok) {
    throw new AdminApiError(
      res.status,
      formatFarmCheckErrorMessage(res.status, await readDemoError(res), 'cancel'),
      path,
    )
  }
  return adminFarmCheckDto.parse(await res.json())
}
