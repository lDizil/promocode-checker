import { expect, fn, waitFor } from 'storybook/test'

import preview from '#.storybook/preview'

import { adminVerificationCapabilitiesFixture } from '../mocks.ts'
import { toAdminFarmCheck, toAdminVerificationCapabilities } from '../model/farm-check.ts'
import { FarmCheckDrawer, type FarmCheckTarget } from './FarmCheckDrawer.tsx'

const onStart = fn()
const onCancel = fn()

const CAPABILITIES = toAdminVerificationCapabilities(adminVerificationCapabilitiesFixture())

const TARGET: FarmCheckTarget = {
  id: '22222222-2222-4222-8222-222222222201',
  code: 'LAVKA300',
  title: 'Скидка 300 ₽ на первый заказ',
  merchantName: 'Яндекс Лавка',
  merchantSlug: 'yandex-lavka',
  customerType: 'new',
  platform: 'web',
  verificationEnabled: true,
}

const BASE_CHECK = {
  id: '44444444-4444-4444-8444-444444444201',
  offer_id: TARGET.id,
  merchant_slug: 'yandex-lavka',
  farm_job_id: 'farm-job-201',
  method: 'cart_test' as const,
  cached: false,
  coalesced: false,
  platform: 'web' as const,
  customer_type: 'new' as const,
  region: 'RU-MOW',
  discount: null,
  reject_reason: null,
  raw_reason: null,
  inconclusive_reason: null,
  conditions_note: null,
  created_at: '2026-12-14T12:40:00Z',
  started_at: null,
  finished_at: null,
}

const meta = preview.meta({
  title: 'Admin/FarmCheckDrawer',
  component: FarmCheckDrawer,
  args: {
    target: TARGET,
    open: true,
    onOpenChange: fn(),
    capabilities: CAPABILITIES,
    capabilitiesLoading: false,
    check: null,
    onStart,
    onCancel,
  },
})

export const IdleLaunchCheck = meta.story({
  play: async ({ canvas, userEvent }) => {
    onStart.mockClear()
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByText('Ферма подключена · 3 сессии')).toBeVisible()

    await userEvent.click(canvas.getByRole('button', { name: 'Моб. сайт' }))
    await userEvent.click(canvas.getByRole('button', { name: 'Все' }))
    await userEvent.click(canvas.getByRole('button', { name: 'RU-SPE' }))
    await userEvent.click(canvas.getByRole('checkbox', { name: /Игнорировать кеш/ }))
    await userEvent.click(canvas.getByRole('button', { name: 'Запустить проверку на ферме' }))

    await expect(onStart).toHaveBeenCalledWith(TARGET.id, {
      platform: 'mobile_web',
      customer_type: 'all',
      region: 'RU-SPE',
      force_refresh: true,
    })
  },
})

export const QueuedWithCancel = meta.story({
  args: {
    check: toAdminFarmCheck({
      ...BASE_CHECK,
      status: 'queued',
    }),
  },
  play: async ({ canvas, userEvent }) => {
    onCancel.mockClear()
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByText('В очереди фермы…')).toBeVisible()

    await userEvent.click(canvas.getByRole('button', { name: 'Отменить проверку' }))
    await expect(onCancel).toHaveBeenCalledWith(BASE_CHECK.id)
  },
})

export const RunningInCart = meta.story({
  args: {
    check: toAdminFarmCheck({
      ...BASE_CHECK,
      status: 'running',
      started_at: '2026-12-14T12:40:02Z',
    }),
  },
  play: async ({ canvas }) => {
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByText('Проверяется в корзине магазина…')).toBeVisible()
  },
})

export const AppliedFromCache = meta.story({
  args: {
    check: toAdminFarmCheck({
      ...BASE_CHECK,
      status: 'applied',
      cached: true,
      discount: { minor: 30000, currency: 'RUB', percent: null },
      conditions_note: 'Скидка применилась к корзине от 1 500 ₽.',
      started_at: '2026-12-14T12:40:02Z',
      finished_at: '2026-12-14T12:40:07Z',
    }),
  },
  play: async ({ canvas }) => {
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByText('Применился')).toBeVisible()
    await expect(canvas.getByText('Скидка 300 ₽')).toBeVisible()
    await expect(canvas.getByText(/свежего кеша/)).toBeVisible()
  },
})

export const RejectedCondition = meta.story({
  args: {
    check: toAdminFarmCheck({
      ...BASE_CHECK,
      status: 'rejected',
      reject_reason: 'min_order',
      raw_reason: 'Минимальная сумма заказа для применения промокода — 1500 ₽',
      started_at: '2026-12-14T12:40:02Z',
      finished_at: '2026-12-14T12:40:06Z',
    }),
  },
  play: async ({ canvas }) => {
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByText('Не подошёл по условиям')).toBeVisible()
    await expect(canvas.getByText('Не выполнена минимальная сумма заказа')).toBeVisible()
    await expect(canvas.getByText(/Минимальная сумма заказа/)).toBeVisible()
  },
})

export const InconclusiveCaptcha = meta.story({
  args: {
    check: toAdminFarmCheck({
      ...BASE_CHECK,
      status: 'inconclusive',
      inconclusive_reason: 'captcha',
      raw_reason: 'SmartCaptcha challenge detected on checkout',
      started_at: '2026-12-14T12:40:02Z',
      finished_at: '2026-12-14T12:40:09Z',
    }),
  },
  play: async ({ canvas }) => {
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByText('Не удалось проверить')).toBeVisible()
    await expect(canvas.getByText(/капчу/i)).toBeVisible()
    await expect(canvas.getByText('Прошлый успешный статус и score не изменены')).toBeVisible()
  },
})

export const FarmDisabled = meta.story({
  args: {
    capabilities: { enabled: false, merchants: [] },
  },
  play: async ({ canvas }) => {
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByText('Ферма не подключена')).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Запустить проверку на ферме' })).toBeDisabled()
  },
})

export const ServerError422 = meta.story({
  args: {
    serverError: 'Для магазина не настроен slug для проверки на ферме',
  },
  play: async ({ canvas }) => {
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByRole('alert')).toHaveTextContent('Для магазина не настроен slug для проверки на ферме')
  },
})
