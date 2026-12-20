import { expect, fn, waitFor } from 'storybook/test'

import preview from '#.storybook/preview'

import { adminMerchantFixtures, adminSubmissionFixtures } from '../mocks.ts'
import { toAdminSubmission, type StaffMerchant } from '../model/admin.ts'
import { PublishSubmissionDrawer } from './PublishSubmissionDrawer.tsx'

const SUBMISSIONS = adminSubmissionFixtures().map(toAdminSubmission)
const LINKED_SUBMISSION = SUBMISSIONS[0]!
const UNLINKED_SUBMISSION = SUBMISSIONS[2]!

const STAFF_MERCHANTS: StaffMerchant[] = adminMerchantFixtures()
  .filter((m) => m.effective_visible)
  .map((m) => ({
    id: m.id,
    name: m.name,
    siteUrl: m.site_url,
    category: null,
    categorySlug: null,
    verificationEnabled: m.effective_verification_enabled,
  }))

const onSubmit = fn()

const meta = preview.meta({
  title: 'Admin/PublishSubmissionDrawer',
  component: PublishSubmissionDrawer,
  args: {
    submission: LINKED_SUBMISSION,
    merchants: STAFF_MERCHANTS,
    open: true,
    onOpenChange: fn(),
    onSubmit,
  },
})

export const PublishLinkedSubmission = meta.story({
  play: async ({ canvas, userEvent }) => {
    onSubmit.mockClear()
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())

    await expect(canvas.getByLabelText('Промокод')).toHaveValue('ZIMA400')
    await expect(canvas.getByLabelText('Категория')).toHaveValue('food')
    await userEvent.click(canvas.getByRole('button', { name: 'Опубликовать в каталог' }))

    await expect(onSubmit).toHaveBeenCalledTimes(1)
    const [submittedId, payload] = onSubmit.mock.calls[0]!
    expect(submittedId).toBe(LINKED_SUBMISSION.id)
    expect(payload).toMatchObject({
      merchant_id: LINKED_SUBMISSION.merchantId,
      offer_type: 'promo_code',
      code: 'ZIMA400',
      category: 'food',
      benefit: { kind: 'fixed', value: '400', currency: 'RUB' },
      is_personal: false,
      is_one_time: false,
    })
  },
})

export const UnlinkedSubmissionAutoSelectsCreatedMerchant = meta.story({
  args: {
    submission: UNLINKED_SUBMISSION,
    onCreateMerchant: async (payload) => ({
      id: '11111111-1111-4111-8111-111111111999',
      name: payload.name,
      siteUrl: payload.site_url,
      category: null,
      categorySlug: payload.category ?? null,
      verificationEnabled: true,
    }),
  },
  play: async ({ canvas, userEvent }) => {
    onSubmit.mockClear()
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())

    await userEvent.click(canvas.getByRole('button', { name: 'Создать «Selectel Cloud»' }))
    await userEvent.type(canvas.getByLabelText('Сайт магазина (HTTP/HTTPS)'), 'https://selectel.ru')
    await userEvent.click(canvas.getByRole('button', { name: 'Создать магазин' }))

    await waitFor(() =>
      expect(canvas.getByLabelText(/Магазин в каталоге/)).toHaveValue('11111111-1111-4111-8111-111111111999'),
    )
  },
})
