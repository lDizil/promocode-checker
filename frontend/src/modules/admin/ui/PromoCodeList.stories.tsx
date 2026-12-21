import { expect, fn } from 'storybook/test'

import preview from '#.storybook/preview'

import {
  MOCK_ADMIN_MERCHANT_IDS,
  adminMerchantFixtures,
  adminOfferFixtures,
  adminPromoCodeFixtures,
  adminVerificationCapabilitiesFixture,
} from '../mocks.ts'
import { toAdminMerchant, toAdminOffer } from '../model/admin.ts'
import { toAdminVerificationCapabilities } from '../model/farm-check.ts'
import { PromoCodeList } from './PromoCodeList.tsx'

const SAMOKAT = toAdminMerchant(adminMerchantFixtures().find((m) => m.id === MOCK_ADMIN_MERCHANT_IDS.samokat)!)
const PROMOS = adminPromoCodeFixtures(SAMOKAT.id)
const OFFERS_BY_ID = new Map(
  adminOfferFixtures()
    .map(toAdminOffer)
    .map((offer) => [offer.id, offer]),
)
const CAPABILITIES = toAdminVerificationCapabilities(adminVerificationCapabilitiesFixture())

const onFarmCheck = fn()

const meta = preview.meta({
  title: 'Admin/PromoCodeList',
  component: PromoCodeList,
  args: {
    merchant: SAMOKAT,
    promoCodes: PROMOS,
    capabilities: CAPABILITIES,
    offersById: OFFERS_BY_ID,
    onEdit: fn(),
    onRequestHide: fn(),
    onManualCheck: fn(),
    onFarmCheck,
  },
})

export const WithScoreAndFarmCheck = meta.story({
  play: async ({ canvas, userEvent }) => {
    onFarmCheck.mockClear()
    await expect(canvas.getByText('SAMOKAT300')).toBeVisible()
    await expect(canvas.getByText('Score 94%')).toBeVisible()

    const farmBtn = canvas.getAllByRole('button', { name: 'Проверить на ферме' })[0]!
    await userEvent.click(farmBtn)
    await expect(onFarmCheck).toHaveBeenCalledWith(PROMOS[0])
  },
})

export const MissingCanonicalSlugBlocksFarm = meta.story({
  args: {
    merchant: {
      ...SAMOKAT,
      slug: null,
    },
  },
  play: async ({ canvas }) => {
    const farmBtn = canvas.getAllByRole('button', { name: 'Проверить на ферме' })[0]!
    await expect(farmBtn).toHaveAttribute('aria-disabled', 'true')
    await expect(canvas.getAllByText(/не настроен идентификатор \(slug\)/i)[0]).toBeVisible()
  },
})

export const KillSwitchDisabled = meta.story({
  args: {
    merchant: {
      ...SAMOKAT,
      verificationEnabled: false,
      effectiveVerificationEnabled: false,
      verificationMessage: 'Проверка временно отключена на техработы',
    },
  },
  play: async ({ canvas }) => {
    const farmBtn = canvas.getAllByRole('button', { name: 'Проверить на ферме' })[0]!
    await expect(farmBtn).toHaveAttribute('aria-disabled', 'true')
    await expect(canvas.getAllByText('Проверка временно отключена на техработы')[0]).toBeVisible()
  },
})
