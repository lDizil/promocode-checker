import { QueryClient } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { ApiError } from '@/common/http.ts'

import {
  createPublicCheckRequestDto,
  publicCheckMerchantsResponseDto,
  publicCheckResponseDto,
  type PublicCheckResponseDto,
} from '../api/check.dto.ts'
import { createPublicCheckMutationOptions } from '../api/check.mutations.ts'
import { checkQueries } from '../api/check.queries.ts'
import {
  PUBLIC_CHECK_DEFAULT_REGION,
  PUBLIC_CHECK_POLL_INTERVAL_MS,
  buildCreatePublicCheckRequest,
  buildSubmitPrefillParams,
  computeRemainingRetrySeconds,
  createPublicCheckDraft,
  formatPublicCheckDiscount,
  formatPublicCheckError,
  formatPublicCheckInconclusiveReason,
  formatPublicCheckRejectReason,
  formatRateLimitMessage,
  formatRetryCountdown,
  getPublicCheckRefetchInterval,
  hasPublicCheckErrors,
  isPublicCheckActive,
  isPublicCheckTerminal,
  reconcileDraftForMerchant,
  resolveActiveSubmitError,
  resolveCatalogOfferParams,
  resolveEffectiveCheckDraft,
  toPublicCheck,
  toPublicCheckMerchants,
  validatePublicCheckDraft,
  type PublicCheckMerchant,
} from './check.ts'

const LAVKA_ID = '55555555-5555-4555-8555-555555555501'
const KUPER_ID = '55555555-5555-4555-8555-555555555502'
const EDA_ID = '55555555-5555-4555-8555-555555555503'
const CHECK_ID = '77777777-7777-4777-8777-000000000001'
const OFFER_ID = '66666666-6666-4666-8666-666666666612'

const SAMPLE_MERCHANTS: PublicCheckMerchant[] = [
  {
    id: LAVKA_ID,
    name: 'Яндекс Лавка',
    slug: 'yandex-lavka',
    siteUrl: 'https://lavka.yandex.ru/',
    logoUrl: null,
    verificationEnabled: true,
    available: true,
    platforms: ['web', 'mobile_web'],
    customerTypes: ['all', 'new', 'existing'],
    regions: ['RU-MOW', 'RU-SPE'],
  },
  {
    id: KUPER_ID,
    name: 'Купер',
    slug: 'kuper',
    siteUrl: 'https://kuper.ru/',
    logoUrl: null,
    verificationEnabled: true,
    available: true,
    platforms: ['mobile_web'],
    customerTypes: ['new'],
    regions: ['RU-SPE'],
  },
  {
    id: EDA_ID,
    name: 'Яндекс Еда',
    slug: 'yandex-eda',
    siteUrl: 'https://eda.yandex.ru/',
    logoUrl: null,
    verificationEnabled: false,
    available: false,
    platforms: ['web'],
    customerTypes: ['all'],
    regions: ['RU-MOW'],
  },
]

const BASE_CHECK_DTO: PublicCheckResponseDto = {
  id: CHECK_ID,
  merchant_id: LAVKA_ID,
  merchant_name: 'Яндекс Лавка',
  code: 'LAVKA300',
  offer_id: null,
  is_in_catalog: false,
  status: 'applied',
  cached: false,
  coalesced: false,
  platform: 'web',
  customer_type: 'all',
  region: 'RU-MOW',
  discount: { minor: 30000, currency: 'RUB', percent: null },
  reject_reason: null,
  raw_reason: null,
  inconclusive_reason: null,
  conditions_note: 'От 1 500 ₽',
  created_at: '2026-12-19T12:00:00Z',
  started_at: '2026-12-19T12:00:02Z',
  finished_at: '2026-12-19T12:00:06Z',
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('strict OpenAPI Zod DTOs', () => {
  it('accepts omitted optional nullable fields from ogen JSON and rejects unknown extra keys', () => {
    const minimalCheck = publicCheckResponseDto.parse({
      id: CHECK_ID,
      merchant_id: LAVKA_ID,
      merchant_name: 'Яндекс Лавка',
      code: 'LAVKA300',
      is_in_catalog: false,
      status: 'queued',
      cached: false,
      coalesced: false,
      platform: 'web',
      customer_type: 'all',
      region: 'RU-MOW',
      created_at: '2026-12-19T12:00:00Z',
    })
    expect(minimalCheck.status).toBe('queued')
    expect(minimalCheck.offer_id).toBeUndefined()

    const extraField = publicCheckResponseDto.safeParse({
      ...BASE_CHECK_DTO,
      unexpected_field: true,
    })
    expect(extraField.success).toBe(false)

    const merchantsParsed = publicCheckMerchantsResponseDto.parse({
      enabled: true,
      items: [
        {
          id: LAVKA_ID,
          name: 'Яндекс Лавка',
          slug: 'yandex-lavka',
          site_url: 'https://lavka.yandex.ru/',
          logo_url: null,
          verification_enabled: true,
          available: true,
          platforms: ['web', 'mobile_web'],
          customer_types: ['all', 'new'],
          regions: ['RU-MOW'],
        },
      ],
    })
    expect(toPublicCheckMerchants(merchantsParsed).items).toHaveLength(1)

    expect(
      createPublicCheckRequestDto.safeParse({
        merchant_id: LAVKA_ID,
        code: 'LAVKA300',
        extra: 1,
      }).success,
    ).toBe(false)
  })
})

describe('polling lifecycle and status helpers', () => {
  it('polls every 2000ms while queued or running and stops immediately on terminal statuses or errors', () => {
    expect(isPublicCheckActive('queued')).toBe(true)
    expect(isPublicCheckActive('running')).toBe(true)
    expect(isPublicCheckActive('applied')).toBe(false)
    expect(isPublicCheckTerminal('applied')).toBe(true)
    expect(isPublicCheckTerminal('rejected')).toBe(true)
    expect(isPublicCheckTerminal('inconclusive')).toBe(true)

    expect(getPublicCheckRefetchInterval({ data: { status: 'queued' }, error: null })).toBe(
      PUBLIC_CHECK_POLL_INTERVAL_MS,
    )
    expect(getPublicCheckRefetchInterval({ data: { status: 'running' }, error: null })).toBe(
      PUBLIC_CHECK_POLL_INTERVAL_MS,
    )
    expect(getPublicCheckRefetchInterval({ data: { status: 'applied' }, error: null })).toBe(false)
    expect(getPublicCheckRefetchInterval({ data: { status: 'rejected' }, error: null })).toBe(false)
    expect(getPublicCheckRefetchInterval({ data: { status: 'inconclusive' }, error: null })).toBe(false)

    expect(
      getPublicCheckRefetchInterval({
        data: { status: 'running' },
        error: new ApiError(404, `/v1/checks/${CHECK_ID}`),
      }),
    ).toBe(false)
    expect(
      getPublicCheckRefetchInterval({
        data: { status: 'queued' },
        error: new ApiError(429, `/v1/checks/${CHECK_ID}`, { retryAfterSeconds: 30 }),
      }),
    ).toBe(false)
    expect(
      getPublicCheckRefetchInterval({
        data: undefined,
        error: new ApiError(500, `/v1/checks/${CHECK_ID}`),
      }),
    ).toBe(false)
  })
})

describe('form draft, reconciliation, validation, and request building', () => {
  it('selects first available merchant and reconciles platform, customer type, and region on merchant switch', () => {
    const initial = createPublicCheckDraft(SAMPLE_MERCHANTS)
    expect(initial).toEqual({
      merchantId: LAVKA_ID,
      code: '',
      platform: 'web',
      customerType: 'all',
      region: 'RU-MOW',
    })

    const switched = reconcileDraftForMerchant(initial, SAMPLE_MERCHANTS[1])
    expect(switched).toEqual({
      merchantId: KUPER_ID,
      code: '',
      platform: 'mobile_web',
      customerType: 'new',
      region: 'RU-SPE',
    })

    // Async load regression: initial draft mounted with empty merchants (default RU-MOW),
    // then a merchant that only supports RU-SPE arrives asynchronously.
    const emptyInitial = createPublicCheckDraft([])
    expect(emptyInitial.region).toBe(PUBLIC_CHECK_DEFAULT_REGION)
    const afterAsyncLoad = resolveEffectiveCheckDraft(emptyInitial, [SAMPLE_MERCHANTS[1]!])
    expect(afterAsyncLoad).toEqual({
      merchantId: KUPER_ID,
      code: '',
      platform: 'mobile_web',
      customerType: 'new',
      region: 'RU-SPE',
    })

    // Once that merchant is selected, a user-typed custom region stays preserved.
    const customRegionDraft = { ...afterAsyncLoad, region: 'RU-KZN' }
    expect(resolveEffectiveCheckDraft(customRegionDraft, [SAMPLE_MERCHANTS[1]!]).region).toBe('RU-KZN')
  })

  it('validates merchant availability, promo code format (2..64 ASCII), and region token', () => {
    const base = createPublicCheckDraft(SAMPLE_MERCHANTS)
    expect(hasPublicCheckErrors(validatePublicCheckDraft({ ...base, code: 'LAVKA300' }, SAMPLE_MERCHANTS))).toBe(false)
    expect(hasPublicCheckErrors(validatePublicCheckDraft({ ...base, code: 'ab' }, SAMPLE_MERCHANTS))).toBe(false)

    expect(validatePublicCheckDraft({ ...base, code: '' }, SAMPLE_MERCHANTS).code).toBe('Введите промокод')
    expect(validatePublicCheckDraft({ ...base, code: 'A' }, SAMPLE_MERCHANTS).code).toContain('от 2 до 64')
    expect(validatePublicCheckDraft({ ...base, code: 'A'.repeat(65) }, SAMPLE_MERCHANTS).code).toContain('от 2 до 64')
    expect(validatePublicCheckDraft({ ...base, code: 'ПРОМО10' }, SAMPLE_MERCHANTS).code).toContain('латинские')
    expect(
      validatePublicCheckDraft({ ...base, merchantId: EDA_ID, code: 'LAVKA300' }, SAMPLE_MERCHANTS).merchantId,
    ).toBe('Для этого магазина проверка временно недоступна')
    expect(
      validatePublicCheckDraft({ ...base, code: 'LAVKA300', region: 'RU MOW' }, SAMPLE_MERCHANTS).region,
    ).toContain('содержать пробелов')

    const payload = buildCreatePublicCheckRequest({
      merchantId: LAVKA_ID,
      code: '  lavka-300_1  ',
      platform: 'mobile_web',
      customerType: 'new',
      region: '  ',
    })
    expect(payload).toEqual({
      merchant_id: LAVKA_ID,
      code: 'LAVKA-300_1',
      platform: 'mobile_web',
      customer_type: 'new',
    })
  })
})

describe('formatting, errors, and catalog/submit links', () => {
  it('formats discounts, reject/inconclusive reasons, and retry countdowns', () => {
    expect(formatPublicCheckDiscount({ minor: 30000, currency: 'RUB', percent: null })).toBe('−300\u00a0₽')
    expect(formatPublicCheckDiscount({ minor: null, currency: null, percent: 15 })).toBe('−15%')
    expect(formatPublicCheckDiscount({ minor: 50000, currency: 'RUB', percent: 20 })).toBe('−20% (−500\u00a0₽)')
    expect(formatPublicCheckDiscount(null)).toBeNull()

    expect(formatPublicCheckRejectReason('expired')).toBe('Срок действия промокода истёк')
    expect(formatPublicCheckRejectReason('min_order')).toBe('Не выполнена минимальная сумма заказа')
    expect(formatPublicCheckInconclusiveReason('captcha')).toBe('Магазин запросил капчу (антибот-проверка)')
    expect(formatPublicCheckInconclusiveReason('timeout')).toBe('Магазин не успел ответить вовремя')

    expect(formatRetryCountdown(45)).toBe('45 сек.')
    expect(formatRetryCountdown(125)).toBe('3 мин.')
  })

  it('formats 429, 409 ADR-02, 503, 422, 404, 403, and 400 API errors into clear Russian notices', () => {
    expect(formatPublicCheckError(new ApiError(429, '/v1/checks', { retryAfterSeconds: 45 }))).toEqual({
      kind: 'rate-limit',
      message: 'Слишком много проверок. Попробуйте через 45 сек.',
      retryAfterSeconds: 45,
    })
    expect(
      formatPublicCheckError(
        new ApiError(409, '/v1/checks', {
          serverMessage: 'Персональные и одноразовые промокоды нельзя проверять автоматически',
        }),
      ),
    ).toEqual({
      kind: 'personal-code',
      message: 'Персональные и одноразовые промокоды нельзя проверять автоматически',
      retryAfterSeconds: null,
    })
    expect(
      formatPublicCheckError(new ApiError(503, '/v1/checks', { serverMessage: 'Проверка временно недоступна' })),
    ).toEqual({
      kind: 'unavailable',
      message: 'Проверка временно недоступна',
      retryAfterSeconds: null,
    })
    expect(formatPublicCheckError(new ApiError(422, '/v1/checks')).kind).toBe('unsupported')
    expect(formatPublicCheckError(new ApiError(404, '/v1/checks'), 'create').message).toContain('магазин не найден')
    expect(formatPublicCheckError(new ApiError(404, `/v1/checks/${CHECK_ID}`), 'poll').message).toContain(
      'Проверка не найдена',
    )
    expect(formatPublicCheckError(new ApiError(403, '/v1/checks')).kind).toBe('forbidden')
  })

  it('anchors 429 countdown to wall-clock time and clears submitError when countdown expires', () => {
    const startMs = 1_700_000_000_000
    const retryUntilMs = startMs + 45_000
    const rateLimitErr = formatPublicCheckError(new ApiError(429, '/v1/checks', { retryAfterSeconds: 45 }))

    expect(formatRateLimitMessage(45)).toBe('Слишком много проверок. Попробуйте через 45 сек.')
    expect(formatRateLimitMessage(null)).toBe('Достигнут лимит проверок. Попробуйте позже')
    expect(computeRemainingRetrySeconds(retryUntilMs, startMs + 10_000)).toBe(35)

    const mid = resolveActiveSubmitError(rateLimitErr, retryUntilMs, startMs + 44_100)
    expect(mid.remainingSeconds).toBe(1)
    expect(mid.error?.message).toBe(formatRateLimitMessage(1))

    // Once countdown hits 0, submitError clears cleanly instead of jumping back to 45 сек.
    const expired = resolveActiveSubmitError(rateLimitErr, retryUntilMs, retryUntilMs)
    expect(expired).toEqual({ error: null, remainingSeconds: 0 })

    // Non-rate-limit errors are preserved unchanged.
    const personalErr = formatPublicCheckError(
      new ApiError(409, '/v1/checks', {
        serverMessage: 'Персональные и одноразовые промокоды нельзя проверять автоматически',
      }),
    )
    expect(resolveActiveSubmitError(personalErr, null, retryUntilMs)).toEqual({
      error: personalErr,
      remainingSeconds: 0,
    })
  })

  it('builds /submit prefill params and catalog offer links for live and mock modes', () => {
    const check = toPublicCheck(BASE_CHECK_DTO)
    expect(buildSubmitPrefillParams(check, { mockMode: false })).toEqual({
      m: LAVKA_ID,
      code: 'LAVKA300',
      value: '−300\u00a0₽',
    })
    expect(buildSubmitPrefillParams(check, { mockMode: true })).toEqual({
      m: 'Яндекс Лавка',
      code: 'LAVKA300',
      value: '−300\u00a0₽',
    })

    expect(resolveCatalogOfferParams(check, 'yandex-lavka', { mockMode: false })).toBeNull()

    const inCatalogCheck = toPublicCheck({
      ...BASE_CHECK_DTO,
      merchant_id: KUPER_ID,
      merchant_name: 'Купер',
      code: 'KUPER500',
      is_in_catalog: true,
      offer_id: OFFER_ID,
    })
    expect(resolveCatalogOfferParams(inCatalogCheck, 'kuper', { mockMode: false })).toEqual({
      slug: KUPER_ID,
      offerId: OFFER_ID,
    })
    expect(resolveCatalogOfferParams(inCatalogCheck, 'kuper', { mockMode: true })).toEqual({
      slug: 'kuper',
      offerId: OFFER_ID,
    })
  })
})

describe('public check API calls', () => {
  it('calls GET /api/v1/checks/merchants, POST /api/v1/checks, and GET /api/v1/checks/{id} with same-origin credentials', async () => {
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ enabled: true, items: [] }), {
          status: 200,
          headers: { 'content-type': 'application/json' },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ ...BASE_CHECK_DTO, status: 'queued' }), {
          status: 202,
          headers: { 'content-type': 'application/json' },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(BASE_CHECK_DTO), {
          status: 200,
          headers: { 'content-type': 'application/json' },
        }),
      )
    vi.stubGlobal('fetch', fetchMock)

    const queryClient = new QueryClient()
    const merchantsOpts = checkQueries.merchants()
    const merchantsDto = await queryClient.fetchQuery(merchantsOpts)
    expect(merchantsOpts.select!(merchantsDto)).toEqual({ enabled: true, items: [] })

    const createOpts = createPublicCheckMutationOptions()
    expect(createOpts.networkMode).toBe('always')
    const created = await createOpts.mutationFn!(
      {
        merchant_id: LAVKA_ID,
        code: 'LAVKA300',
        platform: 'web',
        customer_type: 'all',
        region: PUBLIC_CHECK_DEFAULT_REGION,
      },
      { client: queryClient, meta: undefined },
    )
    expect(created.status).toBe('queued')

    const statusOpts = checkQueries.status(CHECK_ID)
    expect(statusOpts.staleTime).toBe(1_500)
    const statusDto = await queryClient.fetchQuery(statusOpts)
    expect(statusOpts.select!(statusDto).status).toBe('applied')

    expect(fetchMock).toHaveBeenCalledTimes(3)
    expect(String(fetchMock.mock.calls[0]?.[0])).toContain('/api/v1/checks/merchants')
    expect(fetchMock.mock.calls[0]?.[1]?.credentials).toBe('same-origin')
    expect(String(fetchMock.mock.calls[1]?.[0])).toContain('/api/v1/checks')
    expect(fetchMock.mock.calls[1]?.[1]?.method).toBe('POST')
    expect(fetchMock.mock.calls[1]?.[1]?.credentials).toBe('same-origin')
    expect(String(fetchMock.mock.calls[2]?.[0])).toContain(`/api/v1/checks/${CHECK_ID}`)
    expect(fetchMock.mock.calls[2]?.[1]?.credentials).toBe('same-origin')
  })
})
