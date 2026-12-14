import { expect, fn, waitFor } from 'storybook/test'

import preview from '#.storybook/preview'

import { adminSubmissionFixtures } from '../mocks.ts'
import { toAdminSubmission } from '../model/admin.ts'
import { RejectSubmissionDialog } from './RejectSubmissionDialog.tsx'

const PERSONAL_SUBMISSION = toAdminSubmission(adminSubmissionFixtures()[1]!)
const onConfirm = fn()

const meta = preview.meta({
  title: 'Admin/RejectSubmissionDialog',
  component: RejectSubmissionDialog,
  args: {
    submission: PERSONAL_SUBMISSION,
    open: true,
    onOpenChange: fn(),
    onConfirm,
  },
})

export const RequiresReasonAndSubmits = meta.story({
  play: async ({ canvas, userEvent }) => {
    onConfirm.mockClear()
    await waitFor(() => expect(canvas.getByRole('alertdialog')).toBeVisible())

    await userEvent.click(canvas.getByRole('button', { name: 'Отклонить заявку' }))
    await expect(onConfirm).not.toHaveBeenCalled()
    await expect(canvas.getByText('Укажите причину отклонения заявки')).toBeVisible()

    await userEvent.click(canvas.getByRole('button', { name: 'Персональный или одноразовый промокод' }))
    await userEvent.click(canvas.getByRole('button', { name: 'Отклонить заявку' }))

    await expect(onConfirm).toHaveBeenCalledWith(PERSONAL_SUBMISSION.id, {
      reason: 'Персональный или одноразовый промокод',
    })
  },
})

export const AlreadyModeratedConflict409 = meta.story({
  args: {
    error: 'Эта заявка уже была обработана ранее. Закройте окно, чтобы увидеть актуальный статус.',
  },
  play: async ({ canvas }) => {
    await waitFor(() => expect(canvas.getByRole('alertdialog')).toBeVisible())
    await expect(canvas.getByRole('alert')).toHaveTextContent('уже была обработана')
  },
})
