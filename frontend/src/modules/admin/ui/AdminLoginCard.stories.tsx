import { expect, fn } from 'storybook/test'

import preview from '#.storybook/preview'

import { AdminLoginCard } from './AdminLoginCard.tsx'

const onSubmit = fn()

const meta = preview.meta({
  title: 'Admin/AdminLoginCard',
  component: AdminLoginCard,
  args: {
    onSubmit,
    showDemoHint: true,
  },
})

export const Default = meta.story({
  play: async ({ canvas, userEvent }) => {
    onSubmit.mockClear()
    const input = canvas.getByLabelText('Bearer-токен')
    await expect(input).toHaveAttribute('type', 'password')
    await userEvent.click(canvas.getByRole('button', { name: 'Показать токен' }))
    await expect(input).toHaveAttribute('type', 'text')
    await userEvent.click(canvas.getByRole('button', { name: 'Подставить admin' }))
    await userEvent.click(canvas.getByRole('button', { name: 'Войти в панель' }))
    await expect(onSubmit).toHaveBeenCalledWith('demo-admin-token')
  },
})

export const EditorDemoLogin = meta.story({
  play: async ({ canvas, userEvent }) => {
    onSubmit.mockClear()
    await userEvent.click(canvas.getByRole('button', { name: 'Подставить editor' }))
    await userEvent.click(canvas.getByRole('button', { name: 'Войти в панель' }))
    await expect(onSubmit).toHaveBeenCalledWith('demo-editor-token')
  },
})

export const ForbiddenRole = meta.story({
  args: {
    error: 'Недостаточно прав: для входа в панель требуется роль editor или admin',
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByRole('alert')).toHaveTextContent('роль editor или admin')
  },
})

export const ExpiredSession = meta.story({
  args: {
    sessionReason: 'expired',
  },
  play: async ({ canvas }) => {
    await expect(canvas.getByText(/Предыдущая сессия истекла/)).toBeVisible()
  },
})

export const Submitting = meta.story({
  args: {
    pending: true,
  },
})
