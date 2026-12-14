import { expect, fn } from 'storybook/test'

import preview from '#.storybook/preview'

import { adminSubmissionFixtures } from '../mocks.ts'
import { toAdminSubmission } from '../model/admin.ts'
import { AdminSubmissionsList } from './AdminSubmissionsList.tsx'

const SUBMISSIONS = adminSubmissionFixtures().map(toAdminSubmission)

const meta = preview.meta({
  title: 'Admin/AdminSubmissionsList',
  component: AdminSubmissionsList,
  args: {
    submissions: SUBMISSIONS,
    total: SUBMISSIONS.length,
    limit: 20,
    offset: 0,
    hasMore: false,
    onPublish: fn(),
    onReject: fn(),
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
