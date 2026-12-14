import { useState } from 'react'
import { expect, fn, waitFor } from 'storybook/test'

import preview from '#.storybook/preview'

import { Button } from '../Button/Button.tsx'
import { AlertDialog } from './AlertDialog.tsx'

const meta = preview.meta({
  title: 'UI/AlertDialog',
  component: AlertDialog,
  args: {
    open: true,
    onOpenChange: fn(),
    title: 'Скрыть промокод DEMO10?',
    description: 'Промокод исчезнет из каталога и поиска. Вернуть его через UI пока нельзя.',
    confirmLabel: 'Скрыть промокод',
    onConfirm: fn(),
  },
})

export const Danger = meta.story()

export const WithError = meta.story({
  args: {
    error: 'Магазин уже находится в архиве — операция недоступна.',
  },
})

export const Pending = meta.story({
  args: {
    pending: true,
  },
})

const onConfirm = fn()

function InteractiveDemo() {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button variant="danger" onClick={() => setOpen(true)}>
        Удалить
      </Button>
      <AlertDialog
        open={open}
        onOpenChange={setOpen}
        title="Подтвердить действие?"
        description="Действие нельзя отменить."
        confirmLabel="Подтвердить"
        onConfirm={() => {
          onConfirm()
          setOpen(false)
        }}
      />
    </>
  )
}

export const Interactive = meta.story({
  render: () => <InteractiveDemo />,
  play: async ({ canvas, userEvent }) => {
    onConfirm.mockClear()
    await userEvent.click(canvas.getByRole('button', { name: 'Удалить' }))
    await waitFor(() => expect(canvas.getByRole('alertdialog', { name: 'Подтвердить действие?' })).toBeVisible())
    await userEvent.click(canvas.getByRole('button', { name: 'Подтвердить' }))
    await expect(onConfirm).toHaveBeenCalledTimes(1)
    await waitFor(() => expect(canvas.queryByRole('alertdialog')).not.toBeInTheDocument())
  },
})
