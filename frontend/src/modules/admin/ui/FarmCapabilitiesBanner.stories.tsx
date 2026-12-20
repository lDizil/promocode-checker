import { expect, fn } from 'storybook/test'

import preview from '#.storybook/preview'

import { adminVerificationCapabilitiesFixture } from '../mocks.ts'
import {
  getMerchantFarmEligibility,
  toAdminVerificationCapabilities,
  type AdminVerificationCapabilities,
} from '../model/farm-check.ts'
import { FarmCapabilitiesBanner } from './FarmCapabilitiesBanner.tsx'

const PARTIAL_CAPABILITIES = toAdminVerificationCapabilities(adminVerificationCapabilitiesFixture())

const ALL_READY_CAPABILITIES: AdminVerificationCapabilities = {
  enabled: true,
  merchants: PARTIAL_CAPABILITIES.merchants.filter((item) => item.available),
}

const DISABLED_CAPABILITIES: AdminVerificationCapabilities = {
  enabled: false,
  merchants: [],
}

const LONG_NAME_CAPABILITIES: AdminVerificationCapabilities = {
  enabled: true,
  merchants: [
    {
      merchantSlug: 'super-long-marketplace-partner',
      displayName: 'Очень длинное название федерального маркетплейса доставки продуктов и товаров для дома',
      platforms: ['web', 'mobile_web', 'app'],
      customerTypes: ['all', 'new', 'existing'],
      regions: ['RU-MOW', 'RU-SPE', 'RU-SVE', 'RU-NVS', 'RU-KDA'],
      available: true,
      circuitState: 'half_open',
      healthySessions: 4,
      onlineSlots: 6,
    },
  ],
}

const onRefresh = fn()

const meta = preview.meta({
  title: 'Admin/FarmCapabilitiesBanner',
  component: FarmCapabilitiesBanner,
  args: {
    capabilities: PARTIAL_CAPABILITIES,
    onRefresh,
  },
})

export const PartiallyAvailable = meta.story({
  play: async ({ canvas, userEvent }) => {
    onRefresh.mockClear()
    await expect(canvas.getByText('Checker Farm')).toBeVisible()
    await expect(canvas.getByText('Частично доступна')).toBeVisible()
    await expect(canvas.getByText('3 из 4')).toBeVisible()
    await expect(canvas.getByText('Wildberries')).toBeVisible()
    await expect(canvas.getAllByText(/Защита сработала/)[0]).toBeVisible()

    await userEvent.click(canvas.getByRole('button', { name: 'Обновить статус' }))
    await expect(onRefresh).toHaveBeenCalledTimes(1)
  },
})

export const AllAvailable = meta.story({
  args: {
    capabilities: ALL_READY_CAPABILITIES,
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText('Ферма активна')).toBeVisible()
    await expect(canvas.getByText('3 из 3')).toBeVisible()
  },
})

export const FarmDisabled = meta.story({
  args: {
    capabilities: DISABLED_CAPABILITIES,
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText('Отключена')).toBeVisible()
    await expect(canvas.getByText(/Ручная проверка остаётся доступной/)).toBeVisible()
  },
})

export const LoadError = meta.story({
  args: {
    capabilities: null,
    error: 'Checker Farm временно недоступна (503)',
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByRole('alert')).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Повторить' })).toBeVisible()
  },
})

export const Loading = meta.story({
  args: {
    capabilities: null,
    loading: true,
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByLabelText('Загрузка состояния Checker Farm')).toBeVisible()
  },
})

export const MerchantFocusedReady = meta.story({
  args: {
    capabilities: PARTIAL_CAPABILITIES,
    merchantFocus: {
      merchantName: 'Самокат',
      merchantSlug: 'samokat',
      eligibility: getMerchantFarmEligibility(
        {
          verificationEnabled: true,
          merchantSlug: 'samokat',
          merchantName: 'Самокат',
          hasCanonicalMerchantSlug: true,
        },
        PARTIAL_CAPABILITIES,
      ),
    },
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText('Checker Farm · Самокат')).toBeVisible()
    await expect(canvas.getByText('Готов к проверке')).toBeVisible()
    await expect(canvas.getByText('RU-MOW, RU-SPE')).toBeVisible()
  },
})

export const MerchantFocusedCircuitOpen = meta.story({
  args: {
    capabilities: PARTIAL_CAPABILITIES,
    merchantFocus: {
      merchantName: 'Wildberries',
      merchantSlug: 'wildberries',
      eligibility: getMerchantFarmEligibility(
        {
          verificationEnabled: true,
          merchantSlug: 'wildberries',
          merchantName: 'Wildberries',
          hasCanonicalMerchantSlug: true,
        },
        PARTIAL_CAPABILITIES,
      ),
    },
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText('Checker Farm · Wildberries')).toBeVisible()
    await expect(canvas.getByText(/circuit open/i)).toBeVisible()
  },
})

export const LongMerchantNameAndHalfOpen = meta.story({
  args: {
    capabilities: LONG_NAME_CAPABILITIES,
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText(/Очень длинное название федерального маркетплейса/)).toBeVisible()
    await expect(canvas.getByText('Восстановление')).toBeVisible()
  },
})
