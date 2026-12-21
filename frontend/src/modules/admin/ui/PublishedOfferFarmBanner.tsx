import { IconButton } from '@/common/ui/Button/index.ts'
import { icons } from '@/common/ui/Icon/index.ts'
import { Tag } from '@/common/ui/Tag/index.ts'

import type { AdminOffer } from '../model/admin.ts'
import { getFarmCheckEligibility, type AdminVerificationCapabilities } from '../model/farm-check.ts'
import { FarmCheckActionButton } from './FarmCheckActionButton.tsx'
import { scoreTone } from './offer-badges.ts'
import styles from './PublishedOfferFarmBanner.module.css'

export interface PublishedOfferFarmBannerProps {
  offer: AdminOffer
  capabilities?: AdminVerificationCapabilities | null
  capabilitiesLoading?: boolean
  capabilitiesError?: boolean
  onFarmCheck: (offer: AdminOffer) => void
  onDismiss: () => void
}

export function PublishedOfferFarmBanner({
  offer,
  capabilities,
  capabilitiesLoading = false,
  capabilitiesError = false,
  onFarmCheck,
  onDismiss,
}: PublishedOfferFarmBannerProps) {
  const eligibility = getFarmCheckEligibility(
    {
      offerType: offer.type,
      code: offer.code,
      verificationEnabled: offer.verificationEnabled,
      verificationMessage: offer.verificationMessage,
      merchantSlug: offer.merchantSlug,
      merchantName: offer.merchantName,
      merchantSiteUrl: offer.merchantSiteUrl,
    },
    capabilities,
    { capabilitiesLoading, capabilitiesError },
  )

  return (
    <div className={styles.banner} role="status" aria-live="polite">
      <div className={styles.info}>
        <div className={styles.titleRow}>
          <Tag tone="success">Опубликован</Tag>
          <span className={`text-body-sm-strong ${styles.offerLabel}`}>
            {offer.code ?? offer.title} · {offer.merchantName}
          </span>
          {offer.verification.score !== null && (
            <Tag tone={scoreTone(offer.verification.score)}>Score {offer.verification.score}%</Tag>
          )}
        </div>
        <p className={`text-caption ${styles.subtitle}`}>
          Оффер добавлен в каталог. Можно сразу запустить проверку промокода на Checker Farm.
        </p>
      </div>
      <div className={styles.actions}>
        <FarmCheckActionButton eligibility={eligibility} variant="primary" onClick={() => onFarmCheck(offer)} />
        <IconButton
          type="button"
          icon={icons.X}
          label="Скрыть уведомление о публикации"
          variant="secondary"
          size="sm"
          onClick={onDismiss}
        />
      </div>
    </div>
  )
}
