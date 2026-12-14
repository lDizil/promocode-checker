import { useId } from 'react'

import { Button } from '@/common/ui/Button/index.ts'
import { FilterChip } from '@/common/ui/FilterChip/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { SearchField } from '@/common/ui/SearchField/index.ts'

import type { SubmissionStatusFilterValue } from '../hooks/useAdminSubmissionsFilters.ts'
import type { StaffMerchant } from '../model/admin.ts'
import styles from './AdminSubmissionsToolbar.module.css'

export interface AdminSubmissionsToolbarProps {
  search: string
  onSearchChange: (value: string) => void
  status: SubmissionStatusFilterValue
  onStatusChange: (status: SubmissionStatusFilterValue) => void
  personalSuspected?: boolean
  onPersonalSuspectedChange: (next: boolean | undefined) => void
  merchantId?: string
  onMerchantIdChange: (merchantId: string | undefined) => void
  merchants: readonly StaffMerchant[]
  hasFilters: boolean
  onReset: () => void
}

const STATUS_TABS: readonly { value: SubmissionStatusFilterValue; label: string }[] = [
  { value: 'pending', label: 'На модерации' },
  { value: 'published', label: 'Опубликованные' },
  { value: 'rejected', label: 'Отклонённые' },
  { value: 'all', label: 'Все заявки' },
]

const PERSONAL_OPTIONS: readonly { value: boolean | undefined; label: string }[] = [
  { value: undefined, label: 'Любые коды' },
  { value: true, label: 'Подозрение на персональный' },
  { value: false, label: 'Без флага персонального' },
]

export function AdminSubmissionsToolbar({
  search,
  onSearchChange,
  status,
  onStatusChange,
  personalSuspected,
  onPersonalSuspectedChange,
  merchantId,
  onMerchantIdChange,
  merchants,
  hasFilters,
  onReset,
}: AdminSubmissionsToolbarProps) {
  const merchantSelectId = useId()

  return (
    <search className={styles.toolbar} aria-label="Фильтры очереди модерации">
      <div className={styles.topRow}>
        <SearchField
          value={search}
          onChange={onSearchChange}
          placeholder="Код, выгода или название магазина"
          label="Поиск заявок модерации"
          size="md"
          className={styles.search}
        />

        <div className={styles.merchantSelectWrap}>
          <label htmlFor={merchantSelectId} className={`text-caption ${styles.merchantLabel}`}>
            Магазин
          </label>
          <select
            id={merchantSelectId}
            className={styles.merchantSelect}
            value={merchantId ?? ''}
            onChange={(event) => onMerchantIdChange(event.target.value || undefined)}
          >
            <option value="">Все магазины</option>
            {merchants.map((merchant) => (
              <option key={merchant.id} value={merchant.id}>
                {merchant.name}
              </option>
            ))}
          </select>
        </div>

        {hasFilters && (
          <Button type="button" variant="ghost" size="sm" icon={icons.RotateCcw} onClick={onReset}>
            Сбросить
          </Button>
        )}
      </div>

      <div className={styles.filters}>
        <div className={styles.chipGroup} role="group" aria-label="Фильтр по статусу заявки">
          {STATUS_TABS.map((option) => (
            <FilterChip
              key={option.value}
              selected={status === option.value}
              onClick={() => onStatusChange(option.value)}
            >
              {option.label}
            </FilterChip>
          ))}
        </div>

        <div className={styles.chipGroup} role="group" aria-label="Фильтр по флагу персонального кода">
          {PERSONAL_OPTIONS.map((option) => (
            <FilterChip
              key={option.label}
              selected={personalSuspected === option.value}
              onClick={() => onPersonalSuspectedChange(option.value)}
            >
              {option.label}
            </FilterChip>
          ))}
        </div>
      </div>
    </search>
  )
}
