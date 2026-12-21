import { useId } from 'react'

import { Icon, icons } from '@/common/ui/Icon/index.ts'

import { getAdminCategoryOptions, isKnownAdminCategorySlug } from '../model/admin.ts'
import styles from './AdminCategorySelect.module.css'

export interface AdminCategorySelectProps {
  label?: string
  name: string
  value: string
  onChange: (slug: string) => void
  /** Нестандартный slug существующей записи для сохранения без свободного ввода. */
  legacySlug?: string | null
  allowEmpty?: boolean
  emptyLabel?: string
  required?: boolean
  disabled?: boolean
  helper?: string
  error?: string
  className?: string
}

export function AdminCategorySelect({
  label = 'Категория',
  name,
  value,
  onChange,
  legacySlug,
  allowEmpty = false,
  emptyLabel = 'Без категории',
  required = false,
  disabled = false,
  helper,
  error,
  className,
}: AdminCategorySelectProps) {
  const selectId = useId()
  const helperId = useId()
  const errorId = useId()

  const normalizedValue = value.trim()
  const normalizedLegacy = legacySlug?.trim() ?? ''
  const legacyCandidate =
    normalizedLegacy !== '' && !isKnownAdminCategorySlug(normalizedLegacy)
      ? normalizedLegacy
      : normalizedValue !== '' && !isKnownAdminCategorySlug(normalizedValue)
        ? normalizedValue
        : null

  const options = getAdminCategoryOptions(legacyCandidate)
  const legacyOptions = options.filter((option) => option.group === 'legacy')
  const mainOptions = options.filter((option) => option.group === 'main')
  const freeOptions = options.filter((option) => option.group === 'free')

  const invalid = error !== undefined && error !== ''
  const describedBy = invalid ? errorId : helper ? helperId : undefined

  return (
    <div className={[styles.field, className].filter(Boolean).join(' ')}>
      <label htmlFor={selectId} className={`text-body-sm-strong ${styles.label}`}>
        {label}
      </label>

      <div className={styles.selectWrap}>
        <select
          id={selectId}
          name={name}
          className={`text-body ${styles.select}`}
          value={normalizedValue}
          required={required}
          disabled={disabled}
          aria-invalid={invalid ? 'true' : undefined}
          aria-describedby={describedBy}
          onChange={(event) => onChange(event.target.value)}
        >
          {allowEmpty ? (
            <option value="">{emptyLabel}</option>
          ) : (
            normalizedValue === '' && <option value="">— Выберите категорию —</option>
          )}

          {legacyOptions.length > 0 && (
            <optgroup label="Текущая категория">
              {legacyOptions.map((option) => (
                <option key={option.slug} value={option.slug}>
                  {option.title}
                </option>
              ))}
            </optgroup>
          )}

          <optgroup label="Основные категории">
            {mainOptions.map((option) => (
              <option key={option.slug} value={option.slug}>
                {option.title}
              </option>
            ))}
          </optgroup>

          <optgroup label="Бесплатные программы">
            {freeOptions.map((option) => (
              <option key={option.slug} value={option.slug}>
                {option.title}
              </option>
            ))}
          </optgroup>
        </select>

        <span className={styles.chevron} aria-hidden="true">
          <Icon icon={icons.ChevronDown} size={16} />
        </span>
      </div>

      {invalid ? (
        <p id={errorId} className={`text-caption ${styles.error}`} role="alert">
          {error}
        </p>
      ) : (
        helper && (
          <p id={helperId} className={`text-caption ${styles.helper}`}>
            {helper}
          </p>
        )
      )}
    </div>
  )
}
