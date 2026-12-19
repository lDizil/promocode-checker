import { expect, fn } from 'storybook/test'

import preview from '#.storybook/preview'

import { MOCK_CHECK_MERCHANT_IDS, publicCheckMerchantsFixture } from '../mocks.ts'
import { toPublicCheckMerchants } from '../model/check.ts'
import { PublicCheckForm } from './PublicCheckForm.tsx'

const onSubmit = fn()
const MERCHANTS_DATA = toPublicCheckMerchants(publicCheckMerchantsFixture())

const meta = preview.meta({
  title: 'Check/PublicCheckForm',
  component: PublicCheckForm,
  args: {
    merchantsData: MERCHANTS_DATA,
    loading: false,
    loadError: null,
    pending: false,
    submitError: null,
    retrySecondsRemaining: 0,
    onSubmit,
    onClearError: fn(),
  },
})

export const IdleReady = meta.story({
  play: async ({ canvas, userEvent }) => {
    onSubmit.mockClear()
    const lavkaRadio = canvas.getByRole('radio', { name: /Яндекс Лавка/ })
    const kuperRadio = canvas.getByRole('radio', { name: /Купер/ })
    await expect(lavkaRadio).toHaveAttribute('aria-checked', 'true')
    await expect(lavkaRadio).toHaveAttribute('tabindex', '0')
    await expect(kuperRadio).toHaveAttribute('tabindex', '-1')
    await expect(canvas.getByRole('radio', { name: /Яндекс Еда/ })).toBeDisabled()

    lavkaRadio.focus()
    await userEvent.keyboard('{ArrowRight}')
    await expect(kuperRadio).toHaveAttribute('aria-checked', 'true')
    await expect(kuperRadio).toHaveFocus()
    await expect(kuperRadio).toHaveAttribute('tabindex', '0')
    await expect(lavkaRadio).toHaveAttribute('tabindex', '-1')

    await userEvent.type(canvas.getByLabelText('Промокод'), 'kuper500')
    await userEvent.click(canvas.getByRole('button', { name: 'Мобильный сайт' }))
    await userEvent.click(canvas.getByRole('button', { name: 'Первый заказ' }))
    await userEvent.click(canvas.getByRole('button', { name: 'RU-SPE' }))
    await userEvent.click(canvas.getByRole('button', { name: 'Проверить код' }))

    await expect(onSubmit).toHaveBeenCalledWith({
      merchant_id: MOCK_CHECK_MERCHANT_IDS.kuper,
      code: 'KUPER500',
      platform: 'mobile_web',
      customer_type: 'new',
      region: 'RU-SPE',
    })
  },
})

export const FarmDisabled = meta.story({
  args: {
    merchantsData: { enabled: false, items: [] },
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByRole('heading', { name: 'Проверка временно недоступна' })).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'Перейти в каталог' })).toBeVisible()
    await expect(canvas.getByRole('link', { name: 'Прислать код в каталог' })).toBeVisible()
  },
})

export const AllMerchantsUnavailable = meta.story({
  args: {
    merchantsData: {
      enabled: true,
      items: MERCHANTS_DATA.items.map((merchant) => ({
        ...merchant,
        verificationEnabled: false,
        available: false,
      })),
    },
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByRole('button', { name: 'Проверить код' })).toBeDisabled()
  },
})

export const ErrorRateLimit429 = meta.story({
  args: {
    initialCode: 'LIMIT429',
    retrySecondsRemaining: 45,
    submitError: {
      kind: 'rate-limit',
      message: 'Слишком много проверок. Попробуйте через 45 сек.',
      retryAfterSeconds: 45,
    },
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByRole('alert')).toHaveTextContent('Слишком много проверок. Попробуйте через 45 сек.')
    await expect(canvas.getByRole('button', { name: 'Проверить код' })).toBeDisabled()
  },
})

export const ErrorPersonalCode409 = meta.story({
  args: {
    initialCode: 'PERSONAL-1234-ABCD',
    submitError: {
      kind: 'personal-code',
      message: 'Персональные и одноразовые промокоды нельзя проверять автоматически',
      retryAfterSeconds: null,
    },
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByRole('alert')).toHaveTextContent(
      'Персональные и одноразовые промокоды нельзя проверять автоматически',
    )
  },
})

export const ErrorUnavailable503 = meta.story({
  args: {
    initialCode: 'LAVKA300',
    submitError: {
      kind: 'unavailable',
      message: 'Проверка временно недоступна',
      retryAfterSeconds: null,
    },
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByRole('alert')).toHaveTextContent('Проверка временно недоступна')
  },
})

export const LoadingSkeleton = meta.story({
  args: {
    merchantsData: null,
    loading: true,
  },
})
