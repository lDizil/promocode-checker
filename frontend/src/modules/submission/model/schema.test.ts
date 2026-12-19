import { QueryClient } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { ApiError } from '@/common/http.ts'

import { submitOfferMutationOptions } from '../api/submission.mutations.ts'
import { submissionQueries } from '../api/submission.queries.ts'
import {
  filterMerchantSuggestions,
  findMerchantSlug,
  formatSubmissionError,
  INITIAL_SUBMISSION_VALUES,
  resolveMerchantPrefill,
  resolveSubmissionPrefill,
  submissionFormSchema,
  toSubmissionRequest,
  type SubmissionFormValues,
} from './schema.ts'

function validValues(patch: Partial<SubmissionFormValues> = {}): SubmissionFormValues {
  return {
    ...INITIAL_SUBMISSION_VALUES,
    merchantName: 'Самокат',
    merchantSlug: 'samokat',
    code: 'samokat300',
    value: '−300 ₽',
    sourceKind: 'telegram',
    sourceUrl: 't.me/skidki_msk/1234',
    selfChecked: 'yes',
    notPersonal: true,
    ...patch,
  }
}

function issueMessages(values: SubmissionFormValues): Record<string, string> {
  const result = submissionFormSchema.safeParse(values)
  if (result.success) return {}
  const map: Record<string, string> = {}
  for (const issue of result.error.issues) {
    const key = issue.path.join('.')
    if (key && !(key in map)) map[key] = issue.message
  }
  return map
}

describe('submissionFormSchema', () => {
  it('normalizes promo code to uppercase and validates allowed characters and length', () => {
    const parsed = submissionFormSchema.parse(validValues({ code: '  promo-2026_1  ' }))
    expect(parsed.code).toBe('PROMO-2026_1')

    expect(issueMessages(validValues({ code: 's1' }))['code']).toBe('Код — от 3 до 32 символов, только буквы и цифры')
    expect(issueMessages(validValues({ code: 'A'.repeat(33) }))['code']).toBe(
      'Код — от 3 до 32 символов, только буквы и цифры',
    )
    expect(issueMessages(validValues({ code: 'КОД123' }))['code']).toBe(
      'Код — от 3 до 32 символов, только буквы и цифры',
    )
    expect(issueMessages(validValues({ code: 'SAM 300' }))['code']).toBe(
      'Код — от 3 до 32 символов, только буквы и цифры',
    )
  })

  it('requires merchant, value, sourceKind, selfChecked and notPersonal', () => {
    const errors = issueMessages(INITIAL_SUBMISSION_VALUES)
    expect(errors['merchantName']).toBe('Укажите магазин')
    expect(errors['code']).toBe('Код — от 3 до 32 символов, только буквы и цифры')
    expect(errors['value']).toBe('Укажите выгоду, например −300 ₽')
    expect(errors['sourceKind']).toBe('Укажите, где нашли код')
    expect(errors['selfChecked']).toBe('Укажите, проверяли ли вы код')
    expect(errors['notPersonal']).toBe('Подтвердите, что код не персональный и не одноразовый')
  })

  it('requires positive minOrder only when hasMinOrder is enabled', () => {
    expect(submissionFormSchema.safeParse(validValues({ hasMinOrder: false, minOrder: '' })).success).toBe(true)
    expect(issueMessages(validValues({ hasMinOrder: true, minOrder: '' }))['minOrder']).toBe(
      'Укажите минимальную сумму заказа',
    )
    expect(issueMessages(validValues({ hasMinOrder: true, minOrder: '0' }))['minOrder']).toBe(
      'Укажите минимальную сумму заказа',
    )
    expect(submissionFormSchema.safeParse(validValues({ hasMinOrder: true, minOrder: '1 500' })).success).toBe(true)
  })
})

describe('toSubmissionRequest', () => {
  it('maps validated form values into SubmissionRequest DTO', () => {
    const request = toSubmissionRequest(
      validValues({
        firstOrderOnly: true,
        hasMinOrder: true,
        minOrder: '1500',
        hasPartialProducts: true,
        categoriesNote: 'Готовая еда',
        appOnly: true,
        expiresAt: '2026-11-30',
        unknownExpiry: false,
      }),
    )

    expect(request).toEqual({
      merchant_name: 'Самокат',
      merchant_slug: 'samokat',
      code: 'SAMOKAT300',
      value: '−300 ₽',
      first_order_only: true,
      min_order: 1500,
      categories_note: 'Готовая еда',
      app_only: true,
      expires_at: '2026-11-30',
      source_kind: 'telegram',
      source_url: 't.me/skidki_msk/1234',
      self_checked: 'yes',
      not_personal: true,
    })
  })

  it('drops conditional fields when toggles are unchecked or source is not telegram', () => {
    const request = toSubmissionRequest(
      validValues({
        hasMinOrder: false,
        minOrder: '1500',
        hasPartialProducts: false,
        categoriesNote: 'Одежда',
        expiresAt: '2026-11-30',
        unknownExpiry: true,
        sourceKind: 'site',
        sourceUrl: 't.me/skidki_msk/1234',
        selfChecked: 'no',
      }),
    )

    expect(request.min_order).toBeNull()
    expect(request.categories_note).toBeNull()
    expect(request.expires_at).toBeNull()
    expect(request.source_url).toBeNull()
    expect(request.self_checked).toBe('no')
  })
})

describe('merchant suggestion helpers', () => {
  const merchants = [
    { slug: 'samokat', name: 'Самокат' },
    { slug: 'yandex-eda', name: 'Яндекс Еда' },
  ]

  it('finds slug by case-insensitive name or slug', () => {
    expect(findMerchantSlug('самокат', merchants)).toBe('samokat')
    expect(findMerchantSlug('yandex-eda', merchants)).toBe('yandex-eda')
    expect(findMerchantSlug('Неизвестный магазин', merchants)).toBeNull()
  })

  it('filters suggestions by name or slug without matching random hex substrings in UUID slugs', () => {
    expect(filterMerchantSuggestions(merchants, '')).toHaveLength(2)
    expect(filterMerchantSuggestions(merchants, 'янд').map((m) => m.slug)).toEqual(['yandex-eda'])
    expect(filterMerchantSuggestions(merchants, 'samo').map((m) => m.slug)).toEqual(['samokat'])

    const uuidMerchants = [
      { slug: '6336e68e-dd21-41db-96a1-e0f8e01118a1', name: 'Самокат' },
      { slug: '11111111-1111-4111-8111-111111111111', name: 'Ozon' },
    ]
    expect(filterMerchantSuggestions(uuidMerchants, 'dd21')).toEqual([])
    expect(filterMerchantSuggestions(uuidMerchants, 'само').map((m) => m.name)).toEqual(['Самокат'])
    expect(filterMerchantSuggestions(uuidMerchants, '6336e68e-dd21-41db-96a1-e0f8e01118a1')).toHaveLength(1)
  })

  it('resolves prefill param across live UUIDs, human slugs, unlinked merchant names, and unknown UUIDs', () => {
    const liveMerchants = [{ slug: '6336e68e-dd21-41db-96a1-e0f8e01118a1', name: 'Самокат' }, ...merchants]

    expect(resolveMerchantPrefill(undefined, liveMerchants)).toEqual({ merchantName: '', merchantSlug: null })
    expect(resolveMerchantPrefill('6336e68e-dd21-41db-96a1-e0f8e01118a1', liveMerchants)).toEqual({
      merchantName: 'Самокат',
      merchantSlug: '6336e68e-dd21-41db-96a1-e0f8e01118a1',
    })
    expect(resolveMerchantPrefill('yandex-eda', liveMerchants)).toEqual({
      merchantName: 'Яндекс Еда',
      merchantSlug: 'yandex-eda',
    })
    expect(resolveMerchantPrefill('Фокстрот', liveMerchants)).toEqual({
      merchantName: 'Фокстрот',
      merchantSlug: null,
    })
    expect(resolveMerchantPrefill('00000000-0000-4000-8000-000000000000', liveMerchants)).toEqual({
      merchantName: '',
      merchantSlug: null,
    })
  })

  it('normalizes merchant, code, and value query prefill params in resolveSubmissionPrefill', () => {
    expect(
      resolveSubmissionPrefill(
        {
          merchant: 'samokat',
          code: '  lavka-300_long_code_12345678901234567890  ',
          value: `  −300 ₽ ${'x'.repeat(80)}  `,
        },
        merchants,
      ),
    ).toEqual({
      merchantName: 'Самокат',
      merchantSlug: 'samokat',
      code: 'LAVKA-300_LONG_CODE_123456789012',
      value: `−300 ₽ ${'x'.repeat(57)}`,
    })

    expect(resolveSubmissionPrefill({}, merchants)).toEqual({
      merchantName: '',
      merchantSlug: null,
      code: '',
      value: '',
    })
  })
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('submission error formatting and /v1 endpoints', () => {
  it('formats 429 rate-limit windows, 503 queue full, and 400 validation errors', () => {
    expect(formatSubmissionError(new ApiError(429, '/v1/submissions', { retryAfterSeconds: 45 }))).toEqual({
      kind: 'rate-limit',
      message: 'Слишком много отправок. Попробуйте через 45 сек.',
      retryAfterSeconds: 45,
    })
    expect(formatSubmissionError(new ApiError(429, '/v1/submissions', { retryAfterSeconds: 300 }))).toEqual({
      kind: 'rate-limit',
      message: 'Слишком много отправок за час. Попробуйте через 5 мин.',
      retryAfterSeconds: 300,
    })
    expect(formatSubmissionError(new ApiError(429, '/v1/submissions'))).toEqual({
      kind: 'rate-limit',
      message: 'Слишком много отправок за час. Попробуйте позже',
      retryAfterSeconds: null,
    })
    expect(
      formatSubmissionError(new ApiError(503, '/v1/submissions', { serverMessage: 'submission queue is full' })),
    ).toEqual({
      kind: 'queue-full',
      message: 'Очередь модерации переполнена. Попробуйте отправить код позже',
      retryAfterSeconds: null,
    })
    expect(
      formatSubmissionError(
        new ApiError(400, '/v1/submissions', { serverMessage: 'source_url must be a valid HTTP(S) URL' }),
      ).message,
    ).toBe('Проверьте ссылку на источник — укажите корректный HTTP(S)-адрес')
  })

  it('calls GET /api/v1/offers/check-duplicate and POST /api/v1/submissions with UUID or null merchant_slug', async () => {
    const merchantUuid = '6336e68e-dd21-41db-96a1-e0f8e01118a1'
    const offerUuid = '50f3288e-21bc-49ef-876c-84b41028c081'
    const submissionUuid = '77777777-7777-4777-8777-777777777777'

    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            duplicate: {
              id: offerUuid,
              merchant_slug: merchantUuid,
              code: 'SAMOKAT300',
              score: 86,
              last_checked_at: '2026-12-12T09:00:00Z',
            },
          }),
          { status: 200 },
        ),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            id: submissionUuid,
            status: 'pending',
            merchant_name: 'Фокстрот',
            merchant_slug: null,
          }),
          { status: 201 },
        ),
      )
    vi.stubGlobal('fetch', fetchMock)

    const queryClient = new QueryClient()
    const dupOptions = submissionQueries.duplicate(merchantUuid, 'samokat300')
    const rawDup = await queryClient.fetchQuery(dupOptions)
    const dup = dupOptions.select!(rawDup)
    expect(dup).toMatchObject({
      id: offerUuid,
      merchantSlug: merchantUuid,
      code: 'SAMOKAT300',
      score: 86,
    })
    const dupUrl = new URL(String(fetchMock.mock.calls[0]?.[0]), 'http://localhost:3000')
    expect(dupUrl.pathname).toBe('/api/v1/offers/check-duplicate')
    expect(dupUrl.searchParams.get('merchant')).toBe(merchantUuid)
    expect(dupUrl.searchParams.get('code')).toBe('SAMOKAT300')

    const mutation = submitOfferMutationOptions()
    const payload = toSubmissionRequest(validValues({ merchantName: 'Фокстрот', merchantSlug: null }))
    const created = await mutation.mutationFn!(payload, { client: queryClient, meta: undefined })
    expect(created).toEqual({
      id: submissionUuid,
      status: 'pending',
      merchantName: 'Фокстрот',
      merchantSlug: null,
    })
    const [submitUrl, submitInit] = fetchMock.mock.calls[1]!
    expect(String(submitUrl)).toContain('/api/v1/submissions')
    expect(submitInit?.credentials).toBe('same-origin')
  })
})
