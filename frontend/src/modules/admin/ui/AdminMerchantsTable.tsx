import { Link } from '@tanstack/react-router'

import { Button } from '@/common/ui/Button/index.ts'
import { EmptyState } from '@/common/ui/EmptyState/index.ts'
import { GotchaNote } from '@/common/ui/GotchaNote/index.ts'
import { Icon, icons } from '@/common/ui/Icon/index.ts'
import { Switch } from '@/common/ui/Switch/index.ts'
import { Tag } from '@/common/ui/Tag/index.ts'

import { canMutateMerchant, formatAdminDateTime, getGlobalFlagOverrides, type AdminMerchant } from '../model/admin.ts'
import styles from './AdminMerchantsTable.module.css'
import { MerchantStatusBadge } from './MerchantStatusBadge.tsx'

export interface AdminMerchantsTableProps {
  merchants: readonly AdminMerchant[]
  limit: number
  offset: number
  hasMore: boolean
  pendingVisibility: ReadonlySet<string>
  pendingVerification: ReadonlySet<string>
  onToggleVisibility: (id: string, visible: boolean) => void
  onToggleVerification: (id: string, enabled: boolean) => void
  onRequestArchive: (merchant: AdminMerchant) => void
  onPageChange: (nextOffset: number) => void
  onResetFilters?: () => void
  hasFilters?: boolean
}

function safeDomain(url: string): string {
  if (!url) return 'Сайт не указан'
  try {
    return new URL(url).hostname.replace(/^www\./, '')
  } catch {
    return url
  }
}

export function AdminMerchantsTable({
  merchants,
  limit,
  offset,
  hasMore,
  pendingVisibility,
  pendingVerification,
  onToggleVisibility,
  onToggleVerification,
  onRequestArchive,
  onPageChange,
  onResetFilters,
  hasFilters = false,
}: AdminMerchantsTableProps) {
  if (merchants.length === 0) {
    return (
      <EmptyState
        illustration="empty-cart"
        title={hasFilters ? 'Магазины по фильтрам не найдены' : 'В каталоге пока нет магазинов'}
        description={
          hasFilters
            ? 'Попробуйте изменить запрос или сбросить фильтры видимости и проверки.'
            : 'Как только магазины появятся в базе данных, ими можно будет управлять здесь.'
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
  const to = offset + merchants.length
  const hasGlobalVisibilityOff = merchants.some((m) => getGlobalFlagOverrides(m).visibilityOverriddenByGlobal)
  const hasGlobalVerificationOff = merchants.some((m) => getGlobalFlagOverrides(m).verificationOverriddenByGlobal)

  return (
    <div className={styles.container}>
      {(hasGlobalVisibilityOff || hasGlobalVerificationOff) && (
        <GotchaNote tone="warning" title="Действует глобальный флаг" icon={icons.TriangleAlert}>
          {hasGlobalVisibilityOff && hasGlobalVerificationOff
            ? 'Глобальные флаги feature_flags скрывают каталог и отключают автопроверку для всех магазинов, даже если локальные тумблеры включены.'
            : hasGlobalVisibilityOff
              ? 'Глобальный флаг visible=false скрывает каталог для всех магазинов, даже если локальный тумблер видимости включён.'
              : 'Глобальный флаг auto_check=false временно останавливает автопроверку для всех магазинов, даже если локальный тумблер включён.'}
        </GotchaNote>
      )}

      <div className={styles.tableWrap}>
        <table className={styles.table}>
          <thead>
            <tr>
              <th scope="col" className={styles.merchantCol}>
                Магазин
              </th>
              <th scope="col" className={styles.statusCol}>
                Статус
              </th>
              <th scope="col" className={styles.toggleCol}>
                Виден в каталоге
              </th>
              <th scope="col" className={styles.toggleCol}>
                Автопроверка
              </th>
              <th scope="col" className={styles.numCol}>
                Коды / проверки
              </th>
              <th scope="col" className={styles.actionsCol}>
                Действия
              </th>
            </tr>
          </thead>
          <tbody>
            {merchants.map((merchant) => {
              const mutable = canMutateMerchant(merchant)
              const overrides = getGlobalFlagOverrides(merchant)
              const visPending = pendingVisibility.has(merchant.id)
              const verPending = pendingVerification.has(merchant.id)
              return (
                <tr key={merchant.id} data-archived={!mutable || undefined}>
                  <td className={styles.merchantCol}>
                    <div className={styles.merchantCell}>
                      <Link
                        to="/admin/merchants/$merchantId"
                        params={{ merchantId: merchant.id }}
                        className={`text-title ${styles.merchantLink}`}
                      >
                        {merchant.name}
                      </Link>
                      <span className={`text-caption ${styles.merchantSub}`}>
                        {safeDomain(merchant.siteUrl)}
                        {merchant.archivedAt ? ` · архив ${formatAdminDateTime(merchant.archivedAt)}` : ''}
                      </span>
                    </div>
                  </td>
                  <td className={styles.statusCol}>
                    <MerchantStatusBadge merchant={merchant} />
                  </td>
                  <td className={styles.toggleCol}>
                    <div className={styles.switchCell}>
                      <Switch
                        label={`Видимость магазина ${merchant.name}`}
                        hideLabel
                        checked={merchant.visible}
                        disabled={!mutable}
                        pending={visPending}
                        onCheckedChange={(next) => onToggleVisibility(merchant.id, next)}
                      />
                      {overrides.visibilityOverriddenByGlobal && <Tag tone="warning">Глобально выкл</Tag>}
                    </div>
                  </td>
                  <td className={styles.toggleCol}>
                    <div className={styles.switchCell}>
                      <Switch
                        label={`Проверка промокодов магазина ${merchant.name}`}
                        hideLabel
                        checked={merchant.verificationEnabled}
                        disabled={!mutable}
                        pending={verPending}
                        onCheckedChange={(next) => onToggleVerification(merchant.id, next)}
                      />
                      {overrides.verificationOverriddenByGlobal && <Tag tone="warning">Глобально выкл</Tag>}
                    </div>
                  </td>
                  <td className={styles.numCol}>
                    <span className={`text-body-sm ${styles.counts}`}>
                      {merchant.promoCodeCount} / {merchant.promoCheckCount}
                    </span>
                  </td>
                  <td className={styles.actionsCol}>
                    <div className={styles.rowActions}>
                      <Button
                        variant="secondary"
                        size="sm"
                        icon={icons.Pencil}
                        render={<Link to="/admin/merchants/$merchantId" params={{ merchantId: merchant.id }} />}
                      >
                        Открыть
                      </Button>
                      {mutable && (
                        <Button
                          type="button"
                          variant="danger-ghost"
                          size="sm"
                          icon={icons.Archive}
                          onClick={() => onRequestArchive(merchant)}
                        >
                          В архив
                        </Button>
                      )}
                    </div>
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>

      <div className={styles.cards}>
        {merchants.map((merchant) => {
          const mutable = canMutateMerchant(merchant)
          const overrides = getGlobalFlagOverrides(merchant)
          const visPending = pendingVisibility.has(merchant.id)
          const verPending = pendingVerification.has(merchant.id)
          return (
            <article key={merchant.id} className={styles.card} data-archived={!mutable || undefined}>
              <div className={styles.cardHead}>
                <div className={styles.merchantCell}>
                  <Link
                    to="/admin/merchants/$merchantId"
                    params={{ merchantId: merchant.id }}
                    className={`text-title ${styles.merchantLink}`}
                  >
                    {merchant.name}
                  </Link>
                  <span className={`text-caption ${styles.merchantSub}`}>
                    {safeDomain(merchant.siteUrl)}
                    {merchant.archivedAt ? ` · архив ${formatAdminDateTime(merchant.archivedAt)}` : ''}
                  </span>
                </div>
                <MerchantStatusBadge merchant={merchant} />
              </div>

              <div className={styles.cardSwitches}>
                <div className={styles.cardSwitchRow}>
                  <Switch
                    label="Виден в каталоге"
                    checked={merchant.visible}
                    disabled={!mutable}
                    pending={visPending}
                    onCheckedChange={(next) => onToggleVisibility(merchant.id, next)}
                  />
                  {overrides.visibilityOverriddenByGlobal && <Tag tone="warning">Глобально выкл</Tag>}
                </div>
                <div className={styles.cardSwitchRow}>
                  <Switch
                    label="Автопроверка промокодов"
                    checked={merchant.verificationEnabled}
                    disabled={!mutable}
                    pending={verPending}
                    onCheckedChange={(next) => onToggleVerification(merchant.id, next)}
                  />
                  {overrides.verificationOverriddenByGlobal && <Tag tone="warning">Глобально выкл</Tag>}
                </div>
              </div>

              <div className={styles.cardMeta}>
                <span className={`text-caption ${styles.counts}`}>
                  <Icon icon={icons.Ticket} size={16} />
                  Промокодов: {merchant.promoCodeCount} · Проверок: {merchant.promoCheckCount}
                </span>
              </div>

              <div className={styles.cardActions}>
                <Button
                  variant="secondary"
                  size="sm"
                  icon={icons.Pencil}
                  render={<Link to="/admin/merchants/$merchantId" params={{ merchantId: merchant.id }} />}
                >
                  Открыть
                </Button>
                {mutable && (
                  <Button
                    type="button"
                    variant="danger-ghost"
                    size="sm"
                    icon={icons.Archive}
                    onClick={() => onRequestArchive(merchant)}
                  >
                    В архив
                  </Button>
                )}
              </div>
            </article>
          )
        })}
      </div>

      {(offset > 0 || hasMore) && (
        <nav className={styles.pagination} aria-label="Постраничная навигация">
          <span className={`text-caption ${styles.pageRange}`}>
            Показаны {from}–{to}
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
