import { describe, expect, it } from 'vitest'

import { adminFarmCheckDto, adminVerificationCapabilitiesDto, startAdminFarmCheckRequestDto } from '../api/admin.dto.ts'
import { adminVerificationCapabilitiesFixture } from '../api/admin.mocks.ts'
import {
  FARM_CHECK_STATUS_LABELS,
  FARM_DEFAULT_REGION,
  buildStartFarmCheckRequest,
  createFarmCheckDraft,
  describeMerchantFarmAvailability,
  formatFarmCheckDiscount,
  formatFarmCheckErrorMessage,
  formatFarmInconclusiveReason,
  formatFarmRejectReason,
  formatSessionsCount,
  getOfferFarmCheckEligibility,
  hasFarmCheckErrors,
  isFarmCheckActive,
  isFarmCheckDecisive,
  isFarmCheckTerminal,
  matchFarmMerchantCapability,
  summarizeFarmCapabilities,
  toAdminFarmCheck,
  toAdminVerificationCapabilities,
  validateFarmCheckDraft,
} from './farm-check.ts'

describe('farm-check domain helpers, strict OpenAPI DTOs & error mapping', () => {
  it('strictly validates capabilities and farm check DTOs and maps them to domain models', () => {
    const rawCaps = adminVerificationCapabilitiesDto.parse(adminVerificationCapabilitiesFixture())
    const caps = toAdminVerificationCapabilities(rawCaps)
    expect(caps.enabled).toBe(true)
    expect(caps.merchants).toHaveLength(2)
    expect(caps.merchants[0]?.merchantSlug).toBe('yandex-lavka')
    expect(caps.merchants[1]?.merchantSlug).toBe('kuper')

    expect(() =>
      adminVerificationCapabilitiesDto.parse({
        ...rawCaps,
        extra_field: true,
      }),
    ).toThrow(/Unrecognized key/i)

    // Backend ogen omits optional nullable fields when unset; strict Zod accepts both omitted and null.
    const minimalCheck = adminFarmCheckDto.parse({
      id: '44444444-4444-4444-8444-444444444201',
      offer_id: '22222222-2222-4222-8222-222222222201',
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

  it('classifies check statuses and provides Russian labels for statuses, reject and inconclusive reasons', () => {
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

    expect(FARM_CHECK_STATUS_LABELS.applied).toBe('Применился')
    expect(FARM_CHECK_STATUS_LABELS.rejected).toBe('Не подошёл по условиям')
    expect(FARM_CHECK_STATUS_LABELS.inconclusive).toBe('Не удалось проверить')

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
  })

  it('formats fixed, percent, combined and empty discounts cleanly', () => {
    expect(formatFarmCheckDiscount({ minor: 30000, currency: 'RUB', percent: null })).toBe('Скидка 300 ₽')
    expect(formatFarmCheckDiscount({ minor: 150050, currency: 'RUB' })).toBe('Скидка 1\u00a0500,5 ₽')
    expect(formatFarmCheckDiscount({ minor: 1000, currency: 'USD' })).toBe('Скидка 10 $')
    expect(formatFarmCheckDiscount({ minor: 500, currency: 'KZT' })).toBe('Скидка 5 KZT')
    expect(formatFarmCheckDiscount({ percent: 15, minor: null, currency: null })).toBe('Скидка 15%')
    expect(formatFarmCheckDiscount({ percent: 12.5, minor: 25000, currency: 'RUB' })).toBe('Скидка 12,5% (250 ₽)')
    expect(formatFarmCheckDiscount({ percent: 0, minor: 0, currency: 'RUB' })).toBeNull()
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

  it('matches merchant capability by canonical slug and falls back to normalized display_name', () => {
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
    expect(matchFarmMerchantCapability(caps, { merchantSlug: 'unknown', merchantName: 'Самокат' })).toBeNull()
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
    expect(summaryOnline.badgeLabel).toBe('Ферма: онлайн (Яндекс Лавка, Купер)')

    const summaryDisabled = summarizeFarmCapabilities({ capabilities: { enabled: false, merchants: [] } })
    expect(summaryDisabled.tone).toBe('neutral')
    expect(summaryDisabled.badgeLabel).toBe('Ферма: выключена')
  })

  it('validates draft options, checks offer eligibility, and builds strict StartAdminFarmCheckRequestDto', () => {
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
    expect(getOfferFarmCheckEligibility({ type: 'promo_code', code: 'MYCODE', isPersonal: true }).allowed).toBe(false)
    expect(getOfferFarmCheckEligibility({ type: 'promo_code', code: 'ONCE1', isOneTime: true }).allowed).toBe(false)
  })

  it('maps HTTP 400/404/409/422/503 backend errors to clear Russian messages', () => {
    expect(formatFarmCheckErrorMessage(400, 'only promo_code offers with a non-empty code can be verified')).toMatch(
      /только промокоды/i,
    )
    expect(formatFarmCheckErrorMessage(404, 'not found')).toBe('Оффер или проверка не найдены')
    expect(formatFarmCheckErrorMessage(409, 'merchant is archived')).toMatch(/в архиве/i)
    expect(
      formatFarmCheckErrorMessage(409, 'personal or one-time promo codes cannot be verified automatically'),
    ).toMatch(/Персональные и одноразовые/i)
    expect(formatFarmCheckErrorMessage(409, 'check cannot be cancelled in its current state')).toMatch(
      /нельзя отменить/i,
    )
    expect(formatFarmCheckErrorMessage(422, 'merchant is not configured for farm verification')).toMatch(/slug/i)
    expect(formatFarmCheckErrorMessage(503, 'Проверка временно недоступна')).toBe('Проверка временно недоступна')
    expect(formatFarmCheckErrorMessage(503, 'checker farm is disabled')).toMatch(/отключена на сервере/i)
    expect(formatFarmCheckErrorMessage(503, 'checker farm adapter is unavailable')).toMatch(/Адаптер магазина/i)
  })
})
