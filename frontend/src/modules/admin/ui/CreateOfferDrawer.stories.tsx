import { expect, fn, waitFor } from 'storybook/test'

import preview from '#.storybook/preview'

import { adminMerchantFixtures, MOCK_ADMIN_MERCHANT_IDS } from '../mocks.ts'
import type { StaffMerchant } from '../model/admin.ts'
import { CreateOfferDrawer } from './CreateOfferDrawer.tsx'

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
  title: 'Admin/CreateOfferDrawer',
  component: CreateOfferDrawer,
  args: {
    open: true,
    onOpenChange: fn(),
    merchants: STAFF_MERCHANTS,
    defaultMerchantId: MOCK_ADMIN_MERCHANT_IDS.samokat,
    onSubmit,
  },
})

export const CreateFreeCreditOfferWithErid = meta.story({
  play: async ({ canvas, userEvent }) => {
    onSubmit.mockClear()
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())

    const categorySelect = canvas.getByLabelText('Категория')
    await expect(categorySelect).toHaveValue('food')

    await userEvent.click(canvas.getByRole('button', { name: 'Грант / бонусный счёт' }))
    await expect(categorySelect).toHaveValue('free')
    await userEvent.selectOptions(categorySelect, 'free/cloud')
    await expect(categorySelect).toHaveValue('free/cloud')

    await userEvent.click(canvas.getByRole('button', { name: 'Грант / счёт' }))
    await userEvent.type(canvas.getByLabelText('Числовое значение'), '5000')
    await userEvent.type(canvas.getByLabelText('Длительность выгоды (дней)'), '60')
    await userEvent.click(canvas.getByRole('button', { name: 'Переслал пользователь' }))

    await userEvent.type(canvas.getByLabelText('Рекламодатель'), 'ООО «Умный ритейл»')
    await userEvent.type(canvas.getByLabelText('ИНН (10 или 12 цифр)'), '7811657720')
    await userEvent.type(canvas.getByLabelText('Токен erid'), '2VtzqvX9Free5000')

    await userEvent.click(canvas.getByRole('button', { name: 'Создать оффер' }))

    await expect(onSubmit).toHaveBeenCalledTimes(1)
    const [payload] = onSubmit.mock.calls[0]!
    expect(payload).toMatchObject({
      merchant_id: MOCK_ADMIN_MERCHANT_IDS.samokat,
      offer_type: 'free_credit',
      category: 'free/cloud',
      benefit: { kind: 'credit', value: '5000', currency: 'RUB', duration_days: 60 },
      source_kind: 'user_forward',
      publication_status: 'published',
      ad_marking: {
        advertiser: 'ООО «Умный ритейл»',
        inn: '7811657720',
        erid: '2VtzqvX9Free5000',
      },
    })
  },
})
