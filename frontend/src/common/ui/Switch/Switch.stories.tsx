import { useState } from 'react'
import { expect, fn } from 'storybook/test'

import preview from '#.storybook/preview'

import { Switch } from './Switch.tsx'

const meta = preview.meta({
  title: 'UI/Switch',
  component: Switch,
  args: {
    label: 'Показывать магазин в каталоге',
  },
})

export const Off = meta.story({
  args: { defaultChecked: false },
  play: async ({ canvas }) => {
    await expect(canvas.getByRole('switch', { name: 'Показывать магазин в каталоге' })).toHaveAttribute(
      'aria-checked',
      'false',
    )
  },
})

export const On = meta.story({
  args: { defaultChecked: true },
  play: async ({ canvas }) => {
    await expect(canvas.getByRole('switch', { name: 'Показывать магазин в каталоге' })).toHaveAttribute(
      'aria-checked',
      'true',
    )
  },
})

export const CompactHiddenLabel = meta.story({
  args: { label: 'Автопроверка Самокат', hideLabel: true, defaultChecked: true },
  play: async ({ canvas }) => {
    const sw = canvas.getByRole('switch', { name: 'Автопроверка Самокат' })
    await expect(sw).toHaveAttribute('aria-checked', 'true')
  },
})

export const Pending = meta.story({
  args: { checked: true, pending: true },
  play: async ({ canvas }) => {
    const sw = canvas.getByRole('switch', { name: 'Показывать магазин в каталоге' })
    await expect(sw).toHaveAttribute('aria-busy', 'true')
  },
})

export const Disabled = meta.story({
  args: { defaultChecked: false, disabled: true },
})

const onCheckedChange = fn()

function InteractiveDemo() {
  const [checked, setChecked] = useState(false)
  return (
    <Switch
      label="Проверка промокодов"
      checked={checked}
      onCheckedChange={(next) => {
        onCheckedChange(next)
        setChecked(next)
      }}
    />
  )
}

export const Interactive = meta.story({
  render: () => <InteractiveDemo />,
  play: async ({ canvas, userEvent }) => {
    onCheckedChange.mockClear()
    const sw = canvas.getByRole('switch', { name: 'Проверка промокодов' })
    await userEvent.click(sw)
    await expect(sw).toHaveAttribute('aria-checked', 'true')
    await expect(onCheckedChange).toHaveBeenLastCalledWith(true)
    await userEvent.keyboard(' ')
    await expect(sw).toHaveAttribute('aria-checked', 'false')
    await expect(onCheckedChange).toHaveBeenLastCalledWith(false)
  },
})
