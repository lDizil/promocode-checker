import { Button } from '@/common/ui/Button/index.ts'
import { FilterChip } from '@/common/ui/FilterChip/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { SearchField } from '@/common/ui/SearchField/index.ts'

import type { AdminMerchantVisibility } from '../api/admin.dto.ts'
import styles from './AdminMerchantsToolbar.module.css'

export interface AdminMerchantsToolbarProps {
  search: string
  onSearchChange: (value: string) => void
  status?: AdminMerchantVisibility
  onStatusChange: (status: AdminMerchantVisibility | undefined) => void
  verificationEnabled?: boolean
  onVerificationChange: (enabled: boolean | undefined) => void
  onReset: () => void
}

const STATUS_OPTIONS: readonly { value: AdminMerchantVisibility | undefined; label: string }[] = [
  { value: undefined, label: 'Все статусы' },
  { value: 'visible', label: 'Видимые' },
  { value: 'hidden', label: 'Скрытые' },
  { value: 'archived', label: 'В архиве' },
]

const VERIFICATION_OPTIONS: readonly { value: boolean | undefined; label: string }[] = [
  { value: undefined, label: 'Любая проверка' },
  { value: true, label: 'Проверка вкл' },
  { value: false, label: 'Проверка выкл' },
]

export function AdminMerchantsToolbar({
  search,
  onSearchChange,
  status,
  onStatusChange,
  verificationEnabled,
  onVerificationChange,
  onReset,
}: AdminMerchantsToolbarProps) {
  const hasFilters = search.trim() !== '' || status !== undefined || verificationEnabled !== undefined

  return (
    <div className={styles.toolbar}>
      <div className={styles.searchRow}>
        <SearchField
          value={search}
          onChange={onSearchChange}
          placeholder="Название или домен магазина"
          label="Поиск магазинов в админке"
          size="md"
          className={styles.search}
        />
        {hasFilters && (
          <Button type="button" variant="ghost" size="sm" icon={icons.RotateCcw} onClick={onReset}>
            Сбросить
          </Button>
        )}
      </div>

      <div className={styles.filters}>
        <div className={styles.chipGroup} role="group" aria-label="Фильтр по видимости">
          {STATUS_OPTIONS.map((option) => (
            <FilterChip
              key={option.label}
              selected={status === option.value}
              onClick={() => onStatusChange(option.value)}
            >
              {option.label}
            </FilterChip>
          ))}
        </div>

        <div className={styles.chipGroup} role="group" aria-label="Фильтр по проверке промокодов">
          {VERIFICATION_OPTIONS.map((option) => (
            <FilterChip
              key={option.label}
              selected={verificationEnabled === option.value}
              onClick={() => onVerificationChange(option.value)}
            >
              {option.label}
            </FilterChip>
          ))}
        </div>
      </div>
    </div>
  )
}
