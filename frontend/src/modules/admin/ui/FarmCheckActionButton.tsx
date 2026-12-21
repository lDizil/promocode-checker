import { useId } from 'react'

import { Button } from '@/common/ui/Button/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'

import type { OfferFarmEligibility } from '../model/farm-check.ts'
import styles from './FarmCheckActionButton.module.css'

export interface FarmCheckActionButtonProps {
  eligibility: OfferFarmEligibility
  onClick: () => void
  align?: 'start' | 'end'
  variant?: 'primary' | 'secondary'
}

export function FarmCheckActionButton({
  eligibility,
  onClick,
  align = 'start',
  variant = 'secondary',
}: FarmCheckActionButtonProps) {
  const hintId = useId()
  const disabled = !eligibility.canStart
  const showReason = disabled && eligibility.reason !== null

  return (
    <div className={[styles.root, align === 'end' && styles.alignEnd].filter(Boolean).join(' ')}>
      <Button
        type="button"
        variant={variant}
        size="sm"
        icon={icons.Zap}
        disabled={disabled}
        focusableWhenDisabled={disabled}
        aria-describedby={showReason ? hintId : undefined}
        onClick={onClick}
      >
        Проверить на ферме
      </Button>
      {showReason && (
        <span id={hintId} className={`text-caption ${styles.hint}`}>
          {eligibility.reason}
        </span>
      )}
    </div>
  )
}
