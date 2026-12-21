import { QueryClient } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { v1PromoCodeSchema } from '@/common/catalog-v1.ts'

import {
  AdminApiError,
  adminFarmCheckDto,
  adminOfferDto,
  adminVerificationCapabilitiesDto,
  startAdminFarmCheckRequestDto,
} from '../api/admin.dto.ts'
import {
  DEMO_ADMIN_TOKEN,
  DEMO_EDITOR_TOKEN,
  MOCK_ADMIN_MERCHANT_IDS,
  MOCK_ADMIN_OFFER_IDS,
  adminFarmCheckFixtures,
  adminHandlers,
  adminMerchantFixtures,
  adminOfferFixtures,
  adminPromoCodeFixtures,
  adminSubmissionFixtures,
  adminVerificationCapabilitiesFixture,
  resetAdminMocks,
  setAdminFarmCapabilitiesMock,
  setAdminFarmPollErrorMock,
  setAdminFarmStartErrorMock,
} from '../api/admin.mocks.ts'
import { invalidateAfterFarmCheckOutcome } from '../api/admin.mutations.ts'
import { toAdminMerchant, toAdminOffer, toAdminSubmission } from './admin.ts'
import {
  FARM_CHECK_POLL_INTERVAL_MS,
  FARM_CHECK_STATUS_LABELS,
  FARM_DEFAULT_REGION,
  buildStartFarmCheckRequest,
  canCancelFarmCheck,
  createFarmCheckDraft,
  describeMerchantFarmAvailability,
  findMerchantCapability,
  formatFarmCheckDiscount,
  formatFarmCheckErrorMessage,
  formatFarmCheckOutcome,
  formatFarmCircuitState,
  formatFarmDiscount,
  formatFarmInconclusiveReason,
  formatFarmRejectReason,
  formatSessionsCount,
  getAvailableFarmCustomerTypes,
  getAvailableFarmPlatforms,
  getAvailableFarmRegions,
  getDefaultFarmCheckParams,
  getFarmCapabilitiesErrorMessage,
  getFarmCapabilitiesStats,
  getFarmCheckEligibility,
  getFarmCheckRefetchInterval,
  getMerchantFarmEligibility,
  getOfferFarmCheckEligibility,
  hasFarmCheckErrors,
  isFarmCapabilityReady,
  isFarmCheckActive,
  isFarmCheckDecisive,
  isFarmCheckTerminal,
  matchFarmMerchantCapability,
  offerToFarmCheckTarget,
  promoCodeToFarmCheckTarget,
  resolveOfferMerchantSlug,
  submissionToFarmCheckTarget,
  summarizeFarmCapabilities,
  toAdminFarmCheck,
  toAdminVerificationCapabilities,
  validateFarmCheckDraft,
} from './farm-check.ts'

async function dispatchAdminMock(request: Request): Promise<Response | null> {
  for (const handler of adminHandlers) {
    const result = await handler.run({ request, requestId: 'farm-check-test' })
    if (result?.response) {
      return result.response
    }
  }
  return null
}

function makeAuthRequest(path: string, init?: { method?: string; token?: string; body?: unknown }): Request {
  const headers = new Headers()
  if (init?.token !== undefined) {
    if (init.token !== '') {
      headers.set('authorization', `Bearer ${init.token}`)
    }
  } else {
    headers.set('authorization', `Bearer ${DEMO_ADMIN_TOKEN}`)
  }
  let body: string | undefined
  if (init?.body !== undefined) {
    headers.set('content-type', 'application/json')
    body = JSON.stringify(init.body)
  }
  return new Request(`http://localhost${path}`, {
    method: init?.method ?? 'GET',
    headers,
    body,
  })
}

afterEach(() => {
  resetAdminMocks()
})

describe('farm-check domain helpers, strict OpenAPI DTOs & error mapping', () => {
  it('strictly validates capabilities and farm check DTOs and maps them to domain models', () => {
    const rawCaps = adminVerificationCapabilitiesDto.parse(adminVerificationCapabilitiesFixture())
    const caps = toAdminVerificationCapabilities(rawCaps)
    expect(caps.enabled).toBe(true)
    expect(caps.merchants).toHaveLength(4)
    expect(caps.merchants.map((m) => m.merchantSlug)).toEqual(['yandex-lavka', 'kuper', 'samokat', 'wildberries'])

    expect(() =>
      adminVerificationCapabilitiesDto.parse({
        ...rawCaps,
        extra_field: true,
      }),
    ).toThrow(/Unrecognized key/i)

    // Backend ogen omits optional nullable fields when unset; strict Zod accepts both omitted and null.
    const minimalCheck = adminFarmCheckDto.parse({
      id: '44444444-4444-4444-8444-444444444201',
      offer_id: MOCK_ADMIN_OFFER_IDS.samokat300,
      merchant_slug: 'yandex-lavka',
      method: 'cart_test',
      status: 'queued',
      cached: false,
      coalesced: false,
      platform: 'web',
      customer_type: 'new',
      region: 'RU-MOW',
      created_at: '2026-12-14T12:40:00Z',
    })
    const mapped = toAdminFarmCheck(minimalCheck)
    expect(mapped.farmJobId).toBeNull()
    expect(mapped.discount).toBeNull()
    expect(mapped.startedAt).toBeNull()
    expect(mapped.finishedAt).toBeNull()
    expect(mapped.createdAt.toISOString()).toBe('2026-12-14T12:40:00.000Z')

    expect(() =>
      adminFarmCheckDto.parse({
        ...minimalCheck,
        unexpected: 123,
      }),
    ).toThrow(/Unrecognized key/i)
  })

  it('classifies check statuses and provides BR-826/BR-830 Russian labels, outcomes and circuit states', () => {
    expect(isFarmCheckActive('queued')).toBe(true)
    expect(isFarmCheckActive('running')).toBe(true)
    expect(isFarmCheckActive('applied')).toBe(false)

    expect(isFarmCheckDecisive('applied')).toBe(true)
    expect(isFarmCheckDecisive('rejected')).toBe(true)
    expect(isFarmCheckDecisive('inconclusive')).toBe(false)

    expect(isFarmCheckTerminal('applied')).toBe(true)
    expect(isFarmCheckTerminal('rejected')).toBe(true)
    expect(isFarmCheckTerminal('inconclusive')).toBe(true)
    expect(isFarmCheckTerminal('queued')).toBe(false)

    expect(FARM_CHECK_STATUS_LABELS).toEqual({
      queued: 'В очереди',
      running: 'Проверяется',
      applied: 'Применился',
      rejected: 'Отклонён',
      inconclusive: 'Не удалось проверить',
    })

    expect(formatFarmCircuitState('closed')).toBe('Штатно')
    expect(formatFarmCircuitState('half_open')).toBe('Восстановление')
    expect(formatFarmCircuitState('open')).toBe('Защита сработала (open)')
    expect(formatFarmCircuitState('custom')).toBe('custom')

    expect(formatFarmRejectReason('min_order')).toBe('Не выполнена минимальная сумма заказа')
    expect(formatFarmRejectReason('expired')).toBe('Срок действия промокода истёк')
    expect(formatFarmRejectReason('new_customers')).toMatch(/новых покупателей/i)
    expect(formatFarmRejectReason('custom_reason')).toBe('Причина: custom_reason')
    expect(formatFarmRejectReason(null)).toMatch(/не уточнена/i)

    expect(formatFarmInconclusiveReason('captcha')).toMatch(/капчу/i)
    expect(formatFarmInconclusiveReason('cancelled')).toBe('Проверка отменена оператором')
    expect(formatFarmInconclusiveReason('no_healthy_session')).toMatch(/здоровой тестовой сессии/i)
    expect(formatFarmInconclusiveReason('unknown_code')).toBe('Причина: unknown_code')
    expect(formatFarmInconclusiveReason(undefined)).toMatch(/однозначный результат/i)

    const fixtures = adminFarmCheckFixtures()
    expect(canCancelFarmCheck(toAdminFarmCheck(fixtures.queued))).toBe(true)
    expect(canCancelFarmCheck(toAdminFarmCheck(fixtures.running))).toBe(false)
    expect(canCancelFarmCheck(toAdminFarmCheck(fixtures.applied))).toBe(false)

    const appliedOutcome = formatFarmCheckOutcome(toAdminFarmCheck(fixtures.applied))
    expect(appliedOutcome.headline).toBe('Применился · скидка 300\u00A0₽')
    expect(appliedOutcome.tone).toBe('success')

    const rejectedOutcome = formatFarmCheckOutcome(toAdminFarmCheck(fixtures.rejected))
    expect(rejectedOutcome.headline).toBe('Отклонён · Не выполнена минимальная сумма заказа')
    expect(rejectedOutcome.tone).toBe('danger')

    const cancelledOutcome = formatFarmCheckOutcome(toAdminFarmCheck(fixtures.cancelled))
    expect(cancelledOutcome.isCancelled).toBe(true)
    expect(cancelledOutcome.headline).toBe('Не удалось проверить · Проверка отменена оператором')
  })

  it('formats fixed, percent, combined and empty discounts with NBSP per DESIGN_SPEC §6.2', () => {
    expect(formatFarmDiscount({ minor: 30000, currency: 'RUB', percent: null })).toBe('300\u00A0₽')
    expect(formatFarmDiscount({ minor: 150050, currency: 'RUB' })).toBe('1\u00A0500,5\u00A0₽')
    expect(formatFarmDiscount({ minor: 1000, currency: 'USD' })).toBe('10\u00A0$')
    expect(formatFarmDiscount({ minor: 500, currency: 'KZT' })).toBe('5\u00A0₸')
    expect(formatFarmDiscount({ percent: 15, minor: null, currency: null })).toBe('15%')
    expect(formatFarmDiscount({ percent: 12.5, minor: 25000, currency: 'RUB' })).toBe('250\u00A0₽ (12,5%)')
    expect(formatFarmDiscount({ percent: 0, minor: 0, currency: 'RUB' })).toBeNull()
    expect(formatFarmDiscount(null)).toBeNull()

    expect(formatFarmCheckDiscount({ minor: 30000, currency: 'RUB', percent: null })).toBe('Скидка 300\u00A0₽')
    expect(formatFarmCheckDiscount({ percent: 15, minor: null, currency: null })).toBe('Скидка 15%')
    expect(formatFarmCheckDiscount(null)).toBeNull()
  })

  it('pluralizes Russian session counts accurately', () => {
    expect(formatSessionsCount(0)).toBe('0 сессий')
    expect(formatSessionsCount(1)).toBe('1 сессия')
    expect(formatSessionsCount(2)).toBe('2 сессии')
    expect(formatSessionsCount(4)).toBe('4 сессии')
    expect(formatSessionsCount(5)).toBe('5 сессий')
    expect(formatSessionsCount(11)).toBe('11 сессий')
    expect(formatSessionsCount(14)).toBe('14 сессий')
    expect(formatSessionsCount(21)).toBe('21 сессия')
    expect(formatSessionsCount(23)).toBe('23 сессии')
  })

  it('matches merchant capability by canonical slug, display_name, and siteUrl host and enforces strictSlugOnly', () => {
    const caps = toAdminVerificationCapabilities(adminVerificationCapabilitiesFixture())

    expect(matchFarmMerchantCapability(caps, { merchantSlug: 'yandex-lavka' })?.displayName).toBe('Яндекс Лавка')
    expect(matchFarmMerchantCapability(caps, { merchantSlug: 'KUPER' })?.merchantSlug).toBe('kuper')
    // When /api/v1/offers carries merchant UUID as slug, display_name fallback still resolves the capability.
    expect(
      matchFarmMerchantCapability(caps, {
        merchantSlug: '11111111-1111-4111-8111-111111111199',
        merchantName: '  яндекс   лавка ',
      })?.merchantSlug,
    ).toBe('yandex-lavka')
    // siteUrl host fallback resolves canonical slug when display_name differs.
    expect(
      findMerchantCapability(caps, {
        slug: '11111111-1111-4111-8111-111111111199',
        name: 'Нестандартное имя',
        siteUrl: 'https://www.samokat.ru/promo',
      })?.merchantSlug,
    ).toBe('samokat')
    // strictSlugOnly forbids displayName/siteUrl fallback on merchant detail cards.
    expect(
      findMerchantCapability(
        caps,
        { slug: 'custom-unlinked', name: 'Самокат', siteUrl: 'https://samokat.ru' },
        { strictSlugOnly: true },
      ),
    ).toBeNull()
    expect(matchFarmMerchantCapability(caps, { merchantSlug: 'unknown', merchantName: 'Ozon' })).toBeNull()
  })

  it('evaluates strict merchant and offer farm eligibility across all blocker states', () => {
    const caps = toAdminVerificationCapabilities(adminVerificationCapabilitiesFixture())

    // Strict merchant card: null/UUID slug => merchant_not_configured even when name/siteUrl match Самокат.
    const unconfigured = getMerchantFarmEligibility(
      {
        verificationEnabled: true,
        merchantSlug: null,
        merchantName: 'Самокат',
        merchantSiteUrl: 'https://samokat.ru',
        hasCanonicalMerchantSlug: true,
      },
      caps,
    )
    expect(unconfigured.canStart).toBe(false)
    expect(unconfigured.reasonCode).toBe('merchant_not_configured')

    // Strict merchant card: configured slug without farm adapter => adapter_unavailable even if name matches.
    const noAdapterStrict = getMerchantFarmEligibility(
      {
        verificationEnabled: true,
        merchantSlug: 'samokat-legacy',
        merchantName: 'Самокат',
        merchantSiteUrl: 'https://samokat.ru',
        hasCanonicalMerchantSlug: true,
      },
      caps,
    )
    expect(noAdapterStrict.canStart).toBe(false)
    expect(noAdapterStrict.reasonCode).toBe('adapter_unavailable')

    // Strict merchant card: Wildberries has circuit_state: open.
    const wbStrict = getMerchantFarmEligibility(
      {
        verificationEnabled: true,
        merchantSlug: 'wildberries',
        merchantName: 'Wildberries',
        hasCanonicalMerchantSlug: true,
      },
      caps,
    )
    expect(wbStrict.canStart).toBe(false)
    expect(wbStrict.reasonCode).toBe('circuit_open')

    // Soft offer list: UUID slug + unknown merchant stays startable with advisory so backend decides.
    const unknownListOffer = getFarmCheckEligibility(
      {
        offerType: 'promo_code',
        code: 'OZON100',
        verificationEnabled: true,
        merchantSlug: MOCK_ADMIN_MERCHANT_IDS.ozon,
        merchantName: 'Ozon',
        merchantSiteUrl: 'https://www.ozon.ru',
        hasCanonicalMerchantSlug: false,
      },
      caps,
    )
    expect(unknownListOffer.canStart).toBe(true)
    expect(unknownListOffer.advisory).toMatch(/проверит сервер/i)

    // Offer-level blockers: non-promo, empty code, ADR-02, archived, kill-switch, farm disabled.
    expect(
      getFarmCheckEligibility({ offerType: 'free_credit', code: null, verificationEnabled: true }, caps).reasonCode,
    ).toBe('not_promo_code')
    expect(
      getFarmCheckEligibility({ offerType: 'promo_code', code: '   ', verificationEnabled: true }, caps).reasonCode,
    ).toBe('empty_code')
    expect(
      getFarmCheckEligibility(
        { offerType: 'promo_code', code: 'PERS1', isPersonal: true, verificationEnabled: true },
        caps,
      ).reasonCode,
    ).toBe('personal_or_one_time')
    expect(
      getFarmCheckEligibility(
        {
          offerType: 'promo_code',
          code: 'ARCH1',
          verificationEnabled: true,
          merchantVisibilityStatus: 'archived',
        },
        caps,
      ).reasonCode,
    ).toBe('merchant_archived')
    expect(
      getFarmCheckEligibility(
        {
          offerType: 'promo_code',
          code: 'EDA20',
          verificationEnabled: false,
          verificationMessage: 'Проверка временно недоступна',
        },
        caps,
      ).reasonCode,
    ).toBe('verification_disabled')
    expect(
      getFarmCheckEligibility(
        { offerType: 'promo_code', code: 'SAMOKAT300', verificationEnabled: true, merchantSlug: 'samokat' },
        { enabled: false, merchants: [] },
      ).reasonCode,
    ).toBe('farm_disabled')
    expect(
      getFarmCheckEligibility(
        { offerType: 'promo_code', code: 'SAMOKAT300', verificationEnabled: true, merchantSlug: 'samokat' },
        null,
        { capabilitiesLoading: true },
      ).reasonCode,
    ).toBe('capabilities_loading')
    expect(
      getFarmCheckEligibility(
        { offerType: 'promo_code', code: 'SAMOKAT300', verificationEnabled: true, merchantSlug: 'samokat' },
        null,
        { capabilitiesError: true },
      ).reasonCode,
    ).toBe('capabilities_unavailable')

    // Online slots / healthy sessions readiness.
    expect(isFarmCapabilityReady(caps.merchants[0]!)).toBe(true)
    expect(isFarmCapabilityReady(caps.merchants[3]!)).toBe(false)
    expect(
      getMerchantFarmEligibility(
        { verificationEnabled: true, merchantSlug: 'kuper', hasCanonicalMerchantSlug: true },
        { enabled: true, merchants: [{ ...caps.merchants[1]!, available: true, onlineSlots: 0 }] },
      ).reasonCode,
    ).toBe('no_online_slots')
    expect(
      getMerchantFarmEligibility(
        { verificationEnabled: true, merchantSlug: 'kuper', hasCanonicalMerchantSlug: true },
        { enabled: true, merchants: [{ ...caps.merchants[1]!, available: true, healthySessions: 0 }] },
      ).reasonCode,
    ).toBe('no_healthy_sessions')

    expect(getFarmCapabilitiesStats(caps)).toEqual({
      enabled: true,
      totalMerchants: 4,
      availableMerchants: 3,
      unavailableMerchants: 1,
      totalOnlineSlots: 6,
      totalHealthySessions: 7,
    })
    expect(getFarmCapabilitiesErrorMessage(new AdminApiError(503, 'Ферма недоступна', '/cap'))).toBe('Ферма недоступна')
    expect(getFarmCapabilitiesErrorMessage(new Error('network'))).toMatch(/Checker Farm/i)
  })

  it('describes merchant availability and global farm capabilities summary across states', () => {
    const caps = toAdminVerificationCapabilities(adminVerificationCapabilitiesFixture())

    const online = describeMerchantFarmAvailability({
      capabilities: caps,
      merchantSlug: 'yandex-lavka',
      merchantName: 'Яндекс Лавка',
    })
    expect(online.kind).toBe('available')
    expect(online.tone).toBe('success')
    expect(online.badgeLabel).toBe('Ферма подключена · 3 сессии')

    const disabled = describeMerchantFarmAvailability({
      capabilities: { enabled: false, merchants: [] },
      merchantSlug: 'yandex-lavka',
    })
    expect(disabled.kind).toBe('farm_disabled')
    expect(disabled.badgeLabel).toBe('Ферма не подключена')

    const noSessions = describeMerchantFarmAvailability({
      capabilities: {
        enabled: true,
        merchants: [{ ...caps.merchants[0]!, available: false, healthySessions: 0 }],
      },
      merchantSlug: 'yandex-lavka',
    })
    expect(noSessions.kind).toBe('no_sessions')
    expect(noSessions.badgeLabel).toBe('Нет активных сессий для магазина')

    const circuitOpen = describeMerchantFarmAvailability({
      capabilities: {
        enabled: true,
        merchants: [{ ...caps.merchants[0]!, available: false, circuitState: 'open' }],
      },
      merchantSlug: 'yandex-lavka',
    })
    expect(circuitOpen.kind).toBe('circuit_open')
    expect(circuitOpen.badgeLabel).toBe('Адаптер на паузе')

    const summaryOnline = summarizeFarmCapabilities({ capabilities: caps })
    expect(summaryOnline.tone).toBe('success')
    expect(summaryOnline.badgeLabel).toBe('Ферма: онлайн (Яндекс Лавка, Купер, Самокат)')
    expect(summaryOnline.detail).toBe('7 сессий · готово адаптеров: 3 из 4')

    const summaryDisabled = summarizeFarmCapabilities({ capabilities: { enabled: false, merchants: [] } })
    expect(summaryDisabled.tone).toBe('neutral')
    expect(summaryDisabled.badgeLabel).toBe('Ферма: выключена')
  })

  it('filters platforms/customerTypes/regions to adapter capability and builds strict StartAdminFarmCheckRequestDto', () => {
    const caps = toAdminVerificationCapabilities(adminVerificationCapabilitiesFixture())
    const kuper = caps.merchants.find((m) => m.merchantSlug === 'kuper')!
    const wb = caps.merchants.find((m) => m.merchantSlug === 'wildberries')!

    expect(getAvailableFarmPlatforms(kuper)).toEqual(['web', 'mobile_web'])
    expect(getAvailableFarmCustomerTypes(wb)).toEqual(['all', 'new'])
    expect(getAvailableFarmRegions(kuper)).toEqual(['RU-MOW'])

    // Offer says app + existing, but wb only supports web/mobile_web and all/new -> clamped cleanly.
    expect(getDefaultFarmCheckParams({ platform: 'app', customerType: 'existing' }, wb)).toEqual({
      platform: 'web',
      customerType: 'all',
      region: 'RU-MOW',
      forceRefresh: false,
    })

    const draft = createFarmCheckDraft({ platform: 'both', customerType: 'unknown' })
    expect(draft).toEqual({
      platform: 'web',
      customerType: 'all',
      region: FARM_DEFAULT_REGION,
      forceRefresh: false,
    })

    expect(hasFarmCheckErrors(validateFarmCheckDraft(draft))).toBe(false)
    expect(hasFarmCheckErrors(validateFarmCheckDraft({ ...draft, region: 'RU MOW' }))).toBe(true)
    expect(hasFarmCheckErrors(validateFarmCheckDraft({ ...draft, region: 'X'.repeat(33) }))).toBe(true)

    const payload = startAdminFarmCheckRequestDto.parse(
      buildStartFarmCheckRequest({
        platform: 'mobile_web',
        customerType: 'new',
        region: '  RU-SPE ',
        forceRefresh: true,
      }),
    )
    expect(payload).toEqual({
      platform: 'mobile_web',
      customer_type: 'new',
      region: 'RU-SPE',
      force_refresh: true,
    })

    expect(getOfferFarmCheckEligibility({ type: 'promo_code', code: 'LAVKA300' }).allowed).toBe(true)
    expect(getOfferFarmCheckEligibility({ type: 'free_credit', code: null }).allowed).toBe(false)
    expect(getOfferFarmCheckEligibility({ type: 'promo_code', code: '   ' }).allowed).toBe(false)
  })

  it('stops polling immediately when query state carries an error even if previous status was queued', () => {
    expect(getFarmCheckRefetchInterval({ data: { status: 'queued' }, error: null })).toBe(FARM_CHECK_POLL_INTERVAL_MS)
    expect(getFarmCheckRefetchInterval({ data: { status: 'running' }, error: null })).toBe(FARM_CHECK_POLL_INTERVAL_MS)
    expect(getFarmCheckRefetchInterval({ data: { status: 'applied' }, error: null })).toBe(false)
    expect(getFarmCheckRefetchInterval({ data: { status: 'rejected' }, error: null })).toBe(false)
    expect(getFarmCheckRefetchInterval({ data: { status: 'inconclusive' }, error: null })).toBe(false)

    const forbidden = new AdminApiError(403, 'forbidden', '/api/v1/admin/checks/id')
    const unavailable = new AdminApiError(503, 'unavailable', '/api/v1/admin/checks/id')
    expect(getFarmCheckRefetchInterval({ data: { status: 'queued' }, error: forbidden, errorUpdateCount: 1 })).toBe(
      false,
    )
    expect(getFarmCheckRefetchInterval({ data: { status: 'running' }, error: unavailable, errorUpdateCount: 1 })).toBe(
      false,
    )
  })

  it('normalizes UUID merchantSlug values and builds targets for offers, promo codes and published submissions', () => {
    const merchantId = MOCK_ADMIN_MERCHANT_IDS.samokat
    expect(resolveOfferMerchantSlug(merchantId, merchantId)).toBeNull()
    expect(resolveOfferMerchantSlug(merchantId.toUpperCase(), merchantId)).toBeNull()
    expect(resolveOfferMerchantSlug('22222222-2222-4222-8222-222222222299', merchantId)).toBeNull()
    expect(resolveOfferMerchantSlug('   ', merchantId)).toBeNull()
    expect(resolveOfferMerchantSlug(null, merchantId)).toBeNull()
    expect(resolveOfferMerchantSlug(' yandex-lavka ', merchantId)).toBe('yandex-lavka')

    const offers = adminOfferFixtures().map(toAdminOffer)
    const samokatOffer = offers.find((o) => o.code === 'SAMOKAT300')!
    const offerTarget = offerToFarmCheckTarget(samokatOffer)
    expect(offerTarget).toMatchObject({
      id: samokatOffer.id,
      code: 'SAMOKAT300',
      merchantId: samokatOffer.merchantId,
      merchantName: 'Самокат',
      merchantSlug: null,
      hasCanonicalMerchantSlug: false,
      verificationEnabled: true,
      initialScore: 94,
    })

    const freeOffer = offers.find((o) => o.type === 'free_credit')!
    expect(offerToFarmCheckTarget(freeOffer)).toBeNull()

    const samokatMerchant = toAdminMerchant(adminMerchantFixtures()[0]!)
    const samokatPromo = adminPromoCodeFixtures()[0]!
    expect(promoCodeToFarmCheckTarget(samokatPromo, samokatMerchant, samokatOffer)).toMatchObject({
      id: samokatPromo.id,
      code: 'SAMOKAT300',
      merchantId: samokatMerchant.id,
      merchantSlug: 'samokat',
      hasCanonicalMerchantSlug: true,
      verificationEnabled: true,
      initialScore: 94,
    })

    const pendingSub = toAdminSubmission(adminSubmissionFixtures()[0]!)
    expect(submissionToFarmCheckTarget(pendingSub)).toBeNull()

    const publishedSub = {
      ...pendingSub,
      status: 'published' as const,
      promoCodeId: samokatOffer.id,
    }
    expect(submissionToFarmCheckTarget(publishedSub)).toMatchObject({
      id: samokatOffer.id,
      code: 'ZIMA400',
      merchantId: MOCK_ADMIN_MERCHANT_IDS.samokat,
      merchantName: 'Самокат',
      merchantSlug: null,
      hasCanonicalMerchantSlug: false,
      customerType: 'new',
      platform: 'app',
      verificationEnabled: undefined,
      initialScore: undefined,
    })
  })

  it('keeps MSW mock capabilities consistent with seeded mock merchants and offers', () => {
    const caps = toAdminVerificationCapabilities(adminVerificationCapabilitiesFixture())
    const merchants = adminMerchantFixtures().map(toAdminMerchant)
    const offers = adminOfferFixtures().map(toAdminOffer)

    const samokatMerchant = merchants.find((m) => m.slug === 'samokat')!
    const samokatOffer = offers.find((o) => o.code === 'SAMOKAT300')!
    const wildberriesOffer = offers.find((o) => o.code === 'WB10')!

    const merchantAvail = describeMerchantFarmAvailability({
      capabilities: caps,
      merchantSlug: samokatMerchant.slug,
      merchantName: samokatMerchant.name,
      hasCanonicalMerchantSlug: true,
    })
    expect(merchantAvail.kind).toBe('available')
    expect(merchantAvail.capability?.merchantSlug).toBe('samokat')

    const offerAvail = describeMerchantFarmAvailability({
      capabilities: caps,
      merchantSlug: resolveOfferMerchantSlug(samokatOffer.merchantSlug, samokatOffer.merchantId),
      merchantName: samokatOffer.merchantName,
      merchantSiteUrl: samokatOffer.merchantSiteUrl,
    })
    expect(offerAvail.kind).toBe('available')
    expect(offerAvail.capability?.merchantSlug).toBe('samokat')

    const wbAvail = describeMerchantFarmAvailability({
      capabilities: caps,
      merchantSlug: resolveOfferMerchantSlug(wildberriesOffer.merchantSlug, wildberriesOffer.merchantId),
      merchantName: wildberriesOffer.merchantName,
      merchantSiteUrl: wildberriesOffer.merchantSiteUrl,
    })
    expect(wbAvail.kind).toBe('circuit_open')
  })

  it('deduplicates decisive farm-check cache invalidations by checkId and includes offer & merchant keys', () => {
    const queryClient = new QueryClient()
    const spy = vi.spyOn(queryClient, 'invalidateQueries')

    const first = invalidateAfterFarmCheckOutcome(
      queryClient,
      '44444444-4444-4444-8444-444444444901',
      MOCK_ADMIN_MERCHANT_IDS.samokat,
      MOCK_ADMIN_OFFER_IDS.samokat300,
    )
    const second = invalidateAfterFarmCheckOutcome(
      queryClient,
      '44444444-4444-4444-8444-444444444901',
      MOCK_ADMIN_MERCHANT_IDS.samokat,
      MOCK_ADMIN_OFFER_IDS.samokat300,
    )

    expect(first).toBe(true)
    expect(second).toBe(false)
    const invalidatedKeys = spy.mock.calls.map(([arg]) => arg?.queryKey)
    expect(invalidatedKeys).toContainEqual(['admin', 'merchant', MOCK_ADMIN_MERCHANT_IDS.samokat])
    expect(invalidatedKeys).toContainEqual(['admin', 'offer', MOCK_ADMIN_OFFER_IDS.samokat300])
    expect(invalidatedKeys).toContainEqual(['admin', 'offers'])
    expect(invalidatedKeys).toContainEqual(['admin', 'merchant-promocodes'])
    expect(spy).toHaveBeenCalledTimes(7)
  })

  it('maps HTTP 400/404/409/422/429/503 backend errors to clear Russian messages', () => {
    expect(formatFarmCheckErrorMessage(400, 'only promo_code offers with a non-empty code can be verified')).toMatch(
      /только промокоды/i,
    )
    expect(formatFarmCheckErrorMessage(404, 'not found')).toBe('Оффер или проверка не найдены')
    expect(formatFarmCheckErrorMessage(404, 'not found', 'poll')).toBe('Проверка не найдена')
    expect(formatFarmCheckErrorMessage(409, 'merchant is archived')).toMatch(/в архиве/i)
    expect(
      formatFarmCheckErrorMessage(409, 'personal or one-time promo codes cannot be verified automatically'),
    ).toMatch(/Персональные и одноразовые/i)
    expect(formatFarmCheckErrorMessage(409, 'check cannot be cancelled in its current state', 'cancel')).toMatch(
      /нельзя отменить/i,
    )
    expect(formatFarmCheckErrorMessage(422, 'merchant is not configured for farm verification')).toMatch(/slug/i)
    expect(formatFarmCheckErrorMessage(429, 'rate limit exceeded')).toMatch(/Слишком много запросов/i)
    expect(formatFarmCheckErrorMessage(503, 'Проверка временно недоступна')).toBe('Проверка временно недоступна')
    expect(formatFarmCheckErrorMessage(503, 'checker farm is disabled')).toMatch(/отключена на сервере/i)
    expect(formatFarmCheckErrorMessage(503, 'checker farm adapter is unavailable')).toMatch(/Адаптер магазина/i)
  })
})

describe('admin farm-check MSW handlers lifecycle & RBAC', () => {
  it('allows both admin and editor tokens, rejects unauthenticated requests, and advances status only on refresh=true', async () => {
    const anonRes = await dispatchAdminMock(makeAuthRequest('/api/v1/admin/verification/capabilities', { token: '' }))
    expect(anonRes?.status).toBe(401)

    const editorCapsRes = await dispatchAdminMock(
      makeAuthRequest('/api/v1/admin/verification/capabilities', { token: DEMO_EDITOR_TOKEN }),
    )
    expect(editorCapsRes?.status).toBe(200)

    const startRes = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/offers/${MOCK_ADMIN_OFFER_IDS.samokat300}/checks/farm`, {
        method: 'POST',
        token: DEMO_EDITOR_TOKEN,
        body: { platform: 'app', customer_type: 'new', region: 'RU-MOW' },
      }),
    )
    expect(startRes?.status).toBe(202)
    const created = adminFarmCheckDto.parse(await startRes!.json())
    expect(created.status).toBe('queued')

    // Coalescing: duplicate start while queued returns 200 with coalesced: true.
    const coalescedRes = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/offers/${MOCK_ADMIN_OFFER_IDS.samokat300}/checks/farm`, {
        method: 'POST',
        token: DEMO_EDITOR_TOKEN,
        body: { platform: 'app', customer_type: 'new', region: 'RU-MOW' },
      }),
    )
    expect(coalescedRes?.status).toBe(200)
    const coalesced = adminFarmCheckDto.parse(await coalescedRes!.json())
    expect(coalesced.id).toBe(created.id)
    expect(coalesced.coalesced).toBe(true)

    // GET without refresh=true keeps queued state.
    const noRefreshRes = await dispatchAdminMock(makeAuthRequest(`/api/v1/admin/checks/${created.id}`))
    expect(adminFarmCheckDto.parse(await noRefreshRes!.json()).status).toBe('queued')

    // First refresh=true -> running; second refresh=true -> applied + score 94 -> 97.
    const runningRes = await dispatchAdminMock(makeAuthRequest(`/api/v1/admin/checks/${created.id}?refresh=true`))
    expect(adminFarmCheckDto.parse(await runningRes!.json()).status).toBe('running')

    const appliedRes = await dispatchAdminMock(makeAuthRequest(`/api/v1/admin/checks/${created.id}?refresh=true`))
    const applied = adminFarmCheckDto.parse(await appliedRes!.json())
    expect(applied.status).toBe('applied')
    expect(applied.discount?.minor).toBe(30000)

    // GET /api/v1/offers/<uuid> returns updated score and cart_test method.
    const offerRes = await dispatchAdminMock(makeAuthRequest(`/api/v1/offers/${MOCK_ADMIN_OFFER_IDS.samokat300}`))
    expect(offerRes?.status).toBe(200)
    const updatedOffer = adminOfferDto.parse(await offerRes!.json())
    expect(updatedOffer.verification.score).toBe(97)
    expect(updatedOffer.verification.method).toBe('cart_test')

    // V1 /api/v1/promocodes LatestCheck schema strictly allows only method: 'manual'.
    const promosRes = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/promocodes?merchant_id=${MOCK_ADMIN_MERCHANT_IDS.samokat}`),
    )
    const promosBody = (await promosRes!.json()) as { items: unknown[] }
    for (const item of promosBody.items) {
      expect(() => v1PromoCodeSchema.parse(item)).not.toThrow()
    }

    // Subsequent start without force_refresh returns 200 cached: true; with force_refresh: true returns 202 queued.
    const cachedRes = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/offers/${MOCK_ADMIN_OFFER_IDS.samokat300}/checks/farm`, {
        method: 'POST',
        body: { platform: 'app', customer_type: 'new', region: 'RU-MOW' },
      }),
    )
    expect(cachedRes?.status).toBe(200)
    expect(adminFarmCheckDto.parse(await cachedRes!.json()).cached).toBe(true)

    const forcedRes = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/offers/${MOCK_ADMIN_OFFER_IDS.samokat300}/checks/farm`, {
        method: 'POST',
        body: { platform: 'app', customer_type: 'new', region: 'RU-MOW', force_refresh: true },
      }),
    )
    expect(forcedRes?.status).toBe(202)
    expect(adminFarmCheckDto.parse(await forcedRes!.json()).id).not.toBe(created.id)
  })

  it('handles rejected score drop, inconclusive score preservation, cancel 200/409, and backend error statuses', async () => {
    // FRESH15 -> rejected (88 -> 35).
    const freshStart = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/offers/${MOCK_ADMIN_OFFER_IDS.fresh15}/checks/farm`, {
        method: 'POST',
        body: { platform: 'web', customer_type: 'all', region: 'RU-MOW' },
      }),
    )
    const freshCheck = adminFarmCheckDto.parse(await freshStart!.json())
    await dispatchAdminMock(makeAuthRequest(`/api/v1/admin/checks/${freshCheck.id}?refresh=true`))
    const freshDone = await dispatchAdminMock(makeAuthRequest(`/api/v1/admin/checks/${freshCheck.id}?refresh=true`))
    const freshResult = adminFarmCheckDto.parse(await freshDone!.json())
    expect(freshResult.status).toBe('rejected')
    expect(freshResult.reject_reason).toBe('min_order')

    const freshOfferRes = await dispatchAdminMock(makeAuthRequest(`/api/v1/offers/${MOCK_ADMIN_OFFER_IDS.fresh15}`))
    expect(adminOfferDto.parse(await freshOfferRes!.json()).verification.score).toBe(35)

    // FREESHIP -> inconclusive (captcha), score stays null.
    const freeStart = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/offers/${MOCK_ADMIN_OFFER_IDS.freeship}/checks/farm`, {
        method: 'POST',
        body: {},
      }),
    )
    const freeCheck = adminFarmCheckDto.parse(await freeStart!.json())
    await dispatchAdminMock(makeAuthRequest(`/api/v1/admin/checks/${freeCheck.id}?refresh=true`))
    const freeDone = await dispatchAdminMock(makeAuthRequest(`/api/v1/admin/checks/${freeCheck.id}?refresh=true`))
    expect(adminFarmCheckDto.parse(await freeDone!.json()).inconclusive_reason).toBe('captcha')

    const freeOfferRes = await dispatchAdminMock(makeAuthRequest(`/api/v1/offers/${MOCK_ADMIN_OFFER_IDS.freeship}`))
    expect(adminOfferDto.parse(await freeOfferRes!.json()).verification.score).toBeNull()

    // Cancel queued -> 200 cancelled; cancel again -> 409 Conflict.
    const cancelStart = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/offers/${MOCK_ADMIN_OFFER_IDS.samokat300}/checks/farm`, {
        method: 'POST',
        body: { platform: 'web', customer_type: 'all', region: 'RU-SPE' },
      }),
    )
    const queuedCheck = adminFarmCheckDto.parse(await cancelStart!.json())
    const cancelOk = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/checks/${queuedCheck.id}/cancel`, { method: 'POST' }),
    )
    expect(cancelOk?.status).toBe(200)
    expect(adminFarmCheckDto.parse(await cancelOk!.json()).inconclusive_reason).toBe('cancelled')

    const cancelConflict = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/checks/${queuedCheck.id}/cancel`, { method: 'POST' }),
    )
    expect(cancelConflict?.status).toBe(409)

    // Non-promo offer -> 400; kill-switch -> 503; circuit_open (WB) -> 503.
    const nonPromo = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/offers/${MOCK_ADMIN_OFFER_IDS.freeCredit}/checks/farm`, {
        method: 'POST',
        body: {},
      }),
    )
    expect(nonPromo?.status).toBe(400)

    const killSwitch = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/offers/${MOCK_ADMIN_OFFER_IDS.eda20}/checks/farm`, {
        method: 'POST',
        body: {},
      }),
    )
    expect(killSwitch?.status).toBe(503)

    const wbOpen = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/offers/${MOCK_ADMIN_OFFER_IDS.wb10}/checks/farm`, {
        method: 'POST',
        body: {},
      }),
    )
    expect(wbOpen?.status).toBe(503)

    // ADR-02: draft offer flagged is_personal -> 409 Conflict on farm start.
    const personalOfferRes = await dispatchAdminMock(
      makeAuthRequest('/api/v1/admin/offers', {
        method: 'POST',
        body: {
          merchant_id: MOCK_ADMIN_MERCHANT_IDS.samokat,
          offer_type: 'promo_code',
          code: 'PERS409',
          category: 'food',
          publication_status: 'draft',
          is_personal: true,
          benefit: { kind: 'fixed', value: '200', currency: 'RUB' },
        },
      }),
    )
    expect(personalOfferRes?.status).toBe(201)
    const personalOffer = adminOfferDto.parse(await personalOfferRes!.json())
    const personalFarmRes = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/offers/${personalOffer.id}/checks/farm`, {
        method: 'POST',
        body: {},
      }),
    )
    expect(personalFarmRes?.status).toBe(409)

    // Merchant without canonical slug -> 422 Unprocessable Entity.
    const noSlugMerchantRes = await dispatchAdminMock(
      makeAuthRequest('/api/v1/admin/merchants', {
        method: 'POST',
        body: {
          name: 'Магазин без слага',
          site_url: 'https://noslug.example',
          category: 'food',
        },
      }),
    )
    expect(noSlugMerchantRes?.status).toBe(201)
    const noSlugMerchant = (await noSlugMerchantRes!.json()) as { id: string }
    const noSlugOfferRes = await dispatchAdminMock(
      makeAuthRequest('/api/v1/admin/offers', {
        method: 'POST',
        body: {
          merchant_id: noSlugMerchant.id,
          offer_type: 'promo_code',
          code: 'NOSLUG10',
          category: 'food',
          benefit: { kind: 'percent', value: '10' },
        },
      }),
    )
    const noSlugOffer = adminOfferDto.parse(await noSlugOfferRes!.json())
    const noSlugFarmRes = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/offers/${noSlugOffer.id}/checks/farm`, {
        method: 'POST',
        body: {},
      }),
    )
    expect(noSlugFarmRes?.status).toBe(422)

    // Mock override helpers for 429 start, 503 poll, and disabled farm.
    setAdminFarmStartErrorMock({ status: 429, error: 'rate limit exceeded' })
    const rateLimited = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/offers/${MOCK_ADMIN_OFFER_IDS.samokat300}/checks/farm`, {
        method: 'POST',
        body: {},
      }),
    )
    expect(rateLimited?.status).toBe(429)
    setAdminFarmStartErrorMock(null)

    setAdminFarmPollErrorMock({ status: 503, error: 'temporary poll outage' })
    const pollErr = await dispatchAdminMock(makeAuthRequest(`/api/v1/admin/checks/${queuedCheck.id}?refresh=true`))
    expect(pollErr?.status).toBe(503)
    setAdminFarmPollErrorMock(null)

    setAdminFarmCapabilitiesMock({ enabled: false, merchants: [] })
    const disabledStart = await dispatchAdminMock(
      makeAuthRequest(`/api/v1/admin/offers/${MOCK_ADMIN_OFFER_IDS.samokat300}/checks/farm`, {
        method: 'POST',
        body: {},
      }),
    )
    expect(disabledStart?.status).toBe(503)

    // Non-UUID /api/v1/offers/* routes must NOT be intercepted by adminHandlers.
    expect(await dispatchAdminMock(makeAuthRequest('/api/v1/offers/check-duplicate?code=SAMOKAT300'))).toBeNull()
    expect(await dispatchAdminMock(makeAuthRequest('/api/v1/offers/recent'))).toBeNull()
  })
})
