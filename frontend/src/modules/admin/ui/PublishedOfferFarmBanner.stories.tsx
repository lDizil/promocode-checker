import { expect, fn } from 'storybook/test'

import preview from '#.storybook/preview'

import { adminOfferFixtures, adminVerificationCapabilitiesFixture } from '../mocks.ts'
import { toAdminOffer } from '../model/admin.ts'
import { toAdminVerificationCapabilities } from '../model/farm-check.ts'
import { PublishedOfferFarmBanner } from './PublishedOfferFarmBanner.tsx'

const OFFER = toAdminOffer(adminOfferFixtures()[0]!)
const CAPABILITIES = toAdminVerificationCapabilities(adminVerificationCapabilitiesFixture())

const onFarmCheck = fn()
const onDismiss = fn()

const meta = preview.meta({
  title: 'Admin/PublishedOfferFarmBanner',
  component: PublishedOfferFarmBanner,
  args: {
    offer: OFFER,
    capabilities: CAPABILITIES,
    onFarmCheck,
    onDismiss,
  },
})

export const ReadyAfterPublish = meta.story({
  play: async ({ canvas, userEvent }) => {
    onFarmCheck.mockClear()
    await expect(canvas.getByText('Опубликован')).toBeVisible()
    await expect(canvas.getByText('Score 94%')).toBeVisible()
    await userEvent.click(canvas.getByRole('button', { name: 'Проверить на ферме' }))
    await expect(onFarmCheck).toHaveBeenCalledWith(OFFER)
  },
})

export const FarmDisabled = meta.story({
  args: {
    capabilities: { enabled: false, merchants: [] },
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByRole('button', { name: 'Проверить на ферме' })).toHaveAttribute('aria-disabled', 'true')
    await expect(canvas.getByText(/Checker Farm отключена/)).toBeVisible()
  },
})
