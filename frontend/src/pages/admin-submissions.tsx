import { useState } from 'react'

import { ErrorState } from '@/common/ui/EmptyState/index.ts'
import { Skeleton } from '@/common/ui/Skeleton/index.ts'
import {
  ADMIN_SUBMISSIONS_PAGE_SIZE,
  AdminSubmissionsList,
  AdminSubmissionsToolbar,
  FarmCapabilitiesBanner,
  FarmCheckDrawer,
  PublishSubmissionDrawer,
  PublishedOfferFarmBanner,
  RejectSubmissionDialog,
  isAdminApiError,
  toAdminOffer,
  useAdminSubmissions,
  useAdminSubmissionsFilters,
  useCreateMerchant,
  useFarmCheckDrawer,
  usePublishSubmission,
  useRejectSubmission,
  useStaffMerchants,
  type AdminOffer,
  type AdminSubmission,
  type AdminSubmissionsSearchParams,
} from '@/modules/admin/index.ts'

import styles from './admin-submissions.module.css'

export interface AdminSubmissionsPageProps {
  search: AdminSubmissionsSearchParams
  onSearchChange: (next: AdminSubmissionsSearchParams) => Promise<unknown>
}

export function AdminSubmissionsPage({ search, onSearchChange }: AdminSubmissionsPageProps) {
  const filters = useAdminSubmissionsFilters(search, onSearchChange)
  const merchantsQuery = useStaffMerchants()
  const submissionsQuery = useAdminSubmissions({
    status: filters.apiStatus,
    merchantId: filters.merchantId,
    personalSuspected: filters.personalSuspected,
    search: search.q,
    limit: ADMIN_SUBMISSIONS_PAGE_SIZE,
    offset: filters.offset,
  })

  const publishMutation = usePublishSubmission()
  const rejectMutation = useRejectSubmission()
  const createMerchantMutation = useCreateMerchant()

  const [publishTarget, setPublishTarget] = useState<AdminSubmission | null>(null)
  const [publishError, setPublishError] = useState<string | null>(null)
  const [rejectTarget, setRejectTarget] = useState<AdminSubmission | null>(null)
  const [rejectError, setRejectError] = useState<string | null>(null)
  const [lastPublishedOffer, setLastPublishedOffer] = useState<AdminOffer | null>(null)

  const farmCheck = useFarmCheckDrawer({
    onTerminal: (_finishedCheck, refreshedOffer) => {
      if (refreshedOffer) {
        setLastPublishedOffer((prev) => (prev && prev.id === refreshedOffer.id ? refreshedOffer : prev))
      }
    },
  })

  const merchantsById = new Map((merchantsQuery.data ?? []).map((merchant) => [merchant.id, merchant]))

  return (
    <main className={styles.page}>
      <header className={styles.header}>
        <div className={styles.titleBlock}>
          <h1 className="text-h1">Заявки на модерацию</h1>
          <p className={`text-body-sm ${styles.subtitle}`}>
            Проверка предложенных пользователями промокодов, контроль персональных кодов и публикация в каталог.
          </p>
        </div>
      </header>

      <FarmCapabilitiesBanner {...farmCheck.bannerProps} />

      {lastPublishedOffer && (
        <PublishedOfferFarmBanner
          offer={lastPublishedOffer}
          capabilities={farmCheck.capabilities}
          capabilitiesLoading={farmCheck.capabilitiesLoading}
          capabilitiesError={Boolean(farmCheck.capabilitiesError)}
          onFarmCheck={(offer) => farmCheck.openForOffer(offer)}
          onDismiss={() => setLastPublishedOffer(null)}
        />
      )}

      <AdminSubmissionsToolbar
        search={filters.queryInput}
        onSearchChange={filters.setQueryInput}
        status={filters.statusTab}
        onStatusChange={filters.setStatusTab}
        personalSuspected={filters.personalSuspected}
        onPersonalSuspectedChange={filters.setPersonalSuspected}
        merchantId={filters.merchantId}
        onMerchantIdChange={filters.setMerchantId}
        merchants={merchantsQuery.data ?? []}
        hasFilters={filters.hasFilters}
        onReset={filters.reset}
      />

      {submissionsQuery.isPending ? (
        <div className={styles.skeletons} aria-busy="true" aria-label="Загрузка заявок модерации">
          <Skeleton height={72} />
          <Skeleton height={72} />
          <Skeleton height={72} />
        </div>
      ) : submissionsQuery.isError ? (
        <ErrorState
          title="Не удалось загрузить очередь заявок"
          description={
            isAdminApiError(submissionsQuery.error)
              ? submissionsQuery.error.serverMessage
              : 'Проверьте соединение с сервером.'
          }
          onRetry={() => void submissionsQuery.refetch()}
        />
      ) : (
        <AdminSubmissionsList
          submissions={submissionsQuery.data.items}
          total={submissionsQuery.data.total}
          limit={submissionsQuery.data.limit}
          offset={submissionsQuery.data.offset}
          hasMore={submissionsQuery.data.hasMore}
          hasFilters={filters.hasFilters}
          capabilities={farmCheck.capabilities}
          capabilitiesLoading={farmCheck.capabilitiesLoading}
          capabilitiesError={Boolean(farmCheck.capabilitiesError)}
          merchantsById={merchantsById}
          onPublish={(submission) => {
            setPublishError(null)
            setPublishTarget(submission)
          }}
          onReject={(submission) => {
            setRejectError(null)
            setRejectTarget(submission)
          }}
          onFarmCheck={(submission) =>
            farmCheck.openForSubmission(
              submission,
              submission.merchantId ? (merchantsById.get(submission.merchantId) ?? null) : null,
            )
          }
          onPageChange={filters.setOffset}
          onResetFilters={filters.reset}
        />
      )}

      <PublishSubmissionDrawer
        submission={publishTarget}
        merchants={merchantsQuery.data ?? []}
        open={publishTarget !== null}
        onOpenChange={(open) => {
          if (!open) {
            setPublishTarget(null)
            setPublishError(null)
          }
        }}
        onCreateMerchant={(payload) => createMerchantMutation.mutateAsync(payload)}
        creatingMerchant={createMerchantMutation.isPending}
        pending={publishMutation.isPending}
        serverError={publishError}
        onSubmit={(submissionId, body) => {
          setPublishError(null)
          publishMutation.mutate(
            { id: submissionId, body },
            {
              onSuccess: (result) => {
                setLastPublishedOffer(toAdminOffer(result.offer))
                setPublishTarget(null)
                setPublishError(null)
              },
              onError: (err) => {
                if (isAdminApiError(err) && err.status === 409) {
                  setPublishError('Заявка уже была обработана другим модератором (или выбранный магазин в архиве).')
                  return
                }
                setPublishError(isAdminApiError(err) ? err.serverMessage : 'Не удалось опубликовать заявку')
              },
            },
          )
        }}
      />

      <RejectSubmissionDialog
        submission={rejectTarget}
        open={rejectTarget !== null}
        onOpenChange={(open) => {
          if (!open) {
            setRejectTarget(null)
            setRejectError(null)
          }
        }}
        pending={rejectMutation.isPending}
        error={rejectError}
        onConfirm={(submissionId, body) => {
          setRejectError(null)
          rejectMutation.mutate(
            { id: submissionId, body },
            {
              onSuccess: () => {
                setRejectTarget(null)
                setRejectError(null)
              },
              onError: (err) => {
                if (isAdminApiError(err) && err.status === 409) {
                  setRejectError(
                    'Эта заявка уже была обработана ранее. Закройте окно, чтобы увидеть актуальный статус.',
                  )
                  return
                }
                setRejectError(isAdminApiError(err) ? err.serverMessage : 'Не удалось отклонить заявку')
              },
            },
          )
        }}
      />

      <FarmCheckDrawer {...farmCheck.drawerProps} />
    </main>
  )
}
