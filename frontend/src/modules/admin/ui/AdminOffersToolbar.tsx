import { useId } from 'react'

import { Button } from '@/common/ui/Button/index.ts'
import { Checkbox } from '@/common/ui/Checkbox/index.ts'
import { FilterChip } from '@/common/ui/FilterChip/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { SearchField } from '@/common/ui/SearchField/index.ts'

import type { AdminOfferKind } from '../api/admin.dto.ts'
import { ADMIN_KNOWN_CATEGORIES, OFFER_KIND_LABELS, type StaffMerchant } from '../model/admin.ts'
import styles from './AdminOffersToolbar.module.css'

export interface AdminOffersToolbarProps {
  search: string
  onSearchChange: (value: string) => void
  kind?: AdminOfferKind
  onKindChange: (kind: AdminOfferKind | undefined) => void
  category?: string
  onCategoryChange: (category: string | undefined) => void
  merchantId?: string
  onMerchantIdChange: (merchantId: string | undefined) => void
  merchants: readonly StaffMerchant[]
  includeEnded: boolean
  onIncludeEndedChange: (next: boolean) => void
  hasFilters: boolean
  onReset: () => void
}

const KIND_OPTIONS: readonly { value: AdminOfferKind | undefined; label: string }[] = [
  { value: undefined, label: 'Все виды' },
  { value: 'code', label: OFFER_KIND_LABELS.code },
  { value: 'sale', label: OFFER_KIND_LABELS.sale },
  { value: 'cashback', label: OFFER_KIND_LABELS.cashback },
  { value: 'free', label: OFFER_KIND_LABELS.free },
]

export function AdminOffersToolbar({
  search,
  onSearchChange,
  kind,
  onKindChange,
  category,
  onCategoryChange,
  merchantId,
  onMerchantIdChange,
  merchants,
  includeEnded,
  onIncludeEndedChange,
  hasFilters,
  onReset,
}: AdminOffersToolbarProps) {
  const categorySelectId = useId()
  const merchantSelectId = useId()

  return (
    <search className={styles.toolbar} aria-label="Фильтры каталога офферов">
      <div className={styles.topRow}>
        <SearchField
          value={search}
          onChange={onSearchChange}
          placeholder="Код, заголовок, описание или магазин"
          label="Поиск офферов в панели каталога"
          size="md"
          className={styles.search}
        />

        <div className={styles.selectWrap}>
          <label htmlFor={categorySelectId} className={`text-caption ${styles.selectLabel}`}>
            Категория
          </label>
          <select
            id={categorySelectId}
            className={styles.selectControl}
            value={category ?? ''}
            onChange={(event) => onCategoryChange(event.target.value || undefined)}
          >
            <option value="">Все категории</option>
            {ADMIN_KNOWN_CATEGORIES.map((cat) => (
              <option key={cat.slug} value={cat.slug}>
                {cat.title} ({cat.slug})
              </option>
            ))}
          </select>
        </div>

        <div className={styles.selectWrap}>
          <label htmlFor={merchantSelectId} className={`text-caption ${styles.selectLabel}`}>
            Магазин
          </label>
          <select
            id={merchantSelectId}
            className={styles.selectControl}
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
        <div className={styles.chipGroup} role="group" aria-label="Фильтр по виду оффера">
          {KIND_OPTIONS.map((option) => (
            <FilterChip key={option.label} selected={kind === option.value} onClick={() => onKindChange(option.value)}>
              {option.label}
            </FilterChip>
          ))}
        </div>

        <Checkbox
          label="Включать завершённые и истёкшие"
          name="offers-include-ended"
          checked={includeEnded}
          onCheckedChange={(checked) => onIncludeEndedChange(checked === true)}
        />
      </div>
    </search>
  )
}
