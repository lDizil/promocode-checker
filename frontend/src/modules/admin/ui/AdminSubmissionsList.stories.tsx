import { expect, fn } from 'storybook/test'

import preview from '#.storybook/preview'

import { MOCK_ADMIN_OFFER_IDS, adminSubmissionFixtures, adminVerificationCapabilitiesFixture } from '../mocks.ts'
import { toAdminSubmission, type AdminSubmission } from '../model/admin.ts'
import { toAdminVerificationCapabilities } from '../model/farm-check.ts'
import { AdminSubmissionsList } from './AdminSubmissionsList.tsx'

const SUBMISSIONS = adminSubmissionFixtures().map(toAdminSubmission)
const PUBLISHED_SUBMISSION: AdminSubmission = {
  ...SUBMISSIONS[0]!,
  id: '33333333-3333-4333-8333-333333333399',
  status: 'published',
  promoCodeId: MOCK_ADMIN_OFFER_IDS.samokat300,
  moderatedAt: new Date('2026-12-13T10:00:00Z'),
}
const CAPABILITIES = toAdminVerificationCapabilities(adminVerificationCapabilitiesFixture())

const onFarmCheck = fn()

const meta = preview.meta({
  title: 'Admin/AdminSubmissionsList',
  component: AdminSubmissionsList,
  args: {
    submissions: SUBMISSIONS,
    total: SUBMISSIONS.length,
    limit: 20,
    offset: 0,
    hasMore: false,
    capabilities: CAPABILITIES,
    onPublish: fn(),
    onReject: fn(),
    onFarmCheck,
    onPageChange: fn(),
  },
})

export const QueueWithPersonalFlagAndUnlinkedMerchant = meta.story({
  play: async ({ canvas }) => {
    await expect(canvas.getAllByText('ZIMA400')[0]).toBeVisible()
    await expect(canvas.getAllByText('PERSONAL999')[0]).toBeVisible()
    await expect(canvas.getAllByText('SELECTEL2027')[0]).toBeVisible()
    await expect(canvas.getAllByText(/detected personal or one-time indicator/)[0]).toBeVisible()
  },
})

export const PublishedSubmissionFarmAction = meta.story({
  args: {
    submissions: [PUBLISHED_SUBMISSION],
    total: 1,
  },
  play: async ({ canvas, userEvent }) => {
    onFarmCheck.mockClear()
    const farmButton = canvas.getAllByRole('button', { name: 'Проверить на ферме' })[0]!
    await userEvent.click(farmButton)
    await expect(onFarmCheck).toHaveBeenCalledWith(PUBLISHED_SUBMISSION)
  },
})

export const EmptyFiltered = meta.story({
  args: {
    submissions: [],
    total: 0,
    hasFilters: true,
    onResetFilters: fn(),
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText('Заявки по выбранным фильтрам не найдены')).toBeVisible()
  },
})
