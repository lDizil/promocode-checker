import { useState } from 'react'
import { expect, fn } from 'storybook/test'

import preview from '#.storybook/preview'

import { ADMIN_KNOWN_CATEGORIES } from '../model/admin.ts'
import { AdminCategorySelect, type AdminCategorySelectProps } from './AdminCategorySelect.tsx'

const onChange = fn()

function ControlledCategorySelect(props: AdminCategorySelectProps) {
  const [value, setValue] = useState(props.value)
  return (
    <div style={{ maxInlineSize: 360 }}>
      <AdminCategorySelect
        {...props}
        value={value}
        onChange={(next) => {
          setValue(next)
          props.onChange(next)
        }}
      />
    </div>
  )
}

const meta = preview.meta({
  title: 'Admin/AdminCategorySelect',
  component: ControlledCategorySelect,
  args: {
    name: 'admin-category-demo',
    value: 'food',
    onChange,
  },
})

export const RequiredCatalogCategories = meta.story({
  args: {
    required: true,
    value: 'food',
  },
  play: async ({ canvas, userEvent }) => {
    onChange.mockClear()
    const select = canvas.getByLabelText('Категория')
    await expect(select).toHaveValue('food')

    const options = canvas.getAllByRole('option')
    await expect(options).toHaveLength(ADMIN_KNOWN_CATEGORIES.length)

    await userEvent.selectOptions(select, 'free/cloud')
    await expect(select).toHaveValue('free/cloud')
    await expect(onChange).toHaveBeenCalledWith('free/cloud')
  },
})

export const OptionalAllowEmpty = meta.story({
  args: {
    allowEmpty: true,
    value: 'food',
  },
  play: async ({ canvas, userEvent }) => {
    onChange.mockClear()
    const select = canvas.getByLabelText('Категория')
    await userEvent.selectOptions(select, '')
    await expect(select).toHaveValue('')
    await expect(onChange).toHaveBeenCalledWith('')
  },
})

export const LegacySlugPreserved = meta.story({
  args: {
    required: true,
    value: 'legacy/custom-cat',
    legacySlug: 'legacy/custom-cat',
    helper: 'Нестандартная категория сохранится, пока вы не выберете новую из каталога',
  },
  play: async ({ canvas, userEvent }) => {
    onChange.mockClear()
    const select = canvas.getByLabelText('Категория')
    await expect(select).toHaveValue('legacy/custom-cat')
    await expect(canvas.getByRole('option', { name: 'legacy/custom-cat (текущая)' })).toBeInTheDocument()

    await userEvent.selectOptions(select, 'free/ai')
    await expect(select).toHaveValue('free/ai')
    await expect(onChange).toHaveBeenCalledWith('free/ai')
  },
})

export const WithError = meta.story({
  args: {
    required: true,
    value: '',
    error: 'Выберите категорию из списка каталога',
  },
  play: async ({ canvas }) => {
    const select = canvas.getByLabelText('Категория')
    await expect(select).toHaveAttribute('aria-invalid', 'true')
    await expect(canvas.getByRole('alert')).toHaveTextContent('Выберите категорию из списка каталога')
  },
})
