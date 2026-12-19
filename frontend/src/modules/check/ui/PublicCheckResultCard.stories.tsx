import { expect, fn } from 'storybook/test'

import preview from '#.storybook/preview'

import { MOCK_CATALOG_KUPER_OFFER_ID, MOCK_CHECK_MERCHANT_IDS } from '../mocks.ts'
import { toPublicCheck } from '../model/check.ts'
import { PublicCheckResultCard } from './PublicCheckResultCard.tsx'

const onReset = fn()

const BASE_DTO = {
  id: '77777777-7777-4777-8777-000000000101',
  merchant_id: MOCK_CHECK_MERCHANT_IDS.yandexLavka,
  merchant_name: 'Яндекс Лавка',
  code: 'LAVKA300',
  offer_id: null,
  is_in_catalog: false,
  status: 'queued' as const,
  cached: false,
  coalesced: false,
  platform: 'web' as const,
  customer_type: 'all' as const,
  region: 'RU-MOW',
  discount: null,
  reject_reason: null,
  raw_reason: null,
  inconclusive_reason: null,
  conditions_note: null,
  created_at: '2026-12-19T12:00:00Z',
  started_at: null,
  finished_at: null,
}

const meta = preview.meta({
  title: 'Check/PublicCheckResultCard',
  component: PublicCheckResultCard,
  args: {
    check: toPublicCheck(BASE_DTO),
    merchantSlug: 'yandex-lavka',
    pollError: null,
    onReset,
  },
})

export const Queued = meta.story({
  play: async ({ canvas, userEvent }) => {
    onReset.mockClear()
    await expect(canvas.getByText('На проверке')).toBeVisible()
    await expect(canvas.getByText('В очереди фермы…')).toBeVisible()
    await userEvent.click(canvas.getByRole('button', { name: 'Проверить другой код' }))
    await expect(onReset).toHaveBeenCalledTimes(1)
  },
})

export const Running = meta.story({
  args: {
    check: toPublicCheck({
      ...BASE_DTO,
      status: 'running',
      coalesced: true,
      started_at: '2026-12-19T12:00:02Z',
    }),
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText('Проверяем код в корзине магазина…')).toBeVisible()
    await expect(canvas.getByText('Общая проверка')).toBeVisible()
  },
})

export const AppliedNotInCatalog = meta.story({
  args: {
    check: toPublicCheck({
      ...BASE_DTO,
      status: 'applied',
      cached: true,
      discount: { minor: 30000, currency: 'RUB', percent: null },
      conditions_note: 'Скидка применилась к тестовой корзине от 1 500 ₽.',
      started_at: '2026-12-19T12:00:02Z',
      finished_at: '2026-12-19T12:00:06Z',
    }),
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText('Применился')).toBeVisible()
    await expect(canvas.getByText('Из кеша')).toBeVisible()
    await expect(canvas.getByText('−300 ₽')).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'Отправить код в каталог' })).toBeVisible()
  },
})

export const AppliedInCatalog = meta.story({
  args: {
    merchantSlug: 'kuper',
    check: toPublicCheck({
      ...BASE_DTO,
      merchant_id: MOCK_CHECK_MERCHANT_IDS.kuper,
      merchant_name: 'Купер',
      code: 'KUPER500',
      is_in_catalog: true,
      offer_id: MOCK_CATALOG_KUPER_OFFER_ID,
      status: 'applied',
      discount: { minor: 50000, currency: 'RUB', percent: null },
      conditions_note: 'Скидка применилась к заказу из гипермаркетов от 2 500 ₽.',
      started_at: '2026-12-19T12:00:02Z',
      finished_at: '2026-12-19T12:00:07Z',
    }),
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText('Применился')).toBeVisible()
    await expect(canvas.getByText('−500 ₽')).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'Открыть в каталоге' })).toBeVisible()
  },
})

export const RejectedExpired = meta.story({
  args: {
    check: toPublicCheck({
      ...BASE_DTO,
      code: 'EXPIRED2025',
      status: 'rejected',
      reject_reason: 'expired',
      raw_reason: 'Срок действия промокода истёк',
      started_at: '2026-12-19T12:00:02Z',
      finished_at: '2026-12-19T12:00:05Z',
    }),
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText('Не подошёл по условиям')).toBeVisible()
    await expect(canvas.getByRole('heading', { name: 'Срок действия промокода истёк' })).toBeVisible()
  },
})

export const InconclusiveCaptcha = meta.story({
  args: {
    check: toPublicCheck({
      ...BASE_DTO,
      code: 'CAPTCHA',
      status: 'inconclusive',
      inconclusive_reason: 'captcha',
      raw_reason: 'SmartCaptcha challenge detected on checkout',
      started_at: '2026-12-19T12:00:02Z',
      finished_at: '2026-12-19T12:00:08Z',
    }),
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText('Не удалось проверить')).toBeVisible()
    await expect(canvas.getByText(/капчу/i)).toBeVisible()
    await expect(canvas.getByText(/не отказ самого промокода/)).toBeVisible()
  },
})

export const PollErrorState = meta.story({
  args: {
    check: toPublicCheck({
      ...BASE_DTO,
      status: 'running',
      started_at: '2026-12-19T12:00:02Z',
    }),
    pollError: {
      kind: 'generic',
      message: 'Не удалось обновить статус проверки. Попробуйте повторить запрос',
      retryAfterSeconds: null,
    },
    onRetryPoll: fn(),
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByRole('alert')).toHaveTextContent('Не удалось обновить статус проверки')
    await expect(canvas.getByRole('button', { name: 'Повторить запрос статуса' })).toBeVisible()
  },
})
