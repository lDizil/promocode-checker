import { expect, fn } from 'storybook/test'

import preview from '#.storybook/preview'

import { adminMerchantFixtures } from '../mocks.ts'
import { toAdminMerchant } from '../model/admin.ts'
import { AdminMerchantsTable } from './AdminMerchantsTable.tsx'

const MERCHANTS = adminMerchantFixtures().map(toAdminMerchant)
const EMPTY_SET = new Set<string>()

const onToggleVisibility = fn()
const onToggleVerification = fn()
const onRequestArchive = fn()
const onPageChange = fn()

const meta = preview.meta({
  title: 'Admin/AdminMerchantsTable',
  component: AdminMerchantsTable,
  args: {
    merchants: MERCHANTS,
    limit: 20,
    offset: 0,
    hasMore: false,
    pendingVisibility: EMPTY_SET,
    pendingVerification: EMPTY_SET,
    onToggleVisibility,
    onToggleVerification,
    onRequestArchive,
    onPageChange,
  },
})

export const AllStates = meta.story({
  play: async ({ canvas }) => {
    await expect(canvas.getAllByText('Самокат')[0]).toBeVisible()
    await expect(canvas.getAllByText('Скрыт')[0]).toBeVisible()
    await expect(canvas.getAllByText('В архиве')[0]).toBeVisible()
    await expect(canvas.queryByText('Приостановлена')).not.toBeInTheDocument()
  },
})

export const GlobalVerificationPaused = meta.story({
  args: {
    merchants: MERCHANTS.map((merchant) => ({
      ...merchant,
      effectiveVerificationEnabled: false,
      verificationMessage: 'Проверка временно недоступна',
    })),
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText('Действует глобальный флаг')).toBeVisible()
    await expect(canvas.getAllByText('Глобально выкл')[0]).toBeVisible()
  },
})

export const EmptyFiltered = meta.story({
  args: {
    merchants: [],
    hasFilters: true,
    onResetFilters: fn(),
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText('Магазины по фильтрам не найдены')).toBeVisible()
    await expect(canvas.getByRole('button', { name: 'Сбросить фильтры' })).toBeVisible()
  },
})
