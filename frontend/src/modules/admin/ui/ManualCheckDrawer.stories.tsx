import { expect, fn, waitFor } from 'storybook/test'

import preview from '#.storybook/preview'

import { ManualCheckDrawer } from './ManualCheckDrawer.tsx'

const onSubmit = fn()

const TARGET = {
  id: '22222222-2222-4222-8222-222222222201',
  label: 'SAMOKAT300',
  merchantName: 'Самокат',
  customerType: 'new' as const,
  platform: 'app' as const,
}

const meta = preview.meta({
  title: 'Admin/ManualCheckDrawer',
  component: ManualCheckDrawer,
  args: {
    target: TARGET,
    open: true,
    onOpenChange: fn(),
    onSubmit,
  },
})

export const RecordRejectedManualCheck = meta.story({
  play: async ({ canvas, userEvent }) => {
    onSubmit.mockClear()
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())

    await userEvent.click(canvas.getByRole('radio', { name: 'Не сработал' }))
    await userEvent.type(canvas.getByLabelText(/Код причины отказа/), 'min_order')
    await userEvent.type(canvas.getByLabelText(/Комментарий модератора/), 'Корзина была на 1200 ₽ вместо 1500 ₽')

    await userEvent.click(canvas.getByRole('button', { name: 'Сохранить проверку' }))

    await expect(onSubmit).toHaveBeenCalledWith(TARGET.id, {
      status: 'rejected',
      customer_type: 'new',
      platform: 'app',
      reason_code: 'min_order',
      note: 'Корзина была на 1200 ₽ вместо 1500 ₽',
    })
  },
})
