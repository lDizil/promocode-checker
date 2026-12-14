import { useState } from 'react'

import { ErrorState } from '@/common/ui/EmptyState/index.ts'
import { Skeleton } from '@/common/ui/Skeleton/index.ts'
import {
  ADMIN_MERCHANTS_PAGE_SIZE,
  AdminMerchantsTable,
  AdminMerchantsToolbar,
  ArchiveMerchantDialog,
  isAdminApiError,
  useAdminMerchants,
  useAdminMerchantsActions,
  useAdminMerchantsFilters,
  type AdminMerchant,
  type AdminMerchantsSearchParams,
} from '@/modules/admin/index.ts'

import styles from './admin-merchants.module.css'

export interface AdminMerchantsPageProps {
  search: AdminMerchantsSearchParams
  onSearchChange: (next: AdminMerchantsSearchParams) => Promise<unknown>
}

export function AdminMerchantsPage({ search, onSearchChange }: AdminMerchantsPageProps) {
  const filters = useAdminMerchantsFilters(search, onSearchChange)
  const query = useAdminMerchants({
    search: search.q,
    status: filters.status,
    verificationEnabled: filters.verificationEnabled,
    limit: ADMIN_MERCHANTS_PAGE_SIZE,
    offset: filters.offset,
  })
  const { pendingVisibility, pendingVerification, toggleVisibility, toggleVerification, archiveMutation } =
    useAdminMerchantsActions()
  const [archiveTarget, setArchiveTarget] = useState<AdminMerchant | null>(null)
  const [archiveError, setArchiveError] = useState<string | null>(null)

  const hasFilters = Boolean(search.q?.trim() || filters.status || filters.verificationEnabled !== undefined)

  return (
    <main className={styles.page}>
      <header className={styles.header}>
        <div className={styles.titleBlock}>
          <h1 className="text-h1">Магазины</h1>
          <p className={`text-body-sm ${styles.subtitle}`}>
            Управление видимостью в каталоге, независимым kill-switch проверки промокодов и архивацией.
          </p>
        </div>
      </header>

      <AdminMerchantsToolbar
        search={filters.queryInput}
        onSearchChange={filters.setQueryInput}
        status={filters.status}
        onStatusChange={filters.setStatus}
        verificationEnabled={filters.verificationEnabled}
        onVerificationChange={filters.setVerification}
        onReset={filters.reset}
      />

      {query.isPending ? (
        <div className={styles.skeletons} aria-busy="true" aria-label="Загрузка списка магазинов">
          <Skeleton height={56} />
          <Skeleton height={56} />
          <Skeleton height={56} />
          <Skeleton height={56} />
        </div>
      ) : query.isError ? (
        <ErrorState
          title="Не удалось загрузить магазины"
          description={isAdminApiError(query.error) ? query.error.serverMessage : 'Проверьте соединение с сервером.'}
          onRetry={() => void query.refetch()}
        />
      ) : (
        <AdminMerchantsTable
          merchants={query.data.items}
          limit={query.data.limit}
          offset={query.data.offset}
          hasMore={query.data.hasMore}
          pendingVisibility={pendingVisibility}
          pendingVerification={pendingVerification}
          onToggleVisibility={toggleVisibility}
          onToggleVerification={toggleVerification}
          onRequestArchive={(merchant) => {
            setArchiveError(null)
            setArchiveTarget(merchant)
          }}
          onPageChange={filters.setOffset}
          onResetFilters={filters.reset}
          hasFilters={hasFilters}
        />
      )}

      <ArchiveMerchantDialog
        merchant={archiveTarget}
        open={archiveTarget !== null}
        onOpenChange={(open) => {
          if (!open) {
            setArchiveTarget(null)
            setArchiveError(null)
          }
        }}
        pending={archiveMutation.isPending}
        error={archiveError}
        onConfirm={(id) => {
          setArchiveError(null)
          archiveMutation.mutate(id, {
            onSuccess: () => {
              setArchiveTarget(null)
              setArchiveError(null)
            },
            onError: (err) => {
              setArchiveError(isAdminApiError(err) ? err.serverMessage : 'Не удалось архивировать магазин')
            },
          })
        }}
      />
    </main>
  )
}
