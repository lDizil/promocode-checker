import { expect, fn } from 'storybook/test'

import preview from '#.storybook/preview'

import { adminMerchantFixtures } from '../mocks.ts'
import { toAdminMerchant } from '../model/admin.ts'
import { MerchantEditForm } from './MerchantEditForm.tsx'

const FIXTURES = adminMerchantFixtures().map(toAdminMerchant)
const SAMOKAT = FIXTURES[0]!
const ARCHIVED = FIXTURES[4]!
const onSubmit = fn()

const meta = preview.meta({
  title: 'Admin/MerchantEditForm',
  component: MerchantEditForm,
  args: {
    merchant: SAMOKAT,
    onSubmit,
  },
})

export const Editable = meta.story({
  play: async ({ canvas, userEvent }) => {
    onSubmit.mockClear()
    const saveButton = canvas.getByRole('button', { name: 'Сохранить изменения' })
    await expect(saveButton).toBeDisabled()

    const nameField = canvas.getByLabelText('Название магазина')
    await userEvent.clear(nameField)
    await userEvent.type(nameField, 'Самокат Экспресс')
    await expect(saveButton).toBeEnabled()
    await userEvent.click(saveButton)
    await expect(onSubmit).toHaveBeenCalledWith({ name: 'Самокат Экспресс' })
  },
})

export const ArchivedReadOnly = meta.story({
  args: {
    merchant: ARCHIVED,
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText(/Магазин переведён в архив/)).toBeVisible()
    await expect(canvas.getByLabelText('Название магазина')).toBeDisabled()
    await expect(canvas.queryByRole('button', { name: 'Сохранить изменения' })).not.toBeInTheDocument()
  },
})
