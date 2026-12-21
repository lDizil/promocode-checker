import { Button } from '@/common/ui/Button/index.ts'
import { EmptyState } from '@/common/ui/EmptyState/index.ts'
import { Icon, icons } from '@/common/ui/Icon/index.ts'
import { Tag, type TagTone } from '@/common/ui/Tag/index.ts'

import {
  CHECK_STATUS_LABELS,
  OFFER_LIFECYCLE_LABELS,
  OFFER_SOURCE_KIND_LABELS,
  OFFER_TYPE_LABELS,
  VERIFICATION_METHOD_LABELS,
  formatAdminDateTime,
  formatAdminOfferValue,
  type AdminOffer,
} from '../model/admin.ts'
import { getFarmCheckEligibility, type AdminVerificationCapabilities } from '../model/farm-check.ts'
import styles from './AdminOffersList.module.css'
import { FarmCheckActionButton } from './FarmCheckActionButton.tsx'
import { checkStatusTone, scoreTone } from './offer-badges.ts'

export interface AdminOffersListProps {
  offers: readonly AdminOffer[]
  total: number
  limit: number
  offset: number
  hasMore: boolean
  hasFilters?: boolean
  capabilities?: AdminVerificationCapabilities | null
  capabilitiesLoading?: boolean
  capabilitiesError?: boolean
  onManualCheck: (offer: AdminOffer) => void
  onFarmCheck?: (offer: AdminOffer) => void
  onPageChange: (nextOffset: number) => void
  onResetFilters?: () => void
}

function lifecycleTone(lifecycle: AdminOffer['lifecycle']): TagTone {
  if (lifecycle === 'active') return 'success'
  if (lifecycle === 'changed') return 'warning'
  return 'neutral'
}

export function AdminOffersList({
  offers,
  total,
  limit,
  offset,
  hasMore,
  hasFilters = false,
  capabilities,
  capabilitiesLoading = false,
  capabilitiesError = false,
  onManualCheck,
  onFarmCheck,
  onPageChange,
  onResetFilters,
}: AdminOffersListProps) {
  if (offers.length === 0) {
    return (
      <EmptyState
        illustration="empty-cart"
        title={hasFilters ? 'Офферы по выбранным фильтрам не найдены' : 'В каталоге пока нет опубликованных офферов'}
        description={
          hasFilters
            ? 'Попробуйте сбросить фильтры категории, вида или включить показ завершённых офферов.'
            : 'Создайте первый промокод, акцию или бесплатную программу с помощью кнопки «Добавить оффер».'
        }
        actions={
          hasFilters && onResetFilters ? (
            <Button variant="secondary" onClick={onResetFilters}>
              Сбросить фильтры
            </Button>
          ) : undefined
        }
      />
    )
  }

  const from = offset + 1
  const to = offset + offers.length

  const resolveFarmEligibility = (offer: AdminOffer) =>
    getFarmCheckEligibility(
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
    <div className={styles.container}>
      <div className={styles.tableWrap}>
        <table className={styles.table}>
          <thead>
            <tr>
              <th scope="col">Оффер и код</th>
              <th scope="col">Магазин / категория</th>
              <th scope="col">Рейтинг и статистика (7 дн.)</th>
              <th scope="col">Проверка</th>
              <th scope="col">Источник и маркировка</th>
              <th scope="col" className={styles.actionsCol}>
                Действия
              </th>
            </tr>
          </thead>
          <tbody>
            {offers.map((offer) => {
              const farmEligibility = onFarmCheck ? resolveFarmEligibility(offer) : null
              return (
                <tr key={offer.id}>
                  <td>
                    <div className={styles.cellStack}>
                      <div className={styles.tagRow}>
                        <Tag tone="partner">{OFFER_TYPE_LABELS[offer.type]}</Tag>
                        <Tag tone={lifecycleTone(offer.lifecycle)}>{OFFER_LIFECYCLE_LABELS[offer.lifecycle]}</Tag>
                      </div>
                      {offer.code ? (
                        <span className={`text-code ${styles.codeBadge}`}>{offer.code}</span>
                      ) : (
                        <span className={`text-caption ${styles.mutedText}`}>Без промокода</span>
                      )}
                      <span className={`text-body-sm-strong ${styles.offerTitle}`}>{offer.title}</span>
                      <span className={`text-caption ${styles.mutedText}`}>
                        Выгода: {formatAdminOfferValue(offer.value)}
                      </span>
                    </div>
                  </td>

                  <td>
                    <div className={styles.cellStack}>
                      <span className="text-title">{offer.merchantName}</span>
                      <span className={`text-caption ${styles.mutedText}`}>
                        {offer.category} ({offer.categorySlug})
                      </span>
                    </div>
                  </td>

                  <td>
                    <div className={styles.cellStack}>
                      <div className={styles.tagRow}>
                        <Tag tone={scoreTone(offer.verification.score)}>
                          {offer.verification.score !== null ? `Score ${offer.verification.score}%` : 'Нет score'}
                        </Tag>
                      </div>
                      <span className={`text-caption ${styles.mutedText} ${styles.statsNums}`}>
                        7 дн.: +{offer.verification.success7d} сраб. / −{offer.verification.fail7d} сбоев
                      </span>
                    </div>
                  </td>

                  <td>
                    <div className={styles.cellStack}>
                      <div className={styles.tagRow}>
                        {offer.verification.checkStatus ? (
                          <Tag tone={checkStatusTone(offer.verification.checkStatus)}>
                            {CHECK_STATUS_LABELS[offer.verification.checkStatus]}
                          </Tag>
                        ) : (
                          <Tag tone="neutral">Не проверялся</Tag>
                        )}
                        {!offer.verificationEnabled && <Tag tone="warning">Проверка выкл</Tag>}
                      </div>
                      <span className={`text-caption ${styles.mutedText}`}>
                        {offer.verification.method
                          ? VERIFICATION_METHOD_LABELS[offer.verification.method]
                          : 'Метод не задан'}
                        {offer.verification.lastCheckedAt
                          ? ` · ${formatAdminDateTime(offer.verification.lastCheckedAt)}`
                          : ''}
                      </span>
                    </div>
                  </td>

                  <td>
                    <div className={styles.cellStack}>
                      {offer.source ? (
                        <>
                          <span className="text-body-sm">{OFFER_SOURCE_KIND_LABELS[offer.source.kind]}</span>
                          {offer.source.name && (
                            <span className={`text-caption ${styles.mutedText}`}>{offer.source.name}</span>
                          )}
                          {offer.source.url && (
                            <a
                              href={offer.source.url}
                              target="_blank"
                              rel="noopener noreferrer"
                              className={`text-caption ${styles.sourceLink}`}
                            >
                              <span>Источник</span>
                              <Icon icon={icons.ExternalLink} size={16} />
                            </a>
                          )}
                        </>
                      ) : (
                        <span className={`text-caption ${styles.mutedText}`}>Источник не указан</span>
                      )}

                      {offer.adMarking && (
                        <div className={styles.tagRow}>
                          <Tag tone="neutral">Реклама · erid: {offer.adMarking.erid}</Tag>
                        </div>
                      )}
                    </div>
                  </td>

                  <td className={styles.actionsCol}>
                    <div className={styles.actionStack}>
                      {onFarmCheck && farmEligibility && (
                        <FarmCheckActionButton
                          eligibility={farmEligibility}
                          align="end"
                          onClick={() => onFarmCheck(offer)}
                        />
                      )}
                      <Button
                        type="button"
                        variant="secondary"
                        size="sm"
                        icon={icons.ShieldCheck}
                        onClick={() => onManualCheck(offer)}
                      >
                        Ручная проверка
                      </Button>
                    </div>
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>

      <div className={styles.cards}>
        {offers.map((offer) => {
          const farmEligibility = onFarmCheck ? resolveFarmEligibility(offer) : null
          return (
            <article key={offer.id} className={styles.card}>
              <div className={styles.cardHead}>
                <div className={styles.cellStack}>
                  <div className={styles.tagRow}>
                    <Tag tone="partner">{OFFER_TYPE_LABELS[offer.type]}</Tag>
                    <Tag tone={lifecycleTone(offer.lifecycle)}>{OFFER_LIFECYCLE_LABELS[offer.lifecycle]}</Tag>
                  </div>
                  {offer.code && <span className={`text-code ${styles.codeBadge}`}>{offer.code}</span>}
                  <span className="text-title">{offer.merchantName}</span>
                </div>
                <Tag tone={scoreTone(offer.verification.score)}>
                  {offer.verification.score !== null ? `Score ${offer.verification.score}%` : 'Нет score'}
                </Tag>
              </div>

              <div className={styles.cardBody}>
                <span className={`text-body-sm-strong ${styles.offerTitle}`}>{offer.title}</span>
                <span className={`text-caption ${styles.mutedText}`}>
                  Выгода: {formatAdminOfferValue(offer.value)} · {offer.category} ({offer.categorySlug})
                </span>

                <div className={styles.tagRow}>
                  {offer.verification.checkStatus ? (
                    <Tag tone={checkStatusTone(offer.verification.checkStatus)}>
                      {CHECK_STATUS_LABELS[offer.verification.checkStatus]}
                    </Tag>
                  ) : (
                    <Tag tone="neutral">Не проверялся</Tag>
                  )}
                  {!offer.verificationEnabled && <Tag tone="warning">Проверка выкл</Tag>}
                  {offer.adMarking && <Tag tone="neutral">erid: {offer.adMarking.erid}</Tag>}
                </div>

                <p className={`text-caption ${styles.mutedText} ${styles.statsNums}`}>
                  7 дн.: +{offer.verification.success7d} / −{offer.verification.fail7d}
                  {offer.verification.method ? ` · ${VERIFICATION_METHOD_LABELS[offer.verification.method]}` : ''}
                  {offer.verification.lastCheckedAt
                    ? ` · ${formatAdminDateTime(offer.verification.lastCheckedAt)}`
                    : ''}
                </p>

                <p className={`text-caption ${styles.mutedText}`}>
                  Источник:{' '}
                  {offer.source
                    ? `${OFFER_SOURCE_KIND_LABELS[offer.source.kind]}${offer.source.name ? ` (${offer.source.name})` : ''}`
                    : 'не указан'}
                </p>
              </div>

              <div className={styles.cardActions}>
                {onFarmCheck && farmEligibility && (
                  <FarmCheckActionButton eligibility={farmEligibility} onClick={() => onFarmCheck(offer)} />
                )}
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  icon={icons.ShieldCheck}
                  onClick={() => onManualCheck(offer)}
                >
                  Ручная проверка
                </Button>
              </div>
            </article>
          )
        })}
      </div>

      {(offset > 0 || hasMore) && (
        <nav className={styles.pagination} aria-label="Постраничная навигация по офферам">
          <span className={`text-caption ${styles.pageRange}`}>
            Показаны {from}–{to} из {total}
          </span>
          <div className={styles.pageButtons}>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              icon={icons.ChevronLeft}
              disabled={offset <= 0}
              onClick={() => onPageChange(Math.max(0, offset - limit))}
            >
              Назад
            </Button>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              disabled={!hasMore}
              onClick={() => onPageChange(offset + limit)}
            >
              Вперёд
            </Button>
          </div>
        </nav>
      )}
    </div>
  )
}
