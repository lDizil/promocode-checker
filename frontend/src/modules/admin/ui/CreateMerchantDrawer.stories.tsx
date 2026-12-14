import { expect, fn, waitFor } from 'storybook/test'

import preview from '#.storybook/preview'

import { CreateMerchantDrawer } from './CreateMerchantDrawer.tsx'

const onSubmit = fn()

const meta = preview.meta({
  title: 'Admin/CreateMerchantDrawer',
  component: CreateMerchantDrawer,
  args: {
    open: true,
    onOpenChange: fn(),
    onSubmit,
    prefillName: 'Selectel Cloud',
  },
})

export const CreateMerchantWithFaq = meta.story({
  play: async ({ canvas, userEvent }) => {
    onSubmit.mockClear()
    await waitFor(() => expect(canvas.getByRole('dialog')).toBeVisible())

    const nameInput = canvas.getByLabelText('Название магазина')
    await expect(nameInput).toHaveValue('Selectel Cloud')

    await userEvent.type(canvas.getByLabelText('Сайт магазина (HTTP/HTTPS)'), 'https://selectel.ru')
    await userEvent.click(canvas.getByRole('button', { name: 'Облака и VPS' }))

    await userEvent.click(canvas.getByRole('button', { name: 'Добавить вопрос FAQ' }))
    await userEvent.type(canvas.getByLabelText('Вопрос'), 'Как активировать грант?')
    await userEvent.type(canvas.getByLabelText('Ответ'), 'Введите промокод в разделе биллинга.')

    await userEvent.click(canvas.getByRole('button', { name: 'Создать магазин' }))

    await expect(onSubmit).toHaveBeenCalledWith({
      name: 'Selectel Cloud',
      site_url: 'https://selectel.ru',
      category: 'free/cloud',
      featured: false,
      faq: [{ question: 'Как активировать грант?', answer: 'Введите промокод в разделе биллинга.' }],
      visible: true,
      verification_enabled: true,
    })
  },
})
