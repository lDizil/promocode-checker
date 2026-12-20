import { expect, fn, waitFor } from 'storybook/test'

import preview from '#.storybook/preview'

import { adminFarmCheckFixtures, adminOfferFixtures, adminVerificationCapabilitiesFixture } from '../mocks.ts'
import { toAdminOffer } from '../model/admin.ts'
import {
  offerToFarmCheckTarget,
  toAdminFarmCheck,
  toAdminVerificationCapabilities,
  type FarmCheckTarget,
} from '../model/farm-check.ts'
import { FarmCheckDrawer } from './FarmCheckDrawer.tsx'

const CAPABILITIES = toAdminVerificationCapabilities(adminVerificationCapabilitiesFixture())
const OFFERS = adminOfferFixtures().map(toAdminOffer)
const SAMOKAT_OFFER = OFFERS[0]!
const SAMOKAT_TARGET = offerToFarmCheckTarget(SAMOKAT_OFFER)!
const LAVKA_TARGET: FarmCheckTarget = {
  id: '22222222-2222-4222-8222-222222222201',
  code: 'LAVKA300',
  title: 'Скидка 300 ₽ на первый заказ',
  offerType: 'promo_code',
  merchantName: 'Яндекс Лавка',
  merchantSlug: 'yandex-lavka',
  customerType: 'new',
  platform: 'web',
  verificationEnabled: true,
  initialScore: 80,
}

const CHECK_FIXTURES = adminFarmCheckFixtures()

const onStart = fn()
const onCancel = fn()
const onRefreshStatus = fn()

const meta = preview.meta({
  title: 'Admin/FarmCheckDrawer',
  component: FarmCheckDrawer,
  args: {
    target: SAMOKAT_TARGET,
    open: true,
    onOpenChange: fn(),
    capabilities: CAPABILITIES,
    capabilitiesLoading: false,
    check: null,
    initialScore: SAMOKAT_OFFER.verification.score,
    onStart,
    onCancel,
    onRefreshStatus,
  },
})

export const IdleReady = meta.story({
  args: {
    target: LAVKA_TARGET,
    initialScore: 80,
  },
  play: async ({ canvas, userEvent }) => {
    onStart.mockClear()
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByText('Адаптер: Яндекс Лавка')).toBeVisible()
    // Яндекс Лавка поддерживает только web и mobile_web (без app).
    await expect(canvas.queryByRole('button', { name: 'Приложение' })).not.toBeInTheDocument()

    await userEvent.click(canvas.getByRole('button', { name: 'Мобильный сайт' }))
    await userEvent.click(canvas.getByRole('button', { name: 'Все клиенты' }))
    await userEvent.click(canvas.getByRole('button', { name: 'RU-SPE' }))
    await userEvent.click(canvas.getByRole('checkbox', { name: /Принудительно запустить заново/ }))
    await userEvent.click(canvas.getByRole('button', { name: 'Запустить проверку' }))

    await expect(onStart).toHaveBeenCalledWith(LAVKA_TARGET.id, {
      platform: 'mobile_web',
      customer_type: 'all',
      region: 'RU-SPE',
      force_refresh: true,
    })
  },
})

export const QueuedWithCancel = meta.story({
  args: {
    check: toAdminFarmCheck(CHECK_FIXTURES.queued),
  },
  play: async ({ canvas, userEvent }) => {
    onCancel.mockClear()
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getAllByText('В очереди')[0]).toBeVisible()

    await userEvent.click(canvas.getByRole('button', { name: 'Отменить проверку' }))
    await expect(onCancel).toHaveBeenCalledWith(CHECK_FIXTURES.queued.id)
  },
})

export const Running = meta.story({
  args: {
    check: toAdminFarmCheck(CHECK_FIXTURES.running),
  },
  play: async ({ canvas }) => {
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getAllByText('Проверяется')[0]).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Проверка выполняется…' })).toBeDisabled()
  },
})

export const PollingPaused = meta.story({
  args: {
    check: toAdminFarmCheck(CHECK_FIXTURES.running),
    isPollingPaused: true,
    serverError: 'Временный сбой сети при обновлении статуса',
  },
  play: async ({ canvas, userEvent }) => {
    onRefreshStatus.mockClear()
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByText(/Автообновление статуса приостановлено/)).toBeVisible()
    await expect(canvas.queryByRole('progressbar')).not.toBeInTheDocument()

    await userEvent.click(canvas.getByRole('button', { name: 'Обновить статус' }))
    await expect(onRefreshStatus).toHaveBeenCalledTimes(1)
  },
})

export const AppliedWithDiscountAndUpdatedScore = meta.story({
  args: {
    check: toAdminFarmCheck(CHECK_FIXTURES.applied),
    updatedOffer: {
      ...SAMOKAT_OFFER,
      verification: {
        ...SAMOKAT_OFFER.verification,
        score: 97,
        method: 'cart_test',
        checkStatus: 'applied',
        lastCheckedAt: new Date('2026-12-12T13:16:00Z'),
      },
    },
  },
  play: async ({ canvas }) => {
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByText('Применился')).toBeVisible()
    await expect(canvas.getByText(/Фактическая скидка: 300\s₽/)).toBeVisible()
    await expect(canvas.getByText('Score 97%')).toBeVisible()
    await expect(canvas.getByText('Обновлён: 94% → 97%')).toBeVisible()
  },
})

export const AppliedCachedWithForceRefresh = meta.story({
  args: {
    check: toAdminFarmCheck({
      ...CHECK_FIXTURES.applied,
      cached: true,
    }),
  },
  play: async ({ canvas, userEvent }) => {
    onStart.mockClear()
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByText('Из кеша')).toBeVisible()

    await userEvent.click(canvas.getByRole('button', { name: 'Проверить без кеша' }))
    await expect(onStart).toHaveBeenCalledWith(
      SAMOKAT_TARGET.id,
      expect.objectContaining({
        force_refresh: true,
      }),
    )
  },
})

export const RejectedWithReason = meta.story({
  args: {
    check: toAdminFarmCheck(CHECK_FIXTURES.rejected),
    updatedOffer: {
      ...SAMOKAT_OFFER,
      verification: {
        ...SAMOKAT_OFFER.verification,
        score: 35,
        method: 'cart_test',
        checkStatus: 'rejected',
      },
    },
  },
  play: async ({ canvas }) => {
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByText('Отклонён')).toBeVisible()
    await expect(canvas.getByText(/Не выполнена минимальная сумма заказа/)).toBeVisible()
    await expect(canvas.getByText('Score 35%')).toBeVisible()
  },
})

export const InconclusivePreservesScore = meta.story({
  args: {
    check: toAdminFarmCheck(CHECK_FIXTURES.inconclusive),
  },
  play: async ({ canvas }) => {
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByText('Не удалось проверить')).toBeVisible()
    await expect(canvas.getByText(/капчу/i)).toBeVisible()
    await expect(canvas.getByText(/прошлый успешный статус и score не изменены/i)).toBeVisible()
    await expect(canvas.getByText('Score 94%')).toBeVisible()
  },
})

export const FarmDisabled = meta.story({
  args: {
    capabilities: { enabled: false, merchants: [] },
  },
  play: async ({ canvas }) => {
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByText(/Checker Farm отключена/)).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Запустить проверку' })).toBeDisabled()
  },
})

export const LongMerchantAndCode = meta.story({
  args: {
    target: {
      ...SAMOKAT_TARGET,
      code: 'SUPERLONGPROMOCODE2026_WINTER_EXTENDED_VERIFICATION',
      merchantName: 'Федеральная сеть доставки продуктов и товаров для дома повышенного спроса',
    },
    serverError: 'Для магазина не настроен slug для проверки на ферме',
  },
  play: async ({ canvas }) => {
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    await expect(canvas.getByRole('alert')).toHaveTextContent('Для магазина не настроен slug для проверки на ферме')
  },
})
