import { expect, fn, waitFor } from 'storybook/test'

import preview from '#.storybook/preview'

import { adminMerchantFixtures } from '../mocks.ts'
import { toAdminMerchant } from '../model/admin.ts'
import { ArchiveMerchantDialog } from './ArchiveMerchantDialog.tsx'

const SAMOKAT = toAdminMerchant(adminMerchantFixtures()[0]!)
const onConfirm = fn()

const meta = preview.meta({
  title: 'Admin/ArchiveMerchantDialog',
  component: ArchiveMerchantDialog,
  args: {
    merchant: SAMOKAT,
    open: true,
    onOpenChange: fn(),
    onConfirm,
  },
})

export const RequiresExactName = meta.story({
  play: async ({ canvas, userEvent }) => {
    onConfirm.mockClear()
    await waitFor(() => expect(canvas.getByRole('alertdialog')).toBeVisible())
    const confirmButton = canvas.getByRole('button', { name: 'Архивировать навсегда' })
    await expect(confirmButton).toBeDisabled()

    const input = canvas.getByLabelText(/Введите название магазина/)
    await userEvent.type(input, 'Неверное имя')
    await expect(confirmButton).toBeDisabled()

    await userEvent.clear(input)
    await userEvent.type(input, 'Самокат')
    await expect(confirmButton).toBeEnabled()
    await userEvent.click(confirmButton)
    await expect(onConfirm).toHaveBeenCalledWith(SAMOKAT.id)
  },
})
