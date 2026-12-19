import { Link } from '@tanstack/react-router'

import { Button } from '@/common/ui/Button/index.ts'
import { GotchaNote } from '@/common/ui/GotchaNote/index.ts'
import { Icon, icons } from '@/common/ui/Icon/index.ts'
import { Tag, type TagTone } from '@/common/ui/Tag/index.ts'

import {
  PUBLIC_CHECK_CUSTOMER_TYPE_LABELS,
  PUBLIC_CHECK_PLATFORM_LABELS,
  PUBLIC_CHECK_STATUS_LABELS,
  buildSubmitPrefillParams,
  formatPublicCheckDateTime,
  formatPublicCheckDiscount,
  formatPublicCheckInconclusiveReason,
  formatPublicCheckRejectReason,
  resolveCatalogOfferParams,
  type PublicCheck,
  type PublicCheckErrorInfo,
} from '../model/check.ts'
import styles from './PublicCheckResultCard.module.css'

export interface PublicCheckResultCardProps {
  check: PublicCheck
  merchantSlug?: string | null
  pollError?: PublicCheckErrorInfo | null
  onRetryPoll?: () => void
  onReset: () => void
}

function statusTagTone(status: PublicCheck['status']): TagTone {
  switch (status) {
    case 'queued':
    case 'running':
      return 'partner'
    case 'applied':
      return 'success'
    case 'rejected':
      return 'danger'
    case 'inconclusive':
      return 'neutral'
  }
}

export function PublicCheckResultCard({
  check,
  merchantSlug = null,
  pollError = null,
  onRetryPoll,
  onReset,
}: PublicCheckResultCardProps) {
  const discountLabel = formatPublicCheckDiscount(check.discount)
  const catalogOfferParams = resolveCatalogOfferParams(check, merchantSlug)
  const submitPrefill = buildSubmitPrefillParams(check)

  return (
    <section
      className={styles.card}
      data-status={check.status}
      aria-live="polite"
      aria-label="Результат проверки промокода"
    >
      <div className={styles.header}>
        <div className={styles.identity}>
          <span className={`text-body-sm ${styles.merchantName}`}>{check.merchantName}</span>
          <span className={`text-code ${styles.code}`}>{check.code}</span>
        </div>
        <div className={styles.badges}>
          <Tag tone={statusTagTone(check.status)}>{PUBLIC_CHECK_STATUS_LABELS[check.status]}</Tag>
          {check.cached && <Tag tone="neutral">Из кеша</Tag>}
          {!check.cached && check.coalesced && <Tag tone="neutral">Общая проверка</Tag>}
        </div>
      </div>

      {check.status === 'queued' && (
        <div className={styles.body}>
          <div className={styles.headingRow}>
            <Icon icon={icons.Clock} size={20} className={styles.mutedIcon} />
            <h2 className={`text-title ${styles.heading}`}>В очереди фермы…</h2>
          </div>
          <div className={styles.progressTrack} aria-hidden="true">
            <div className={styles.progressBar} />
          </div>
          <p className={`text-body-sm ${styles.mutedText}`}>
            Ждём свободную тестовую сессию магазина. Статус обновляется автоматически каждые пару секунд.
          </p>
          {check.coalesced && (
            <p className={`text-caption ${styles.hintText}`}>
              Подключили вас к уже активной проверке этого промокода с такими же параметрами.
            </p>
          )}
        </div>
      )}

      {check.status === 'running' && (
        <div className={styles.body}>
          <div className={styles.headingRow}>
            <span className={styles.spinner} aria-hidden="true">
              <Icon icon={icons.LoaderCircle} size={20} />
            </span>
            <h2 className={`text-title ${styles.heading}`}>Проверяем код в корзине магазина…</h2>
          </div>
          <div className={styles.progressTrack} aria-hidden="true">
            <div className={styles.progressBar} />
          </div>
          <p className={`text-body-sm ${styles.mutedText}`}>
            Собираем тестовую корзину и применяем промокод без оплаты и привязки карт. После проверки корзина будет
            очищена.
          </p>
          {check.coalesced && (
            <p className={`text-caption ${styles.hintText}`}>Подключили вас к уже идущей проверке этого промокода.</p>
          )}
        </div>
      )}

      {check.status === 'applied' && (
        <div className={styles.body}>
          <div className={styles.headingRow}>
            <Icon icon={icons.Check} size={20} className={styles.successIcon} />
            <p className={`text-value ${styles.discountValue}`}>{discountLabel ?? 'Промокод применился в корзине'}</p>
          </div>
          {check.conditionsNote && <p className={`text-body-sm ${styles.primaryText}`}>{check.conditionsNote}</p>}
          {check.cached && (
            <p className={`text-caption ${styles.hintText}`}>
              Показан свежий результат недавней проверки этого промокода с теми же условиями.
            </p>
          )}
          {!check.cached && check.coalesced && (
            <p className={`text-caption ${styles.hintText}`}>
              Результат получен из параллельной проверки этого промокода.
            </p>
          )}

          {catalogOfferParams ? (
            <div className={styles.catalogBox}>
              <div className={styles.catalogText}>
                <p className="text-body-sm-strong">Код уже есть в каталоге</p>
                <p className={`text-caption ${styles.mutedText}`}>
                  Откройте карточку, чтобы посмотреть историю проверок, условия и отзывы пользователей.
                </p>
              </div>
              <Button
                variant="primary"
                size="sm"
                icon={icons.ExternalLink}
                render={
                  <Link
                    to="/m/$slug/o/$offerId"
                    params={{ slug: catalogOfferParams.slug, offerId: catalogOfferParams.offerId }}
                  />
                }
              >
                Открыть в каталоге
              </Button>
            </div>
          ) : (
            <div className={styles.catalogBox}>
              <div className={styles.catalogText}>
                <p className="text-body-sm-strong">Код пока не опубликован в каталоге</p>
                <p className={`text-caption ${styles.mutedText}`}>
                  Проверка не публикует коды автоматически. Если промокод публичный (не персональный и не одноразовый),
                  вы можете отправить его на модерацию.
                </p>
              </div>
              <Button
                variant="secondary"
                size="sm"
                icon={icons.Send}
                render={<Link to="/submit" search={submitPrefill} />}
              >
                Отправить код в каталог
              </Button>
            </div>
          )}
        </div>
      )}

      {check.status === 'rejected' && (
        <div className={styles.body}>
          <div className={styles.headingRow}>
            <Icon icon={icons.CircleX} size={20} className={styles.dangerIcon} />
            <h2 className={`text-title ${styles.heading}`}>{formatPublicCheckRejectReason(check.rejectReason)}</h2>
          </div>
          {check.rawReason && (
            <div className={styles.rawReasonBox}>
              <span className={`text-caption ${styles.mutedText}`}>Ответ магазина</span>
              <p className={`text-body-sm ${styles.primaryText}`}>{check.rawReason}</p>
            </div>
          )}
          {check.conditionsNote && <p className={`text-body-sm ${styles.primaryText}`}>{check.conditionsNote}</p>}
          {check.cached && (
            <p className={`text-caption ${styles.hintText}`}>
              Показан свежий результат недавней проверки с теми же параметрами.
            </p>
          )}
          {catalogOfferParams && (
            <div className={styles.catalogBox}>
              <div className={styles.catalogText}>
                <p className="text-body-sm-strong">Этот код есть в каталоге</p>
                <p className={`text-caption ${styles.mutedText}`}>
                  Посмотрите полные условия акции и похожие предложения магазина.
                </p>
              </div>
              <Button
                variant="secondary"
                size="sm"
                icon={icons.ExternalLink}
                render={
                  <Link
                    to="/m/$slug/o/$offerId"
                    params={{ slug: catalogOfferParams.slug, offerId: catalogOfferParams.offerId }}
                  />
                }
              >
                Открыть в каталоге
              </Button>
            </div>
          )}
        </div>
      )}

      {check.status === 'inconclusive' && (
        <div className={styles.body}>
          <div className={styles.headingRow}>
            <Icon icon={icons.CircleHelp} size={20} className={styles.mutedIcon} />
            <h2 className={`text-title ${styles.heading}`}>
              {formatPublicCheckInconclusiveReason(check.inconclusiveReason)}
            </h2>
          </div>
          <GotchaNote tone="neutral" icon={icons.Info} showTitle={false}>
            Это временная техническая проблема на стороне магазина или антибот-проверки, а не отказ самого промокода.
            Попробуйте повторить проверку позже.
          </GotchaNote>
        </div>
      )}

      {pollError && (
        <div className={styles.pollError} role="alert">
          <p className="text-body-sm">{pollError.message}</p>
          {onRetryPoll && (
            <Button type="button" variant="secondary" size="sm" icon={icons.RotateCcw} onClick={onRetryPoll}>
              Повторить запрос статуса
            </Button>
          )}
        </div>
      )}

      <dl className={styles.metaGrid}>
        <div className={styles.metaItem}>
          <dt className={`text-caption ${styles.mutedText}`}>Платформа</dt>
          <dd className="text-body-sm">{PUBLIC_CHECK_PLATFORM_LABELS[check.platform]}</dd>
        </div>
        <div className={styles.metaItem}>
          <dt className={`text-caption ${styles.mutedText}`}>Покупатель</dt>
          <dd className="text-body-sm">{PUBLIC_CHECK_CUSTOMER_TYPE_LABELS[check.customerType]}</dd>
        </div>
        <div className={styles.metaItem}>
          <dt className={`text-caption ${styles.mutedText}`}>Регион</dt>
          <dd className={`text-body-sm ${styles.monoInline}`}>{check.region}</dd>
        </div>
        <div className={styles.metaItem}>
          <dt className={`text-caption ${styles.mutedText}`}>{check.finishedAt ? 'Проверено' : 'Создано'}</dt>
          <dd className="text-body-sm">{formatPublicCheckDateTime(check.finishedAt ?? check.createdAt)}</dd>
        </div>
      </dl>

      <div className={styles.footer}>
        <Button type="button" variant="secondary" size="md" icon={icons.RotateCcw} onClick={onReset}>
          Проверить другой код
        </Button>
      </div>
    </section>
  )
}
