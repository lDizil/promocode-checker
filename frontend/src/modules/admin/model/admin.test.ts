import { describe, expect, it } from 'vitest'

import { FREE_SUBCATEGORIES, TOP_CATEGORIES } from '@/modules/catalog/index.ts'

import {
  adminLoginResultDto,
  adminMerchantDto,
  adminMerchantPageDto,
  adminOfferDto,
  adminSessionDto,
  adminSubmissionDto,
  adminVerificationCapabilitiesDto,
} from '../api/admin.dto.ts'
import {
  adminMerchantFixtures,
  adminOfferFixtures,
  adminSubmissionFixtures,
  adminVerificationCapabilitiesFixture,
} from '../api/admin.mocks.ts'
import { getAdminHomeRoute, getAdminNavForRole } from '../ui/admin-nav.ts'
import {
  ADMIN_KNOWN_CATEGORIES,
  OFFER_SOURCE_KIND_LABELS,
  canMutateMerchant,
  extractJwtCookieMaxAgeSeconds,
  formatAdminOfferValue,
  getAdminCategoryOptions,
  getAdminCategoryTitle,
  getGlobalFlagOverrides,
  isArchivedMerchant,
  isFreeOfferType,
  isKnownAdminCategorySlug,
  normalizeTokenInput,
  parsePrincipalHint,
  toAdminMerchant,
  toAdminOffer,
  toAdminSubmission,
  validateAdminCategorySlug,
} from './admin.ts'

function encodeBase64UrlJson(obj: Record<string, unknown>): string {
  return Buffer.from(JSON.stringify(obj), 'utf8').toString('base64url')
}

function makeFakeJwt(payload: Record<string, unknown>): string {
  return `${encodeBase64UrlJson({ alg: 'HS256', typ: 'JWT' })}.${encodeBase64UrlJson(payload)}.signature`
}

describe('admin model, RBAC & OpenAPI DTO mappers', () => {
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

  it('validates role-aware session/login DTOs and filters navigation by admin vs editor role', () => {
    const editorSession = adminSessionDto.parse({
      authenticated: true,
      role: 'editor',
      principal: { kind: 'static' },
    })
    expect(editorSession.authenticated && editorSession.role).toBe('editor')

    const adminLogin = adminLoginResultDto.parse({
      ok: true,
      role: 'admin',
      principal: { kind: 'jwt', subject: 'boss@catalog.ru', expiresAt: null },
    })
    expect(adminLogin.ok && adminLogin.role).toBe('admin')

    expect(getAdminHomeRoute('admin')).toBe('/admin/merchants')
    expect(getAdminHomeRoute('editor')).toBe('/admin/submissions')
    expect(getAdminNavForRole('admin').map((item) => item.to)).toEqual([
      '/admin/merchants',
      '/admin/submissions',
      '/admin/offers',
    ])
    expect(getAdminNavForRole('editor').map((item) => item.to)).toEqual(['/admin/submissions', '/admin/offers'])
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

  it('strictly validates all mock fixtures against OpenAPI AdminMerchant, AdminSubmission, and Offer schemas', () => {
    const merchants = adminMerchantFixtures().map((dto) => toAdminMerchant(adminMerchantDto.parse(dto)))
    expect(merchants).toHaveLength(5)

    const submissions = adminSubmissionFixtures().map((dto) => toAdminSubmission(adminSubmissionDto.parse(dto)))
    expect(submissions).toHaveLength(3)
    expect(submissions.some((s) => s.isPersonalSuspected && s.personalFlagReason !== null)).toBe(true)
    expect(submissions.some((s) => s.merchantId === null)).toBe(true)

    const offers = adminOfferFixtures().map((dto) => toAdminOffer(adminOfferDto.parse(dto)))
    expect(offers.length).toBeGreaterThanOrEqual(6)

    const eridOffer = offers.find((o) => o.adMarking !== null)
    expect(eridOffer?.adMarking?.erid).toBe('2VtzqvX9Samokat2026')

    const forwardedOffer = offers.find((o) => o.source?.kind === 'user_forward')
    expect(forwardedOffer).toBeDefined()
    expect(OFFER_SOURCE_KIND_LABELS.user_forward).toBe('Переслал пользователь')

    const disabledVerOffer = offers.find((o) => !o.verificationEnabled)
    expect(disabledVerOffer?.verificationMessage).toBe('Проверка временно недоступна')

    const freeOffer = offers.find((o) => isFreeOfferType(o.type))
    expect(freeOffer?.type).toBe('free_credit')
    expect(freeOffer && formatAdminOfferValue(freeOffer.value)).toBe('4 000 ₽ на 60 дней')

    const capabilities = adminVerificationCapabilitiesDto.parse(adminVerificationCapabilitiesFixture())
    expect(capabilities.enabled).toBe(true)
    expect(capabilities.merchants.map((m) => m.merchant_slug)).toEqual([
      'yandex-lavka',
      'kuper',
      'samokat',
      'wildberries',
    ])
  })

  it('keeps ADMIN_KNOWN_CATEGORIES strictly synchronized with catalog branches and validates category slugs', () => {
    const expectedMain = TOP_CATEGORIES.filter((branch) => branch.slug !== 'all' && branch.slug !== 'free').map(
      (branch) => branch.slug,
    )
    const expectedFree = ['free', ...FREE_SUBCATEGORIES.map((branch) => branch.fullSlug)]
    const adminSlugs = ADMIN_KNOWN_CATEGORIES.map((item) => item.slug)

    expect(adminSlugs).toEqual([...expectedMain, ...expectedFree, 'other'])
    expect(ADMIN_KNOWN_CATEGORIES.filter((item) => item.group === 'free').map((item) => item.slug)).toEqual(
      expectedFree,
    )
    for (const top of TOP_CATEGORIES) {
      if (top.slug === 'all') continue
      expect(getAdminCategoryTitle(top.slug)).toBe(top.label)
    }
    for (const sub of FREE_SUBCATEGORIES) {
      expect(getAdminCategoryTitle(sub.fullSlug)).toBe(sub.label)
    }

    expect(isKnownAdminCategorySlug('food')).toBe(true)
    expect(isKnownAdminCategorySlug('free/cloud')).toBe(true)
    expect(isKnownAdminCategorySlug('other')).toBe(true)
    expect(isKnownAdminCategorySlug('custom-slug')).toBe(false)

    expect(getAdminCategoryTitle('food')).toBe('Еда и продукты')
    expect(getAdminCategoryTitle('free/cloud')).toBe('Облака и VPS')
    expect(getAdminCategoryTitle('other')).toBe('Другое')
    expect(getAdminCategoryTitle('')).toBe('Другое')
    expect(getAdminCategoryTitle('legacy-electronics')).toBe('legacy-electronics')

    expect(getAdminCategoryOptions('food')).toEqual(ADMIN_KNOWN_CATEGORIES)
    const withLegacy = getAdminCategoryOptions('legacy-electronics')
    expect(withLegacy[0]).toEqual({
      slug: 'legacy-electronics',
      title: 'legacy-electronics (текущая)',
      group: 'legacy',
    })
    expect(withLegacy.length).toBe(ADMIN_KNOWN_CATEGORIES.length + 1)

    expect(validateAdminCategorySlug('food', { required: true })).toBeUndefined()
    expect(validateAdminCategorySlug('', { required: true })).toMatch(/выберите категорию/i)
    expect(validateAdminCategorySlug('', { required: false })).toBeUndefined()
    expect(validateAdminCategorySlug('custom-slug', { required: true })).toMatch(/списка каталога/i)
    expect(
      validateAdminCategorySlug('legacy-electronics', {
        required: true,
        allowedLegacyCategory: 'legacy-electronics',
      }),
    ).toBeUndefined()
  })
})
