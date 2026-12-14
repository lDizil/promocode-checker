import { describe, expect, it } from 'vitest'

import { adminMerchantDto, adminMerchantPageDto } from '../api/admin.dto.ts'
import {
  canMutateMerchant,
  extractJwtCookieMaxAgeSeconds,
  getGlobalFlagOverrides,
  isArchivedMerchant,
  normalizeTokenInput,
  parsePrincipalHint,
  toAdminMerchant,
} from './admin.ts'

function encodeBase64UrlJson(obj: Record<string, unknown>): string {
  return Buffer.from(JSON.stringify(obj), 'utf8').toString('base64url')
}

function makeFakeJwt(payload: Record<string, unknown>): string {
  return `${encodeBase64UrlJson({ alg: 'HS256', typ: 'JWT' })}.${encodeBase64UrlJson(payload)}.signature`
}

describe('admin model & token helpers', () => {
  it('normalizes token input and strips accidental Bearer prefix', () => {
    expect(normalizeTokenInput('  demo-token  ')).toBe('demo-token')
    expect(normalizeTokenInput('Bearer   my.jwt.token  ')).toBe('my.jwt.token')
    expect(normalizeTokenInput('bearer secret123')).toBe('secret123')
    expect(normalizeTokenInput('   ')).toBe('')
  })

  it('extracts principal hints from JWT payload and falls back to static token', () => {
    const exp = Math.floor(Date.parse('2026-12-20T12:00:00Z') / 1000)
    const jwt = makeFakeJwt({ sub: 'admin@promocode.local', exp })
    expect(parsePrincipalHint(jwt)).toEqual({
      kind: 'jwt',
      subject: 'admin@promocode.local',
      expiresAt: '2026-12-20T12:00:00.000Z',
    })

    const utf8Jwt = makeFakeJwt({ sub: 'илья@team.ru' })
    expect(parsePrincipalHint(utf8Jwt)).toEqual({
      kind: 'jwt',
      subject: 'илья@team.ru',
      expiresAt: null,
    })

    expect(parsePrincipalHint('plain-break-glass-secret-token')).toEqual({ kind: 'static' })
    expect(parsePrincipalHint('not.valid.base64!!!')).toEqual({ kind: 'static' })
  })

  it('computes bounded cookie maxAge from JWT exp', () => {
    const now = Date.parse('2026-12-13T12:00:00Z')
    const oneHourJwt = makeFakeJwt({ sub: 'a', exp: Math.floor(now / 1000) + 3600 })
    expect(extractJwtCookieMaxAgeSeconds(oneHourJwt, now)).toBe(3600)

    const longLivedJwt = makeFakeJwt({ sub: 'a', exp: Math.floor(now / 1000) + 60 * 60 * 24 * 30 })
    expect(extractJwtCookieMaxAgeSeconds(longLivedJwt, now)).toBe(60 * 60 * 24 * 7)

    const expiredJwt = makeFakeJwt({ sub: 'a', exp: Math.floor(now / 1000) - 10 })
    expect(extractJwtCookieMaxAgeSeconds(expiredJwt, now)).toBe(0)

    expect(extractJwtCookieMaxAgeSeconds('static-token', now)).toBeUndefined()
  })

  it('maps AdminMerchantDto strictly and detects global flag overrides vs archived state', () => {
    const raw = adminMerchantDto.parse({
      id: '11111111-1111-4111-8111-111111111104',
      name: 'Wildberries',
      site_url: 'https://www.wildberries.ru',
      visibility_status: 'visible',
      visible: true,
      effective_visible: false,
      verification_enabled: true,
      effective_verification_enabled: false,
      verification_message: 'Проверка временно недоступна',
      promo_code_count: 2,
      promo_check_count: 6,
    })
    const merchant = toAdminMerchant(raw)
    expect(canMutateMerchant(merchant)).toBe(true)
    expect(isArchivedMerchant(merchant)).toBe(false)
    expect(getGlobalFlagOverrides(merchant)).toEqual({
      visibilityOverriddenByGlobal: true,
      verificationOverriddenByGlobal: true,
    })

    const archived = toAdminMerchant(
      adminMerchantDto.parse({
        id: '11111111-1111-4111-8111-111111111105',
        name: 'Old',
        site_url: '',
        visibility_status: 'archived',
        visible: false,
        effective_visible: false,
        verification_enabled: false,
        effective_verification_enabled: false,
        archived_at: '2026-11-20T11:30:00Z',
        promo_code_count: 5,
        promo_check_count: 42,
      }),
    )
    expect(canMutateMerchant(archived)).toBe(false)
    expect(isArchivedMerchant(archived)).toBe(true)
    expect(archived.archivedAt?.toISOString()).toBe('2026-11-20T11:30:00.000Z')
    expect(getGlobalFlagOverrides(archived)).toEqual({
      visibilityOverriddenByGlobal: false,
      verificationOverriddenByGlobal: false,
    })

    expect(() =>
      adminMerchantPageDto.parse({
        items: [{ ...raw, unexpected_field: true }],
        limit: 20,
        offset: 0,
        has_more: false,
      }),
    ).toThrow(/Unrecognized key/i)
  })
})
