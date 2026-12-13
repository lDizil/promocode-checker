import { expect, fn, waitFor } from 'storybook/test'

import preview from '#.storybook/preview'

import { adminPromoCodeFixtures } from '../mocks.ts'
import { PromoCodeEditDrawer } from './PromoCodeEditDrawer.tsx'

const PROMO = adminPromoCodeFixtures()[0]!
const onSubmit = fn()

const meta = preview.meta({
  title: 'Admin/PromoCodeEditDrawer',
  component: PromoCodeEditDrawer,
  args: {
    promo: PROMO,
    open: true,
    onOpenChange: fn(),
    onSubmit,
  },
})

export const EditBenefitAndSubmit = meta.story({
  play: async ({ canvas, userEvent }) => {
    onSubmit.mockClear()
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())
    const saveButton = canvas.getByRole('button', { name: 'Сохранить промокод' })
    await expect(saveButton).toBeDisabled()

    await userEvent.click(canvas.getByRole('radio', { name: 'Доставка' }))
    await expect(saveButton).toBeEnabled()
    await userEvent.click(saveButton)
    await expect(onSubmit).toHaveBeenCalledWith(PROMO.id, {
      benefit: { kind: 'free_shipping' },
    })
  },
})
