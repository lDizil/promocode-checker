import { useQuery } from '@tanstack/react-query'

import { isMockApi } from '@/common/api-mode.ts'
import { plural, type PluralForms } from '@/common/plural.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { ThemeToggle, type ThemeValue } from '@/common/ui/ThemeToggle/index.ts'
import { TopbarChip } from '@/common/ui/TopbarChip/index.ts'
import { offerQueries } from '@/modules/offer/index.ts'
import { SearchAutocomplete } from '@/modules/search/index.ts'

import styles from './AppShell.module.css'

const VERIFIED_COUNT_FORMAT = new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 0 })
const FALLBACK_VERIFIED_TODAY = 1240
const MERCHANT_FORMS: PluralForms = { one: 'магазин', few: 'магазина', many: 'магазинов' }

export interface TopbarProps {
  theme: ThemeValue
  onThemeChange: (value: ThemeValue) => void
}

function resolveChipText(stats: { verifiedToday: number; merchantsCount: number } | undefined): string | null {
  if (isMockApi) {
    const verifiedToday = stats?.verifiedToday ?? FALLBACK_VERIFIED_TODAY
    return `${VERIFIED_COUNT_FORMAT.format(verifiedToday)} проверено сегодня`
  }
  if (!stats) return null
  if (stats.verifiedToday > 0) {
    return `${VERIFIED_COUNT_FORMAT.format(stats.verifiedToday)} проверено сегодня`
  }
  if (stats.merchantsCount > 0) {
    return `${VERIFIED_COUNT_FORMAT.format(stats.merchantsCount)} ${plural(stats.merchantsCount, MERCHANT_FORMS)} в каталоге`
  }
  return null
}

export function Topbar({ theme, onThemeChange }: TopbarProps) {
  const { data } = useQuery(offerQueries.recent())
  const chipText = resolveChipText(data?.stats)

  return (
    <div className={styles.topbar}>
      <SearchAutocomplete variant="bare" size="md" className={styles.topbarSearch} />
      <div className={styles.topbarActions}>
        {chipText && <TopbarChip icon={icons.ShieldCheck}>{chipText}</TopbarChip>}
        <ThemeToggle variant="pill" value={theme} onChange={onThemeChange} />
      </div>
    </div>
  )
}
