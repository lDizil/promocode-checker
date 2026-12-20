import { expect, fn } from 'storybook/test'

import preview from '#.storybook/preview'

import { adminOfferFixtures, adminVerificationCapabilitiesFixture } from '../mocks.ts'
import { toAdminOffer } from '../model/admin.ts'
import { toAdminVerificationCapabilities } from '../model/farm-check.ts'
import { AdminOffersList } from './AdminOffersList.tsx'

const OFFERS = adminOfferFixtures().map(toAdminOffer)
const CAPABILITIES = toAdminVerificationCapabilities(adminVerificationCapabilitiesFixture())

const meta = preview.meta({
  title: 'Admin/AdminOffersList',
  component: AdminOffersList,
  args: {
    offers: OFFERS,
    total: OFFERS.length,
    limit: 20,
    offset: 0,
    hasMore: false,
    capabilities: CAPABILITIES,
    onManualCheck: fn(),
    onFarmCheck: fn(),
    onPageChange: fn(),
  },
})

export const CatalogWithFreeEridAndUserForward = meta.story({
  play: async ({ canvas }) => {
    await expect(canvas.getAllByText('SAMOKAT300')[0]).toBeVisible()
    await expect(canvas.getAllByText(/2VtzqvX9Samokat2026/)[0]).toBeVisible()
    await expect(canvas.getAllByText(/Переслал пользователь/)[0]).toBeVisible()
    await expect(canvas.getAllByText('Грант / бонусный счёт')[0]).toBeVisible()
    await expect(canvas.getAllByText('Проверка выкл')[0]).toBeVisible()
    await expect(canvas.getAllByRole('button', { name: 'Проверить на ферме' })[0]).toBeVisible()
    await expect(canvas.getAllByText(/только для промокодов/i)[0]).toBeVisible()
  },
})

export const FarmDisabledHints = meta.story({
  args: {
    capabilities: { enabled: false, merchants: [] },
  },
  play: async ({ canvas }) => {
    const farmButtons = canvas.getAllByRole('button', { name: 'Проверить на ферме' })
    await expect(farmButtons[0]).toHaveAttribute('aria-disabled', 'true')
    await expect(canvas.getAllByText(/Checker Farm отключена/)[0]).toBeVisible()
  },
})

export const EmptyFiltered = meta.story({
  args: {
    offers: [],
    total: 0,
    hasFilters: true,
    onResetFilters: fn(),
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText('Офферы по выбранным фильтрам не найдены')).toBeVisible()
  },
})
