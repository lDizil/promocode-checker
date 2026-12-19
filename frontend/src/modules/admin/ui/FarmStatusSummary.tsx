import { Button } from '@/common/ui/Button/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { Tag } from '@/common/ui/Tag/index.ts'

import { summarizeFarmCapabilities, type AdminVerificationCapabilities } from '../model/farm-check.ts'
import styles from './FarmStatusSummary.module.css'

export interface FarmStatusSummaryProps {
  capabilities?: AdminVerificationCapabilities | null
  loading?: boolean
  error?: string | null
  onRetry?: () => void
}

export function FarmStatusSummary({ capabilities, loading = false, error, onRetry }: FarmStatusSummaryProps) {
  const summary = summarizeFarmCapabilities({ capabilities, loading, error })

  return (
    <div className={styles.strip} role="status" aria-live="polite">
      <div className={styles.main}>
        <Tag tone={summary.tone}>{summary.badgeLabel}</Tag>
        {summary.detail && <span className={`text-caption ${styles.detail}`}>{summary.detail}</span>}
      </div>
      {error && onRetry && (
        <Button type="button" variant="ghost" size="sm" icon={icons.RotateCcw} onClick={onRetry}>
          Обновить
        </Button>
      )}
    </div>
  )
}
