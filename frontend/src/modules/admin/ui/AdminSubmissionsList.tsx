import { minorToMajor } from '@/common/catalog-v1.ts'
import { Button } from '@/common/ui/Button/index.ts'
import { EmptyState } from '@/common/ui/EmptyState/index.ts'
import { Icon, icons } from '@/common/ui/Icon/index.ts'
import { Tag, type TagTone } from '@/common/ui/Tag/index.ts'

import {
  SUBMISSION_SOURCE_KIND_LABELS,
  SUBMISSION_STATUS_LABELS,
  formatAdminDate,
  formatAdminDateTime,
  type AdminSubmission,
  type StaffMerchant,
} from '../model/admin.ts'
import { getFarmCheckEligibility, type AdminVerificationCapabilities } from '../model/farm-check.ts'
import styles from './AdminSubmissionsList.module.css'
import { FarmCheckActionButton } from './FarmCheckActionButton.tsx'

export interface AdminSubmissionsListProps {
  submissions: readonly AdminSubmission[]
  total: number
  limit: number
  offset: number
  hasMore: boolean
  hasFilters?: boolean
  capabilities?: AdminVerificationCapabilities | null
  capabilitiesLoading?: boolean
  capabilitiesError?: boolean
  merchantsById?: ReadonlyMap<string, StaffMerchant>
  onPublish: (submission: AdminSubmission) => void
  onReject: (submission: AdminSubmission) => void
  onFarmCheck?: (submission: AdminSubmission) => void
  onPageChange: (nextOffset: number) => void
  onResetFilters?: () => void
}

const STATUS_TONE: Record<AdminSubmission['status'], TagTone> = {
  pending: 'warning',
  published: 'success',
  rejected: 'danger',
}

function formatConditions(sub: AdminSubmission): string[] {
  const parts: string[] = []
  if (sub.firstOrderOnly) parts.push('Только 1-й заказ')
  if (sub.appOnly) parts.push('Только приложение')
  if (sub.minOrderMinor !== null) {
    parts.push(`Мин. заказ от ${minorToMajor(sub.minOrderMinor, 'RUB')} ₽`)
  } else if (sub.minOrder !== null) {
    parts.push(`Мин. заказ от ${sub.minOrder} ₽`)
  }
  if (sub.expiresAt) {
    parts.push(`До ${formatAdminDate(sub.expiresAt)}`)
  }
  return parts
}

function shortSourceHost(url: string): string {
  try {
    const parsed = new URL(url)
    return `${parsed.hostname.replace(/^www\./, '')}${parsed.pathname !== '/' ? parsed.pathname : ''}`.slice(0, 42)
  } catch {
    return url.slice(0, 42)
  }
}

export function AdminSubmissionsList({
  submissions,
  total,
  limit,
  offset,
  hasMore,
  hasFilters = false,
  capabilities,
  capabilitiesLoading = false,
  capabilitiesError = false,
  merchantsById,
  onPublish,
  onReject,
  onFarmCheck,
  onPageChange,
  onResetFilters,
}: AdminSubmissionsListProps) {
  if (submissions.length === 0) {
    return (
      <EmptyState
        illustration="empty-cart"
        title={hasFilters ? 'Заявки по выбранным фильтрам не найдены' : 'Очередь модерации пуста'}
        description={
          hasFilters
            ? 'Попробуйте изменить статус, поиск или фильтр по признаку персонального кода.'
            : 'Новые промокоды, отправленные пользователями через форму «Предложить код», появятся здесь.'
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
  const to = offset + submissions.length

  const resolveFarmEligibility = (sub: AdminSubmission) => {
    if (sub.status !== 'published' || sub.promoCodeId === null) return null
    const merchant = sub.merchantId ? merchantsById?.get(sub.merchantId) : undefined
    return getFarmCheckEligibility(
      {
        offerType: 'promo_code',
        code: sub.code,
        verificationEnabled: merchant?.verificationEnabled ?? true,
        merchantSlug: sub.merchantSlug,
        merchantName: sub.merchantName ?? sub.submittedMerchantName,
        merchantSiteUrl: merchant?.siteUrl ?? null,
      },
      capabilities,
      { capabilitiesLoading, capabilitiesError },
    )
  }

  return (
    <div className={styles.container}>
      <div className={styles.tableWrap}>
        <table className={styles.table}>
          <thead>
            <tr>
              <th scope="col">Код и выгода</th>
              <th scope="col">Магазин</th>
              <th scope="col">Условия и проверка</th>
              <th scope="col">Источник</th>
              <th scope="col">Статус</th>
              <th scope="col" className={styles.actionsCol}>
                Модерация
              </th>
            </tr>
          </thead>
          <tbody>
            {submissions.map((sub) => {
              const condParts = formatConditions(sub)
              const farmEligibility = onFarmCheck ? resolveFarmEligibility(sub) : null
              return (
                <tr key={sub.id}>
                  <td>
                    <div className={styles.codeCell}>
                      <span className={`text-code ${styles.codeBadge}`}>{sub.code}</span>
                      <span className={`text-body-sm-strong ${styles.valueText}`}>{sub.value}</span>
                      <span className={`text-caption ${styles.mutedText}`}>
                        Создана {formatAdminDateTime(sub.createdAt)}
                      </span>
                      {sub.isPersonalSuspected && (
                        <div className={`text-caption ${styles.personalAlert}`}>
                          <Icon icon={icons.TriangleAlert} size={16} />
                          <span>
                            <strong>Подозрение на персональный код:</strong>{' '}
                            {sub.personalFlagReason ?? 'сработала эвристика персонального/одноразового кода'}
                          </span>
                        </div>
                      )}
                    </div>
                  </td>

                  <td>
                    <div className={styles.merchantCell}>
                      <span className="text-title">{sub.merchantName ?? sub.submittedMerchantName}</span>
                      <div className={styles.tagRow}>
                        {sub.merchantId ? (
                          <Tag tone="merchant">Привязан</Tag>
                        ) : (
                          <Tag tone="warning">Не привязан к каталогу</Tag>
                        )}
                      </div>
                      {sub.merchantName && sub.merchantName !== sub.submittedMerchantName && (
                        <span className={`text-caption ${styles.mutedText}`}>
                          В заявке: «{sub.submittedMerchantName}»
                        </span>
                      )}
                    </div>
                  </td>

                  <td>
                    <div className={styles.conditionsCell}>
                      <div className={styles.tagRow}>
                        {sub.selfChecked ? (
                          <Tag tone="success">Проверил сам</Tag>
                        ) : (
                          <Tag tone="neutral">Не проверял сам</Tag>
                        )}
                        {sub.isPersonalSuspected && <Tag tone="warning">Флаг personal</Tag>}
                      </div>
                      <p className={`text-body-sm ${styles.mutedText}`}>
                        {condParts.length > 0 ? condParts.join(' · ') : 'Без доп. ограничений'}
                      </p>
                      {sub.categoriesNote && (
                        <p className={`text-caption ${styles.mutedText}`}>Категории: {sub.categoriesNote}</p>
                      )}
                    </div>
                  </td>

                  <td>
                    <div className={styles.sourceCell}>
                      <span className="text-body-sm">{SUBMISSION_SOURCE_KIND_LABELS[sub.sourceKind]}</span>
                      {sub.sourceUrl ? (
                        <a
                          href={sub.sourceUrl}
                          target="_blank"
                          rel="noopener noreferrer"
                          className={`text-caption ${styles.sourceLink}`}
                        >
                          <span>{shortSourceHost(sub.sourceUrl)}</span>
                          <Icon icon={icons.ExternalLink} size={16} />
                        </a>
                      ) : (
                        <span className={`text-caption ${styles.mutedText}`}>Без ссылки</span>
                      )}
                    </div>
                  </td>

                  <td>
                    <div className={styles.conditionsCell}>
                      <div className={styles.tagRow}>
                        <Tag tone={STATUS_TONE[sub.status]}>{SUBMISSION_STATUS_LABELS[sub.status]}</Tag>
                      </div>
                      {sub.moderatedAt && (
                        <span className={`text-caption ${styles.mutedText}`}>
                          {formatAdminDateTime(sub.moderatedAt)}
                        </span>
                      )}
                      {sub.rejectionReason && (
                        <p className={`text-caption ${styles.rejectionNote}`}>Причина: {sub.rejectionReason}</p>
                      )}
                    </div>
                  </td>

                  <td className={styles.actionsCol}>
                    {sub.status === 'pending' ? (
                      <div className={styles.rowActions}>
                        <Button
                          type="button"
                          variant="primary"
                          size="sm"
                          icon={icons.Check}
                          onClick={() => onPublish(sub)}
                        >
                          Опубликовать
                        </Button>
                        <Button
                          type="button"
                          variant="danger-ghost"
                          size="sm"
                          icon={icons.CircleX}
                          onClick={() => onReject(sub)}
                        >
                          Отклонить
                        </Button>
                      </div>
                    ) : onFarmCheck && farmEligibility ? (
                      <FarmCheckActionButton
                        eligibility={farmEligibility}
                        align="end"
                        onClick={() => onFarmCheck(sub)}
                      />
                    ) : (
                      <span className={`text-caption ${styles.mutedText}`}>Обработана</span>
                    )}
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>

      <div className={styles.cards}>
        {submissions.map((sub) => {
          const condParts = formatConditions(sub)
          const farmEligibility = onFarmCheck ? resolveFarmEligibility(sub) : null
          return (
            <article key={sub.id} className={styles.card}>
              <div className={styles.cardHead}>
                <div className={styles.codeCell}>
                  <span className={`text-code ${styles.codeBadge}`}>{sub.code}</span>
                  <span className="text-title">{sub.merchantName ?? sub.submittedMerchantName}</span>
                </div>
                <Tag tone={STATUS_TONE[sub.status]}>{SUBMISSION_STATUS_LABELS[sub.status]}</Tag>
              </div>

              <div className={styles.cardBody}>
                <span className={`text-body-sm-strong ${styles.valueText}`}>{sub.value}</span>

                <div className={styles.tagRow}>
                  {sub.merchantId ? (
                    <Tag tone="merchant">Магазин привязан</Tag>
                  ) : (
                    <Tag tone="warning">Новый магазин</Tag>
                  )}
                  {sub.selfChecked ? <Tag tone="success">Проверил сам</Tag> : <Tag tone="neutral">Не проверял сам</Tag>}
                  {sub.isPersonalSuspected && <Tag tone="warning">Подозрение на персональный</Tag>}
                </div>

                {sub.isPersonalSuspected && (
                  <div className={`text-caption ${styles.personalAlert}`}>
                    <Icon icon={icons.TriangleAlert} size={16} />
                    <span>
                      {sub.personalFlagReason ?? 'Эвристика выявила маркер персонального или одноразового кода'}
                    </span>
                  </div>
                )}

                <p className={`text-body-sm ${styles.mutedText}`}>
                  {condParts.length > 0 ? condParts.join(' · ') : 'Без доп. ограничений'}
                </p>

                {sub.categoriesNote && (
                  <p className={`text-caption ${styles.mutedText}`}>Категории: {sub.categoriesNote}</p>
                )}

                <p className={`text-caption ${styles.mutedText}`}>
                  Источник: {SUBMISSION_SOURCE_KIND_LABELS[sub.sourceKind]} · Создана{' '}
                  {formatAdminDateTime(sub.createdAt)}
                </p>

                {sub.sourceUrl && (
                  <a
                    href={sub.sourceUrl}
                    target="_blank"
                    rel="noopener noreferrer"
                    className={`text-caption ${styles.sourceLink}`}
                  >
                    <span>{shortSourceHost(sub.sourceUrl)}</span>
                    <Icon icon={icons.ExternalLink} size={16} />
                  </a>
                )}

                {sub.rejectionReason && (
                  <p className={`text-caption ${styles.rejectionNote}`}>Причина отклонения: {sub.rejectionReason}</p>
                )}
              </div>

              {sub.status === 'pending' && (
                <div className={styles.cardActions}>
                  <Button type="button" variant="primary" size="sm" icon={icons.Check} onClick={() => onPublish(sub)}>
                    Опубликовать
                  </Button>
                  <Button
                    type="button"
                    variant="danger-ghost"
                    size="sm"
                    icon={icons.CircleX}
                    onClick={() => onReject(sub)}
                  >
                    Отклонить
                  </Button>
                </div>
              )}

              {sub.status === 'published' && onFarmCheck && farmEligibility && (
                <div className={styles.cardActions}>
                  <FarmCheckActionButton eligibility={farmEligibility} onClick={() => onFarmCheck(sub)} />
                </div>
              )}
            </article>
          )
        })}
      </div>

      {(offset > 0 || hasMore) && (
        <nav className={styles.pagination} aria-label="Постраничная навигация по заявкам">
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
