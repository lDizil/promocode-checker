import { QueryClient } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { ApiError } from '@/common/http.ts'

import { feedbackMutationOptions } from '../api/feedback.mutations.ts'
import { ALL_FAIL_REASON_LABELS, formatFailReasonLabel, formatFeedbackError } from './reasons.ts'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('formatFailReasonLabel', () => {
  it('maps all raw Go FailReason enum codes to Russian labels and preserves already-localized text', () => {
    expect(formatFailReasonLabel('min_order')).toBe('Не подошла сумма заказа')
    expect(formatFailReasonLabel('expired')).toBe('Код истёк или не существует')
    expect(formatFailReasonLabel('card_rejected')).toBe('Не прошла карта')
    expect(formatFailReasonLabel('region_unavailable')).toBe('Регион недоступен')
    expect(formatFailReasonLabel('только первый заказ')).toBe('только первый заказ')

    for (const [code, label] of Object.entries(ALL_FAIL_REASON_LABELS)) {
      expect(formatFailReasonLabel(code)).toBe(label)
    }
  })
})

describe('formatFeedbackError', () => {
  it('formats 409 ended offer, 429 rate-limit windows, 503 service errors, and generic errors', () => {
    expect(
      formatFeedbackError(
        new ApiError(409, '/v1/offers/1/feedback', {
          serverMessage: 'feedback is not accepted for ended or expired offers',
        }),
      ),
    ).toBe('Оффер уже завершён — отзывы больше не принимаются.')

    expect(formatFeedbackError(new ApiError(429, '/v1/offers/1/feedback', { retryAfterSeconds: 25 }))).toBe(
      'Слишком много отзывов. Попробуйте через 25 сек.',
    )
    expect(formatFeedbackError(new ApiError(429, '/v1/offers/1/feedback', { retryAfterSeconds: 180 }))).toBe(
      'Слишком много отзывов. Попробуйте через 3 мин.',
    )
    expect(formatFeedbackError(new ApiError(429, '/v1/offers/1/feedback'))).toBe(
      'Слишком много отзывов. Попробуйте позже.',
    )

    expect(
      formatFeedbackError(
        new ApiError(503, '/v1/offers/1/feedback', { serverMessage: 'Проверка временно недоступна' }),
      ),
    ).toBe('Проверка временно недоступна.')
    expect(formatFeedbackError(new ApiError(503, '/v1/offers/1/feedback'))).toBe(
      'Сервис отзывов временно недоступен. Попробуйте позже.',
    )
    expect(formatFeedbackError(new ApiError(403, '/v1/offers/1/feedback'))).toBe(
      'Не удалось подтвердить сессию. Обновите страницу и попробуйте снова.',
    )
    expect(formatFeedbackError(new Error('network'))).toBe('Не удалось отправить. Попробуйте ещё раз.')
  })
})

describe('feedbackMutationOptions', () => {
  it('posts to /api/v1/offers/{id}/feedback with same-origin credentials', async () => {
    const offerId = '50f3288e-21bc-49ef-876c-84b41028c081'
    const fetchMock = vi.fn<typeof fetch>().mockResolvedValueOnce(
      new Response(
        JSON.stringify({
          offer_id: offerId,
          verdict: 'failed',
          reason: 'min_order',
          score: 72,
        }),
        { status: 200 },
      ),
    )
    vi.stubGlobal('fetch', fetchMock)

    const queryClient = new QueryClient()
    const options = feedbackMutationOptions(queryClient, offerId)
    const response = await options.mutationFn!(
      { verdict: 'failed', reason: 'min_order' },
      { client: queryClient, meta: undefined },
    )

    expect(response).toEqual({
      offer_id: offerId,
      verdict: 'failed',
      reason: 'min_order',
      score: 72,
    })
    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [url, init] = fetchMock.mock.calls[0]!
    expect(String(url)).toContain(`/api/v1/offers/${offerId}/feedback`)
    expect(init?.credentials).toBe('same-origin')
  })
})
